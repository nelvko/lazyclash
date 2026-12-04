package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

func overviewModeCard(o dashboardOptions, width int) dashboardBlock {
	tr, s := o.Locale.T, o.Snapshot
	inner := overviewInnerWidth(width)
	action := overviewControlButton{id: "card.proxies", label: tr("dashboard.overview.proxiesAction"), enabled: s.Installed && !o.Busy}
	heading := overviewLabelControl(o, inner, overviewHeading(o, tr("dashboard.overview.route")), action, buttonText)
	bodyHeight := o.overviewPairedBodyHeight(heading)
	panelWith := func(content dashboardBlock) dashboardBlock {
		body := centerContentBlock(content, inner, len(content.lines))
		return overviewPanel(o, width, heading, body, nil)
	}
	if o.StateUnavailable {
		return panelWith(overviewTextBlock([]string{themed(tr("dashboard.overview.selectionUnavailable"), muted, panel, o.Dim)}, inner))
	}
	if !s.Installed {
		return panelWith(overviewTextBlock([]string{themed(tr("dashboard.control.modeAfterInstall"), muted, panel, o.Dim)}, inner))
	}
	issue := runtimeControlIssue(s, o.Locale)
	if issue == "" && s.Service.Active {
		if s.Mode.Error != "" {
			issue = clean(o.Locale.Diagnostic(s.Mode.Error, s.Mode.ErrorDiagnostic))
		} else if s.APIError != "" {
			issue = clean(o.Locale.Diagnostic(s.APIError, s.APIDiagnostic))
		}
	}
	known := s.Service.Active && s.ServiceError == "" && s.APIError == "" && s.Mode.Error == "" && mihomo.ValidMode(s.Mode.Actual)
	selectedMode := s.Mode.Desired
	if known {
		selectedMode = s.Mode.Actual
	}
	tabs := TextTabs{
		Items:    routingModeTabItems(o.Locale, issue == "" && !o.Busy),
		Selected: "mode." + selectedMode, Focused: o.Focus, Surface: panel,
		Dim: o.Dim, Plain: o.Monochrome, Compact: o.Height < textTabMinBarHeight,
	}
	var details dashboardBlock
	notice := func(value, color string) dashboardBlock {
		return overviewTextBlock([]string{themed(value, color, panel, o.Dim)}, inner)
	}
	if !known || s.Mode.Desired != s.Mode.Actual {
		saved, actual := tr("dashboard.status.unknown"), tr("dashboard.status.unknown")
		if mihomo.ValidMode(s.Mode.Desired) {
			saved = dashboardModeLabel(s.Mode.Desired, o.Locale)
		}
		if known {
			actual = dashboardModeLabel(s.Mode.Actual, o.Locale)
		}
		savedLine := themed(tr("dashboard.control.savedMode", saved), muted, panel, o.Dim)
		actualLine := themed(tr("dashboard.control.runningMode", actual), warning, panel, o.Dim)
		if bodyHeight > 0 && known {
			// The two observed values describe the drift in a single summary line.
			details.lines = append(details.lines, cellCrop(savedLine+" "+actualLine, inner))
		} else {
			details.append(overviewTextBlock([]string{savedLine}, inner))
			if s.Service.Active {
				details.append(overviewTextBlock([]string{actualLine}, inner))
			}
			if known && mihomo.ValidMode(s.Mode.Desired) {
				details.append(notice(tr("diagnostic.snapshot.modeDrift"), warning))
			}
		}
	}
	if issue != "" {
		if bodyHeight > 0 {
			issue = cellCrop(issue, inner)
		}
		details.append(notice(issue, warning))
	}

	// Leave room for the group and final hop in a paired card, including
	// when a mode or runtime diagnostic is visible.
	if bodyHeight > 0 && bodyHeight-len(details.lines) < tabs.rowHeight()+2 {
		tabs.Compact = true
	}
	content := tabs.layout(inner)
	for y := 0; tabs.rowHeight() == 2 && y+1 < len(content.lines); y += 2 {
		// Center the indicator and its labels at the same horizontal offset.
		content.lines[y+1] = cellPad(content.lines[y+1], ansi.StringWidth(content.lines[y]))
	}
	content.append(details)

	var route dashboardBlock
	switch {
	case !known:
		if s.ServiceError == "" && !s.Service.Active {
			route = notice(tr("dashboard.groups.startHint"), muted)
		} else {
			route = notice(tr("dashboard.overview.selectionUnavailable"), muted)
		}
	case s.Mode.Actual == "direct":
		route = notice(tr("dashboard.overview.modeDirect"), muted)
	default:
		index, canChoose := o.overviewRouteGroup()
		if index >= 0 {
			route = overviewGroupSelection(o, s.Groups[index], canChoose && !o.Busy, inner, bodyHeight-len(content.lines))
		} else if s.Mode.Actual == "global" && len(s.Groups) > 0 {
			route = notice(tr("dashboard.overview.selectionUnavailable"), muted)
		} else {
			route = notice(tr("dashboard.groups.empty"), muted)
		}
	}
	if (tabs.rowHeight() == 1 || len(details.lines) > 0) &&
		(bodyHeight == 0 || len(content.lines)+len(route.lines) < bodyHeight) {
		content.blank()
	}
	content.append(route)
	return panelWith(content)
}

