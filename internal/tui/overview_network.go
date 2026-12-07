package tui

import (
	"cmp"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/shellintegration"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type overviewNetworkSetting struct {
	title              string
	status             overviewControl
	extra              overviewControl // Optional shell activation command.
	inlineStatusIndent int             // Extra cells before the status when it shares a row with its title.
}

func (o dashboardOptions) hasAutomaticTerminal() bool {
	state := o.Snapshot.TerminalProxy.State
	return state != "" && state != "unsupported"
}

func (o dashboardOptions) networkConfigAvailable() bool {
	return !o.Busy && !o.StateUnavailable && o.firstNetworkDetail() != ""
}

func (o dashboardOptions) firstNetworkDetail() string {
	switch {
	case o.Snapshot.Installed:
		return "network.terminalDetails"
	case o.hasSystemNetworkSetting():
		return "network.systemDetails"
	default:
		return ""
	}
}

func overviewNetworkCard(o dashboardOptions, width int) cardBlock {
	inner := overviewInnerWidth(width)
	settings := []overviewNetworkSetting{overviewTerminalSetting(o)}
	if o.hasSystemNetworkSetting() {
		settings = append(settings, overviewNetworkSetting{
			title: overviewHeading(o, o.Locale.T("dashboard.field.systemProxy")), status: o.switchControl("system.toggle", o.systemProxySwitch()),
		})
	}
	settings = append(settings, overviewTUNSetting(o))
	title := overviewHeading(o, o.Locale.T("dashboard.overview.network"))
	heading := overviewLabelControl(o, inner, title, overviewControlButton{
		id: "network.configure", label: o.Locale.T("dashboard.network.configure"), enabled: o.networkConfigAvailable(),
	}, components.ButtonText)
	body := overviewNetworkBody(o, settings, inner, o.overviewPairedBodyHeight(heading))
	return overviewPanel(o, width, heading, body, nil)
}

func overviewNetworkBody(o dashboardOptions, settings []overviewNetworkSetting, width, pairedHeight int) layout.Block {
	// Reserve a consistent width for a compact switch in either layout.
	const gap = 2
	tr := o.Locale.T
	switchWidth := ansi.StringWidth(tr("dashboard.network.tun")) + ansi.StringWidth(tr("dashboard.network.off")) + 6
	minColumn := max(switchWidth, ansi.StringWidth(tr("terminal.title")))
	nameWidth, statusWidth := 0, switchWidth
	for _, setting := range settings {
		nameWidth = max(nameWidth, ansi.StringWidth(setting.title))
		faceWidth := ansi.StringWidth(setting.status.face)
		statusWidth = max(statusWidth, setting.inlineStatusIndent+faceWidth)
		minColumn = max(minColumn, nameWidth, faceWidth)
	}
	var group layout.Block
	cellWidth := (width - (len(settings)-1)*gap) / len(settings)
	if len(settings) == 1 || cellWidth >= minColumn {
		var columns []layout.Block
		for _, setting := range settings {
			cell := layout.Block{Lines: []string{layout.Crop(setting.title, cellWidth)}}
			cell.Append(networkControlRow(setting.status, cellWidth))
			if setting.extra.face != "" {
				cell.Append(networkControlRow(setting.extra, cellWidth))
			}
			columns = append(columns, layout.Center(cell, cellWidth, len(cell.Lines)))
		}
		group = components.Join(gap, columns...)
		// In columns all switches are on the same row, above the optional command.
		slices.SortStableFunc(group.Targets, func(a, b layout.Region) int { return cmp.Compare(a.Y, b.Y) })
	} else {
		// Present a compact list with shared label and state columns on small terminals.
		listWidth := min(width, max(34, nameWidth+1+statusWidth))
		stackFields := listWidth < max(nameWidth, ansi.StringWidth(tr("terminal.title")))+1+statusWidth
		controlRows := len(settings)
		if stackFields {
			controlRows += len(settings)
		}
		for _, setting := range settings {
			if setting.extra.face != "" {
				controlRows++
			}
		}
		gaps := len(settings) - 1
		if pairedHeight > 0 {
			// The activation command can use the gap before the last switch.
			gaps = min(gaps, pairedHeight-controlRows)
		}
		statusX := max(nameWidth+1, min(listWidth/2, listWidth-statusWidth))
		for i, setting := range settings {
			if i > 0 && i <= gaps {
				group.Blank()
			}
			if stackFields {
				group.Lines = append(group.Lines, layout.Crop(setting.title, listWidth))
				group.Append(networkControlRow(setting.status, listWidth))
			} else {
				x := statusX + setting.inlineStatusIndent
				row := networkControlRow(setting.status, listWidth-x)
				row.Lines[0] = layout.Pad(layout.Pad(setting.title, x)+row.Lines[0], listWidth)
				for j := range row.Targets {
					row.Targets[j].X += x
				}
				group.Append(row)
			}
			if setting.extra.face != "" {
				extra := networkControlRow(setting.extra, listWidth)
				group.Append(layout.Center(extra, listWidth, 1))
			}
		}
	}
	return layout.Center(group, width, max(pairedHeight, len(group.Lines)))
}

