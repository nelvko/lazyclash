package app

import (
	"context"
	"slices"

	"github.com/nelvko/lazyclash/internal/configuration"
	"github.com/nelvko/lazyclash/internal/diagnostic"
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
		lib, _, err := a.library().Load()
		if err != nil {
			return err
		}
		id, err := resolveProfileID(lib, name)
		if err != nil {
			return err
		}
		return a.applyProfileLocked(ctx, lib, id)
	})
}

// DeactivateProfile keeps an explicit card action bound to its original ID.
// An empty expectedID deliberately addresses whichever profile is selected.
func (a *App) DeactivateProfile(ctx context.Context, expectedID string) error {
	return a.locked(ctx, func() error {
		m, installed, err := a.buildContext()
		if err != nil || !installed || m.selectedProfile() == "" {
			return err
		}
		if expectedID != "" && expectedID != m.Applied {
			return diagnostic.New("diagnostic.profile.deactivateSelectionChanged", "the selected profile changed; review the selection before deactivating it")
		}
		return a.applyProfileLocked(ctx, configuration.Library{}, "default")
	})
}

func (a *App) applyProfileLocked(ctx context.Context, lib configuration.Library, name string) error {
	if err := a.requireService(); err != nil {
		return err
	}
	m, old, err := a.load()
	if err != nil {
		return err
	}
	status, err := a.profileServiceStatus(ctx)
	if err != nil {
		return err
	}
	cfg, inputs, err := a.buildProfile(ctx, lib, name, m, false)
	if err != nil {
		return err
	}
	candidate, err := a.prepareProfileCandidate(ctx, name, m, cfg)
	if err != nil {
		return err
	}
	defer candidate.Close()
	if err := a.publishProfileSelection(ctx, old, m, cfg, inputs, status, candidate); err != nil {
		return err
	}
	if err := a.markProfileValidated(name); err != nil {
		return diagnostic.New("diagnostic.profile.metadataSave", "configuration applied, but profile validation metadata could not be saved: %w", err)
	}
	return nil
}

// Publish the validated selection even when its effective YAML matches the
// previous one. The running process reloads in place unless GEO needs a restart.
func (a *App) publishProfileSelection(ctx context.Context, old string, m manifest, cfg []byte, recipe buildRecord, status service.Status, candidate *geoCandidate) error {
	m.Applied, m.Build = recipe.Profile, &recipe
	return a.publishProfileGeneration(ctx, old, m, cfg, status, true, candidate)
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
		return status, diagnostic.New("diagnostic.profile.serviceChanging", "service is changing state; wait before applying a profile")
	}
	return status, err
}
