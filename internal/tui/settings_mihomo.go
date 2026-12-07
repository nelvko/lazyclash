package tui

import (
	"context"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
)

var coreLogLevelItems = []menuItem{
	{ID: "debug", Label: "debug"},
	{ID: "info", Label: "info"},
	{ID: "warning", Label: "warning"},
	{ID: "error", Label: "error"},
	{ID: "silent", Label: "silent"},
}

type coreSettingsTab int

const (
	accessTab coreSettingsTab = iota
	networkTab
	resourcesTab
)

var coreSettingsTabs = [...]string{"settings.tab.access", "settings.tab.network", "settings.tab.resources"}

func (m *Model) selectSettingsTab(id string) {
	for tab, name := range coreSettingsTabs {
		if name == id {
			m.settingsTab, m.focus = coreSettingsTab(tab), id
			m.revealContentFocus()
			return
		}
	}
}

func (m *Model) settingsTabNavigation(key string) bool {
	if m.page != "settings" || m.sidebarOpen || m.focus != coreSettingsTabs[m.settingsTab] {
		return false
	}
	count := len(coreSettingsTabs)
	next := int(m.settingsTab)
	switch key {
	case "left", "h":
		next = (next + count - 1) % count
	case "right", "l":
		next = (next + 1) % count
	case "home":
		next = 0
	case "end":
		next = count - 1
	default:
		return false
	}
	m.selectSettingsTab(coreSettingsTabs[next])
	return true
}