// A summary face always occupies one row. Full status and diagnostics live in settings.
func networkControlRow(control overviewControl, width int) layout.Block {
	face := layout.Crop(control.face, width)
	b := layout.Block{Lines: []string{face}}
	if w := ansi.StringWidth(face); control.id != "" && w > 0 {
		b.Targets = []layout.Region{{ID: control.id, W: w, H: 1}}
	}
	return b
}

func (o dashboardOptions) networkSwitch() components.Switch {
	return components.Switch{
		Variant: components.SwitchStatus, CenterStatus: true, Disabled: o.Busy,
		OnLabel: o.Locale.T("dashboard.network.on"), OffLabel: o.Locale.T("dashboard.network.off"),
	}
}

func (o dashboardOptions) terminalSwitch() components.Switch {
	tr, s := o.Locale.T, o.Snapshot
	t := s.TerminalProxy
	control := o.networkSwitch()
	// The switch edits the saved request. Settings also shows when the shell applied it.
	control.On = t.Desired
	if o.StateUnavailable {
		control.Disabled, control.Message = true, tr("dashboard.status.unknown")
		return control
	}
	switch t.State {
	case "off", "disabling":
		control.On = false
	case "on", "enabling":
		control.On = true
	case "uninstalled", "incomplete":
		label := "dashboard.network.notSetUp"
		if t.State == "incomplete" {
			label = "dashboard.network.incomplete"
		}
		control.OffLabel = tr(label)
	case "pending", "waiting":
		control.Message, control.Color = "◌ "+tr("dashboard.network."+t.State), theme.Accent
	case "customized":
		control.Message = tr("dashboard.network.customized")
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
	if s.TerminalAuthRequired && s.RuntimeSettings.ProxyUserCount == 0 {
		switch t.State {
		case "waiting":
			control.Message = tr("network.terminalConfig.authRequired") // Still allows cancelling the wait.
		case "off", "uninstalled", "incomplete":
			control.Disabled, control.Message = true, tr("network.terminalConfig.authRequired")
		}
	}
	if o.PendingOperation == "terminal-proxy" {
		control.Pending, control.Message, control.Color = true, tr("terminal.updating"), theme.Accent
	}
	return control
}

func overviewTerminalSetting(o dashboardOptions) overviewNetworkSetting {
	t := o.Snapshot.TerminalProxy
	if t.State == "outdated" && !o.StateUnavailable {
		action := overviewControlButton{id: "terminal.updateIntegration", label: o.Locale.T("dashboard.network.updateIntegration"), enabled: !o.Busy}
		control := overviewControl{face: overviewButton(o, action, components.ButtonText)}
		if action.enabled {
			control.id = action.id
		}
		return overviewNetworkSetting{title: overviewHeading(o, o.Locale.T("terminal.title")), status: control}
	}
	if !o.hasAutomaticTerminal() {
		key := o.manualStatusKey()
		control := overviewControl{face: theme.Render(o.Locale.T(key), theme.Muted, theme.Panel, o.Dim)}
		if !o.Busy && !o.StateUnavailable && (manualEndpointPort(o.Snapshot) > 0 || shellintegration.ManualShell(t.Shell)) {
			control.id = "terminal.manual"
			control.face = overviewButton(o, overviewControlButton{id: control.id, label: o.Locale.T(key) + " ›", enabled: true}, components.ButtonText)
		}
		return overviewNetworkSetting{title: overviewHeading(o, o.Locale.T("terminal.title")), status: control}
	}
	setting := overviewNetworkSetting{
		title: overviewHeading(o, o.Locale.T("terminal.title")), status: o.switchControl("terminal.toggle", o.terminalSwitch()),
	}
	if !o.StateUnavailable && pendingActivationCommand(t) != "" {
		const id = "terminal.activation"
		button := dashboardButtonOptions(id, o, false, theme.Panel)
		button.Kind, button.Compact, button.Disabled = components.ButtonText, true, o.Busy
		// Balance the compact button's one-cell focus gutter on the right.
		setting.extra.face = components.Button(o.Locale.T("dashboard.network.activationCommand"), button) + " "
		if !button.Disabled {
			setting.extra.id = id
		}
	}
	return setting
}

func (o dashboardOptions) tunSwitch() components.Switch {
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
	case corestatus.ControlIssue(s, o.Locale) != "":
		control.Disabled, control.Message = true, tr("dashboard.status.unknown")
	case !s.Service.Active && (s.Service.State == "inactive" || s.Service.State == "failed"):
		control.OnLabel = tr("tun.onNextStart")
	case !s.Service.Active || s.TUNActual == nil || s.APIError != "":
		control.OnLabel, control.OffLabel, control.Color = tr("dashboard.status.unknown"), tr("dashboard.status.unknown"), theme.Muted
	case *s.TUNActual != s.TUN:
		control.OnLabel, control.OffLabel, control.Color = tr("tun.notApplied"), tr("tun.notApplied"), theme.Warning
	}
	return control
}

