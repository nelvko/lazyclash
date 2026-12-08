package app

import (
	"context"
	"net/url"
	"slices"
	"time"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/service"
)

// RelocateProfile moves a subscription relative to another stable ID in the
// current library. Ordering is independent of the selected runtime profile.
func (a *App) RelocateProfile(ctx context.Context, id, neighborID string, after bool) error {
	return a.locked(ctx, func() error {
		lib, old, err := a.library().Load()
		if err != nil {
			return err
		}
		ids := lib.OrderedProfileIDs()
		from, to := slices.Index(ids, id), slices.Index(ids, neighborID)
		if from < 0 || to < 0 {
			return diagnostic.New("diagnostic.profile.missing", "profile does not exist")
		}
		if from == to {
			return nil
		}
		if from < to {
			to--
		}
		if after {
			to++
		}
		if from == to {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		lib.ProfileOrder = slices.Insert(slices.Delete(ids, from, from+1), to, id)
		return a.library().Save(lib, old)
	})
}

func (a *App) Apply(ctx context.Context, name string) error {
	return a.locked(ctx, func() error {
		lib, old, err := a.library().Load()
		if err != nil {
			return err
		}
		id, err := lib.ResolveID(name)
		if err != nil {
			return err
		}
		if err := a.requireService(); err != nil {
			return err
		}
		m, target, err := a.load()
		if err != nil {
			return err
		}
		return a.applyProfileLocked(ctx, lib, old, id, m, target)
	})
}

// DeactivateProfile keeps an explicit card action bound to its original ID.
// An empty expectedID deliberately addresses whichever profile is selected.
func (a *App) DeactivateProfile(ctx context.Context, expectedID string) error {
	return a.locked(ctx, func() error {
		m, target, err := a.buildTarget()
		if err != nil || target == "" || m.selectedProfile() == "" {
			return err
		}
		if expectedID != "" && expectedID != m.Applied {
			return diagnostic.New("diagnostic.profile.deactivateSelectionChanged", "the selected profile changed; review the selection before deactivating it")
		}
		lib, old, err := a.library().Load()
		if err != nil {
			return err
		}
		return a.applyProfileLocked(ctx, lib, old, "default", m, target)
	})
}

func (a *App) applyProfileLocked(ctx context.Context, lib profile.Library, old []byte, name string, m manifest, target string) error {
	status, err := a.profileServiceStatus(ctx)
	if err != nil {
		return err
	}
	built, err := a.buildProfile(ctx, lib, name, m, false)
	if err != nil {
		return a.recordProfileValidation(ctx, lib, old, name, built.notices, err)
	}
	candidate, err := a.prepareProfileCandidate(ctx, name, m, built.config)
	if err != nil {
		return a.recordProfileValidation(ctx, lib, old, name, built.notices, err)
	}
	defer candidate.Close()
	if err := ctx.Err(); err != nil {
		return err
	}
	// Engine validation is complete even when the subsequent reload fails.
	if err := a.recordProfileValidation(ctx, lib, old, name, built.notices, nil); err != nil {
		return err
	}
	return a.publishProfileSelection(ctx, target, m, built, status, candidate)
}

// Publish the validated selection even when its effective YAML matches the
// previous one. The publisher chooses how to apply it to a running service.
func (a *App) publishProfileSelection(ctx context.Context, old string, m manifest, built profileBuild, status service.Status, candidate *geoCandidate) error {
	m.Applied, m.Build, m.EditNotices = built.recipe.Profile, &built.recipe, built.notices
	return a.publishProfileGeneration(ctx, old, m, built.config, status, generationUpdate{apply: controller.Client.Reload}, candidate)
}

func (a *App) profileServiceStatus(ctx context.Context) (service.Status, error) {
	if err := a.requireService(); err != nil {
		return service.Status{}, err
	}
	bin, config, data := a.paths()
	if err := a.Service.Verify(ctx, bin, config, data); err != nil {
		return service.Status{}, err
	}
	status, err := a.Service.Inspect(ctx)
	if err == nil && (status.State == "activating" || status.State == "deactivating" || status.State == "reloading") {
		return status, diagnostic.New("diagnostic.profile.serviceChanging", "service is changing state")
	}
	return status, err
}

type ProfileInfo struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Description  string    `json:"description,omitempty"`
	NameSource   string    `json:"name_source"`
	NameBase     string    `json:"name_base"`
	Core         string    `json:"core"`
	Kind         string    `json:"kind"`
	Origin       string    `json:"origin"`
	UpdatedAt    time.Time `json:"updated_at"`
	Pending      bool      `json:"pending"`
	Validated    bool      `json:"validated"`
	HasOverrides bool      `json:"has_overrides"`
	EditNotices  int       `json:"edit_notices,omitempty"`

	ValidationFailure profile.ValidationFailure `json:"validation_failure,omitzero"`
	Quota             *profile.Quota            `json:"quota,omitempty"`
}

