package settings

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

var coreLogLevelItems = []components.MenuItem{
	{ID: "debug", Label: "debug"},
	{ID: "info", Label: "info"},
	{ID: "warning", Label: "warning"},
	{ID: "error", Label: "error"},
	{ID: "silent", Label: "silent"},
}

type Tab int

const (
	Access Tab = iota
	Network
	Resources
)

var coreSettingsTabs = [...]string{"settings.tab.access", "settings.tab.network", "settings.tab.resources"}

// Lay tabs out from the left at their label widths. The underline identifies
// the open pane independently of the pointer and keyboard focus.
func settingsTabs(o Options, width, inset int, items []string, selected string) layout.Block {
	const minGap, maxGap = 2, 4
	inner := width - 2*inset
	tabs := components.Tabs{
		Variant: components.LineTabs, Inset: inset,
		Selected: selected, Focused: o.Focus, Plain: o.Monochrome, Dim: o.Dim,
	}
	total := 0
	for _, id := range items {
		label := o.Locale.T(id)
		total += ansi.StringWidth(label)
		tabs.Items = append(tabs.Items, components.Tab{ID: id, Label: label})
	}
	gaps := len(tabs.Items) - 1
	gap := minGap
	if total+minGap*gaps <= inner {
		gap = min(maxGap, (inner-total)/gaps)
	} else {
		for i := range tabs.Items {
			tabs.Items[i].Label = o.Locale.T(tabs.Items[i].ID + ".compact")
		}
	}
	tabs.Gap = gap
	return tabs.Layout(width)
}

func Mihomo(o Options, width int) Card {
	title := o.Locale.T("settings.mihomo")
	if !o.Snapshot.Installed {
		if o.StateUnavailable {
			return Card{}
		}
		return settingsSection(o, width, title, o.Locale.T("settings.afterInstall"), nil)
	}
	// Match the tallest pane at this width, including any wrapping. Copy hit
	// regions from the selected pane only.
	var selected Card
	height := 0
	for tab := range coreSettingsTabs {
		card := settingsSection(o, width, title, "", coreSettingsRows(o, Tab(tab), width))
		height = max(height, len(card.Lines))
		if Tab(tab) == o.Tab {
			selected = card
		}
	}
	for len(selected.Lines) < height {
		selected.Lines = append(selected.Lines, selected.Lines[0])
	}
	return selected
}

func ControlListenerSummary(s app.RuntimeSettings, available int, locale i18n.Localizer) string {
	if !s.ExternalControlEnabled() {
		return locale.T("dashboard.status.disabled")
	}
	var addresses, protocols []string
	if address := ControllerAddress(s); address != "" {
		addresses = append(addresses, "http://"+address)
		protocols = append(protocols, "HTTP")
	}
	if s.HTTPSAddress != "" {
		addresses = append(addresses, "https://"+s.HTTPSAddress)
		protocols = append(protocols, "HTTPS")
	}
	if value := strings.Join(addresses, " · "); ansi.StringWidth(value) <= available {
		return value
	}
	return strings.Join(protocols, " + ")
}

