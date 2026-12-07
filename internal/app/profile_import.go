package app

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/profile"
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

// ImportProfile validates the downloaded snapshot with the current settings.
// A saved entry is returned even if its validation or selection fails.
func (a *App) ImportProfile(ctx context.Context, draft ProfileDraft) (ProfileImportResult, error) {
	saved, err := a.SaveProfile(ctx, draft)
	result := ProfileImportResult{ID: saved.ID, Name: saved.Name}
	if err != nil {
		return result, err
	}
	err = a.CompleteProfileImport(ctx, saved)
	if err != nil && !saved.AutoActivate {
		return result, diagnostic.New("diagnostic.profile.savedNotValidated", "subscription %s was saved; validation did not complete: %w", saved.Name, err)
	}
	result.Selected = saved.AutoActivate && err == nil
	return result, err
}

// SaveProfile checks the source format and commits the subscription without
// starting core validation or changing the selected configuration.
func (a *App) SaveProfile(ctx context.Context, draft ProfileDraft) (ProfileSaveResult, error) {
	var result ProfileSaveResult
	if draft.Name != "" && profile.CleanName(draft.Name) == "" {
		return result, diagnostic.New("diagnostic.profile.emptyName", "profile name must not be empty")
	}
	draft.Description = profile.CleanDescription(draft.Description)
	draft.Address = strings.TrimSpace(draft.Address)
	userAgent, err := profile.SourceUserAgent(draft.Address, draft.UserAgent)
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
		id, err := newProfileID(lib, draft.Name)
		if err != nil {
			return err
		}
		selectFirst := len(lib.Profiles) == 0 && m.Applied == "default"
		revision, err := a.library().Put(download.Raw)
		if err != nil {
			return err
		}
		entry := profile.Record{
			Spec:        profile.Spec{Core: "mihomo", Revision: revision},
			Description: draft.Description,
			Address:     draft.Address,
			UserAgent:   userAgent,
			UpdatedAt:   time.Now().UTC(),
			Quota:       profile.ParseQuota(download.Headers),
		}
		lib.Profiles[id] = entry
		nameProfile(&lib, id, profile.ResolveName(draft.Name, download.Headers, draft.Address))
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
		result.guard = result.importGuard(m.ID, target, lib.Profiles[id])
		return nil
	})
	return result, err
}

// Auto-selection requires the original entry and generation. An inactive
// import can finish after a rename or a change of the active subscription.
func (saved ProfileSaveResult) importGuard(installation, target string, entry profile.Record) string {
	state := []any{installation, saved.ID, entry.Spec, entry.UpdatedAt}
	if saved.AutoActivate {
		state = []any{installation, saved.ID, entry, target}
	}
	raw, _ := json.Marshal(state)
	return digest(raw)
}

// CompleteProfileImport validates the committed snapshot. Automatic selection
// publishes its own validated candidate in a single pass.
func (a *App) CompleteProfileImport(ctx context.Context, saved ProfileSaveResult) error {
	err := a.locked(ctx, func() error {
		m, target, err := a.profileImportTarget()
		if err != nil {
			return err
		}
		lib, old, err := a.library().Load()
		if err != nil {
			return err
		}
		entry, ok := lib.Profiles[saved.ID]
		if !ok || (saved.AutoActivate && m.Applied != "default") || saved.guard != saved.importGuard(m.ID, target, entry) {
			return diagnostic.New("diagnostic.profile.activationChanged", "the selected configuration or saved subscription has changed")
		}
		if !saved.AutoActivate {
			return a.checkSavedProfile(ctx, lib, old, saved.ID, m)
		}
		return a.applyProfileLocked(ctx, lib, old, saved.ID, m, target)
	})
	if err != nil && saved.AutoActivate {
		return diagnostic.New("diagnostic.profile.firstImportNotApplied", "subscription %s was saved, but automatic selection could not be confirmed: %w", saved.Name, err)
	}
	return err
}

// Called under the instance lock, before reading or downloading a source.
func (a *App) profileImportTarget() (manifest, string, error) {
	m, target, err := a.load()
	if a.installationAbsent(err) {
		return manifest{}, "", diagnostic.New("diagnostic.profile.installForImport", "Mihomo is not installed")
	}
	return m, target, err
}

// Fetch and check source bytes without holding the instance lock. Only the
// commit phase writes snapshots, after checking the installation and profile.
func (a *App) fetchProfileSource(ctx context.Context, address, userAgent string) (profile.Source, error) {
	download, err := profile.ReadSource(ctx, address, userAgent, a.HTTP)
	if err != nil {
		return profile.Source{}, err
	}
	if profile.IsRemoteSource(address) {
		download.Raw, err = mihomo.NormalizeSubscription(download.Raw, download.Headers.Get("Content-Type"))
	} else {
		err = mihomo.ValidateSource(download.Raw)
	}
	if err != nil {
		return profile.Source{}, err
	}
	return download, ctx.Err()
}
