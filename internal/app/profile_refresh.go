package app

import (
	"context"
	"errors"
	"time"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/profile"
)

func profileDownloadChanged() error {
	return diagnostic.New("diagnostic.profile.downloadChanged", "the installation or subscription source changed")
}

// Bind a download to the source it read. A refresh advances UpdatedAt even
// when its response has the same YAML but different quota or title headers.
type profileDownloadTarget struct {
	installation, id, address, userAgent, revision string
	updatedAt                                      time.Time
}

func downloadTarget(installation, id string, record profile.Record) profileDownloadTarget {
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
	return a.refreshProfile(ctx, reference, nil)
}

func (a *App) refreshProfile(ctx context.Context, reference string, batchTarget *profileDownloadTarget) error {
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
			id, err = lib.ResolveID(reference)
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
		userAgent := entry.UserAgent
		if !profile.IsRemoteSource(entry.Address) {
			userAgent = ""
		}
		request = profileSourceUpdate{target: target, address: entry.Address, userAgent: userAgent}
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
		entry.Quota = profile.ParseQuota(download.Headers)
		entry.Address, entry.UserAgent = request.address, request.userAgent
		lib.Profiles[id] = entry
		if entry.NameSource != profile.NameCustom {
			if request.changeAddress {
				lib.SetName(id, profile.ResolveName("", download.Headers, request.address))
			} else if name := profile.ProviderName(download.Headers); name != "" {
				lib.SetName(id, profile.NameCandidate{Name: name, Source: profile.NameProvider})
			}
		}
		if request.settings != nil {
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
			if err := a.publishProfileRefreshCandidate(ctx, target, m, cfg, candidate, controller.Client.Reload); err != nil {
				return diagnostic.New("diagnostic.profile.refreshNotApplied", "subscription saved; refresh again to retry the runtime update: %w", err)
			}
		}
		return nil
	})
}

// A failed runtime reload can leave a newer source in the library. Compare
// against the deployed recipe so retrying that same download still reloads.
func (a *App) prepareSelectedRefresh(ctx context.Context, lib *profile.Library, id string, m *manifest) ([]byte, *geoCandidate, error) {
	if m.Build == nil || m.Build.Profile != id || m.Build.Recipe == nil || m.Build.Recipe.Core != "mihomo" {
		return nil, nil, diagnostic.New("diagnostic.profile.pinnedRecipeMissing", "could not identify the applied profile recipe")
	}
	entry := lib.Profiles[id]
	entry.Validated = true
	entry.ValidationFailure = profile.ValidationFailure{}
	entry.ValidatedGlobal = lib.Global.ValidationStamp()
	next, err := recipeRecord(*lib, id)
	if err != nil {
		return nil, nil, err
	}
	if next.fingerprint() == m.Build.fingerprint() {
		entry.EditNotices = m.EditNotices
		lib.Profiles[id] = entry
		return nil, nil, nil
	}
	built, err := a.buildProfileRecipe(ctx, next, *m, false)
	if err != nil {
		return nil, nil, err
	}
	var candidate *geoCandidate
	if digest(built.config) != m.SHA {
		candidate, err = a.prepareProfileCandidate(ctx, id, *m, built.config)
		if err != nil {
			return nil, nil, err
		}
	}
	entry.EditNotices = built.notices
	lib.Profiles[id] = entry
	m.Build, m.EditNotices = &next, built.notices
	return built.config, candidate, nil
}

type ProfileRefreshSummary struct {
	Updated int
	Failed  int
}

// RefreshAllProfiles commits each profile independently, preserving successful
// downloads if another fails. Cancellation stops the remaining downloads.
func (a *App) RefreshAllProfiles(ctx context.Context) (ProfileRefreshSummary, error) {
	var summary ProfileRefreshSummary
	var lib profile.Library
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
		if err := a.refreshProfile(ctx, id, &target); err != nil {
			if ctx.Err() != nil && diagnostic.CancellationOnly(err) {
				return summary, errors.Join(append(failures, err)...)
			}
			summary.Failed++
			failures = append(failures, diagnostic.New("diagnostic.profile.namedError", "%s: %w", profile.DisplayName(lib.Profiles[id].Name, id), err))
		} else {
			summary.Updated++
		}
	}
	return summary, errors.Join(failures...)
}

func (a *App) validateProfile(ctx context.Context, lib *profile.Library, id string, m manifest) error {
	built, err := a.buildProfile(ctx, *lib, id, m, true)
	if err != nil {
		return err
	}
	entry := lib.Profiles[id]
	entry.Validated = true
	entry.ValidationFailure = profile.ValidationFailure{}
	entry.ValidatedGlobal = lib.Global.ValidationStamp()
	entry.EditNotices = built.notices
	lib.Profiles[id] = entry
	return nil
}