func coreSettingsRows(o Options, tab Tab, width int) []settingsRow {
	tr, s := o.Locale.T, o.Snapshot
	p := s.CoreSettings
	enabled := s.Installed && !o.Busy && !o.StateUnavailable
	group := func(id string) settingsRow { return settingsRow{label: tr(id), control: settingsGroup} }
	toggle := func(id string) settingsRow {
		return o.switchRow(id, tr(id))
	}
	toggleWithTip := func(id string) settingsRow {
		row := toggle(id)
		row.tip = layout.Tooltip{Owner: id, Text: tr(id + ".tooltip")}
		return row
	}
	selectRow := func(id string) settingsRow {
		row := settingsSelectRow(o, id, tr(id))
		row.actions[0].enabled = enabled
		return row
	}
	link := func(id, label, value string, available bool) settingsRow {
		return settingsRow{label: label, control: settingsLink, actions: []action{{id: id, label: value, enabled: enabled && available}}}
	}
	number := func(id, unit string) settingsRow {
		_, value, editable := NumberSetting(id, p)
		label, display := "  "+tr(id), tr(unit, value)
		if !editable {
			return settingsRow{label: label, control: settingsReadOnly, value: display}
		}
		return link(id, label, display, true)
	}
	rows := []settingsRow{{control: settingsTabStrip, tabItems: coreSettingsTabs[:], selectedTab: tab.ID()}}
	switch tab {
	case Access:
		runtime := s.RuntimeSettings
		listeners := runtime.SupportedListeners()
		port, count := 0, 0
		for _, p := range []int{runtime.MixedPort, listeners.HTTPPort, listeners.SOCKSPort, listeners.RedirPort, listeners.TProxyPort} {
			if p > 0 && p <= 65535 {
				port, count = p, count+1
			}
		}
		summary := tr("settings.portsDisabled")
		if count == 1 {
			summary = strconv.Itoa(port)
		}
		if count > 1 {
			summary = tr("settings.portCount", count)
		}
		rows = append(rows, group("settings.proxyInbound"),
			link("runtime-settings", tr("settings.proxyPorts"), summary+" "+settingsDetailChevron, true),
			link("settings.allowLAN", tr("settings.allowLAN"), LANAccessSummary(runtime, o.Locale)+" "+settingsDetailChevron, true),
			link("settings.accessRules", tr("settings.accessRules"), AccessRulesSummary(runtime, o.Locale)+" "+settingsDetailChevron, true))
		var users string
		switch runtime.ProxyUserCount {
		case 0:
			users = tr("settings.authNotConfigured")
		case 1:
			users = tr("settings.authOneUser")
		default:
			users = tr("settings.authUserCount", runtime.ProxyUserCount)
		}
		rows = append(rows, link("settings.proxyAuth", tr("settings.proxyAuth"), users+" "+settingsDetailChevron, true))
		userinfo := ""
		if runtime.ProxyUserCount > 0 {
			userinfo = tr("settings.proxyUserinfo")
		}
		if address := runtime.ProxyAddress(userinfo); address != "" {
			rows = append(rows, settingsRow{
				label: tr("settings.proxyAddress"), value: o.Locale.ProxyAddress(address), control: settingsAddress,
				actions: []action{{id: "settings.copyProxyAddress", label: tr("access.copyAddress"), enabled: enabled}},
			})
		}
		label := tr("settings.externalControl")
		// Allow for card padding, group indent, label gap and the detail arrow.
		externalControl := ControlListenerSummary(runtime, width-ansi.StringWidth(label)-10, o.Locale)
		rows = append(rows, group("settings.controlAPI"), link("settings.externalControl", label, externalControl+" "+settingsDetailChevron, true))
	case Network:
		ipv6 := toggle("settings.ipv6")
		if s.TUN {
			ipv6 = settingsRow{label: tr("settings.ipv6"), control: settingsReadOnly, value: tr("settings.tunIPv6On")}
		}
		rows = append(rows, group("settings.networkGroup"), ipv6,
			toggleWithTip("settings.tcpConcurrent"), toggle("settings.tcpKeepAlive"),
			number("settings.keepAliveIdle", "settings.seconds"),
			number("settings.keepAliveInterval", "settings.seconds"),
			toggleWithTip("settings.unifiedDelay"), group("settings.runtimeGroup"),
			selectRow("settings.logLevel"), selectRow("settings.findProcessMode"))
	case Resources:
		rows = append(rows, group("settings.geoGroup"), toggle("settings.geoAutoUpdate"),
			number("settings.geoUpdateInterval", "settings.hours"),
			selectRow("settings.geodataLoader"), geoMaintenanceRow(o),
			group("settings.downloadGroup"), toggle("settings.etagSupport"),
			toggle("settings.storeFakeIP"))
	}
	for i, row := range rows {
		if (!s.Installed || o.StateUnavailable) && row.control != settingsTabStrip && row.control != settingsGroup {
			rows[i] = settingsRow{label: row.label, tip: row.tip, value: "—", control: settingsReadOnly}
		}
		rows[i].rightAlign = true
	}
	return rows
}

func CopyAddressHint(accounts int) string {
	if accounts > 0 {
		return "settings.copyProxyAddress"
	}
	return "settings.copyPlainProxyAddress"
}

func TabIDs() [3]string { return coreSettingsTabs }
