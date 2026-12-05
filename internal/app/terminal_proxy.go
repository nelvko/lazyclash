package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/nelvko/lazyclash/internal/localproxy"
	"github.com/nelvko/lazyclash/internal/shellintegration"
	"github.com/nelvko/lazyclash/internal/store"
	"golang.org/x/sys/unix"
)

func (a *App) terminalEndpoint(port int) shellintegration.Endpoint {
	return shellintegration.Endpoint{Namespace: a.proxyNamespace(), Host: localproxy.Host, Port: port}
}

func (a *App) terminalProxyStatus() shellintegration.Status {
	m, err := shellintegration.New()
	if err != nil {
		return shellintegration.Status{State: "unsupported", Detail: err.Error()}
	}
	s, err := m.Current()
	if err != nil {
		s.Detail = err.Error()
		s.State = "error"
		if errors.Is(err, shellintegration.ErrInstallPending) {
			s.State = "incomplete" // Enabling can resume this interrupted installation.
		}
	}
	return s
}

// SetTerminalProxy saves intent for the calling shell. Only that shell's hook
// can apply it or restore the original environment after the TUI returns.
func (a *App) SetTerminalProxy(ctx context.Context, enabled bool) error {
	m, err := shellintegration.New()
	if err != nil {
		return err
	}
	s, err := m.Current()
	// An interrupted startup-file transaction can be resumed by the next enable.
	if err != nil && !(enabled && errors.Is(err, shellintegration.ErrInstallPending)) {
		return err
	}
	if s.State == "unsupported" {
		return fmt.Errorf("terminal proxy: %s", s.Detail)
	}
	if !enabled {
		if err := ctx.Err(); err != nil {
			return err
		}
		return m.Set(false, a.terminalEndpoint(0))
	}
	if !s.Installed && !s.Loaded {
		// Validate before changing startup files, then observe again after the
		// installation: another management process may have changed the port.
		if err := a.locked(ctx, func() error { _, err := a.terminalEndpointLocked(ctx); return err }); err != nil {
			return err
		}
		if err := m.Install(s.Shell); err != nil {
			return err
		}
	}
	return a.locked(ctx, func() error {
		endpoint, err := a.terminalEndpointLocked(ctx)
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		return m.Set(true, endpoint)
	})
}

func (a *App) terminalEndpointLocked(ctx context.Context) (shellintegration.Endpoint, error) {
	port, err := a.runningLoopbackPortLocked(ctx, false)
	if err == nil {
		err = a.probeProxy(ctx, port)
	}
	return a.terminalEndpoint(port), err
}

func (a *App) publishTerminalEndpoint(port int) error {
	m, err := shellintegration.New()
	if err != nil {
		return err
	}
	return m.PublishEndpoint(a.terminalEndpoint(port))
}

// UpdateTerminalIntegration refreshes managed startup files without toggling the session.
func (a *App) UpdateTerminalIntegration(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	manager, err := shellintegration.New()
	if err != nil {
		return err
	}
	return manager.UpdateCurrent()
}

func prepareTerminalIntegration(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	manager, err := shellintegration.New()
	if err != nil {
		return err
	}
	s, err := manager.Current()
	if err != nil {
		return err
	}
	if s.State != "unsupported" {
		return manager.Install(s.Shell)
	}
	return nil
}

func (a *App) saveTerminalDefaultLocked(ctx context.Context, enabled bool) error {
	prefs, old, err := a.loadPreferencesLocked()
	if err != nil || prefs.TerminalDefault == enabled {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	prefs.TerminalDefault = enabled
	return a.savePreferencesLocked(prefs, old)
}

func (a *App) TerminalDefaultNamespace(ctx context.Context) string {
	// Startup must stay responsive when another management operation owns the lock.
	// A combined port/default save publishes preferences before removing its journal.
	for range 3 {
		enabled, retry := a.observeTerminalDefault(ctx)
		if !retry {
			if enabled {
				return a.proxyNamespace()
			}
			break
		}
	}
	return ""
}

func (a *App) observeTerminalDefault(ctx context.Context) (enabled, retry bool) {
	path := filepath.Join(a.Home, "preferences.json")
	// Pin the inode across both reads. A rollback can replace preferences and
	// remove its journal between reads, even if neither read returns an error.
	file, err := os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return false, false
	}
	defer file.Close()
	before, err := file.Stat()
	if err != nil || !before.Mode().IsRegular() {
		return false, false
	}
	prefs, err := a.ReadPreferences(ctx)
	if err != nil {
		return false, false
	}
	enabled = prefs.TerminalDefault
	raw, err := store.Read(filepath.Join(a.Home, "apply-pending.json"))
	switch {
	case err == nil:
		var entry pending
		if json.Unmarshal(raw, &entry) != nil || !generationName.MatchString(entry.Old) || !generationName.MatchString(entry.New) {
			return false, false
		}
		if entry.PreviousTerminalDefault != nil && (entry.Geo == nil || !entry.Geo.Committed) {
			enabled = *entry.PreviousTerminalDefault
		}
	case !errors.Is(err, os.ErrNotExist):
		return false, false
	}
	after, err := os.Lstat(path)
	if err != nil {
		return false, false
	}
	if !os.SameFile(before, after) {
		return false, true
	}
	return enabled, false
}

// ResolveTerminalDefault observes the live endpoint before a waiting shell takes over.
func (a *App) ResolveTerminalDefault(ctx context.Context, m *shellintegration.Manager) error {
	// A prompt must yield to management operations and must never run their recovery.
	if a.systemService() != nil {
		if err := trustedRootAncestors(a.Home); err != nil {
			return err
		}
	}
	unlock, err := store.TryReadLock(ctx, a.Home)
	if err != nil {
		return err
	}
	defer unlock()
	pending, err := a.hasRecoveryJournal()
	if err != nil {
		return err
	}
	if pending {
		return errors.New("terminal proxy is waiting for installation recovery")
	}
	endpoint, err := a.terminalEndpointLocked(ctx)
	if err != nil {
		return err
	}
	return m.ResolveDefault(ctx, endpoint)
}
