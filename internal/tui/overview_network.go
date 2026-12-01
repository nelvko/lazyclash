package tui

import (
	"cmp"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

type overviewNetworkSetting struct {
	title  string
	status overviewControl
	extra  overviewControl // Optional shell activation command.
}

func (o dashboardOptions) hasTerminalNetworkSetting() bool {
	state := o.Snapshot.TerminalProxy.State
	return state != "" && state != "unsupported"
}

func (o dashboardOptions) networkConfigAvailable() bool {
	return !o.Busy && !o.StateUnavailable && o.firstNetworkDetail() != ""
}

func (o dashboardOptions) firstNetworkDetail() string {
	switch {
	case o.hasSystemNetworkSetting():
		return "network.systemDetails"
	case o.Snapshot.Installed && o.hasTerminalNetworkSetting():
		return "network.terminalDetails"
	case o.Snapshot.Installed && o.Snapshot.Capabilities.TUN.Supported:
		return "network.tunDetails"
	default:
		return ""
	}
}

func overviewNetworkCard(o dashboardOptions, width int) dashboardBlock {
	inner := overviewInnerWidth(width)
	var settings []overviewNetworkSetting
	if o.hasSystemNetworkSetting() {
		settings = append(settings, overviewNetworkSetting{
			title: themed(o.Locale.T("dashboard.field.systemProxy"), text, panel, o.Dim), status: o.switchControl("system.toggle", o.systemProxySwitch()),
		})
	}
	if o.hasTerminalNetworkSetting() {
		settings = append(settings, overviewTerminalSetting(o))
	}
	if o.Snapshot.Capabilities.TUN.Supported {
		settings = append(settings, overviewTUNSetting(o))
	}
	title := overviewHeading(o, o.Locale.T("dashboard.overview.network"))
	heading := overviewLabelControl(o, inner, title, overviewControlButton{
		id: "network.configure", label: o.Locale.T("dashboard.network.configure"), enabled: o.networkConfigAvailable(),
	}, buttonText)
	if len(settings) == 0 {
		// Keep the header height on narrow cards when its unavailable action disappears.
		headerRows := len(heading.lines)
		heading = overviewTextBlock([]string{title}, inner)
		for len(heading.lines) < headerRows {
			heading.blank()
		}
	}
	body := overviewNetworkBody(o, settings, inner)
	return overviewPanel(o, width, heading, body, nil)
}

func overviewNetworkBody(o dashboardOptions, settings []overviewNetworkSetting, width int) dashboardBlock {
	if len(settings) == 0 {
		key := "dashboard.status.unavailable"
		if o.StateUnavailable {
			key = "dashboard.status.unknown"
		}
		return overviewTextBlock([]string{themed(o.Locale.T(key), muted, panel, o.Dim)}, width)
	}

	var body dashboardBlock
	for _, setting := range settings {
		row := overviewTextBlock([]string{setting.title}, width)
		x := max(0, width-ansi.StringWidth(setting.status.face))
		y := len(row.lines)
		if ansi.StringWidth(setting.title)+1 <= x {
			y = 0
		}
		setting.status.place(&row, x, y, width)
		if setting.extra.face != "" {
			setting.extra.place(&row, max(0, width-ansi.StringWidth(setting.extra.face)), len(row.lines), width)
		}
		body.append(row)
	}
	return body
}

func (o dashboardOptions) networkSwitch() Switch {
	return Switch{Variant: Status, OnLabel: o.Locale.T("dashboard.network.on"), OffLabel: o.Locale.T("dashboard.network.off"), Disabled: o.Busy}
}

func (o dashboardOptions) terminalSwitch() Switch {
	tr, s := o.Locale.T, o.Snapshot
	t := s.TerminalProxy
	control := o.networkSwitch()
	// A saved, outstanding shell request is reversible even before the next
	// shell prompt applies it. Its message names the observed phase explicitly.
	control.On = t.Desired || t.Applied && t.State != "disabling"
	if o.StateUnavailable {
		control.Disabled, control.Message = true, tr("dashboard.status.unknown")
		return control
	}
	switch t.State {
	case "off":
		control.On = false
	case "on":
		control.On = true
		control.OnLabel = tr("dashboard.network.applied")
	case "uninstalled", "incomplete":
		label := "dashboard.network.notSetUp"
		if t.State == "incomplete" {
			label = "dashboard.network.incomplete"
		}
		control.OffLabel = tr(label)
	case "pending", "enabling", "disabling":
		control.Message, control.Color = "◌ "+tr("dashboard.network."+t.State), accent
	case "conflict":
		control.Disabled, control.Message = true, tr("dashboard.network.conflict")
	case "error":
		control.Message = tr("dashboard.network.syncError")
		// A shell acknowledgment can fail after the saved request was read.
		// Without its revision even the direction to request is unknown.
		control.Disabled = control.Disabled || t.Revision == 0
	case "unsupported":
		control.Disabled, control.Message = true, tr("dashboard.network.unsupported")
	default:
		control.Disabled, control.Message = true, tr("dashboard.status.unknown")
	}
	control.Disabled = control.Disabled || !control.On && (!s.Installed || !s.Service.Active || s.ServiceError != "")
	if o.PendingOperation == "terminal-proxy" {
		control.Pending, control.Message, control.Color = true, tr("terminal.updating"), accent
	}
	return control
}

func overviewTerminalSetting(o dashboardOptions) overviewNetworkSetting {
	t := o.Snapshot.TerminalProxy
	setting := overviewNetworkSetting{
		title: themed(o.Locale.T("terminal.title"), text, panel, o.Dim), status: o.switchControl("terminal.toggle", o.terminalSwitch()),
	}
	if !o.StateUnavailable && pendingActivationCommand(t) != "" {
		action := overviewControlButton{id: "terminal.activation", label: o.Locale.T("dashboard.network.activationCommand"), enabled: !o.Busy}
		setting.extra.face = overviewButton(o, action, buttonText)
		if action.enabled {
			setting.extra.id = action.id
		}
	}
	return setting
}

func (o dashboardOptions) tunSwitch() Switch {
	tr, s := o.Locale.T, o.Snapshot
	control := o.networkSwitch()
	// The switch edits the saved policy, including when Mihomo has yet to apply it.
	control.On = s.TUN
	switch {
	case o.StateUnavailable:
		control.Disabled, control.Message = true, tr("dashboard.status.unknown")
	case !s.Capabilities.TUN.Supported:
		control.Disabled, control.Message = true, tr("dashboard.network.unsupported")
	case !s.Installed:
		control.Disabled, control.Message = true, tr("dashboard.status.unavailable")
	case o.PendingOperation == "tun":
		control.Pending, control.Message = true, tr("tun.applying")
	case runtimeControlIssue(s, o.Locale) != "":
		control.Disabled, control.Message = true, tr("dashboard.status.unknown")
	case !s.Service.Active && (s.Service.State == "inactive" || s.Service.State == "failed"):
		control.OnLabel = tr("tun.onNextStart")
	case !s.Service.Active || s.TUNActual == nil || s.APIError != "":
		control.OnLabel, control.OffLabel, control.Color = tr("dashboard.status.unknown"), tr("dashboard.status.unknown"), muted
	case *s.TUNActual != s.TUN:
		control.OnLabel, control.OffLabel, control.Color = tr("tun.notApplied"), tr("tun.notApplied"), warning
	}
	return control
}

func overviewTUNSetting(o dashboardOptions) overviewNetworkSetting {
	return overviewNetworkSetting{
		title: themed(o.Locale.T("dashboard.network.tun"), text, panel, o.Dim), status: o.switchControl("tun.toggle", o.tunSwitch()),
	}
}

// If a fresh observation removes the focused action, keep focus inside the network card.
func (m *Model) syncNetworkActionFocus() {
	if m.busy {
		return
	}
	if m.page == "settings" && m.focus == "network.systemDetails" && !m.ports.open {
		m.focus = cmp.Or(m.navigationOptions().firstNetworkDetail(), "install")
	}
	if m.page != "overview" {
		return
	}
	o := m.navigationOptions()
	switch m.focus {
	case "system.toggle":
		if o.systemProxySwitch().Enabled() {
			return
		}
	case "terminal.activation":
		if !o.StateUnavailable && pendingActivationCommand(o.Snapshot.TerminalProxy) != "" {
			return
		}
		m.focus = "terminal.toggle"
		fallthrough
	case "terminal.toggle":
		if o.hasTerminalNetworkSetting() && o.terminalSwitch().Enabled() {
			return
		}
	case "tun.toggle":
		if o.tunSwitch().Enabled() {
			return
		}
	case "network.configure":
	default:
		return
	}
	m.focus = "overview.card.dashboard.overview.network"
	if o.networkConfigAvailable() {
		m.focus = "network.configure"
	}
}

// Controller metadata contains a local address; display only its host and port,
// excluding any user info, path or query even in an incomplete observation.
func overviewControllerAddress(value string) string {
	value = clean(value)
	if !strings.Contains(value, "://") {
		value = "//" + value
	}
	endpoint, err := url.Parse(value)
	if err != nil {
		return "--"
	}
	if _, port, err := net.SplitHostPort(endpoint.Host); err == nil {
		if number, err := strconv.Atoi(port); err == nil && number > 0 && number <= 65535 {
			return endpoint.Host
		}
	}
	return "--"
}
