package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"
)

type terminalProxyBackend interface {
	SetTerminalProxy(context.Context, bool) error
}

func (m *Model) terminalProxyAction(enabled bool) tea.Cmd {
	backend, ok := m.backend.(terminalProxyBackend)
	if !ok {
		return nil
	}
	return m.begin(m.tr("terminal.updating"), m.tr("terminal.saved"), func(ctx context.Context) error {
		return backend.SetTerminalProxy(ctx, enabled)
	}, notificationOperation{Key: "terminal-proxy", Context: m.tr("terminal.title")})
}

func (m *Model) updateTerminalIntegration() tea.Cmd {
	backend, ok := m.backend.(interface{ UpdateTerminalIntegration(context.Context) error })
	if !ok || m.quitting || overviewTerminalSetting(m.navigationOptions()).status.id != "terminal.updateIntegration" {
		return nil
	}
	return m.begin(m.tr("dashboard.network.updateIntegration"), m.tr("terminal.integrationUpdated"), backend.UpdateTerminalIntegration)
}

func (m *Model) terminalDefaultLabel(enabled bool) string {
	if enabled {
		return m.tr("dashboard.control.on")
	}
	return m.tr("dashboard.control.off")
}
