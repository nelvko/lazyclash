package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/nelvko/lazyclash/internal/configuration"
	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

// ProfileDraft contains the user-facing metadata for a new complete profile.
// Address may be an HTTP(S) URL or an absolute local file path. The address is saved for refresh.
type ProfileDraft struct {
	Name        string
	Description string
	Address     string
	UserAgent   string
}

// ProfileImportResult describes what committed, including when selection failed.
type ProfileImportResult struct {
	ID       string
	Name     string
	Selected bool
}

// ProfileSaveResult identifies the saved snapshot and whether this import
// should activate it. The private guard binds that decision to the saved state.
type ProfileSaveResult struct {
	ProfileInfo
	AutoActivate bool
	guard        string
}

// CreateProfile saves a source and completes first-profile activation if needed.
func (a *App) CreateProfile(ctx context.Context, draft ProfileDraft) error {
	_, err := a.ImportProfile(ctx, draft)
	return err
}

// ImportProfile selects the first profile saved to an empty library when the
// default configuration is selected. A saved entry is returned even if selection fails.
func (a *App) ImportProfile(ctx context.Context, draft ProfileDraft) (ProfileImportResult, error) {
	saved, err := a.SaveProfile(ctx, draft)
	result := ProfileImportResult{ID: saved.ID, Name: saved.Name}
	if err != nil || !saved.AutoActivate {
		return result, err
	}
	err = a.ActivateFirstProfile(ctx, saved)
	result.Selected = err == nil
	return result, err
}

// SaveProfile checks the source format and commits the subscription without
// starting core validation or changing the selected configuration.
func (a *App) SaveProfile(ctx context.Context, draft ProfileDraft) (ProfileSaveResult, error) {
	var result ProfileSaveResult
	if draft.Name != "" && configuration.CleanName(draft.Name) == "" {
		return result, diagnostic.New("diagnostic.profile.emptyName", "profile name must not be empty")
	}
	draft.Description = configuration.CleanDescription(draft.Description)
	draft.Address = strings.TrimSpace(draft.Address)
	userAgent, err := configuration.SourceUserAgent(draft.Address, draft.UserAgent)
	if err != nil {
		return result, err
	}
	var installation string
	err = a.locked(ctx, func() error {
		m, _, err := a.profileImportTarget()
		if err != nil {
			return err
		}
		installation = m.ID
		_, _, err = a.library().Load()
		return err
	})
	if err != nil {
		return result, err
	}
	download, err := a.fetchProfileSource(ctx, draft.Address, userAgent)
	if err != nil {
		return result, err
	}
	err = a.locked(ctx, func() error {
		m, target, err := a.profileImportTarget()
		if err != nil {
			return err
		}
		if m.ID != installation {
			return profileDownloadChanged()
		}
		lib, old, err := a.library().Load()
		if err != nil {
			return err
		}
		id, err := configurationID(lib, draft.Name)
		if err != nil {
			return err
		}
		selectFirst := len(lib.Profiles) == 0 && m.Applied == "default"
		revision, err := a.library().Put(download.Raw)
		if err != nil {
			return err
		}
		entry := configuration.ProfileRecord{
			Spec:        configuration.Profile{Core: "mihomo", Revision: revision},
			Description: draft.Description,
			Address:     draft.Address,
			UserAgent:   userAgent,
			UpdatedAt:   time.Now().UTC(),
			Quota:       configuration.ParseSubscriptionQuota(download.Headers),
		}
		lib.Profiles[id] = entry
		nameProfile(&lib, id, configuration.ResolveName(draft.Name, download.Headers, draft.Address))
		info, err := a.profileInfo(lib, id, m, true)
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := a.library().Save(lib, old); err != nil {
			return err
		}
		result = ProfileSaveResult{ProfileInfo: info, AutoActivate: selectFirst}
		if selectFirst {
			result.guard = firstActivationGuard(m.ID, target, id, lib.Profiles[id])
		}
		return nil
	})
	return result, err
}

// Bind activation to the generation and this entry only. Saving another profile
// may proceed in between without superseding the first import.
func firstActivationGuard(installation, target, id string, entry configuration.ProfileRecord) string {
	raw, _ := json.Marshal([]any{installation, target, id, entry})
	return digest(raw)
}

// ActivateFirstProfile applies the already-saved snapshot using the current
// service state. A superseded selection never changes the running generation.
func (a *App) ActivateFirstProfile(ctx context.Context, saved ProfileSaveResult) error {
	if !saved.AutoActivate {
		return nil
	}
	err := a.locked(ctx, func() error {
		m, target, err := a.profileImportTarget()
		if err != nil {
			return err
		}
		lib, _, err := a.library().Load()
		if err != nil {
			return err
		}
		entry, ok := lib.Profiles[saved.ID]
		if !ok || m.Applied != "default" || saved.guard != firstActivationGuard(m.ID, target, saved.ID, entry) {
			return diagnostic.New("diagnostic.profile.activationChanged", "the selected configuration or saved subscription has changed")
		}
		return a.applyProfileLocked(ctx, lib, saved.ID, m, target)
	})
	if err != nil {
		return diagnostic.New("diagnostic.profile.firstImportNotApplied", "subscription %s was saved, but automatic selection could not be confirmed. If it is not selected, choose Use to retry: %w", saved.Name, err)
	}
	return nil
}

