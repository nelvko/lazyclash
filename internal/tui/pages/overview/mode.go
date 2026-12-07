package overview

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/internal/routemode"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const ReapplyModeID = "overview.reapplyMode"

func (o View) ModeControl() (components.SegmentedControl, string) {
	s := o.Snapshot
	modes := routemode.Control(s, o.Locale)
	issue := corestatus.ControlIssue(s, o.Locale)
	if issue == "" && s.Service.Active {
		if s.Mode.Error != "" {
			// Only the saved segment can be activated until a live mode is observed.
			saved := modes.Selected
			for i, item := range modes.Items {
				if item.ID == saved {
					modes.Items[i].ID = ReapplyModeID
					modes.Selected = ReapplyModeID
				} else {
					modes.Items[i].Disabled = true
				}
			}
		} else if s.APIError != "" {
			issue = layout.Clean(o.Locale.Diagnostic(s.APIError, s.APIDiagnostic))
		}
	}
	modes.Disabled, modes.Plain, modes.Dim = issue != "" || o.Busy || o.StateUnavailable || !s.Installed, o.Monochrome, o.Dim
	modes.Focused, modes.Hovered = o.Focus, o.Hover
	return modes, issue
}

func overviewModeCard(o View, width int) cardBlock {
	tr, s := o.Locale.T, o.Snapshot
	inner := overviewInnerWidth(width)
	action := overviewControlButton{id: "card.proxies", label: tr("dashboard.overview.proxiesAction"), enabled: s.Installed && !o.Busy}
	heading := overviewLabelControl(o, inner, overviewHeading(o, tr("dashboard.overview.route")), action, components.ButtonText)
	bodyHeight := o.overviewPairedBodyHeight(heading)
	panelWith := func(content layout.Block) cardBlock {
		body := layout.Center(content, inner, len(content.Lines))
		return overviewPanel(o, width, heading, body, nil)
	}
	if o.StateUnavailable {
		return panelWith(overviewTextBlock([]string{theme.Render(tr("dashboard.overview.selectionUnavailable"), theme.Muted, theme.Panel, o.Dim)}, inner))
	}
	if !s.Installed {
		return panelWith(overviewTextBlock([]string{theme.Render(tr("dashboard.control.modeAfterInstall"), theme.Muted, theme.Panel, o.Dim)}, inner))
	}
	modes, issue := o.ModeControl()
	content := modes.Layout(inner)
	notice := func(value, color string) layout.Block {
		return overviewTextBlock([]string{theme.Render(value, color, theme.Panel, o.Dim)}, inner)
	}
	if issue != "" {
		if bodyHeight > 0 {
			issue = layout.Crop(issue, inner)
		}
		content.Append(notice(issue, theme.Warning))
	}

	var route layout.Block
	switch {
	case s.Service.Active && s.Mode.Error != "":
		return panelWith(content)
	case routemode.Observed(s) == "":
		if s.ServiceError == "" && !s.Service.Active {
			route = notice(tr("dashboard.groups.startHint"), theme.Muted)
		} else {
			route = notice(tr("dashboard.overview.selectionUnavailable"), theme.Muted)
		}
	case s.Mode.Actual == "direct":
		route = notice(tr("dashboard.overview.modeDirect"), theme.Muted)
	default:
		index, canChoose := o.RouteGroup()
		if index >= 0 {
			route = overviewGroupSelection(o, s.Groups[index], canChoose && !o.Busy, inner, bodyHeight-len(content.Lines))
		} else if s.Mode.Actual == "global" && len(s.Groups) > 0 {
			route = notice(tr("dashboard.overview.selectionUnavailable"), theme.Muted)
		} else {
			route = notice(tr("dashboard.groups.empty"), theme.Muted)
		}
	}
	if bodyHeight == 0 || len(content.Lines)+len(route.Lines) < bodyHeight {
		content.Blank()
	}
	content.Append(route)
	return panelWith(content)
}

