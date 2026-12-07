package app

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"time"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/store"
)

// The caller holds the instance lock. m contains the updated recipe, and SHA
// still identifies the previously published effective configuration.
func (a *App) publishProfileRefresh(ctx context.Context, old string, m manifest, cfg []byte) error {
	return a.publishProfileRefreshCandidate(ctx, old, m, cfg, nil, controller.Client.Reload)
}

func (a *App) publishProfileRefreshCandidate(ctx context.Context, old string, m manifest, cfg []byte, candidate *geoCandidate, update controller.ConfigUpdate) error {
	return a.publishProfileRefreshUpdate(ctx, old, m, cfg, candidate, generationUpdate{apply: update})
}

func (a *App) publishProfileRefreshUpdate(ctx context.Context, old string, m manifest, cfg []byte, candidate *geoCandidate, update generationUpdate) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if digest(cfg) == m.SHA && (candidate == nil || !geoCandidateNeedsPublication(candidate, m)) {
		// A new source revision can build to exactly the same YAML. Pin the
		// revision on disk without contacting the service or its controller.
		if update.authorize != nil {
			if ok, err := update.authorize(service.Status{}, false); err != nil || !ok {
				return err
			}
		}
		base := filepath.Join(a.Home, "installation")
		next, err := a.writeGeneration(base, m, cfg)
		if err != nil {
			return err
		}
		return store.Switch(filepath.Join(base, "current"), next, old)
	}
	status, err := a.profileServiceStatus(ctx)
	if err != nil {
		return err
	}
	return a.publishProfileGeneration(ctx, old, m, cfg, status, update, candidate)
}

type generationUpdate struct {
	apply     controller.ConfigUpdate
	modePatch bool // Only the routing mode can differ, so recovery can verify it in place.
	// Check the actual service impact before creating a generation or journal.
	authorize func(status service.Status, restart bool) (bool, error)
}

