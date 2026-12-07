package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"time"

	"github.com/nelvko/lazyclash/internal/service/tun"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/store"
)

type tunTransition struct {
	Old bool `json:"old"`
	New bool `json:"new"`
}

func (a *App) bindTUN(m manifest, raw []byte) error {
	enabled, err := mihomo.ConfigTUN(raw)
	if err != nil {
		return err
	}
	if enabled != m.TUN {
		return fmt.Errorf("saved TUN policy differs from the managed configuration")
	}
	if s, ok := a.Service.(interface {
		ServiceScope() service.Scope
		BindTUN(bool)
	}); ok {
		if m.TUN && s.ServiceScope() != service.System {
			return fmt.Errorf("TUN is not supported by a user service")
		}
		s.BindTUN(m.TUN)
	}
	return nil
}

func (a *App) verifyForStop(ctx context.Context, bin, config, data string) error {
	if s, ok := a.Service.(interface {
		VerifyForStop(context.Context, string, string, string) error
	}); ok {
		return s.VerifyForStop(ctx, bin, config, data)
	}
	return a.Service.Verify(ctx, bin, config, data)
}

func (a *App) setTUNPolicy(ctx context.Context, enabled bool) error {
	s, ok := a.Service.(interface {
		SetTUNPolicy(context.Context, bool, string, string, string) error
	})
	if !ok {
		if enabled {
			return fmt.Errorf("TUN requires root's system service")
		}
		return nil
	}
	bin, config, data := a.paths()
	return s.SetTUNPolicy(ctx, enabled, bin, config, data)
}

// SetTUN applies the host traffic policy after the CLI or TUI has obtained the
// explicit scope confirmation. User instances never request elevation.
func (a *App) SetTUN(ctx context.Context, enabled bool) error {
	if enabled && !a.serviceCapabilities().TUN.Supported {
		return diagnostic.New("diagnostic.runtime.tunUnavailable", "TUN requires root's system service; an ordinary user service supports HTTP/SOCKS proxying only")
	}
	return a.locked(ctx, func() error {
		if err := a.requireService(); err != nil {
			return err
		}
		m, old, err := a.load()
		if err != nil {
			return err
		}
		bin, config, data := a.paths()
		if err := a.Service.Verify(ctx, bin, config, data); err != nil {
			return err
		}
		status, err := a.Service.Inspect(ctx)
		if err != nil {
			return err
		}
		if status.State == "activating" || status.State == "deactivating" || status.State == "reloading" {
			return fmt.Errorf("service is changing state; wait before changing TUN")
		}
		if m.TUN == enabled {
			if status.Active {
				cfg, err := a.client(m, status.PID).Configuration(ctx)
				if err != nil {
					return fmt.Errorf("cannot confirm the running TUN state: %w", err)
				}
				if cfg.TUN != enabled {
					return fmt.Errorf("running TUN differs from saved policy; restart the service")
				}
			}
			return nil
		}
		if enabled {
			if err := a.checkTUNConflict(ctx, m); err != nil {
				return err
			}
		}
		nextManifest := m
		nextManifest.TUN = enabled
		nextConfig, err := a.tunConfig(nextManifest, config)
		if err != nil {
			return err
		}
		candidate, err := a.prepareGeoCandidate(ctx, bin, m, nextConfig)
		if err != nil {
			return err
		}
		defer candidate.Close()
		if geoCandidateNeedsPublication(candidate, m) {
			// Repair the old configuration first. A rejected TUN permission change
			// can then restore that generation without downloading its GEO inputs.
			deployed, err := a.readGenerationConfig(old, m.SHA)
			if err != nil {
				return err
			}
			sources, err := mihomo.GeoSources(deployed)
			if err != nil {
				return err
			}
			if !maps.Equal(sources, candidate.Sources) {
				return diagnostic.New("diagnostic.geo.tunSources", "GEO data sources changed; apply the profile before changing TUN")
			}
			if err := a.validateGeoCandidateConfig(ctx, bin, deployed, candidate); err != nil {
				return err
			}
			after, err := inspectGeoFiles(ctx, candidate.Data, true)
			if err != nil {
				return err
			}
			// The previous DNS policy may initialize another database. Confirm
			// that the proposed policy also accepts the resulting files.
			if !maps.Equal(after, candidate.After) {
				if err := a.validateGeoCandidateConfig(ctx, bin, nextConfig, candidate); err != nil {
					return err
				}
				stable, err := hashGeoFiles(ctx, candidate.Data)
				if err != nil {
					return err
				}
				if !maps.Equal(stable, after) {
					return diagnostic.New("diagnostic.geo.changed", "GEO data changed during validation")
				}
				candidate.After = after
			}
			if err := a.publishPreparedGeo(ctx, old, m, deployed, status, candidate); err != nil {
				return err
			}
			m, old, err = a.load()
			if err != nil {
				return err
			}
			nextManifest.GeoSources = m.GeoSources
			status, err = a.profileServiceStatus(ctx)
			if err != nil {
				return err
			}
		}
		base := filepath.Join(a.Home, "installation")
		next, err := a.writeGeneration(base, nextManifest, nextConfig)
		if err != nil {
			return err
		}
		keep := false
		defer func() {
			if !keep {
				_ = os.RemoveAll(filepath.Join(base, next))
			}
		}()
		oldGuard, err := a.generationGuard(old)
		if err != nil {
			return err
		}
		newGuard, err := a.generationGuard(next)
		if err != nil {
			return err
		}
		observed, err := a.Service.Inspect(ctx)
		if err != nil {
			return err
		}
		if observed.Active != status.Active || observed.State != status.State || profileProcess(observed) != profileProcess(status) {
			return fmt.Errorf("service changed while validating TUN; retry")
		}
		p := pending{Old: old, New: next, Active: status.Active, OldGuard: oldGuard, NewGuard: newGuard, TUNChange: &tunTransition{Old: m.TUN, New: enabled}}
		journal := filepath.Join(a.Home, "apply-pending.json")
		encoded, _ := json.Marshal(p)
		if err := store.Replace(journal, encoded, nil, 0600); err != nil {
			return err
		}
		rollback := func(cause error) error {
			cleanup, cancel := cleanupContext()
			defer cancel()
			recoveryErr := a.recover(cleanup)
			keep = recoveryErr != nil
			return errors.Join(cause, recoveryErr)
		}
		// Stop while the previous policy is still published so its cleanup hook can
		// identify its own resources, then update the capabilities and generation.
		if status.Active {
			if err := a.Service.Action(ctx, "stop"); err != nil {
				return rollback(err)
			}
		}
		if err := a.setTUNPolicy(ctx, enabled); err != nil {
			return rollback(err)
		}
		if err := store.Switch(filepath.Join(base, "current"), next, old); err != nil {
			return rollback(err)
		}
		if status.Active {
			if err := a.restartReady(ctx, nextManifest); err != nil {
				return rollback(err)
			}
		}
		if err := ctx.Err(); err != nil {
			return rollback(err)
		}
		if err := os.Remove(journal); err != nil {
			return rollback(err)
		}
		keep = true
		return nil
	})
}

