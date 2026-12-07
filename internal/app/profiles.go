package app

import (
	"context"
	"slices"

	"github.com/nelvko/lazyclash/internal/configuration"
	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/mihomo"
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
		id, err := resolveProfileID(lib, name)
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
		return a.applyProfileLocked(ctx, configuration.Library{}, nil, "default", m, target)
	})
}

func (a *App) applyProfileLocked(ctx context.Context, lib configuration.Library, old []byte, name string, m manifest, target string) error {
	status, err := a.profileServiceStatus(ctx)
	if err != nil {
		return err
	}
	cfg, inputs, err := a.buildProfile(ctx, lib, name, m, false)
	if err != nil {
		return a.recordProfileValidation(ctx, lib, old, name, err)
	}
	candidate, err := a.prepareProfileCandidate(ctx, name, m, cfg)
	if err != nil {
		return a.recordProfileValidation(ctx, lib, old, name, err)
	}
	defer candidate.Close()
	if err := ctx.Err(); err != nil {
		return err
	}
	// Engine validation is complete even when the subsequent reload fails.
	if err := a.recordProfileValidation(ctx, lib, old, name, nil); err != nil {
		return err
	}
	return a.publishProfileSelection(ctx, target, m, cfg, inputs, status, candidate)
}

// Publish the validated selection even when its effective YAML matches the
// previous one. The publisher chooses how to apply it to a running service.
func (a *App) publishProfileSelection(ctx context.Context, old string, m manifest, cfg []byte, recipe buildRecord, status service.Status, candidate *geoCandidate) error {
	m.Applied, m.Build = recipe.Profile, &recipe
	return a.publishProfileGeneration(ctx, old, m, cfg, status, generationUpdate{apply: mihomo.Client.Reload}, candidate)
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