func (a *App) publishProfileGeneration(ctx context.Context, old string, m manifest, cfg []byte, status service.Status, update generationUpdate, candidate *geoCandidate) error {
	hot := update.apply != nil
	var change *geoTransition
	if candidate != nil {
		// A candidate may have been checked by a replacement binary or seeded
		// with specific assets. Do not silently rebuild it using the live core.
		_, _, data := a.paths()
		currentFiles, err := hashGeoFiles(ctx, data)
		if err != nil {
			return err
		}
		if !maps.Equal(currentFiles, candidate.Before) {
			return diagnostic.New("diagnostic.geo.changed", "GEO data changed during validation")
		}
		change = planGeoTransition(m.GeoSources, candidate)
		m.GeoSources = candidate.Sources
		if change != nil {
			hot = false
		}
	}
	// Only the managed mixed, HTTP and SOCKS listeners capture both Fast Open and
	// keepalive on creation. Redir and TProxy ignore inbound-tfo and apply
	// keepalive to each newly accepted connection.
	hasManagedTCPListener := m.Port != 0 || m.Listeners.HTTPPort != 0 || m.Listeners.SOCKSPort != 0
	if hot && status.Active && hasManagedTCPListener && digest(cfg) != m.SHA {
		deployed, err := a.readGenerationConfig(old, m.SHA)
		if err != nil {
			return err
		}
		changed, err := mihomo.ConfigTCPListenerPolicyChanged(deployed, cfg)
		if err != nil {
			return err
		}
		hot = !changed
	}
	if update.authorize != nil {
		if ok, err := update.authorize(status, status.Active && !hot); err != nil || !ok {
			return err
		}
	}
	base := filepath.Join(a.Home, "installation")
	current := filepath.Join(base, "current")
	next, err := a.writeGeneration(base, m, cfg)
	if err != nil {
		return err
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(filepath.Join(base, next))
		}
	}()
	p := pending{Old: old, New: next, Active: status.Active, HotReload: hot, ModePatch: status.Active && hot && update.modePatch, Geo: change}
	if p.OldGuard, err = a.generationGuard(old); err != nil {
		return err
	}
	if p.NewGuard, err = a.generationGuard(next); err != nil {
		return err
	}
	if err := a.checkProfileProcess(ctx, status); err != nil {
		return err
	}
	if err := a.checkGeoUndoDestination(p); err != nil {
		return err
	}
	raw, _ := json.Marshal(p)
	journal := filepath.Join(a.Home, "apply-pending.json")
	if err := store.Replace(journal, raw, nil, 0600); err != nil {
		// Replace may have published the journal before a directory sync failed.
		if _, statErr := os.Lstat(journal); statErr == nil {
			keep = true
		}
		return err
	}
	keep = true
	rollback := func(cause error) error {
		// A recovery can need a full controller request followed by readiness.
		cleanup, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		recoveryErr := a.recover(cleanup)
		if recoveryErr == nil {
			target, err := os.Readlink(current)
			if err != nil || target != old {
				recoveryErr = diagnostic.New("diagnostic.recovery.targetChanged", "recovery target changed; refusing to modify")
			} else {
				keep = false
			}
		}
		if !hot {
			if recoveryErr != nil {
				return diagnostic.New("diagnostic.recovery.profileSwitch", "profile switch failed and recovery could not be confirmed: %w", errors.Join(cause, recoveryErr))
			}
			return cause
		}
		if recoveryErr != nil {
			return diagnostic.New("diagnostic.profile.reloadRecovery", "reload failed and recovery could not be confirmed: %w", errors.Join(cause, recoveryErr))
		}
		if observed, err := a.Service.Inspect(cleanup); err == nil {
			if !observed.Active {
				return diagnostic.New("diagnostic.profile.reloadRestoredStopped", "previous configuration restored; service is stopped: %w", cause)
			}
			if profileProcess(observed) != profileProcess(status) {
				return diagnostic.New("diagnostic.profile.reloadRestoredNewProcess", "previous configuration restored in a new service process: %w", cause)
			}
		}
		return diagnostic.New("diagnostic.profile.reloadRestored", "previous configuration restored: %w", cause)
	}
	previous := old
	if change != nil {
		if err := a.installGeoCandidate(ctx, current, &p, &raw, candidate); err != nil {
			return rollback(err)
		}
		previous = geoBarrier(p.Old)
	}
	if err := store.Switch(current, next, previous); err != nil {
		return rollback(err)
	}
	if status.Active {
		if hot {
			err = a.applyProfileReady(ctx, m, status, &p, &raw, update.apply)
		} else {
			err = a.restartReady(ctx, m)
		}
	} else if hot {
		err = a.checkProfileProcess(ctx, status)
	}
	if err != nil {
		return rollback(err)
	}
	if err := ctx.Err(); err != nil {
		return rollback(err)
	}
	if change != nil {
		// Once readiness is confirmed, cleanup is retryable without the undo files.
		return a.commitGeoJournal(&p, &raw)
	}
	if err := store.Remove(journal, raw); err != nil {
		return rollback(err)
	}
	return nil
}

func (a *App) checkProfileProcess(ctx context.Context, expected service.Status) error {
	bin, config, data := a.paths()
	if err := a.Service.Verify(ctx, bin, config, data); err != nil {
		return err
	}
	observed, err := a.Service.Inspect(ctx)
	if err != nil {
		return err
	}
	if observed.Active != expected.Active || observed.State != expected.State || profileProcess(observed) != profileProcess(expected) {
		return diagnostic.New("diagnostic.profile.serviceChanged", "service changed while validating the profile")
	}
	return nil
}

func profileProcess(s service.Status) reloadProcess {
	return reloadProcess{PID: s.PID, Started: s.StartTimestampMonotonic}
}

