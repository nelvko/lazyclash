package app

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/nelvko/lazyclash/internal/configuration"
	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/service"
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

// CreateProfile downloads or reads a source, validates it, and publishes one
// complete profile atomically. Metadata is stored separately from the core
// recipe and never becomes part of the generated Mihomo YAML.
func (a *App) CreateProfile(ctx context.Context, draft ProfileDraft) error {
	_, err := a.ImportProfile(ctx, draft)
	return err
}

// ImportProfile selects the first profile saved to an empty library when the
// default configuration is selected. A saved entry is returned even if selection fails.
func (a *App) ImportProfile(ctx context.Context, draft ProfileDraft) (ProfileImportResult, error) {
	var result ProfileImportResult
	if draft.Name != "" && configuration.CleanName(draft.Name) == "" {
		return result, diagnostic.New("diagnostic.profile.emptyName", "profile name must not be empty")
	}
	draft.Description = configuration.CleanDescription(draft.Description)
	draft.Address = strings.TrimSpace(draft.Address)
	userAgent, err := configuration.SourceUserAgent(draft.Address, draft.UserAgent)
	if err != nil {
		return result, err
	}
	err = a.locked(ctx, func() error {
		m, target, err := a.profileImportTarget()
		if err != nil {
			return err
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
		var status service.Status
		var selectionErr error
		if selectFirst {
			status, selectionErr = a.profileServiceStatus(ctx)
		}
		revision, headers, err := a.fetchProfileRevision(ctx, draft.Address, userAgent)
		if err != nil {
			return err
		}
		entry := configuration.ProfileRecord{
			Spec:        configuration.Profile{Core: "mihomo", Revision: revision},
			Validated:   true,
			Description: draft.Description,
			Address:     draft.Address,
			UserAgent:   userAgent,
			UpdatedAt:   time.Now().UTC(),
			Quota:       configuration.ParseSubscriptionQuota(headers),
		}
		lib.Profiles[id] = entry
		nameProfile(&lib, id, configuration.ResolveName(draft.Name, headers, draft.Address))
		cfg, recipe, err := a.buildProfile(ctx, lib, id, m, false)
		if err != nil {
			return err
		}
		candidate, err := a.prepareProfileCandidate(ctx, id, m, cfg)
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
		result = ProfileImportResult{ID: id, Name: configuration.DisplayName(lib.Profiles[id].Name, id)}
		if !selectFirst {
			return nil
		}
		if selectionErr == nil {
			selectionErr = a.publishProfileSelection(ctx, target, m, cfg, recipe, status, candidate)
		}
		if selectionErr != nil {
			return diagnostic.New("diagnostic.profile.firstImportNotApplied", "subscription %s was saved, but automatic selection could not be confirmed. If it is not selected, choose Use to retry: %w", result.Name, selectionErr)
		}
		result.Selected = true
		return nil
	})
	return result, err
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

// fetchProfileRevision snapshots the YAML used by the editor and builder.
// Remote services may wrap that YAML in Base64. Local sources are editable YAML files.
func (a *App) fetchProfileRevision(ctx context.Context, address, userAgent string) (string, http.Header, error) {
	download, err := a.downloadSource(ctx, address, userAgent)
	if err != nil {
		return "", nil, err
	}
	raw := download.Raw
	if configuration.IsRemoteSource(address) {
		raw, err = mihomo.NormalizeSubscription(raw)
	} else {
		err = mihomo.ValidateSource(raw)
	}
	if err != nil {
		return "", nil, err
	}
	revision, err := a.library().Put(raw)
	return revision, download.Headers, err
}

// Refresh updates the saved source. A selected profile also picks up the new
// revision using the overrides already applied to this instance.
func (a *App) Refresh(ctx context.Context, reference string) error {
	return a.updateProfile(ctx, reference, "", false)
}

// UpdateProfileAddress replaces a profile's remembered URL or local path only
// after its new content and existing overrides pass validation together.
func (a *App) UpdateProfileAddress(ctx context.Context, reference, address string) error {
	return a.updateProfile(ctx, reference, strings.TrimSpace(address), true)
}

func (a *App) updateProfile(ctx context.Context, reference, address string, changeAddress bool) error {
	return a.locked(ctx, func() error {
		m, target, err := a.profileImportTarget()
		if err != nil {
			return err
		}
		lib, old, err := a.library().Load()
		if err != nil {
			return err
		}
		id, err := resolveProfileID(lib, reference)
		if err != nil {
			return err
		}
		entry, ok := lib.Profiles[id]
		if !ok {
			return diagnostic.New("diagnostic.profile.chooseUpdate", "choose a saved profile to update")
		}
		if !changeAddress {
			address = entry.Address
		}
		if err := a.readProfileSource(ctx, &lib, id, address, changeAddress); err != nil {
			return err
		}
		if changeAddress {
			return a.commitProfileEdit(ctx, lib, old, id, entry, m, target)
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
		if candidate != nil {
			defer candidate.Close()
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := a.library().Save(lib, old); err != nil {
			return err
		}
		if cfg != nil {
			if err := a.publishProfileRefreshCandidate(ctx, target, m, cfg, candidate); err != nil {
				return diagnostic.New("diagnostic.profile.refreshNotApplied", "subscription saved; refresh again to retry the runtime update: %w", err)
			}
		}
		return nil
	})
}

// readProfileSource updates the in-memory candidate using one fetch. Callers
// validate the resulting recipe before committing any metadata to the index.
func (a *App) readProfileSource(ctx context.Context, lib *configuration.Library, id, address string, changeAddress bool) error {
	entry := lib.Profiles[id]
	if _, err := a.library().Read(entry.Spec.Revision); err != nil {
		return err
	}
	if !configuration.IsRemoteSource(address) {
		entry.UserAgent = ""
	}
	revision, headers, err := a.fetchProfileRevision(ctx, address, entry.UserAgent)
	if err != nil {
		return err
	}
	entry.Spec.Revision, entry.UpdatedAt = revision, time.Now().UTC()
	entry.Quota = configuration.ParseSubscriptionQuota(headers)
	if changeAddress {
		entry.Address = address
	}
	lib.Profiles[id] = entry
	if entry.NameSource != configuration.NameCustom {
		if changeAddress {
			nameProfile(lib, id, configuration.ResolveName("", headers, address))
		} else if name := configuration.ProviderName(headers); name != "" {
			nameProfile(lib, id, configuration.NameCandidate{Name: name, Source: configuration.NameProvider})
		}
	}
	return nil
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
	err := a.locked(ctx, func() error {
		if _, _, err := a.profileImportTarget(); err != nil {
			return err
		}
		var err error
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
		if err := a.Refresh(ctx, id); err != nil {
			if ctx.Err() != nil && diagnostic.CancellationOnly(err) {
				return summary, errors.Join(append(failures, err)...)
			}
			summary.Failed++
			failures = append(failures, diagnostic.New("diagnostic.profile.namedError", "%s: %w", configuration.DisplayName(lib.Profiles[id].Name, id), err))
		} else {
			summary.Updated++
		}
	}
	if len(failures) > 0 {
		return summary, diagnostic.New("diagnostic.profile.updateFailures", "%d profiles could not be updated: %w", len(failures), errors.Join(failures...))
	}
	return summary, nil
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

// markProfileValidated records a successful apply without changing its inputs.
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
