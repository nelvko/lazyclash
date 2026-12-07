package tui

import (
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

// Desktop, shell and host each report their own management capability.
func settingsNetwork(o dashboardOptions, width int) cardBlock {
	enabled := o.networkConfigAvailable()
	row := func(id, label, value string) settingsRow {
		return settingsRow{label: o.Locale.T(label), value: value, control: settingsLink, rightAlign: true,
			actions: []overviewControlButton{{id: id, label: settingsDetailChevron, enabled: enabled}}}
	}
	var rows []settingsRow
	if o.Snapshot.Installed {
		rows = append(rows, row("network.terminalDetails", "terminal.title", o.Snapshot.TerminalProxy.Shell))
	}
	if o.canOpenSystemSettings() {
		rows = append(rows, row("network.systemDetails", "dashboard.field.systemProxy", o.Snapshot.SystemProxy.Desktop))
	}
	if o.Snapshot.Installed {
		scope := "network.tunConfig.requiresSystem"
		if o.Snapshot.Capabilities.TUN.Supported {
			scope = "network.tunConfig.scope"
		}
		rows = append(rows, row("network.tunDetails", "dashboard.network.tun", o.Locale.T(scope)))
	}
	if len(rows) == 0 {
		return cardBlock{}
	}
	card := settingsSection(o, width, o.Locale.T("dashboard.overview.network"), "", rows)
	card.cards = []layout.Region{{ID: "settings.network", W: width, H: len(card.Lines)}}
	return card
}