func (a *App) AddSubscription(ctx context.Context, name, address string) error {
	return a.CreateProfile(ctx, ProfileDraft{Name: name, Address: address})
}

// Called under the instance lock, before reading or downloading a source.
func (a *App) profileImportTarget() (manifest, string, error) {
	m, target, err := a.load()
	if a.installationAbsent(err) {
		return manifest{}, "", diagnostic.New("diagnostic.profile.installForImport", "Install Mihomo before importing or refreshing a subscription.")
	}
	return m, target, err
}

// Fetch and check source bytes without holding the instance lock. Only the
// commit phase writes snapshots, after checking the installation and profile.
func (a *App) fetchProfileSource(ctx context.Context, address, userAgent string) (downloadedSource, error) {
	download, err := a.downloadSource(ctx, address, userAgent)
	if err != nil {
		return downloadedSource{}, err
	}
	if configuration.IsRemoteSource(address) {
		download.Raw, err = mihomo.NormalizeSubscription(download.Raw)
	} else {
		err = mihomo.ValidateSource(download.Raw)
	}
	if err != nil {
		return downloadedSource{}, err
	}
	return download, ctx.Err()
}

func profileDownloadChanged() error {
	return diagnostic.New("diagnostic.profile.downloadChanged", "the installation or subscription source changed. Retry with the current subscription.")
}

// Bind a download to the source it read. A refresh advances UpdatedAt even
// when its response has the same YAML but different quota or title headers.
type profileDownloadTarget struct {
	installation, id, address, userAgent, revision string
	updatedAt                                      time.Time
}

func downloadTarget(installation, id string, record configuration.ProfileRecord) profileDownloadTarget {
	return profileDownloadTarget{
		installation: installation, id: id, address: record.Address,
		userAgent: record.UserAgent, revision: record.Spec.Revision, updatedAt: record.UpdatedAt,
	}
}

type profileSourceUpdate struct {
	target             profileDownloadTarget
	address, userAgent string
	changeAddress      bool
	settings           *ProfileSettings
}

// Refresh updates the saved source. Selection and overrides are checked again
// when the source is ready; they may have changed during the download.
func (a *App) Refresh(ctx context.Context, reference string) error {
	return a.updateProfile(ctx, reference, "", false, nil)
}

// UpdateProfileAddress replaces a profile's remembered URL or local path only
// after its new content and existing overrides pass validation together.
func (a *App) UpdateProfileAddress(ctx context.Context, reference, address string) error {
	return a.updateProfile(ctx, reference, strings.TrimSpace(address), true, nil)
}

func (a *App) updateProfile(ctx context.Context, reference, address string, changeAddress bool, batchTarget *profileDownloadTarget) error {
	var request profileSourceUpdate
	err := a.locked(ctx, func() error {
		m, _, err := a.profileImportTarget()
		if err != nil {
			return err
		}
		lib, _, err := a.library().Load()
		if err != nil {
			return err
		}
		id := reference
		if batchTarget == nil {
			id, err = resolveProfileID(lib, reference)
			if err != nil {
				return err
			}
		}
		entry, ok := lib.Profiles[id]
		if !ok {
			return diagnostic.New("diagnostic.profile.chooseUpdate", "choose a saved profile to update")
		}
		target := downloadTarget(m.ID, id, entry)
		if batchTarget != nil && target != *batchTarget {
			return profileDownloadChanged()
		}
		if !changeAddress {
			address = entry.Address
		}
		userAgent := entry.UserAgent
		if !configuration.IsRemoteSource(address) {
			userAgent = ""
		}
		request = profileSourceUpdate{target: target, address: address, userAgent: userAgent, changeAddress: changeAddress}
		_, err = a.library().Read(entry.Spec.Revision)
		return err
	})
	if err != nil {
		return err
	}
	return a.downloadProfileUpdate(ctx, request)
}

