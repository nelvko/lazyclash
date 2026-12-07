package overview

import (
	"cmp"
	"slices"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/shellintegration"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type overviewNetworkSetting struct {
	title              string
	status             overviewControl
	extra              overviewControl // Optional shell activation command.
	inlineStatusIndent int             // Extra cells before the status when it shares a row with its title.
}

func overviewNetworkCard(o View, width int) cardBlock {
	inner := overviewInnerWidth(width)
	settings := []overviewNetworkSetting{overviewTerminalSetting(o)}
	if o.network().HasDesktop() {
		settings = append(settings, overviewNetworkSetting{
			title: overviewHeading(o, o.Locale.T("dashboard.field.systemProxy")), status: o.switchControl("system.toggle", o.network().DesktopSwitch()),
		})
	}
	settings = append(settings, overviewTUNSetting(o))
	title := overviewHeading(o, o.Locale.T("dashboard.overview.network"))
	heading := overviewLabelControl(o, inner, title, overviewControlButton{
		id: "network.configure", label: o.Locale.T("dashboard.network.configure"), enabled: o.network().CanConfigure(),
	}, components.ButtonText)
	body := overviewNetworkBody(o, settings, inner, o.overviewPairedBodyHeight(heading))
	return overviewPanel(o, width, heading, body, nil)
}

func overviewNetworkBody(o View, settings []overviewNetworkSetting, width, pairedHeight int) layout.Block {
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

func overviewTerminalSetting(o View) overviewNetworkSetting {
	t := o.Snapshot.TerminalProxy
	if t.State == "outdated" && !o.StateUnavailable {
		action := overviewControlButton{id: "terminal.updateIntegration", label: o.Locale.T("dashboard.network.updateIntegration"), enabled: !o.Busy}
		control := overviewControl{face: overviewButton(o, action, components.ButtonText)}
		if action.enabled {
			control.id = action.id
		}
		return overviewNetworkSetting{title: overviewHeading(o, o.Locale.T("terminal.title")), status: control}
	}
	if !o.network().HasAutomaticTerminal() {
		key := o.network().ManualStatusKey()
		control := overviewControl{face: theme.Render(o.Locale.T(key), theme.Muted, theme.Panel, o.Dim)}
		if !o.Busy && !o.StateUnavailable && (networkview.ManualPort(o.Snapshot) > 0 || shellintegration.ManualShell(t.Shell)) {
			control.id = "terminal.manual"
			control.face = overviewButton(o, overviewControlButton{id: control.id, label: o.Locale.T(key) + " ›", enabled: true}, components.ButtonText)
		}
		return overviewNetworkSetting{title: overviewHeading(o, o.Locale.T("terminal.title")), status: control}
	}
	setting := overviewNetworkSetting{
		title: overviewHeading(o, o.Locale.T("terminal.title")), status: o.switchControl("terminal.toggle", o.network().TerminalSwitch()),
	}
	if !o.StateUnavailable && networkview.ActivationCommand(t) != "" {
		const id = "terminal.activation"
		button := buttonOptions(id, o, false, theme.Panel)
		button.Kind, button.Compact, button.Disabled = components.ButtonText, true, o.Busy
		// Balance the compact button's one-cell focus gutter on the right.
		setting.extra.face = components.Button(o.Locale.T("dashboard.network.activationCommand"), button) + " "
		if !button.Disabled {
			setting.extra.id = id
		}
	}
	return setting
}

func overviewTUNSetting(o View) overviewNetworkSetting {
	if !o.Snapshot.Capabilities.TUN.Supported && !o.StateUnavailable {
		return overviewNetworkSetting{
			title:              overviewHeading(o, o.Locale.T("dashboard.network.tun")),
			status:             overviewControl{face: theme.Render(o.Locale.T("network.tunConfig.requiresSystem"), theme.Muted, theme.Panel, o.Dim)},
			inlineStatusIndent: 2, // Match the focus and padding cells before a switch indicator.
		}
	}
	return overviewNetworkSetting{
		title: overviewHeading(o, o.Locale.T("dashboard.network.tun")), status: o.switchControl("tun.toggle", o.network().TUNSwitch()),
	}
}

func (o View) TerminalAction() string { return overviewTerminalSetting(o).status.id }

func (o View) NetworkFocus() string {
	id := o.Focus
	switch id {
	case "system.toggle":
		if o.network().DesktopSwitch().Enabled() {
			return id
		}
	case "terminal.manual", "terminal.updateIntegration":
		if o.TerminalAction() == id {
			return id
		}
	case "terminal.activation":
		if !o.StateUnavailable && networkview.ActivationCommand(o.Snapshot.TerminalProxy) != "" {
			return id
		}
		id = "terminal.toggle"
		fallthrough
	case "terminal.toggle":
		if o.network().HasAutomaticTerminal() && o.network().TerminalSwitch().Enabled() {
			return id
		}
	case "tun.toggle":
		if o.network().TUNSwitch().Enabled() {
			return id
		}
	case "network.configure":
	default:
		return id
	}
	if o.network().CanConfigure() {
		return "network.configure"
	}
	return "overview.card.dashboard.overview.network"
}