// Resolve the same observed group for the card, its picker and its Proxies link.
func (o View) RouteGroup() (index int, canChoose bool) {
	s := o.Snapshot
	if o.StateUnavailable || !s.Installed || !s.Service.Active || s.ServiceError != "" ||
		s.APIError != "" || s.Mode.Error != "" || (s.Mode.Actual != "rule" && s.Mode.Actual != "global") {
		return -1, false
	}
	index = -1
	count := 0
	for i, g := range s.Groups {
		if (g.Name == "GLOBAL") != (s.Mode.Actual == "global") {
			continue
		}
		count++
		if index < 0 || g.Name == o.SelectedGroup {
			index = i
		}
	}
	return index, s.Mode.Actual == "rule" && count > 1
}

// Wrap between hops so each arrow stays with its destination. The card centers
// the resulting rows and their hit regions together.
func overviewGroupSelection(o View, group controller.Group, canChoose bool, width, maxRows int) layout.Block {
	name := layout.Clean(group.Name)
	row := theme.Render(layout.Crop(name, width), theme.Foreground, theme.Panel, o.Dim)
	var block layout.Block
	trailing := ""
	if canChoose {
		// Balance the popup's keyboard-focus gutter on the right of this row.
		gutter := min(components.DropdownGutter, max(0, width-1))
		marker := strings.Repeat(" ", gutter)
		trailing = strings.Repeat(" ", min(gutter, max(0, width-gutter-3)))
		expanded := o.OpenDropdown == RouteGroupID
		focused := o.Focus == RouteGroupID || expanded
		if focused && gutter > 0 {
			marker = "›" + marker[1:]
		}
		arrow := "▾"
		if expanded {
			arrow = "▴"
		}
		labelWidth := width - gutter - len(trailing) - 2
		row = theme.Render(marker, theme.Focus, theme.Panel, o.Dim)
		if labelWidth > 0 {
			label := lipgloss.NewStyle().Bold(focused || o.Hover == RouteGroupID).Render(layout.Crop(name, labelWidth))
			row += theme.Render(label+" ", theme.Foreground, theme.Panel, o.Dim)
		}
		row += theme.Render(arrow, theme.Accent, theme.Panel, o.Dim)
		block.Targets = []layout.Region{{ID: RouteGroupID, W: ansi.StringWidth(row), H: 1}}
		if expanded {
			row += trailing
			block.Lines = []string{row}
			block.Targets[0].W = ansi.StringWidth(row)
			return block
		}
	}

	members, hasEndpoint := overviewRoutePath(o.Snapshot.Groups, group, o.Locale)
	var lastHop string
	for i, member := range members {
		value := member
		color := theme.Foreground
		if i == len(members)-1 {
			if hasEndpoint {
				value = lipgloss.NewStyle().Bold(true).Render(value)
			} else {
				color = theme.Muted
			}
		}
		hop := theme.Render("→ ", theme.Muted, theme.Panel, o.Dim) + theme.Render(value, color, theme.Panel, o.Dim)
		lastHop = hop
		if ansi.StringWidth(row)+1+ansi.StringWidth(hop)+len(trailing) > width {
			block.Lines = append(block.Lines, row+trailing)
			row, trailing = layout.Crop(hop, width), ""
		} else {
			row += " " + hop
		}
	}
	block.Lines = append(block.Lines, row+trailing)
	if maxRows > 0 && len(block.Lines) > maxRows {
		// Preserve the first row (including the complete group trigger) and the
		// observed endpoint. Only intermediate hops are omitted.
		block.Lines = block.Lines[:maxRows]
		block.Lines[maxRows-1] = layout.Crop(theme.Render("… ", theme.Muted, theme.Panel, o.Dim)+lastHop, width)
	}
	return block
}

const RouteGroupID = "overview.routeGroup"

func (o View) RuleGroupDropdown() components.Dropdown {
	index, canChoose := o.RouteGroup()
	if !canChoose {
		return components.Dropdown{}
	}
	d := components.Dropdown{Value: o.Snapshot.Groups[index].Name, CenterPopup: true, ShowCursor: true}
	for _, group := range o.Snapshot.Groups {
		if group.Name != "GLOBAL" {
			d.Items = append(d.Items, components.MenuItem{ID: group.Name, Label: group.Name})
		}
	}
	return d
}
