package tui

// Desktop, shell and host each report their own management capability.
func settingsNetwork(o dashboardOptions, width int) dashboardBlock {
	enabled := o.networkConfigAvailable()
	row := func(id, label, value string) settingsRow {
		return settingsRow{label: o.Locale.T(label), value: value, control: settingsLink, rightAlign: true,
			actions: []overviewControlButton{{id: id, label: settingsDetailChevron, enabled: enabled}}}
	}
	var rows []settingsRow
	if o.hasSystemNetworkSetting() {
		rows = append(rows, row("network.systemDetails", "dashboard.field.systemProxy", o.Snapshot.SystemProxy.Desktop))
	}
	if o.Snapshot.Installed && o.hasTerminalNetworkSetting() {
		rows = append(rows, row("network.terminalDetails", "terminal.title", o.Snapshot.TerminalProxy.Shell))
	}
	if o.Snapshot.Installed && o.Snapshot.Capabilities.TUN.Supported {
		rows = append(rows, row("network.tunDetails", "dashboard.network.tun", o.Locale.T("network.tunConfig.scope")))
	}
	if len(rows) == 0 {
		return dashboardBlock{}
	}
	card := settingsSection(o, width, o.Locale.T("dashboard.overview.network"), "", rows)
	card.cards = []hitRegion{{ID: "settings.network", W: width, H: len(card.lines)}}
	return card
}
