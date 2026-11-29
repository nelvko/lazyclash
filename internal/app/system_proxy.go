package app

import (
	"context"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/nelvko/lazyclash/internal/desktopproxy"
	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/localproxy"
)

// SystemProxyStatus describes the calling desktop and the observed local listener.
// CanDisable also allows relinquishing ownership after an external edit.
type SystemProxyStatus struct {
	Desktop    string
	State      string
	Detail     string
	Port       int
	CanEnable  bool
	CanDisable bool
}

func (a *App) SetSystemProxy(ctx context.Context, enabled bool) error {
	owner := a.proxyNamespace()
	if !enabled {
		// Restoring the desktop must also work after a remote uninstall or a
		// broken installation. The desktop backend serializes ownership changes.
		return desktopproxy.Set(ctx, owner, 0, nil)
	}
	return a.locked(ctx, func() error {
		port, err := a.runningLoopbackPortLocked(ctx, true)
		if err != nil {
			return err
		}
		if err := checkDesktopListener(ctx, port); err != nil {
			return err
		}
		return desktopproxy.Set(ctx, owner, port, strings.Split(localproxy.Bypass, ","))
	})
}

// The desktop publishes no credentials. A local SOCKS negotiation verifies both
// that the mixed port speaks proxy protocol and accepts this client without auth.
// No target is contacted.
func checkDesktopListener(ctx context.Context, port int) error {
	ctx, cancel := context.WithTimeout(ctx, 750*time.Millisecond)
	defer cancel()
	invalid := errors.New("the mixed listener must accept local proxy connections without authentication")
	dial := net.Dialer{}
	conn, err := dial.DialContext(ctx, "tcp", net.JoinHostPort(localproxy.Host, strconv.Itoa(port)))
	if err != nil {
		return invalid
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return err
	}
	if _, err := conn.Write([]byte{5, 1, 0}); err != nil {
		return invalid
	}
	var method [2]byte
	if _, err := io.ReadFull(conn, method[:]); err != nil || method != [2]byte{5, 0} {
		return invalid
	}
	return ctx.Err()
}

// port is zero for a confirmed stop/disabled loopback listener. A negative value
// means the service is changing or the control API could not confirm its state.
func (a *App) observeSystemProxy(ctx context.Context, port int) (Capability, SystemProxyStatus) {
	owner := a.proxyNamespace()
	actual, err := desktopproxy.Inspect(ctx, owner)
	capability := Capability{Supported: actual.Available}
	if !capability.Supported {
		capability.Reason = "a writable desktop proxy configuration in the calling local graphical session is required"
		if err != nil {
			capability.Reason = err.Error()
		}
		return capability, SystemProxyStatus{}
	}
	var listenerErr error
	if port > 0 {
		listenerErr = checkDesktopListener(ctx, port)
		if listenerErr != nil {
			port = -1
		}
	}
	if err == nil && actual.Owned && !actual.Conflict && port >= 0 && (actual.RefreshPending || actual.Applied && (port == 0 || port != actual.Port)) {
		writeErr := desktopproxy.Reconcile(ctx, owner, port, strings.Split(localproxy.Bypass, ","))
		actual, err = desktopproxy.Inspect(ctx, owner)
		err = errors.Join(writeErr, err)
		if !actual.Available {
			capability.Supported = false
			capability.Reason = "the calling desktop is no longer available"
			return capability, SystemProxyStatus{}
		}
	}
	status := systemProxyStatus(actual, port, err)
	if status.Detail == "" && listenerErr != nil {
		status.Detail = listenerErr.Error()
	}
	return capability, status
}

func systemProxyStatus(actual desktopproxy.Status, port int, err error) SystemProxyStatus {
	status := SystemProxyStatus{Desktop: actual.Desktop, Port: actual.Port, Detail: actual.Detail, CanDisable: actual.Owned}
	switch {
	case err != nil:
		status.State, status.Detail = "error", err.Error()
	case actual.Conflict:
		status.State = "conflict"
	case actual.RefreshPending:
		status.State, status.Detail = "error", "running KDE applications still need a proxy reload notification"
	case actual.Applied && actual.Owned && port > 0 && actual.Port == port:
		status.State = "on"
	case actual.Owned && actual.Applied:
		status.State = "unavailable"
	case actual.Owned:
		status.State = "unapplied"
	default:
		status.State, status.CanEnable = "off", port > 0
	}
	return status
}

// Core and desktop transactions have independent commit points. A desktop
// failure is reported after a successful core change and never rolls it back.
func (a *App) reconcileManagedDesktop(ctx context.Context, port int) error {
	err := desktopproxy.Reconcile(ctx, a.proxyNamespace(), port, strings.Split(localproxy.Bypass, ","))
	if err != nil {
		return diagnostic.New("diagnostic.systemProxy.sync", "core change completed; could not synchronize the desktop proxy: %w", err)
	}
	return nil
}

func (a *App) syncRunningDesktopLocked(ctx context.Context) error {
	state, err := desktopproxy.Inspect(ctx, a.proxyNamespace())
	if err != nil {
		return diagnostic.New("diagnostic.systemProxy.sync", "core change completed; could not synchronize the desktop proxy: %w", err)
	}
	if !state.Owned || (!state.Applied && !state.RefreshPending) || state.Conflict {
		return nil
	}
	port, err := a.runningLoopbackPortLocked(ctx, true)
	if err == nil {
		err = checkDesktopListener(ctx, port)
	}
	if err != nil {
		return diagnostic.New("diagnostic.systemProxy.listener", "core change completed; the desktop proxy listener could not be confirmed: %w", err)
	}
	if state.Port == port && state.Applied && !state.RefreshPending {
		return nil
	}
	return a.reconcileManagedDesktop(ctx, port)
}
