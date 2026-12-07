package tui

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

type overviewState struct {
	group         string
	route         overviewProxyRoute
	ipInfo        overviewIPState
	websites      []preferences.Website
	websiteTests  websiteTestState
	websiteDrag   overviewWebsiteDragState
	websiteMenu   preferences.Website
	websiteEditor websiteEditorState
	websiteList   *websiteListState
	tunFocus      string
}

// Stopping remains available for recovery while service status is uncertain or
// a transition is in progress. The application still verifies service ownership.
func runtimeStopIssue(s app.Snapshot, locales ...i18n.Localizer) string {
	var locale i18n.Localizer
	if len(locales) > 0 {
		locale = locales[0]
	}
	if !s.Installed {
		return locale.T("runtime.not_installed")
	}
	capability := s.Capabilities.Runtime
	if s.Service.State == "unsupported" || !capability.Supported && (s.Capabilities.Scope != "" || capability.Reason != "") {
		if reason := layout.Clean(capability.Reason); reason != "" {
			return locale.Detail(reason)
		}
		return locale.T("runtime.management_unavailable")
	}
	return ""
}

func runtimeControlIssue(s app.Snapshot, locales ...i18n.Localizer) string {
	var locale i18n.Localizer
	if len(locales) > 0 {
		locale = locales[0]
	}
	if issue := runtimeStopIssue(s, locale); issue != "" {
		return issue
	}
	if s.ServiceError != "" {
		return layout.Clean(locale.Diagnostic(s.ServiceError, s.ServiceDiagnostic))
	}
	switch s.Service.State {
	case "activating", "deactivating", "reloading":
		return locale.T("runtime.transition")
	}
	return ""
}

func (m *Model) serviceAction(action string) tea.Cmd {
	if m.busy || m.quitting {
		return nil
	}
	m.prepareNotification("service."+action, m.tr("notification.service."+action))
	if action != "start" && action != "stop" && action != "restart" {
		m.failure = m.tr("model.unsupported_action")
		return nil
	}
	issue := runtimeControlIssue(m.snapshot, m.locale)
	if action == "stop" {
		issue = runtimeStopIssue(m.snapshot, m.locale)
	}
	if issue != "" {
		m.failure = issue
		return nil
	}
	return m.begin(m.tr("model.service_"+action), m.tr("model.service_"+action+"_done"), func(ctx context.Context) error { return m.backend.Control(ctx, action) }, notificationOperation{Key: "service." + action, Context: m.tr("notification.service." + action)})
}

func (m *Model) overviewAction(id string) (bool, tea.Cmd) {
	if id == "website.all" || strings.HasPrefix(id, "website.site.") {
		return true, m.activateWebsite(id)
	}
	switch id {
	case "website.add":
		if m.pageSelectionMenuAvailable("overview") {
			return true, m.beginWebsiteEdit(preferences.Website{})
		}
		return true, nil
	case "website.viewAll":
		m.openWebsiteList()
		return true, nil
	case "ip.refresh":
		return true, m.syncIPInfo(true)
	case "core.manage":
		if m.page == "overview" && m.snapshotReady && m.snapshot.Installed && !m.busy && !m.quitting {
			m.openOverviewSettings("settings.core", "install")
		}
		return true, nil
	case "terminal.updateIntegration":
		return true, m.updateTerminalIntegration()
	case "terminal.manual":
		if overviewTerminalSetting(m.navigationOptions()).status.id == id {
			m.openManualTerminal()
		}
		return true, nil
	case "terminal.activation":
		m.openTerminalActivation()
		return true, nil
	case "card.proxies":
		m.openOverviewProxies()
		return true, nil
	case "card.profiles":
		return true, m.openProfileLibrary()
	case overviewReapplyMode:
		control, _ := m.navigationOptions().overviewModeControl()
		if !m.pageSelectionMenuAvailable("overview") || !control.Enabled(id) {
			return true, nil
		}
		return true, m.begin(m.tr("model.applying_mode"), m.tr("model.mode_reapplied"), m.backend.ReapplySavedMode,
			notificationOperation{Key: id, Context: m.tr("dashboard.overview.reapplyMode")})
	case overviewRouteGroupTarget:
		d := m.navigationOptions().overviewRuleGroupDropdown()
		if len(d.Items) > 1 {
			m.openPageSelectionMenu("overview", id, d)
		}
		return true, nil
	case "network.configure":
		o := m.navigationOptions()
		if m.pageSelectionMenuAvailable("overview") && o.networkConfigAvailable() {
			m.focus = id
			m.openOverviewSettings("settings.network", o.firstNetworkDetail())
		}
		return true, nil
	}
	return false, nil
}