func (a *App) downloadProfileUpdate(ctx context.Context, request profileSourceUpdate) error {
	download, err := a.fetchProfileSource(ctx, request.address, request.userAgent)
	if err != nil {
		return err
	}
	return a.locked(ctx, func() error {
		m, target, err := a.profileImportTarget()
		if err != nil {
			return err
		}
		lib, old, err := a.library().Load()
		if err != nil {
			return err
		}
		id := request.target.id
		previous, ok := lib.Profiles[id]
		if !ok || downloadTarget(m.ID, id, previous) != request.target {
			return profileDownloadChanged()
		}
		if request.settings != nil {
			if profileSettings(id, previous).reviewed != request.settings.reviewed {
				return profileSettingsChanged()
			}
			request.settings.applyMetadata(&lib)
		}
		revision, err := a.library().Put(download.Raw)
		if err != nil {
			return err
		}
		entry := lib.Profiles[id]
		entry.Spec.Revision, entry.UpdatedAt = revision, time.Now().UTC()
		entry.Quota = configuration.ParseSubscriptionQuota(download.Headers)
		entry.Address, entry.UserAgent = request.address, request.userAgent
		lib.Profiles[id] = entry
		if entry.NameSource != configuration.NameCustom {
			if request.changeAddress {
				nameProfile(&lib, id, configuration.ResolveName("", download.Headers, request.address))
			} else if name := configuration.ProviderName(download.Headers); name != "" {
				nameProfile(&lib, id, configuration.NameCandidate{Name: name, Source: configuration.NameProvider})
			}
		}
		if request.changeAddress || request.settings != nil {
			return a.commitProfileEdit(ctx, lib, old, id, previous, m, target)
		}
		var cfg []byte
		var candidate *geoCandidate
		if m.Applied == id {
			cfg, candidate, err = a.prepareSelectedRefresh(ctx, &lib, id, &m)
		} else {
			err = a.validateProfile(ctx, &lib, id, m)
		}
		if err != nil {
			return err
		}
		defer candidate.Close()
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := a.library().Save(lib, old); err != nil {
			return err
		}
		if cfg != nil {
			if err := a.publishProfileRefreshCandidate(ctx, target, m, cfg, candidate, mihomo.Client.Reload); err != nil {
				return diagnostic.New("diagnostic.profile.refreshNotApplied", "subscription saved; refresh again to retry the runtime update: %w", err)
			}
		}
		return nil
	})
}

// A failed runtime reload can leave a newer source in the library. Compare
// against the deployed recipe so retrying that same download still reloads.
func (a *App) prepareSelectedRefresh(ctx context.Context, lib *configuration.Library, id string, m *manifest) ([]byte, *geoCandidate, error) {
	if m.Build == nil || m.Build.Profile != id || m.Build.Recipe == nil || m.Build.Recipe.Core != "mihomo" {
		return nil, nil, diagnostic.New("diagnostic.profile.pinnedRecipeMissing", "could not identify the applied profile recipe")
	}
	entry := lib.Profiles[id]
	entry.Validated = true
	lib.Profiles[id] = entry
	if entry.Spec == *m.Build.Recipe {
		return nil, nil, nil
	}
	next := buildRecord{Profile: id, Recipe: &entry.Spec}
	cfg, err := a.buildRecipe(next, *m)
	if err != nil {
		return nil, nil, err
	}
	var candidate *geoCandidate
	if digest(cfg) != m.SHA {
		candidate, err = a.prepareProfileCandidate(ctx, id, *m, cfg)
		if err != nil {
			return nil, nil, err
		}
	}
	m.Build = &next
	return cfg, candidate, nil
}

type ProfileRefreshSummary struct {
	Updated int
	Failed  int
}

// RefreshAllProfiles commits each profile independently, preserving successful
// downloads if another fails. Cancellation stops the remaining downloads.
func (a *App) RefreshAllProfiles(ctx context.Context) (ProfileRefreshSummary, error) {
	var summary ProfileRefreshSummary
	var lib configuration.Library
	var installation string
	err := a.locked(ctx, func() error {
		m, _, err := a.profileImportTarget()
		if err != nil {
			return err
		}
		installation = m.ID
		lib, _, err = a.library().Load()
		return err
	})
	if err != nil {
		return summary, err
	}
	var failures []error
	for _, id := range lib.OrderedProfileIDs() {
		if err := ctx.Err(); err != nil {
			return summary, errors.Join(append(failures, err)...)
		}
		target := downloadTarget(installation, id, lib.Profiles[id])
		if err := a.updateProfile(ctx, id, "", false, &target); err != nil {
			if ctx.Err() != nil && diagnostic.CancellationOnly(err) {
				return summary, errors.Join(append(failures, err)...)
			}
			summary.Failed++
			failures = append(failures, diagnostic.New("diagnostic.profile.namedError", "%s: %w", configuration.DisplayName(lib.Profiles[id].Name, id), err))
		} else {
			summary.Updated++
		}
	}
	return summary, errors.Join(failures...)
}

func (a *App) validateProfile(ctx context.Context, lib *configuration.Library, id string, m manifest) error {
	if _, _, err := a.buildProfile(ctx, *lib, id, m, true); err != nil {
		return err
	}
	entry := lib.Profiles[id]
	entry.Validated = true
	lib.Profiles[id] = entry
	return nil
}

// markProfileValidated records a successful core check without changing its inputs.
func (a *App) markProfileValidated(name string) error {
	if name == "default" {
		return nil
	}
	lib, old, err := a.library().Load()
	if err != nil {
		return err
	}
	entry, ok := lib.Profiles[name]
	if !ok {
		return os.ErrNotExist
	}
	if entry.Validated {
		return nil
	}
	entry.Validated = true
	lib.Profiles[name] = entry
	return a.library().Save(lib, old)
}