// Resolve the same observed group for the card, its picker and its Proxies link.
func (o dashboardOptions) overviewRouteGroup() (index int, canChoose bool) {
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

func (m *Model) openOverviewProxies() {
	index, _ := m.navigationOptions().overviewRouteGroup()
	if index < 0 || !m.proxiesReady() {
		m.navigate("proxies")
		return
	}
	m.browsePage("proxies")
	m.closeAllProxySearches()
	// A link from Overview starts a fresh visit to this group.
	m.proxies.history = nil
	m.locateProxyGroup(index)
}

// Wrap between hops so each arrow stays with its destination. The card centers
// the resulting rows and their hit regions together.
func overviewGroupSelection(o dashboardOptions, group mihomo.Group, canChoose bool, width, maxRows int) dashboardBlock {
	name := clean(group.Name)
	row := themed(cellCrop(name, width), text, panel, o.Dim)
	var block dashboardBlock
	trailing := ""
	if canChoose {
		// Balance the popup's keyboard-focus gutter on the right of this row.
		gutter := min(dropdownGutter, max(0, width-1))
		marker := strings.Repeat(" ", gutter)
		trailing = strings.Repeat(" ", min(gutter, max(0, width-gutter-3)))
		expanded := o.OpenDropdown == overviewRouteGroupTarget
		focused := o.Focus == overviewRouteGroupTarget || expanded
		if focused && gutter > 0 {
			marker = "›" + marker[1:]
		}
		arrow := "▾"
		if expanded {
			arrow = "▴"
		}
		labelWidth := width - gutter - len(trailing) - 2
		row = themed(marker, focus, panel, o.Dim)
		if labelWidth > 0 {
			label := lipgloss.NewStyle().Underline(focused || o.Hover == overviewRouteGroupTarget).Render(cellCrop(name, labelWidth))
			row += themed(label+" ", text, panel, o.Dim)
		}
		row += themed(arrow, accent, panel, o.Dim)
		block.targets = []hitRegion{{ID: overviewRouteGroupTarget, W: ansi.StringWidth(row), H: 1}}
		if expanded {
			row += trailing
			block.lines = []string{row}
			block.targets[0].W = ansi.StringWidth(row)
			return block
		}
	}

	members, hasEndpoint := overviewRoutePath(o.Snapshot.Groups, group, o.Locale)
	var lastHop string
	for i, member := range members {
		value := member
		color := text
		if i == len(members)-1 {
			if hasEndpoint {
				value = lipgloss.NewStyle().Bold(true).Render(value)
			} else {
				color = muted
			}
		}
		hop := themed("→ ", muted, panel, o.Dim) + themed(value, color, panel, o.Dim)
		lastHop = hop
		if ansi.StringWidth(row)+1+ansi.StringWidth(hop)+len(trailing) > width {
			block.lines = append(block.lines, row+trailing)
			row, trailing = cellCrop(hop, width), ""
		} else {
			row += " " + hop
		}
	}
	block.lines = append(block.lines, row+trailing)
	if maxRows > 0 && len(block.lines) > maxRows {
		// Preserve the first row (including the complete group trigger) and the
		// observed endpoint. Only intermediate hops are omitted.
		block.lines = block.lines[:maxRows]
		block.lines[maxRows-1] = cellCrop(themed("… ", muted, panel, o.Dim)+lastHop, width)
	}
	return block
}
