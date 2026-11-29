package tui

// The terminal integration belongs to the calling shell. The TUN policy
// belongs to the selected system service. Each detail row requires its own
// capability even when both are available in the same session.
func settingsNetwork(o dashboardOptions, width int) dashboardBlock {
	if !o.Snapshot.Installed {
		return dashboardBlock{}
	}
	enabled := o.networkConfigAvailable()
	row := func(id, label, value string) settingsRow {
		return settingsRow{label: o.Locale.T(label), value: value, control: settingsLink, rightAlign: true,
			actions: []overviewControlButton{{id: id, label: settingsDetailChevron, enabled: enabled}}}
	}
	var rows []settingsRow
	if o.hasTerminalNetworkSetting() {
		rows = append(rows, row("network.terminalDetails", "terminal.title", o.Snapshot.TerminalProxy.Shell))
	}
	if o.Snapshot.Capabilities.TUN.Supported {
		rows = append(rows, row("network.tunDetails", "dashboard.network.tun", o.Locale.T("network.tunConfig.scope")))
	}
	if len(rows) == 0 {
		return dashboardBlock{}
	}
	card := settingsSection(o, width, o.Locale.T("dashboard.overview.network"), "", rows)
	card.cards = []hitRegion{{ID: "settings.network", W: width, H: len(card.lines)}}
	return card
}