func (a *App) tunConfig(next manifest, configPath string) ([]byte, error) {
	if !next.TUN {
		// A pinned build restores the instance IPv6 setting and the profile's
		// DNS policy. Losing the source must never prevent disabling host TUN.
		if cfg, err := a.buildAppliedRecipe(next); err == nil {
			return cfg, nil
		}
	}
	raw, err := store.Read(configPath)
	if err != nil {
		return nil, err
	}
	if next.TUN {
		return mihomo.WithTUN(raw, true, a.Name)
	}
	return mihomo.WithoutTUN(raw, next.CoreSettings)
}

// The backend invokes these operations while an app command may hold its lock.
// The exec-core child replaces itself with the validated Mihomo executable.
func (a *App) ServiceLifecycle(ctx context.Context, action string) error {
	if action == "exec-core" {
		return a.execSupervisedCore(ctx)
	}
	if a.systemService() == nil || os.Geteuid() != 0 {
		return fmt.Errorf("service lifecycle requires root's system service")
	}
	if action == "cleanup" {
		id, err := a.lifecycleIdentity()
		if err != nil {
			return err
		}
		if err := trustedRootFile(filepath.Join(a.Home, "installation", "lazyclash")); err != nil {
			return err
		}
		bin, config, data := a.paths()
		if err := a.verifyForStop(ctx, bin, config, data); err != nil {
			return err
		}
		return (tun.Lifecycle{Home: a.Home, Name: a.Name, InstanceID: id}).Cleanup(ctx)
	}
	m, _, err := a.load()
	if err != nil {
		return err
	}
	bin, config, data := a.paths()
	if err := a.Service.Verify(ctx, bin, config, data); err != nil {
		return err
	}
	lifecycle := tun.Lifecycle{Home: a.Home, Name: a.Name, InstanceID: m.ID, Enabled: m.TUN}
	switch action {
	case "prepare":
		if err := a.checkControlSocket(ctx); err != nil {
			return err
		}
		return lifecycle.Prepare(ctx)
	case "ready":
		if err := lifecycle.Ready(ctx); err != nil {
			return err
		}
		if m.TUN {
			if err := a.waitTUNAPI(ctx, m); err != nil {
				return err
			}
			if status, err := a.Service.Inspect(ctx); err == nil && status.PID > 0 {
				lifecycle.ProbeTCP(ctx, status.PID)
			}
		}
		return nil
	default:
		return fmt.Errorf("invalid service lifecycle action")
	}
}

func (a *App) checkTUNConflict(ctx context.Context, m manifest) error {
	if a.systemService() != nil {
		return (tun.Lifecycle{Home: a.Home, Name: a.Name, InstanceID: m.ID, Enabled: true}).CheckConflict(ctx)
	}
	return nil
}

func (a *App) execSupervisedCore(ctx context.Context) error {
	backend, ok := a.Service.(*service.Builtin)
	if !ok {
		return errors.New("the core launcher requires a builtin installation")
	}
	if err := service.AwaitCoreLaunch(); err != nil {
		return err
	}
	m, _, err := a.load()
	if err != nil {
		return err
	}
	bin, config, data := a.paths()
	if err := backend.Verify(ctx, bin, config, data); err != nil {
		return err
	}
	// A crash can leave the owned socket name behind. Mihomo replaces an
	// unconnected socket, but must never unlink a live or unrelated endpoint.
	if _, err := a.inspectControlSocket(ctx, false); err != nil {
		return err
	}
	uid, gid := os.Geteuid(), os.Getegid()
	if s := a.systemService(); s != nil {
		uid, gid, err = s.Identity()
		if err != nil {
			return err
		}
	}
	return service.ExecSupervisedCore(backend.ServiceScope(), uid, gid, m.TUN, bin, config, data)
}

// Mihomo exposes the TUN interface before its stack initialization completes.
// The post-start hook observes the final API state before the backend marks it active.
func (a *App) waitTUNAPI(ctx context.Context, m manifest) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for {
		cfg, err := a.client(m, 0).Configuration(ctx)
		if err == nil && cfg.TUN {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("Mihomo TUN API did not become ready: %w", ctx.Err())
		case <-time.After(50 * time.Millisecond):
		}
	}
}
