package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

func (m *Model) activate(id string) tea.Cmd {
	return m.activateControl(id, nil)
}

func (m *Model) activateControl(id string, key *tea.KeyPressMsg) tea.Cmd {
	if handled, cmd := m.activateSwitch(id, key); handled {
		return cmd
	}
	if handled, cmd := m.clearInputField(id); handled {
		return cmd
	}
	if m.page == "proxies" && (strings.HasPrefix(id, "proxies.") || strings.HasPrefix(id, "group.") || strings.HasPrefix(id, "node.")) {
		return m.proxyActivate(id)
	}
	if strings.HasPrefix(id, "setup.") {
		return m.inlineInstallActivate(id)
	}
	if id == "content" {
		return nil
	}
	if strings.HasPrefix(id, "overview.card.") {
		m.enterOverviewCard()
		return nil
	}
	if m.notificationAction(id) {
		return nil
	}
	if handled, cmd := m.profileAction(id); handled {
		return cmd
	}
	if handled, cmd := m.overviewAction(id); handled {
		return cmd
	}
	if handled, cmd := m.settingsAction(id); handled {
		return cmd
	}
	switch id {
	case "snapshot.retry":
		if !m.snapshotReady && !m.busy && !m.quitting {
			return m.refresh()
		}
		return nil
	case "card.install", "core.install":
		return m.openWizard(false)
	case "card.start":
		return m.serviceAction("start")
	case "core.start", "core.stop", "core.restart":
		// Other pages retain their existing recovery/start actions. Overview
		// exposes only its observed-state toggle.
		if m.page != "overview" {
			return m.serviceAction(strings.TrimPrefix(id, "core."))
		}
		return nil
	case "logo":
		return m.startLogoPulse()
	}
	switch {
	case strings.HasPrefix(id, "logs."):
		return m.logsActivate(id)
	case strings.HasPrefix(id, "rule.") || strings.HasPrefix(id, "rules."):
		return m.applyRuleAction(m.rulesView().Activate(id))
	case strings.HasPrefix(id, "connection.") || strings.HasPrefix(id, "conn."):
		return m.connectionActivate(id)
	case strings.HasPrefix(id, "nav."):
		m.enterContent()
	case id == "menu":
		m.sidebarOpen = !m.sidebarOpen
		if m.sidebarOpen {
			m.sidebar.reveal = true
			m.focus = "nav." + m.page
		} else {
			m.focus = "menu"
		}
	case id == "install":
		return m.openWizard(false)
	case id == "network":
		m.openNetwork()
	case id == "import" || id == "add":
		return m.openForm()
	case id == "start" || id == "stop" || id == "restart":
		return m.serviceAction(id)
	case strings.HasPrefix(id, "mode."):
		switch m.page {
		case "overview":
			control, _ := m.navigationOptions().overviewModeControl()
			if !control.Enabled(id) {
				return nil
			}
		case "proxies":
			if !m.proxyModeControl().Enabled(id) {
				return nil
			}
		default:
			return nil
		}
		return m.activateMode(id)
	}
	return nil
}
