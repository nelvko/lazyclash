package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/nelvko/lazyclash/internal/localproxy"
	"github.com/nelvko/lazyclash/internal/shellintegration"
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
