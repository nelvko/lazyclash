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
	"github.com/nelvko/lazyclash/internal/localproxy"
	"github.com/nelvko/lazyclash/internal/store"
)

type installJournal struct {
	manifest
	Tree map[string]string `json:"tree"`
}

type reloadProcess struct {
	PID     int    `json:"pid"`
	Started uint64 `json:"started"`
}
type pending struct {
	PreviousTerminalDefault *bool          `json:"previous_terminal_default,omitempty"`
	PreviousTerminalBypass  *string        `json:"previous_terminal_bypass,omitempty"`
	Geo                     *geoTransition `json:"geo,omitempty"`
	Reloading               *reloadProcess `json:"reloading,omitempty"`
	ModePatch               bool           `json:"mode_patch,omitempty"`
	ListenerPatch           bool           `json:"listener_patch,omitempty"`
	HotReload               bool           `json:"hot_reload,omitempty"`
	TUNChange               *tunTransition `json:"tun_change,omitempty"`
	Old, New                string
	Active                  bool
	OldGuard, NewGuard      string `json:",omitempty"`
}

func cleanupContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 20*time.Second)
}

// Read-only observers must leave an interrupted generation for a managing process.
func (a *App) hasRecoveryJournal() (bool, error) {
	for _, name := range []string{"core-pending.json", "apply-pending.json", "install-pending.json", profileEditJournalName, profileSourceEditJournalName} {
		if _, err := os.Lstat(filepath.Join(a.Home, name)); err == nil {
			return true, nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
	}
	return false, nil
}

func (a *App) recover(ctx context.Context) error {
	if b, ok := a.Service.(interface{ Recover(context.Context) error }); ok {
		if err := b.Recover(ctx); err != nil {
			return err
		}
	}
	if err := a.recoverGenerations(ctx); err != nil {
		return err
	}
	if err := a.recoverProfileEdit(); err != nil {
		return err
	}
	return a.recoverProfileSourceEdit()
}

func (a *App) recoverGenerations(ctx context.Context) error {
	if err := a.recoverCore(ctx); err != nil {
		return err
	}
	// A pending apply is always rolled back after interruption. The old complete
	// generation remains available until the new service has passed readiness.
	path := filepath.Join(a.Home, "apply-pending.json")
	raw, err := store.Read(path)
	if errors.Is(err, os.ErrNotExist) {
		return a.recoverInstall(ctx)
	}
	if err != nil {
		return err
	}
	var p pending
	if json.Unmarshal(raw, &p) != nil || !generationName.MatchString(p.Old) || !generationName.MatchString(p.New) {
		return diagnostic.New("diagnostic.recovery.invalidJournal", "invalid recovery journal; manual inspection required")
	}
	if err := a.requireService(); err != nil {
		return err
	}
	current := filepath.Join(a.Home, "installation", "current")
	target, err := os.Readlink(current)
	if err != nil {
		return err
	}
	if p.Geo != nil && (!p.Geo.valid() || p.HotReload || p.TUNChange != nil || p.OldGuard == "" || p.NewGuard == "") {
		return errors.New("invalid GEO recovery journal")
	}
	barrier := p.Geo != nil && target == geoBarrier(p.Old)
	if !barrier && target != p.Old && target != p.New {
		return diagnostic.New("diagnostic.recovery.targetChanged", "recovery target changed; refusing to modify")
	}
	if p.Reloading != nil && (!p.HotReload || p.Reloading.PID < 0) {
		return diagnostic.New("diagnostic.recovery.invalidJournal", "invalid recovery journal; manual inspection required")
	}
	if (p.ListenerPatch || p.ModePatch) && (!p.HotReload || !p.Active || p.ListenerPatch && p.ModePatch) {
		return diagnostic.New("diagnostic.recovery.invalidJournal", "invalid recovery journal; manual inspection required")
	}
	if p.HotReload && (p.TUNChange != nil || p.OldGuard == "" || p.NewGuard == "") {
		return diagnostic.New("diagnostic.recovery.invalidJournal", "invalid recovery journal; manual inspection required")
	}
	if (p.PreviousTerminalDefault != nil || p.PreviousTerminalBypass != nil) && (p.TUNChange != nil || p.OldGuard == "" || p.NewGuard == "") {
		return diagnostic.New("diagnostic.recovery.invalidJournal", "invalid recovery journal; manual inspection required")
	}
	if p.PreviousTerminalBypass != nil {
		if value, err := localproxy.NormalizeBypass(localproxy.TerminalBypass, *p.PreviousTerminalBypass); err != nil || value != *p.PreviousTerminalBypass {
			return diagnostic.New("diagnostic.recovery.invalidJournal", "invalid recovery journal; manual inspection required")
		}
	}
	if p.TUNChange != nil && (p.OldGuard == "" || p.NewGuard == "") {
		return errors.New("TUN recovery requires guarded generations")
	}
	if p.OldGuard != "" || p.NewGuard != "" {
		if len(p.OldGuard) != 64 || len(p.NewGuard) != 64 || p.Old == p.New {
			return diagnostic.New("diagnostic.recovery.guardedJournal", "invalid guarded recovery journal; manual inspection required")
		}
		// The startup barrier cannot be traversed. Check the exact guarded
		// generation and binary that recovery will restore in that case.
		loaded := target
		if barrier {
			loaded = p.Old
		}
		if _, _, err := a.loadGeneration(loaded); err != nil {
			return diagnostic.New("diagnostic.recovery.installationChanged", "recovery installation changed; preserving files and journal: %w", err)
		}
		for target, expected := range map[string]string{p.Old: p.OldGuard, p.New: p.NewGuard} {
			actual, err := a.generationGuard(target)
			if err != nil || actual != expected {
				return diagnostic.New("diagnostic.recovery.generationChanged", "recovery generation changed; preserving files and journal for manual inspection")
			}
		}
		bin, config, data := a.paths()
		if p.TUNChange == nil {
			if err := a.Service.Verify(ctx, bin, config, data); err != nil {
				return err
			}
		} else {
			if p.TUNChange.Old == p.TUNChange.New {
				return errors.New("invalid TUN transition")
			}
			if err := a.verifyForStop(ctx, bin, config, data); err != nil {
				return err
			}
			if err := a.Service.Action(ctx, "stop"); err != nil {
				return err
			}
			if err := a.setTUNPolicy(ctx, p.TUNChange.Old); err != nil {
				return err
			}
		}
	}
	if p.Geo != nil {
		if p.Geo.Committed {
			if target != p.New {
				return errors.New("committed GEO configuration was modified")
			}
			return a.finishGeoJournal(p, raw)
		}
		// No fence or live write preceded failure during backup. In particular
		// do not restart a core that is concurrently completing its own update.
		if !p.Geo.Ready && target == p.Old {
			if !p.Geo.BackupReady || !p.Active {
				return a.finishGeoJournal(p, raw)
			}
			currentStatus, err := a.Service.Inspect(ctx)
			if err != nil {
				return err
			}
			if currentStatus.Active {
				oldManifest, _, err := a.loadGeneration(p.Old)
				if err != nil {
					return err
				}
				if a.waitReady(ctx, oldManifest) == nil {
					return a.finishGeoJournal(p, raw)
				}
			}
		}
		if err := a.restoreGeo(ctx, p, current, target, false); err != nil {
			return err
		}
		target = p.Old
	}
	if target == p.New {
		if err := store.Switch(current, p.Old, p.New); err != nil {
			return err
		}
	} else if target != p.Old {
		return diagnostic.New("diagnostic.recovery.targetChanged", "recovery target changed; refusing to modify")
	}
	m, _, err := a.load()
	if err != nil {
		return err
	}
	stopped, err := a.stopIntent()
	if err != nil {
		return err
	}
	intent, _, err := a.loadRuntimeRecord(m)
	if err != nil && stopped == nil {
		return err
	}
	if p.HotReload {
		if err := a.restoreHotProfile(ctx, m, &p, &raw, stopped != nil || (intent.Desired.Known && !intent.Desired.Running)); err != nil {
			return err
		}
	} else if stopped == nil && p.Active && (!intent.Desired.Known || intent.Desired.Running) {
		readyErr := a.restartReady(ctx, m)
		if readyErr != nil && p.Geo != nil {
			readyErr = a.retryGeoStartLimit(ctx, m, readyErr)
		}
		if readyErr != nil && p.Geo != nil && p.Geo.BackupReady && !p.Geo.Ready {
			readyErr = a.retryGeoBackup(ctx, p, current, m, readyErr)
		}
		if readyErr != nil {
			return diagnostic.New("diagnostic.recovery.serviceFailed", "configuration restored but service recovery failed: %w", readyErr)
		}
	}
	if err := a.saveTerminalPreferencesLocked(ctx, p.PreviousTerminalDefault, p.PreviousTerminalBypass); err != nil {
		return err
	}
	if p.Geo != nil {
		return a.finishGeoJournal(p, raw)
	}
	return store.Remove(path, raw)
}
func (a *App) retryGeoStartLimit(ctx context.Context, m manifest, readyErr error) error {
	// A boot attempt while the pointer was fenced can exhaust the start
	// limit. Only a failed, loaded unit needs reset-failed.
	status, inspectErr := a.Service.Inspect(ctx)
	if inspectErr == nil && status.State == "failed" && status.Result == "start-limit-hit" {
		if s, ok := a.Service.(interface {
			ResetFailedOwned(context.Context, string, string, string) error
		}); ok {
			bin, config, data := a.paths()
			if err := s.ResetFailedOwned(ctx, bin, config, data); err != nil {
				return errors.Join(readyErr, err)
			}
			readyErr = a.restartReady(ctx, m)
		}
	}
	return readyErr
}

func (a *App) recoverInstall(ctx context.Context) error {
	path := filepath.Join(a.Home, "install-pending.json")
	raw, err := store.Read(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var journal installJournal
	if json.Unmarshal(raw, &journal) != nil || journal.ID == "" || journal.Service != a.Name || len(journal.Tree) == 0 {
		return diagnostic.New("diagnostic.recovery.invalidInstallationJournal", "invalid installation recovery journal")
	}
	m := journal.manifest
	if err := a.requireService(); err != nil {
		return err
	}
	bin, config, data := a.paths()
	if _, err := os.Lstat(filepath.Join(a.Home, "installation")); err == nil {
		current, _, err := a.load()
		if err != nil || current.ID != m.ID || current.Backend != m.Backend {
			return diagnostic.New("diagnostic.recovery.interruptedChanged", "interrupted installation changed; refusing to remove files")
		}
		tree, err := installationTree(filepath.Join(a.Home, "installation"))
		if err != nil || !maps.Equal(tree, journal.Tree) {
			return diagnostic.New("diagnostic.recovery.interruptedFiles", "interrupted installation contains changed or additional files; preserving files for manual inspection")
		}
		if err := a.Service.RemoveOwned(ctx, bin, config, data); err != nil {
			return diagnostic.New("diagnostic.recovery.rollback", "installation rollback: %w", err)
		}
		if err := os.RemoveAll(filepath.Join(a.Home, "installation")); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	return a.releaseUserInstance()
}
