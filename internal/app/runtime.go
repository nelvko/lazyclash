package app

import (
	"context"
	"errors"
	"maps"
	"net"
	"strconv"
	"time"

	"github.com/nelvko/lazyclash/internal/service/tun"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/store"
)

func (a *App) requireService() error {
	if a.Service == nil {
		if a.PlatformError != nil {
			return a.PlatformError
		}
		return diagnostic.New("diagnostic.runtime.serviceUnavailable", "Linux core management is unavailable")
	}
	return nil
}

// registerService uses published installation paths. The installation use case
// owns rollback and commits only after this returns; no start or enable occurs.
func (a *App) registerService(ctx context.Context) error {
	if err := a.requireService(); err != nil {
		return err
	}
	bin, config, data := a.paths()
	if a.systemService() != nil {
		if err := tun.PrepareRuntime(); err != nil {
			return err
		}
	}
	return a.Service.Install(ctx, bin, config, data)
}

func (a *App) client(m manifest, pid int) controller.Client {
	if a.controlClient != nil {
		return a.controlClient(m)
	}
	return controller.Client{
		UnixSocket: a.controlSocket(),
		Secret:     m.Secret,
		VerifyUnixPeer: func(ctx context.Context, conn *net.UnixConn) error {
			expected := pid
			if expected == 0 {
				status, err := a.Service.Inspect(ctx)
				if err != nil {
					return err
				}
				expected = status.PID
			}
			if expected <= 0 || socketPeerPID(conn) != expected {
				return diagnostic.New("diagnostic.api.socketPeer", "the Mihomo control socket is not served by the managed process")
			}
			return nil
		},
	}
}

func (a *App) checkPorts(ctx context.Context, m manifest) error {
	if a.CheckPorts != nil {
		return a.CheckPorts(m.Controller, m.Port)
	}
	return checkRuntimePorts(ctx, manifest{}, manifestSettings(m), service.Status{})
}

func (a *App) probeProxy(ctx context.Context, port int) error {
	if a.ProbeProxy != nil {
		return a.ProbeProxy(ctx, port)
	}
	return checkAnonymousListener(ctx, port)
}

func (a *App) probeProxyHost(ctx context.Context, host string, port int) error {
	if a.ProbeProxy != nil {
		return a.ProbeProxy(ctx, port)
	}
	dialer := net.Dialer{Timeout: 200 * time.Millisecond}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return diagnostic.New("diagnostic.runtime.listenerNotReady", "Mihomo mixed proxy listener is not ready")
	}
	return conn.Close()
}

func (a *App) waitReady(ctx context.Context, m manifest) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	waitingForListeners := false
	var lastAPIError error
	timeout := func(err error) error {
		if waitingForListeners {
			return diagnostic.New("diagnostic.runtime.listenersNotReady", "Mihomo did not open all configured listeners; check ports, TLS files and service permissions: %w", err)
		}
		if errors.Is(err, context.DeadlineExceeded) && !errors.Is(lastAPIError, context.DeadlineExceeded) {
			err = errors.Join(lastAPIError, err)
		}
		return diagnostic.New("diagnostic.runtime.apiNotReady", "Mihomo API did not become ready: %w", err)
	}
	for {
		if err := ctx.Err(); err != nil {
			return timeout(err)
		}
		status, err := a.Service.Inspect(ctx)
		if err != nil {
			return err
		}
		if status.State == "failed" {
			return diagnostic.New("diagnostic.runtime.serviceFailed", "Mihomo service failed (result=%s, exit=%d); inspect status before retrying", status.Result, status.ExitCode)
		}
		client := a.client(m, status.PID)
		apiReady := false
		if status.Active {
			lastAPIError = client.Ping(ctx)
			apiReady = lastAPIError == nil
		}
		waitingForListeners = apiReady && !a.listenersReady(ctx, m, status.PID)
		if apiReady && !waitingForListeners {
			if !m.TUN {
				return nil
			}
			cfg, err := client.Configuration(ctx)
			if err == nil && cfg.TUN {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return timeout(ctx.Err())
		case <-tick.C:
		}
	}
}
func (a *App) restartReady(ctx context.Context, m manifest) error {
	if err := a.checkListenerFiles(ctx, manifestSettings(m)); err != nil {
		return err
	}
	bin, config, data := a.paths()
	if err := a.Service.Verify(ctx, bin, config, data); err != nil {
		return err
	}
	finishDelayChange := a.beginProxyDelayChange(proxyDelayCore)
	defer finishDelayChange()
	if err := a.Service.Action(ctx, "restart"); err != nil {
		return err
	}
	return a.waitReady(ctx, m)
}

