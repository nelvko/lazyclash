package tui

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

type coreStatusMsg struct {
	generation uint64
	snapshot   app.Snapshot
	err        error
}

func (m *Model) stopCoreStatus() {
	if m.statusCancel != nil {
		m.statusCancel()
		m.statusCancel = nil
	}
	m.statusGeneration++
}

// A failed log stream does not establish whether the process stopped. Read the
// shared snapshot without turning a background check into a blocking UI job.
func (m *Model) refreshCoreStatus() tea.Cmd {
	m.stopCoreStatus()
	ctx, cancel := context.WithTimeout(m.ctx, 8*time.Second)
	m.statusCancel = cancel
	id, backend := m.statusGeneration, m.backend
	return func() tea.Msg {
		defer cancel()
		s, err := backend.Snapshot(ctx)
		return coreStatusMsg{generation: id, snapshot: s, err: err}
	}
}

func (m *Model) observeCoreState(state string) tea.Cmd {
	// API events can arrive after a process exits. Only an application snapshot
	// may replace systemd state; keep at most one such observation in flight.
	if m.statusCancel != nil {
		return nil
	}
	switch state {
	case "stopped":
		m.snapshot.Groups, m.snapshot.Proxies, m.snapshot.ProxyMembers = nil, nil, nil
		if m.snapshot.Service.Active || m.snapshot.Service.State != "inactive" || m.snapshot.ServiceError != "" {
			return m.refreshCoreStatus()
		}
	case "uninstalled":
		m.snapshot.Groups, m.snapshot.Proxies, m.snapshot.ProxyMembers = nil, nil, nil
		if m.snapshot.Installed {
			return m.refreshCoreStatus()
		}
	case "ready":
		if !m.snapshot.Service.Active || m.snapshot.ServiceError != "" {
			return m.refreshCoreStatus()
		}
	}
	return nil
}

// The service watcher can report a ready process before its version query returns.
func retainRunningVersion(runtime *app.RuntimeSnapshot, observed *app.Snapshot) {
	if runtime.State != "ready" || runtime.RunningVersion != "" {
		return
	}
	current, previous := runtime.Service, observed.Service
	if previous.Active && current.PID > 0 && current.PID == previous.PID &&
		current.StartTimestampMonotonic == previous.StartTimestampMonotonic && current.Restarts == previous.Restarts {
		runtime.RunningVersion = observed.RunningVersion
	}
}

// A full settings/profile read can finish after a newer live ownership check.
// Merge that newer process observation while keeping the read's profile data.
func (m *Model) adoptSnapshot(snapshot app.Snapshot) {
	m.resolveNotificationIssue(savedProfileObservationKey)
	var searchFocus pageViewState
	if m.page == "proxies" && m.proxies.searchReturn != nil {
		// The temporary result list does not update the remembered page focus.
		searchFocus = m.proxyFocusIdentity()
	}
	latest := m.runtime.observed[app.RuntimeStatus]
	configurationObsolete := false
	if !snapshot.ServiceObservedAt.IsZero() && latest.After(snapshot.ServiceObservedAt) {
		runtime := &m.runtime.snapshot
		configurationObsolete = runtime.Generation != "" && runtime.Generation != snapshot.Generation
		retainRunningVersion(runtime, &snapshot)
		if runtime.Service.State != "" {
			snapshot.Service = runtime.Service
			snapshot.ServiceError, snapshot.ServiceDiagnostic = "", nil
		} else if runtime.State == "unavailable" || runtime.State == "unsupported" {
			snapshot.ServiceError, snapshot.ServiceDiagnostic = runtime.Error, runtime.Diagnostic
		}
		snapshot.ServiceObservedAt = latest
		snapshot.RunningVersion = runtime.RunningVersion
		if runtime.State == "ready" || runtime.State == "stopped" {
			snapshot.Installed = true
		}
		if runtime.State == "stopped" || runtime.State == "uninstalled" {
			snapshot.Groups, snapshot.Proxies, snapshot.ProxyMembers = nil, nil, nil
		}
		if runtime.State == "uninstalled" {
			snapshot.Installed, snapshot.ConfigReady = false, false
		}
	}
	m.observeOverviewProxy(snapshot)
	if m.overview.route.observeRoute(snapshot) {
		m.clearOverviewLookups()
	}
	view := m.observeProxyDirectory(&snapshot)
	m.snapshot, m.snapshotReady, m.snapshotStale = snapshot, true, false
	if m.settings.Number.ID != "" {
		if _, _, editable := settingspage.NumberSetting(m.settings.Number.ID, snapshot.CoreSettings); !editable || !snapshot.Installed {
			m.settings.Number = settingspage.NumberEditor{}
		}
	}
	if view != nil {
		if m.pageViews == nil {
			m.pageViews = make(map[string]pageViewState)
		}
		m.pageViews["proxies"] = *view
		if m.page == "proxies" {
			m.scroll = view.scroll
			if m.focus == "content" || m.focus == "proxies.retry" {
				m.focus = cmp.Or(m.restoredContentFocus(*view), "content")
			}
		}
	}
	m.proxies.latency.directory = nil
	m.proxies.latency.obsolete = configurationObsolete
	m.snapshotReadError = nil
	if d := m.profilesUI.Drag; d.Active() && !slices.Equal(d.Order, profileview.IDs(m.snapshot.Profiles)) {
		m.cancelProfileDrag()
	}
	if searchFocus.group != "" {
		m.focus = cmp.Or(m.restoredContentFocus(searchFocus), "content")
	}
	m.syncNetworkActionFocus()
	if !m.runtime.active || !snapshot.ServiceObservedAt.IsZero() {
		m.runtime.history.observeSnapshot(snapshot)
	}
}

func (m *Model) acceptCoreStatus(v coreStatusMsg) {
	if v.generation == m.statusGeneration {
		if m.statusCancel != nil {
			m.statusCancel()
			m.statusCancel = nil
		}
		if v.err == nil {
			m.adoptSnapshot(v.snapshot)
		} else if !errors.Is(v.err, context.Canceled) {
			m.snapshot.ServiceError = "Service status unavailable; refresh or check doctor"
		}
	}
}