func (a *App) profileInfo(lib profile.Library, name string, m manifest, installed bool) (ProfileInfo, error) {
	record, err := recipeRecord(lib, name)
	if err != nil {
		return ProfileInfo{}, err
	}
	entry, ok := lib.Profiles[name]
	if !ok {
		return ProfileInfo{}, diagnostic.New("diagnostic.profile.missing", "profile does not exist")
	}
	info := ProfileInfo{
		ID: name, Name: entry.Name, Description: entry.Description,
		NameSource: entry.NameSource, NameBase: entry.NameBase,
		Core: entry.Spec.Core, UpdatedAt: entry.UpdatedAt,
		Kind: "local", Origin: "Local file",
		HasOverrides: entry.Spec.Overrides != "",
	}
	if entry.ValidatedGlobal == lib.Global.ValidationStamp() {
		info.Validated, info.ValidationFailure = entry.Validated, entry.ValidationFailure
		info.EditNotices = entry.EditNotices
	}
	if quota := entry.Quota; quota != (profile.Quota{}) {
		info.Quota = &quota
	}
	if address, err := url.Parse(entry.Address); err == nil && (address.Scheme == "http" || address.Scheme == "https") {
		info.Kind, info.Origin = "remote", address.Hostname()
	}
	info.Pending = installed && m.Applied == name && (m.Build == nil || m.Build.fingerprint() != record.fingerprint())
	if installed && m.Applied == name && !info.Pending && entry.ValidatedGlobal != lib.Global.ValidationStamp() {
		info.Validated, info.EditNotices = true, m.EditNotices
	}
	return info, nil
}

func (a *App) ListProfiles(ctx context.Context) ([]ProfileInfo, error) {
	out := []ProfileInfo{}
	err := a.locked(ctx, func() error {
		lib, _, err := a.library().Load()
		if err != nil {
			return err
		}
		m, installed, err := a.buildContext()
		if err != nil {
			return err
		}
		for _, name := range lib.OrderedProfileIDs() {
			info, err := a.profileInfo(lib, name, m, installed)
			if err != nil {
				return err
			}
			out = append(out, info)
		}
		return nil
	})
	return out, err
}

func (a *App) ProfileDetails(ctx context.Context, name string) (ProfileInfo, error) {
	var info ProfileInfo
	err := a.locked(ctx, func() error {
		lib, _, err := a.library().Load()
		if err != nil {
			return err
		}
		m, installed, err := a.buildContext()
		if err != nil {
			return err
		}
		id, err := lib.ResolveID(name)
		if err != nil {
			return err
		}
		info, err = a.profileInfo(lib, id, m, installed)
		return err
	})
	return info, err
}

// DeleteProfileWithReplacement switches away from the reviewed selection before
// deleting it. Both arguments identify stable IDs, never display names.
// An interruption between those two commits leaves the old record
// available for an ordinary delete, with a valid selection at every point.
func (a *App) DeleteProfileWithReplacement(ctx context.Context, id, replacementID string) error {
	return a.locked(ctx, func() error {
		lib, old, err := a.library().Load()
		if err != nil {
			return err
		}
		entry, ok := lib.Profiles[id]
		if !ok {
			return diagnostic.New("diagnostic.profile.missing", "profile does not exist")
		}
		m, target, err := a.buildTarget()
		if err != nil {
			return err
		}
		if target == "" || m.Applied != id {
			if replacementID != "" {
				return diagnostic.New("diagnostic.profile.deleteSelectionChanged", "the profile is no longer selected; review the deletion again")
			}
			delete(lib.Profiles, id)
			return a.library().Save(lib, old)
		}
		if replacementID == "" {
			return diagnostic.New("diagnostic.profile.deleteSelected", "choose a replacement profile or confirm using no subscription before deleting the selected profile")
		}
		if replacementID != "default" {
			if _, ok := lib.Profiles[replacementID]; !ok {
				return diagnostic.New("diagnostic.profile.missing", "profile does not exist")
			}
		}
		if id == replacementID {
			return diagnostic.New("diagnostic.profile.deleteSame", "choose a different replacement profile")
		}
		if err := a.applyProfileLocked(ctx, lib, old, replacementID, m, target); err != nil {
			return err
		}
		// Apply may have marked the replacement's revision validated.
		lib, old, err = a.library().Load()
		if err == nil && lib.Profiles[id] != entry {
			return diagnostic.New("diagnostic.profile.deleteTargetChanged", "selection changed; review the updated profile before deleting it")
		}
		if err == nil {
			delete(lib.Profiles, id)
			err = a.library().Save(lib, old)
		}
		if err != nil {
			return diagnostic.New("diagnostic.profile.deleteAfterSwitch", "selection changed, but the profile could not be removed: %w", err)
		}
		return nil
	})
}