// Control records intent before handing a job to the backend. Once submitted, a
// cancelled UI observation must never turn into an implicit stop request.
func (a *App) Control(ctx context.Context, action string) error {
	if action != "start" && action != "stop" && action != "restart" {
		return diagnostic.New("diagnostic.runtime.action", "unsupported service action")
	}
	if a.systemService() != nil {
		if err := trustedRootAncestors(a.Home); err != nil {
			return err
		}
	}
	unlock, err := store.Lock(ctx, a.Home)
	if err != nil {
		return err
	}
	defer unlock()
	if a.systemService() != nil {
		if err := trustedRootAncestors(a.Home); err != nil {
			return err
		}
	}
	if err := a.requireService(); err != nil {
		return err
	}
	if action == "stop" {
		if err := a.stopLocked(ctx); err != nil {
			return err
		}
		return a.reconcileManagedDesktop(ctx, 0)
	}
	if err := a.recover(ctx); err != nil {
		return err
	}
	finishDelayChange := a.beginProxyDelayChange(proxyDelayCore)
	defer finishDelayChange()
	return a.startOrRestartLocked(ctx, action)
}

// Between attempts the built-in supervisor can own the instance without a core PID.
func serviceStopped(status service.Status) bool {
	return !status.Active && status.PID == 0 && status.SupervisorPID == 0 &&
		(status.State == "inactive" || status.State == "failed")
}

func (a *App) startOrRestartLocked(ctx context.Context, action string) error {
	m, target, err := a.load()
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
	if err := a.checkPersistent(ctx); err != nil {
		return err
	}
	if m.TUN {
		if err := a.checkTUNConflict(ctx, m); err != nil {
			return err
		}
	}
	// Report a known conflict before preparing any missing GeoData. Probe again
	// after preparation because another process may have taken a socket meanwhile.
	if action == "start" && serviceStopped(status) {
		if err := a.checkPorts(ctx, m); err != nil {
			return a.suggestStartPort(ctx, m, target, m.Port, err)
		}
	}
	configBytes, err := store.Read(config)
	if err != nil {
		return err
	}
	candidate, err := a.prepareGeoCandidate(ctx, bin, m, configBytes)
	if err != nil {
		return err
	}
	defer candidate.Close()
	status, err = a.Service.Inspect(ctx)
	if err != nil {
		return err
	}
	needsGeo := geoCandidateNeedsPublication(candidate, m)
	if status.State == "deactivating" || status.State == "reloading" || (needsGeo && !status.Active && !serviceStopped(status)) {
		return diagnostic.New("diagnostic.runtime.serviceChanging", "service is changing state; wait before starting or restarting it")
	}
	if err := a.checkListenerFiles(ctx, manifestSettings(m)); err != nil {
		return err
	}
	if !status.Active && status.State != "activating" {
		if err := a.checkPorts(ctx, m); err != nil {
			if action == "start" && serviceStopped(status) {
				return a.suggestStartPort(ctx, m, target, m.Port, err)
			}
			return err
		}
	}
	r, old, err := a.loadRuntimeRecord(m)
	if err != nil {
		return err
	}
	if !r.Desired.Known {
		r.Desired.Autostart = status.Enabled
	}
	r.Desired.Known, r.Desired.Running = true, true
	r.Operation = OperationState{Action: action, State: "pending", UpdatedAt: time.Now().UTC()}
	raw, err := a.saveRuntimeRecord(r, old)
	if err != nil {
		return err
	}
	if err := a.clearStop(); err != nil {
		return a.finishOperation(r, raw, err)
	}
	if needsGeo {
		if err := a.publishPreparedGeo(ctx, target, m, configBytes, status, candidate); err != nil {
			return a.finishOperation(r, raw, err)
		}
	}
	if !needsGeo || !status.Active {
		if err := a.Service.Action(ctx, action); err != nil {
			return a.finishOperation(r, raw, err)
		}
	}
	if err := a.waitReady(ctx, m); err != nil {
		return a.finishOperation(r, raw, err)
	}
	if err := a.finishOperation(r, raw, a.markHasRunLocked(ctx)); err != nil {
		return err
	}
	return a.syncRunningDesktopLocked(ctx)
}

func geoCandidateNeedsPublication(c *geoCandidate, m manifest) bool {
	return !maps.Equal(c.Before, c.After) || !maps.Equal(c.Sources, m.GeoSources)
}
func (a *App) Select(ctx context.Context, group, node string) error {
	return a.locked(ctx, func() error {
		if err := a.requireService(); err != nil {
			return err
		}
		m, _, err := a.load()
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
		if !status.Active {
			return diagnostic.New("diagnostic.runtime.selectStopped", "start the managed service before selecting a node")
		}
		finishDelayChange := a.beginProxyDelayChange(proxyDelayScope{"selection", group})
		defer finishDelayChange()
		return a.client(m, status.PID).Select(ctx, group, node)
	})
}
func (a *App) Port(ctx context.Context) (int, error) {
	var port int
	err := a.locked(ctx, func() error {
		m, _, err := a.load()
		if err != nil {
			return err
		}
		port = manifestSettings(m).LoopbackMixedPort()
		if port == 0 && m.Port != 0 {
			return terminalLoopbackUnavailable()
		}
		return nil
	})
	if err == nil && port == 0 {
		return 0, diagnostic.New("diagnostic.settings.mixedDisabled", "enable a mixed proxy port before exporting shell proxy settings")
	}
	return port, err
}