// Record the PID before dispatch. A crash or lost HTTP reply otherwise leaves
// no way to know if a slow candidate parse can still apply after a rollback.
func (a *App) setReloadProcess(p *pending, raw *[]byte, process *reloadProcess) error {
	next := *p
	next.Reloading = process
	encoded, _ := json.Marshal(next)
	if err := store.Replace(filepath.Join(a.Home, "apply-pending.json"), encoded, *raw, 0600); err != nil {
		return err
	}
	*p, *raw = next, encoded
	return nil
}

func (a *App) applyProfileReady(ctx context.Context, m manifest, expected service.Status, p *pending, raw *[]byte, update controller.ConfigUpdate) error {
	if err := a.trackedReload(ctx, expected, p, raw, func() (bool, error) {
		return update(a.client(m, expected.PID), ctx)
	}); err != nil {
		return err
	}
	if err := a.waitReady(ctx, m); err != nil {
		return err
	}
	return a.checkProfileProcess(ctx, expected)
}

func (a *App) trackedReload(ctx context.Context, expected service.Status, p *pending, raw *[]byte, request func() (bool, error)) error {
	if err := a.checkProfileProcess(ctx, expected); err != nil {
		return err
	}
	target := profileProcess(expected)
	if err := a.setReloadProcess(p, raw, &target); err != nil {
		return err
	}
	finishDelayChange := a.beginProxyDelayChange(proxyDelayCore)
	defer finishDelayChange()
	replied, err := request()
	if replied {
		if journalErr := a.setReloadProcess(p, raw, nil); journalErr != nil {
			return errors.Join(err, journalErr)
		}
	}
	return err
}

// If Mihomo lost a response, its handler can still be parsing the superseded
// configuration outside its apply mutex. A subsequent successful PUT alone
// cannot settle that race. Fence only that process using systemd try-restart,
// which is a no-op for an inactive unit. Completed requests roll back in place.
func (a *App) restoreHotProfile(ctx context.Context, m manifest, p *pending, raw *[]byte, stopRequested bool) error {
	status, err := a.profileServiceStatus(ctx)
	if err != nil || !status.Active {
		return err
	}
	var candidate manifest
	if p.ListenerPatch {
		candidate, _, err = a.loadGeneration(p.New)
		if err != nil {
			return err
		}
	}
	if p.Reloading == nil || *p.Reloading != profileProcess(status) {
		if p.ModePatch {
			err = a.restoreRunningMode(ctx, m, status, p, raw)
		} else if p.ListenerPatch {
			err = a.patchSettingsReady(ctx, candidate, m, status, p, raw)
		} else {
			err = a.applyProfileReady(ctx, m, status, p, raw, controller.Client.Reload)
		}
		if err == nil || p.Reloading == nil || *p.Reloading != profileProcess(status) {
			return err
		}
	}
	if stopRequested {
		return diagnostic.New("diagnostic.profile.reloadAwaitStop", "previous configuration saved; waiting for the requested service stop before confirming recovery")
	}
	if err := a.checkProfileProcess(ctx, status); err != nil {
		return err
	}
	if err := a.Service.Action(ctx, "try-restart"); err != nil {
		return err
	}
	after, err := a.profileServiceStatus(ctx)
	if err != nil {
		return err
	}
	if after.State == "failed" {
		return diagnostic.New("diagnostic.runtime.serviceFailed", "Mihomo service failed (result=%s, exit=%d); inspect status before retrying", after.Result, after.ExitCode)
	}
	if !after.Active {
		return nil
	}
	if profileProcess(after) == profileProcess(status) {
		return diagnostic.New("diagnostic.profile.reloadProcessUnconfirmed", "could not confirm the old reload process exited; recovery remains pending")
	}
	if err := a.waitReady(ctx, m); err != nil {
		return err
	}
	if p.ModePatch {
		return a.restoreRunningMode(ctx, m, after, p, raw)
	}
	if p.ListenerPatch {
		return a.confirmSettings(ctx, candidate, m, after)
	}
	return a.checkProfileProcess(ctx, after)
}