// Lay tabs out from the left at their label widths. The underline identifies
// the open pane independently of the pointer and keyboard focus.
func settingsTabs(o dashboardOptions, width, inset int) dashboardBlock {
	const minGap, maxGap = 2, 4
	inner := width - 2*inset
	tabs := TextTabs{
		Variant: textTabsLine, Inset: inset,
		Selected: coreSettingsTabs[o.settingsTab], Focused: o.Focus, Plain: o.Monochrome, Dim: o.Dim,
	}
	total := 0
	for _, id := range coreSettingsTabs {
		label := o.Locale.T(id)
		total += ansi.StringWidth(label)
		tabs.Items = append(tabs.Items, TextTab{ID: id, Label: label})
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
	return tabs.layout(width)
}

func settingsMihomo(o dashboardOptions, width int) dashboardBlock {
	title := o.Locale.T("settings.mihomo")
	if !o.Snapshot.Installed {
		if o.StateUnavailable {
			return dashboardBlock{}
		}
		return settingsSection(o, width, title, o.Locale.T("settings.afterInstall"), nil)
	}
	// Match the tallest pane at this width, including any wrapping. Copy hit
	// regions from the selected pane only.
	var selected dashboardBlock
	height := 0
	for tab := range coreSettingsTabs {
		card := settingsSection(o, width, title, "", coreSettingsRows(o, coreSettingsTab(tab), width))
		height = max(height, len(card.lines))
		if coreSettingsTab(tab) == o.settingsTab {
			selected = card
		}
	}
	for len(selected.lines) < height {
		selected.lines = append(selected.lines, selected.lines[0])
	}
	return selected
}

func controlListenerSummary(s app.RuntimeSettings, available int, locale i18n.Localizer) string {
	if !s.ExternalControlEnabled() {
		return locale.T("dashboard.status.disabled")
	}
	var addresses, protocols []string
	if address := accessControllerAddress(s); address != "" {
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

func coreSettingsRows(o dashboardOptions, tab coreSettingsTab, width int) []settingsRow {
	tr, s := o.Locale.T, o.Snapshot
	p := s.CoreSettings
	enabled := s.Installed && !o.Busy && !o.StateUnavailable
	group := func(id string) settingsRow { return settingsRow{label: tr(id), control: settingsGroup} }
	toggle := func(id string) settingsRow {
		return o.switchRow(id, tr(id))
	}
	toggleWithTip := func(id string) settingsRow {
		row := toggle(id)
		row.tip = tooltipBinding{owner: id, text: tr(id + ".tooltip")}
		return row
	}
	selectRow := func(id string) settingsRow {
		row := settingsSelectRow(o, id, tr(id))
		row.actions[0].enabled = enabled
		return row
	}
	link := func(id, label, value string, available bool) settingsRow {
		return settingsRow{label: label, control: settingsLink, actions: []overviewControlButton{{id: id, label: value, enabled: enabled && available}}}
	}
	number := func(id, unit string) settingsRow {
		_, value, editable := coreNumberSetting(id, p)
		label, display := "  "+tr(id), tr(unit, value)
		if !editable {
			return settingsRow{label: label, control: settingsReadOnly, value: display}
		}
		return link(id, label, display, true)
	}
	rows := []settingsRow{{control: settingsTabStrip}}
	switch tab {
	case accessTab:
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
			link("settings.allowLAN", tr("settings.allowLAN"), lanAccessSummary(runtime, o.Locale)+" "+settingsDetailChevron, true),
			link("settings.accessRules", tr("settings.accessRules"), accessRulesSummary(runtime, o.Locale)+" "+settingsDetailChevron, true))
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
				label: tr("settings.proxyAddress"), value: localizedProxyAddress(address, o.Locale), control: settingsAddress,
				actions: []overviewControlButton{{id: "settings.copyProxyAddress", label: tr("access.copyAddress"), enabled: enabled}},
			})
		}
		label := tr("settings.externalControl")
		// Allow for card padding, group indent, label gap and the detail arrow.
		externalControl := controlListenerSummary(runtime, width-ansi.StringWidth(label)-10, o.Locale)
		rows = append(rows, group("settings.controlAPI"), link("settings.externalControl", label, externalControl+" "+settingsDetailChevron, true))
	case networkTab:
		ipv6 := toggle("settings.ipv6")
		if s.TUN {
			ipv6 = settingsRow{label: tr("settings.ipv6"), control: settingsReadOnly, value: tr("settings.tunIPv6On")}
		}
		rows = append(rows, group("settings.networkGroup"), ipv6,
			toggleWithTip("settings.tcpConcurrent"), toggle("settings.tcpKeepAlive"),
			number("settings.keepAliveIdle", "settings.seconds"),
			number("settings.keepAliveInterval", "settings.seconds"),
			toggleWithTip("settings.unifiedDelay"), group("settings.runtimeGroup"),
			selectRow("settings.routingMode"), selectRow("settings.logLevel"), selectRow("settings.findProcessMode"))
	case resourcesTab:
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

func localizedProxyAddress(address string, locale i18n.Localizer) string {
	return strings.NewReplacer("<LAN IP>", locale.T("settings.lanIP"), "<LAN IPv4>", locale.T("settings.lanIPv4"), "<LAN IPv6>", locale.T("settings.lanIPv6")).Replace(address)
}

func proxyAddressCopyHelpKey(accounts int) string {
	if accounts > 0 {
		return "settings.copyProxyAddress"
	}
	return "settings.copyPlainProxyAddress"
}

func (m *Model) saveCoreSetting(id, key, current, value string) tea.Cmd {
	if value == current || !m.pageSelectionMenuAvailable("settings") || !m.snapshot.Installed {
		return nil
	}
	label := m.tr("settings.coreSaving", m.tr(id))
	saved := m.tr("settings.coreSaved", m.tr(id))
	backend := m.backend
	op := notificationOperation{Key: id, Context: m.tr(id)}
	switch key {
	case "disable-keep-alive", "keep-alive-idle", "keep-alive-interval":
		return m.beginAction(label, func(ctx context.Context) resultMsg {
			review, err := backend.SetKeepAliveSetting(ctx, key, value)
			if err != nil {
				return resultMsg{err: err}
			}
			if review != nil {
				return resultMsg{keepAliveReview: &keepAliveReview{setting: id, value: value, confirmation: *review}}
			}
			return resultMsg{success: saved}
		}, op)
	}
	return m.begin(label, saved, func(ctx context.Context) error {
		return backend.SetCoreSetting(ctx, key, value)
	}, op)
}