func overviewTUNSetting(o dashboardOptions) overviewNetworkSetting {
	if !o.Snapshot.Capabilities.TUN.Supported && !o.StateUnavailable {
		return overviewNetworkSetting{
			title:              overviewHeading(o, o.Locale.T("dashboard.network.tun")),
			status:             overviewControl{face: theme.Render(o.Locale.T("network.tunConfig.requiresSystem"), theme.Muted, theme.Panel, o.Dim)},
			inlineStatusIndent: 2, // Match the focus and padding cells before a switch indicator.
		}
	}
	return overviewNetworkSetting{
		title: overviewHeading(o, o.Locale.T("dashboard.network.tun")), status: o.switchControl("tun.toggle", o.tunSwitch()),
	}
}

// If a fresh observation removes the focused action, keep focus inside the network card.
func (m *Model) syncNetworkActionFocus() {
	if m.busy {
		return
	}
	if m.page == "settings" && m.focus == "network.systemDetails" && !m.navigationOptions().canOpenSystemSettings() && !m.ports.open {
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
	case "terminal.manual", "terminal.updateIntegration":
		if overviewTerminalSetting(o).status.id == m.focus {
			return
		}
	case "terminal.activation":
		if !o.StateUnavailable && pendingActivationCommand(o.Snapshot.TerminalProxy) != "" {
			return
		}
		m.focus = "terminal.toggle"
		fallthrough
	case "terminal.toggle":
		if o.hasAutomaticTerminal() && o.terminalSwitch().Enabled() {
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
	value = layout.Clean(value)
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
