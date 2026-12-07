package tui

import (
	"cmp"
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	overview "github.com/nelvko/lazyclash/internal/tui/pages/overview"
)

func (m *Model) serviceAction(action string) tea.Cmd {
	if m.busy || m.quitting {
		return nil
	}
	m.prepareNotification("service."+action, m.tr("notification.service."+action))
	if action != "start" && action != "stop" && action != "restart" {
		m.failure = m.tr("model.unsupported_action")
		return nil
	}
	issue := corestatus.ControlIssue(m.snapshot, m.locale)
	if action == "stop" {
		issue = corestatus.StopIssue(m.snapshot, m.locale)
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
		if m.overviewFrame().TerminalAction() == id {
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
	case overview.ReapplyModeID:
		control, _ := m.overviewFrame().ModeControl()
		if !m.pageSelectionMenuAvailable("overview") || !control.Enabled(id) {
			return true, nil
		}
		return true, m.begin(m.tr("model.applying_mode"), m.tr("model.mode_reapplied"), m.backend.ReapplySavedMode,
			notificationOperation{Key: id, Context: m.tr("dashboard.overview.reapplyMode")})
	case overview.RouteGroupID:
		d := m.overviewFrame().RuleGroupDropdown()
		if len(d.Items) > 1 {
			m.openPageSelectionMenu("overview", id, d)
		}
		return true, nil
	case "network.configure":
		network := m.navigationOptions().networkView()
		if m.pageSelectionMenuAvailable("overview") && network.CanConfigure() {
			m.focus = id
			m.openOverviewSettings("settings.network", network.FirstDetail())
		}
		return true, nil
	}
	return false, nil
}

func (m *Model) openOverviewProxies() {
	index, _ := m.overviewFrame().RouteGroup()
	if index < 0 || !m.proxiesReady() {
		m.navigate("proxies")
		return
	}
	m.browsePage("proxies")
	m.closeAllProxySearches()
	// A link from Overview starts a fresh visit to this group.
	m.proxies.history = nil
	m.locateProxyGroup(index)
}

// If a fresh observation removes the focused action, keep focus in its card.
func (m *Model) syncNetworkActionFocus() {
	if m.busy {
		return
	}
	o := m.navigationOptions()
	network := o.networkView()
	if m.page == "settings" && m.focus == "network.systemDetails" && !network.CanOpenSettings() && !m.ports.open {
		m.focus = cmp.Or(network.FirstDetail(), "install")
	}
	if m.page == "overview" {
		m.focus = o.overviewView(dashboardGeometry(o)).NetworkFocus()
	}
}
