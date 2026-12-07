package tui

import (
	"fmt"
	"image"
	"iter"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/internal/routemode"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const proxyModeHeaderMinWidth = 50

func (m *Model) proxyButton(id, label string, surface string, enabled bool) string {
	o := dashboardButtonOptions(id, m.navigationOptions(), false, surface)
	o.Kind, o.Disabled = components.ButtonText, !enabled || m.busy || m.quitting
	return components.Button(layout.Clean(label), o)
}
func (m *Model) proxyModeControl() components.SegmentedControl {
	modes := routemode.Control(m.snapshot, m.locale)
	modes.Disabled = !m.proxiesReady() || m.snapshot.Mode.Error != "" || m.busy || m.quitting
	modes.Focused, modes.Hovered = m.focus, m.hover
	modes.Dim, modes.Plain = m.dashboardDimmed(), m.monochrome()
	return modes
}

func (m *Model) proxiesToolbar(width int) layout.Block {
	if m.width < proxyModeHeaderMinWidth {
		return m.proxyModeControl().Layout(width)
	}
	return layout.Block{}
}
func (m *Model) proxiesBody(width int) (string, []layout.Region) {
	layout := m.layoutProxiesBody(width)
	body := m.paintProxiesBody(layout, 0, layout.total)
	return strings.Join(body.Lines, "\n"), body.Targets
}

func (m *Model) layoutProxiesBody(width int) proxyBodyLayout {
	width = max(1, width)
	body := proxyBodyLayout{width: width, grid: m.proxyGrid(width)}
	var b layout.Block
	finish := func() proxyBodyLayout {
		body.appendBlock(b)
		return body
	}
	if m.proxySearchVisible() && !m.proxySearchFixed(m.dashboardOptions()) {
		b = m.proxySearchBlock(width)
	}
	add := func(value, color string) {
		b.Lines = append(b.Lines, strings.Split(layout.Wrap(theme.Render(layout.Clean(value), color, theme.Background, false), width), "\n")...)
	}
	button := func(id, label string) {
		v := m.proxyButton(id, label, theme.Background, true)
		b.Targets = append(b.Targets, layout.Region{ID: id, Y: len(b.Lines), W: min(width, ansi.StringWidth(v)), H: 1})
		b.Lines = append(b.Lines, layout.Crop(v, width))
	}
	finishEmpty := func(state components.EmptyStateOptions) proxyBodyLayout {
		height := max(1, dashboardGeometry(m.dashboardOptions()).height-len(b.Lines))
		b.Append(m.emptyState(width, height, state))
		return finish()
	}
	if !m.proxiesReady() {
		coreState, _ := m.corePageState()
		if coreState == "uninstalled" || coreState == "stopped" {
			return finishEmpty(components.EmptyStateOptions{Title: m.tr("proxies.core_idle")})
		}
		if state, ok := m.coreEmptyState(); ok {
			return finishEmpty(state)
		}
		detail := m.locale.Diagnostic(m.snapshot.APIError, m.snapshot.APIDiagnostic)
		if !m.snapshot.Service.Active {
			detail = m.tr("dashboard.status.unknown")
		}
		return finishEmpty(components.EmptyStateOptions{Title: m.tr("empty.proxies.failed"), Detail: detail, Error: true,
			ActionID: "proxies.retry", ActionLabel: m.tr("empty.retry"), InlineAction: true})
	}
	if m.snapshot.Mode.Error != "" {
		add(m.locale.Diagnostic(m.snapshot.Mode.Error, m.snapshot.Mode.ErrorDiagnostic), theme.Warning)
	}
	if actual := routemode.Observed(m.snapshot); actual == "" || actual != m.snapshot.Mode.Desired {
		saved, running := routemode.Labels(m.snapshot, m.locale)
		add(saved+"  "+running, theme.Muted)
	}
	if m.proxiesDirect() {
		return finishEmpty(components.EmptyStateOptions{Title: m.tr("proxies.direct.description")})
	}
	if m.proxyMembersNeedRetry() {
		b.Append(m.emptyState(width, 4, components.EmptyStateOptions{
			Title: m.tr("proxies.delay_members_unavailable"), Detail: m.localizeError(m.snapshot.ProxyMembersDiagnostic),
			Error: true, ActionID: "proxies.retry", ActionLabel: m.tr("empty.retry"), InlineAction: true,
		}))
	}
	if len(m.proxies.history) > 0 {
		button("proxies.back", m.tr("proxies.back"))
	} else if m.proxyMemberGroup() != "" {
		button("proxies.directory", m.tr("proxies.directory"))
	}
	groups := m.visibleProxyGroups()
	if len(groups) == 0 {
		return finishEmpty(m.proxyEmptyDirectory())
	}
	compactGroups := m.compactProxyCards()
	spacedDirectory := m.proxiesNarrow() && m.proxies.activeGroup == "" && m.height > proxyCompactMaxHeight
	columns := m.proxyHeaderColumns()
	body.memberGutter = body.grid.rowGap
	for i, gi := range groups {
		if i > 0 && (spacedDirectory || compactGroups && m.proxyGroupExpanded(m.snapshot.Groups[groups[i-1]].Name)) {
			b.Blank()
		}
		g := m.snapshot.Groups[gi]
		header := m.proxyGroupHeader(gi, width, columns)
		b.Append(header)
		if m.proxyGroupExpanded(g.Name) {
			if body.memberGutter > 0 {
				b.Blank()
			}
			members := m.proxyMembers(g)
			if len(members) == 0 {
				if len(groups) == 1 {
					return finishEmpty(m.proxyEmptyMembers(gi))
				}
				b.Append(m.emptyState(width, 3, m.proxyEmptyMembers(gi)))
			} else {
				body.appendBlock(b)
				if m.proxiesNarrow() {
					header = layout.Block{} // The separate member page has its own fixed title.
				}
				body.appendGrid(gi, members, header)
				b = layout.Block{}
			}
		}
	}
	return finish()
}

type proxyHeaderColumns struct{ name, kind, count, testButton int }

func proxyFocusMarker(focused bool) string {
	if focused {
		return components.IconFocus
	}
	return " "
}

func (m *Model) proxyTestProgressLabel(done, total int, canceled bool) string {
	if canceled {
		return m.tr("proxies.test.canceled", done, total)
	}
	return fmt.Sprintf("%s %d/%d", m.tr("proxies.cancel_test"), done, total)
}

func (m *Model) proxyHeaderColumns() proxyHeaderColumns {
	var cols proxyHeaderColumns
	maxMembers := 0
	for _, g := range m.snapshot.Groups {
		cols.name = max(cols.name, ansi.StringWidth(layout.Clean(g.Name)))
		cols.kind = max(cols.kind, ansi.StringWidth(m.proxyGroupTypeLabel(g.Type)))
		maxMembers = max(maxMembers, len(g.All))
	}
	cols.count = len(strconv.Itoa(maxMembers))
	if !m.proxiesNarrow() {
		// Measure once for the directory so idle, running and canceled groups
		// share the same type column, including the button's focus gutter.
		for _, canceled := range []bool{false, true} {
			label := m.proxyTestProgressLabel(maxMembers, maxMembers, canceled)
			cols.testButton = max(cols.testButton, ansi.StringWidth(components.Button(label, components.ButtonOptions{Kind: components.ButtonText})))
		}
	}
	return cols
}

func (m *Model) proxyGroupHeader(gi, width int, cols proxyHeaderColumns) layout.Block {
	g := m.snapshot.Groups[gi]
	id := fmt.Sprintf("group.%d", gi)
	locateID := fmt.Sprintf("%s%d", proxyLocatePrefix, gi)
	testID, sortID := fmt.Sprintf("proxies.test.%d", gi), fmt.Sprintf("proxies.sort.%d", gi)
	expanded := m.proxyGroupExpanded(g.Name)
	marker := proxyFocusMarker(m.focus == id && !m.menu.DropdownOpen(id)) + " "
	arrow := disclosureIcon(expanded)
	color := theme.Foreground
	if expanded {
		color = theme.Accent
	}
	surface := theme.Background
	if m.hover == id || m.hover == locateID || m.hover == testID || m.hover == sortID {
		surface = theme.HoverBackground
		if m.effectiveTheme() == preferences.ThemeDark {
			surface = theme.Raised
		}
	}
	summary, _ := m.proxyGroupSummary(g)
	summary = layout.Clean(summary)
	count := fmt.Sprintf("%*d", cols.count, len(g.All))
	trailing := "  " + count + "  " + arrow + " "
	arrowX := width - 2
	if width < 32 {
		trailing = " " + count + " " + arrow
		arrowX = width - 1
	}
	// The wide columns depend only on the directory and available width, so
	// opening a group or updating its test progress never shifts its identity.
	kind := m.proxyGroupTypeLabel(g.Type)
	nodeGap := "    "
	nameWidth := min(max(cols.name, 18), 24, width/5)
	minTitle := 2 + nameWidth + len(nodeGap) + 6
	rightWidth := ansi.StringWidth(trailing)
	actionEnd := width - rightWidth
	wide := !m.proxiesNarrow()
	if !wide {
		nodeGap = "  "
		nameWidth = min(max(cols.name, 6), 24, width/3)
		minTitle = 2 + min(ansi.StringWidth(kind), 16, width/2)
		actionEnd = width
	}
	actionBudget := max(0, actionEnd-minTitle)
	typeX := 0
	const iconFaceWidth = 3
	const iconButtonWidth = iconFaceWidth + 2
	if wide {
		actionColumns := max(iconButtonWidth, cols.testButton) + 2*iconButtonWidth
		typeWidth := min(cols.kind, 16)
		actionBudget = min(actionColumns, max(0, actionBudget-typeWidth-4))
		typeX = actionEnd - actionBudget - typeWidth - 2
	}
	sortable := m.proxySortable(g)
	sortOrder := m.proxySort(g.Name)
	locateValue := ""
	sortValue := ""
	testValue := ""
	const sortBudget = 1 // Keep the sort indicator even when the full button cannot fit.
	// Leave room for both trailing buttons and a complete count before using
	// equal-width faces. The compact layout keeps the text and controls usable.
	countWidth := 2*cols.count + 1
	equalButtons := actionBudget >= 2*iconButtonWidth+max(iconButtonWidth, countWidth)
	renderIcon := func(label string, options components.ButtonOptions) string {
		options.TextColor, options.InlineIconHoverColor = theme.Muted, theme.Accent
		if equalButtons {
			options.Width = iconFaceWidth
			if ansi.StringWidth(label) == 2 {
				// A two-cell label has no exact center in a three-cell face.
				label = " " + label
			}
		}
		return components.Button(label, options)
	}
	progress := m.proxies.latency.groups[g.Name]
	testing, showCanceled := progress.testing, progress.canceled
	testOptions := dashboardButtonOptions(testID, m.navigationOptions(), false, surface)
	testOptions.Kind, testOptions.Disabled = components.ButtonInlineIcon, m.busy || m.quitting
	if testing || showCanceled || m.proxyGroupHasTestAction(g) {
		testValue = layout.Crop(renderIcon(components.IconTest, testOptions), actionBudget-sortBudget)
	}

	// Place the controls to the right using the idle test width. During a test,
	// its label can use extra space to their left without displacing them.
	available := actionBudget - ansi.StringWidth(testValue)
	if m.visibleCurrentProxyMember(g) >= 0 {
		o := dashboardButtonOptions(locateID, m.navigationOptions(), false, surface)
		o.Kind, o.Disabled = components.ButtonInlineIcon, m.busy || m.quitting
		o.Bold = true
		button := renderIcon(iconLocateProxy, o)
		if buttonWidth := ansi.StringWidth(button); available-sortBudget >= buttonWidth {
			locateValue = button
			available -= buttonWidth
		}
	}
	if available > 0 {
		o := dashboardButtonOptions(sortID, m.navigationOptions(), false, surface)
		o.Kind, o.Disabled = components.ButtonInlineIcon, !sortable || m.busy || m.quitting
		o.AlignLeft = !equalButtons
		o.Width = iconFaceWidth
		icon := iconProxySortDefault
		switch sortOrder {
		case "name":
			icon = iconProxySortName
		case "delay":
			icon = iconProxySortDelay
		}
		sortValue = renderIcon(icon, o)
		if ansi.StringWidth(sortValue) > available {
			width := min(o.Width, available)
			if width < o.Width {
				icon = ansi.Truncate(icon, 1, "")
			}
			color := theme.Muted
			if o.Disabled {
				color = theme.Disabled
			} else if o.Hovered {
				color = theme.Accent
			}
			sortValue = theme.Render(layout.Pad(icon, width), color, surface, o.Dim)
		}
	}
	locateWidth, sortWidth := ansi.StringWidth(locateValue), ansi.StringWidth(sortValue)
	if testing || showCanceled {
		testBudget := actionBudget - locateWidth - sortWidth
		testOptions.Kind, testOptions.Compact = components.ButtonText, width < 52
		label := m.proxyTestProgressLabel(progress.completed, progress.total, showCanceled)
		if showCanceled {
			testOptions.TextColor = theme.Muted
		}
		testValue = components.Button(label, testOptions)
		if ansi.StringWidth(testValue) > testBudget {
			count := fmt.Sprintf("%d/%d", progress.completed, progress.total)
			testValue = components.Button(count, testOptions)
			if buttonWidth := ansi.StringWidth(testValue); buttonWidth > testBudget {
				// Trim the button padding before clipping any of the progress count.
				end := buttonWidth - 1
				testValue = ansi.Cut(testValue, end-max(testBudget, ansi.StringWidth(count)), end)
			}
		}
		testValue = layout.Crop(testValue, testBudget)
	}
	testWidth := ansi.StringWidth(testValue)
	actionWidth := locateWidth + sortWidth + testWidth
	leftWidth := max(0, actionEnd-actionWidth)
	name := theme.Render(lipgloss.NewStyle().Bold(true).Render(layout.Clean(g.Name)), color, surface, false)
	prefix := theme.Render(marker, theme.Focus, surface, false)
	title := prefix + layout.Pad(name, nameWidth) + nodeGap + summary
	meta := "  " + theme.Render(kind, theme.Muted, surface, false)
	actions := testValue + locateValue + sortValue
	countAndArrow := theme.Render(trailing, theme.Muted, surface, false)
	var b layout.Block
	if wide {
		left := layout.Pad(title, max(0, typeX-2)) + "  " + theme.Render(layout.Crop(kind, min(cols.kind, 16)), theme.Muted, surface, false)
		b.Lines = []string{layout.Pad(left, leftWidth) + actions + countAndArrow}
	} else {
		b.Lines = []string{layout.Pad(title, width-rightWidth) + countAndArrow, layout.Pad(meta, leftWidth) + actions}
	}
	actionY := m.proxyHeaderPadding()
	if actionY > 0 {
		b.Lines = append([]string{""}, b.Lines...)
		b.Blank()
	}
	if !wide {
		actionY++
	}
	for i, line := range b.Lines {
		b.Lines[i] = theme.Render(layout.Pad(line, width), theme.Foreground, surface, false)
	}

	// The disclosure belongs to the group row. Only its glyph triggers hover help.
	groupHit := func(x, y, w, h int) layout.Region {
		hit := layout.Region{ID: id, X: x, Y: y, W: w, H: h}
		arrowY := m.proxyHeaderPadding()
		if image.Pt(arrowX, arrowY).In(image.Rect(x, y, x+w, y+h)) {
			key := "navigation.proxies.action.expand"
			if expanded {
				key = "navigation.proxies.action.collapse"
			}
			hit.Tooltip = layout.Tooltip{Owner: id, Text: m.tr(key), TextAnchor: image.Rect(arrowX-x, arrowY-y, arrowX-x+1, arrowY-y+1)}
		}
		return hit
	}
	if actionWidth == 0 {
		b.Targets = []layout.Region{groupHit(0, 0, width, len(b.Lines))}
		return b
	}
	if !m.busy && !m.quitting {
		if testWidth > 0 {
			hit := layout.Region{ID: testID, X: leftWidth, Y: actionY, W: testWidth, H: 1}
			if !testing && !showCanceled {
				hit.Tooltip = layout.Tooltip{Owner: testID, Text: m.tr("proxies.test.tooltip"), OnFocus: true}
			}
			b.Targets = append(b.Targets, hit)
		}
		if locateWidth > 0 {
			hit := layout.Region{ID: locateID, X: leftWidth + testWidth, Y: actionY, W: locateWidth, H: 1}
			hit.Tooltip = layout.Tooltip{Owner: locateID, Text: m.tr("proxies.locate.tooltip"), OnFocus: true}
			b.Targets = append(b.Targets, hit)
		}
		if sortWidth > 0 && sortable {
			hit := layout.Region{ID: sortID, X: leftWidth + locateWidth + testWidth, Y: actionY, W: sortWidth, H: 1}
			hit.Tooltip = layout.Tooltip{Owner: sortID, Text: m.tr("proxies.sort.tooltip", m.tr("proxies.sort."+sortOrder)), OnFocus: true}
			b.Targets = append(b.Targets, hit)
		}
	}
	// Keep the primary group target full-height for keyboard navigation.
	// Disabled actions reserve their cells so a click there cannot fold the group.
	b.Targets = append(b.Targets, groupHit(0, 0, leftWidth, len(b.Lines)))
	for y := range b.Lines {
		x := leftWidth
		if y == actionY {
			x += actionWidth
		}
		if x < width {
			b.Targets = append(b.Targets, groupHit(x, y, width-x, 1))
		}
	}
	return b
}

func (m *Model) proxyGroupBody(gi, width int) layout.Block {
	indices := m.proxyMembers(m.snapshot.Groups[gi])
	if len(indices) == 0 {
		return m.emptyState(width, 3, m.proxyEmptyMembers(gi))
	}
	grid := m.proxyGrid(width)
	return m.proxyGroupRows(gi, width, grid, indices, 0, (len(indices)+grid.columns-1)/grid.columns)
}

func (m *Model) proxyGroupRows(gi, width int, grid proxyGridLayout, indices []int, firstRow, endRow int) layout.Block {
	b := layout.Block{}
	for row := firstRow; row < endRow; row++ {
		first := row * grid.columns
		if row > firstRow && grid.rowGap > 0 {
			b.Blank()
		}
		previousPadding := grid.cardPadding
		if row == 0 {
			previousPadding = m.proxyHeaderPadding()
		}
		aboveRows := previousPadding + grid.rowGap + grid.cardPadding
		var cells []layout.Block
		for c := 0; c < grid.columns && first+c < len(indices); c++ {
			cells = append(cells, m.proxyNode(gi, indices[first+c], grid.cardWidth))
		}
		rowY := len(b.Lines)
		for y := range cells[0].Lines {
			line := theme.Render(strings.Repeat(" ", grid.indent), theme.Foreground, theme.Background, false)
			for c, cell := range cells {
				if c > 0 {
					line += theme.Render(strings.Repeat(" ", proxyColumnGap), theme.Foreground, theme.Background, false)
				}
				line += cell.Lines[y]
			}
			b.Lines = append(b.Lines, layout.Crop(line, width))
		}
		for c, cell := range cells {
			for _, hit := range cell.Targets {
				hit.X += grid.indent + c*(grid.cardWidth+proxyColumnGap)
				hit.Y += rowY
				if !hit.Tooltip.TextAnchor.Empty() {
					hit.Tooltip.AboveRows = aboveRows
				}
				b.Targets = append(b.Targets, hit)
			}
		}
	}
	if len(indices) == 0 {
		b.Append(m.emptyState(width, 3, m.proxyEmptyMembers(gi)))
	}
	return b
}
func (m *Model) proxyEmptyDirectory() components.EmptyStateOptions {
	if m.proxySearchQuery() != "" && m.proxyGroupsForMode() > 0 {
		return components.EmptyStateOptions{Title: m.tr("proxies.search_no_match")}
	}
	if m.snapshot.Mode.Actual == "global" && len(m.snapshot.Groups) > 0 {
		return components.EmptyStateOptions{Title: m.tr("proxies.no_groups_for_mode")}
	}
	if m.snapshot.Applied != "" {
		return components.EmptyStateOptions{Title: m.tr("proxies.no_groups")}
	}
	title := m.tr("proxies.no_profiles")
	if profileview.HasSaved(m.snapshot.Profiles) {
		title = m.tr("dashboard.profile.unselected")
	}
	return components.EmptyStateOptions{
		Title: title, ActionID: "proxies.profiles", ActionLabel: m.tr("proxies.open_profiles"),
		Disabled: m.snapshotStale,
	}
}

func (m *Model) proxyEmptyMembers(gi int) components.EmptyStateOptions {
	state := components.EmptyStateOptions{Title: m.tr("proxies.empty_group")}
	if len(m.snapshot.Groups[gi].All) > 0 && m.proxySearchQuery() != "" {
		state.Title = m.tr("proxies.search_no_match")
		if m.proxySearchGroup() != "" {
			state.Title = m.tr("proxies.search_no_members_match")
		}
	}
	return state
}

// Count the unfiltered directory for the current routing mode. A search cannot
// cause a no-match state when the directory was already empty.
func (m *Model) proxyGroupsForMode() int {
	return len(m.proxyGroups(""))
}

func (m *Model) proxyDelayLabel(group, node string) (label, foreground string, alignToIcon bool) {
	if !m.proxyTestable(group, node) {
		return "—", theme.Muted, false
	}
	sample := m.proxyDelay(group, node)
	switch state := m.proxyNodeTestState(group, node); state {
	case "testing", "queued":
		label, foreground := iconProxyDelayQueued, theme.Muted
		if state == "testing" {
			label, foreground = m.latencySpinner.View(), theme.ProxyNodeEmphasizedBlue
		}
		if sample.last.Delay > 0 {
			label += " " + strconv.Itoa(sample.last.Delay)
		}
		return label, foreground, true
	}
	r := sample.result
	switch r.State {
	case "success":
		color := theme.Success
		if r.Delay >= 150 {
			color = theme.Warning
		}
		return strconv.Itoa(r.Delay), color, true
	case "timeout":
		return m.tr("proxies.timeout"), theme.Error, false
	case "failed":
		return m.tr("proxies.test_failed"), theme.Error, false
	case "error":
		return m.tr("proxies.test_error"), theme.Warning, false
	default:
		return components.IconTest, theme.Muted, false
	}
}

func proxyNodeForeground(foreground string, emphasized bool) string {
	if emphasized {
		switch foreground {
		case theme.Muted:
			return theme.ProxyNodeEmphasizedMeta
		case theme.ProxyCurrentMember:
			return theme.Foreground
		case theme.Accent:
			return theme.ProxyNodeEmphasizedBlue
		case theme.Error:
			return theme.ProxyNodeEmphasizedError
		case theme.Success:
			return theme.ProxyNodeEmphasizedFast
		case theme.Warning:
			return theme.ProxyNodeEmphasizedSlow
		}
	}
	return foreground
}

type proxyNodeLayout struct {
	card, delay, reference         layout.Region
	value, color                   string
	nameWidth, metaWidth           int
	delayEnabled, referenceEnabled bool
}

const proxyNodeInset = 2 // The rail and keyboard focus marker occupy the left inset.

func (m *Model) layoutProxyNode(gi, ni, width, padding int) proxyNodeLayout {
	const gap = 1
	group := m.snapshot.Groups[gi]
	node := group.All[ni]
	rightPad := min(proxyNodeInset, max(0, width-proxyNodeInset))
	right := width - rightPad
	contentWidth := max(0, right-proxyNodeInset)
	nodeLayout := proxyNodeLayout{
		card:      layout.Region{ID: fmt.Sprintf("node.%d.%d", gi, ni), W: width, H: proxyCardHeight(padding)},
		nameWidth: contentWidth, metaWidth: contentWidth,
	}
	if contentWidth < 2 {
		return nodeLayout
	}

	// Keep room for the name on narrow screens. The actual value takes only
	// the cells it displays, and the summary has its own width budget.
	testable := m.proxyTestable(group.Name, node)
	value, color, alignToIcon := m.proxyDelayLabel(group.Name, node)
	if m.busy && m.proxies.pendingGroup == group.Name && m.proxies.pendingNode == node {
		value, color, alignToIcon = m.tr("proxies.switching"), theme.Accent, false
	}
	// The spinner and the final digit share the arrow's column.
	// Their trailing padding belongs to the card's hit region.
	iconWidth := min(ansi.StringWidth(components.IconTest), contentWidth/2)
	nodeLayout.value, nodeLayout.color = layout.Crop(value, contentWidth/2), color
	valueWidth := ansi.StringWidth(nodeLayout.value)
	delayWidth := valueWidth
	if alignToIcon {
		delayWidth += iconWidth - 1
	}
	nodeLayout.delay = layout.Region{ID: fmt.Sprintf("proxies.delay.%d.%d", gi, ni), X: right - delayWidth, Y: padding, W: valueWidth, H: 1}
	if nodeLayout.value == components.IconTest {
		nodeLayout.delay = nodeLayout.delay.WithTooltip("tooltip.testNode")
		nodeLayout.delay.Tooltip.Owner = nodeLayout.card.ID
	}
	nodeLayout.nameWidth = contentWidth - delayWidth - gap
	nodeLayout.card.W = nodeLayout.delay.X

	ready := m.proxiesReady() && !m.busy && !m.quitting
	_, delaySupported := m.backend.(proxyDelayBackend)
	nodeLayout.delayEnabled = ready && delaySupported && testable
	if m.canBrowseProxyReference(group.Name, node) {
		arrowWidth := ansi.StringWidth(iconEnterProxyGroup)
		referenceWidth := max(arrowWidth, iconWidth)
		nodeLayout.reference = layout.Region{ID: fmt.Sprintf("proxies.reference.%d.%d", gi, ni), X: right - referenceWidth, Y: padding + 1, W: arrowWidth, H: 1}
		nodeLayout.reference = nodeLayout.reference.WithTooltip("tooltip.openGroup")
		nodeLayout.metaWidth = contentWidth - referenceWidth - gap
		nodeLayout.referenceEnabled = ready
		nodeLayout.card.W = min(nodeLayout.card.W, nodeLayout.reference.X)
	}
	return nodeLayout
}

func (m *Model) proxyNode(gi, ni, width int) layout.Block {
	g := m.snapshot.Groups[gi]
	node := g.All[ni]
	padding := m.proxyCardPadding()
	nodeLayout := m.layoutProxyNode(gi, ni, width, padding)
	id := nodeLayout.card.ID
	selected := g.Now == node && g.Type != "LoadBalance" && g.Type != "Relay"
	hovered := m.hover != "" && (m.hover == id || m.hover == nodeLayout.reference.ID || m.hover == nodeLayout.delay.ID)
	dark := m.effectiveTheme() == preferences.ThemeDark
	surface := theme.GridCardBackground
	if selected {
		surface = theme.ProxyNodeSelectedBackground
	} else if hovered {
		surface = theme.Raised
		if !dark {
			surface = theme.ButtonHoverBackground
		}
	}
	emphasized := dark && (selected || hovered)
	focused := proxyCardFocus(m.focus) == id
	prefix := proxyFocusMarker(focused)
	rail, railColor, railSurface := " ", theme.Accent, surface
	if selected {
		rail = "▌"
		if padding > 0 {
			// Paint the inner half against the card while retaining the plain-text marker.
			railColor, railSurface = theme.Background, theme.Accent
		}
	}
	edge := theme.Render(rail, railColor, railSurface, false)
	actionIconColor := func(target layout.Region, enabled bool) string {
		if enabled && m.hover == target.ID {
			return theme.Accent
		}
		return theme.Muted
	}
	color := proxyNodeForeground(nodeLayout.color, emphasized)
	if nodeLayout.value == components.IconTest {
		color = actionIconColor(nodeLayout.delay, nodeLayout.delayEnabled)
		if !hovered && !focused {
			nodeLayout.value = strings.Repeat(" ", nodeLayout.delay.W)
		}
	}
	name := layout.Clean(node)
	if nodeLayout.nameWidth > 0 && ansi.StringWidth(name) > nodeLayout.nameWidth {
		nodeLayout.card.Tooltip = layout.Tooltip{
			Owner: id, Text: name,
			TextAnchor: image.Rect(proxyNodeInset, padding, proxyNodeInset+nodeLayout.nameWidth, padding+1),
		}
	}
	nameLabel := lipgloss.NewStyle().Bold(true).Render(name)
	line := edge + theme.Render(prefix, theme.Focus, surface, false) + theme.Render(layout.Pad(nameLabel, nodeLayout.nameWidth), theme.Foreground, surface, false)
	if nodeLayout.delay.W > 0 {
		line += theme.Render(" "+nodeLayout.value, color, surface, false)
	}
	metaColor := proxyNodeForeground(theme.Muted, emphasized)
	metadata, currentMember := m.proxyNodeMeta(g.Name, node)
	label := layout.Clean(metadata)
	if currentMember != "" {
		label += theme.Render(layout.Clean(currentMember), proxyNodeForeground(theme.ProxyCurrentMember, emphasized), surface, false)
	}
	meta := edge + theme.Render(" "+layout.Pad(label, nodeLayout.metaWidth), metaColor, surface, false)
	if nodeLayout.reference.W > 0 {
		arrowColor := actionIconColor(nodeLayout.reference, nodeLayout.referenceEnabled)
		if nodeLayout.referenceEnabled && m.focus == id && m.hover != nodeLayout.reference.ID {
			arrowColor = theme.Foreground
		}
		meta += theme.Render(" ", metaColor, surface, false) + theme.Render(iconEnterProxyGroup, arrowColor, surface, false)
	}
	b := layout.Block{Lines: make([]string, proxyCardHeight(padding))}
	b.Lines[padding] = theme.Render(layout.Pad(line, width), theme.Foreground, surface, false)
	b.Lines[padding+1] = theme.Render(layout.Pad(meta, width), theme.Foreground, surface, false)
	if padding > 0 {
		b.Lines[0], b.Lines[len(b.Lines)-1] = proxyCardEdges(width, surface, selected, m.dashboardDimmed())
	}
	// Keep the primary region first for keyboard navigation. The remaining
	// cells select the card, except for the two inline actions.
	b.Targets = append(b.Targets, nodeLayout.card)
	for y := range b.Lines {
		x := nodeLayout.card.W
		action, enabled := layout.Region{}, false
		switch y {
		case padding:
			action, enabled = nodeLayout.delay, nodeLayout.delayEnabled
		case padding + 1:
			action, enabled = nodeLayout.reference, nodeLayout.referenceEnabled
		}
		if action.W > 0 {
			if action.X > x {
				b.Targets = append(b.Targets, layout.Region{ID: id, X: x, Y: y, W: action.X - x, H: 1})
			}
			if enabled {
				b.Targets = append(b.Targets, action)
			}
			x = action.X + action.W
		}
		if x < width {
			b.Targets = append(b.Targets, layout.Region{ID: id, X: x, Y: y, W: width - x, H: 1})
		}
	}
	return b
}

func proxyCardEdges(width int, surface string, selected, dimmed bool) (top, bottom string) {
	if dimmed {
		// The monochrome backdrop would turn the shaped edges into solid text.
		blank := strings.Repeat(" ", width)
		return blank, blank
	}
	// Mirror the face and its half-width rail around the two text rows.
	if selected && width > 0 {
		top = theme.Render("▗", theme.Accent, theme.Background, false)
		bottom = theme.Render("▝", theme.Accent, theme.Background, false)
		width--
	}
	top += theme.Render(strings.Repeat("▄", width), surface, theme.Background, false)
	bottom += theme.Render(strings.Repeat("▀", width), surface, theme.Background, false)
	return top, bottom
}

// For a padded card, the full-height primary region includes both text rows.
// The other regions for that card only matter for mouse input.
func proxyBodyTextTargets(hits []layout.Region) iter.Seq[layout.Region] {
	return func(yield func(layout.Region) bool) {
		var paddedID string
		for _, hit := range hits {
			if paddedID != "" && hit.ID == paddedID {
				continue
			}
			if strings.HasPrefix(hit.ID, "node.") && hit.H > proxyNodeContentRows {
				paddedID = hit.ID
				hit.Y += (hit.H - proxyNodeContentRows) / 2
				hit.H = proxyNodeContentRows
			}
			if !yield(hit) {
				return
			}
		}
	}
}

// Count unique members in visual order if at least one text row is visible.
// Split hit regions keep each card's inline action independent from selection.
func proxyVisibleRange(locale i18n.Localizer, hits []layout.Region, scroll, height, width int) string {
	if height <= 0 {
		return ""
	}
	seen := make(map[string]int)
	first, last, total, groups := 0, 0, 0, 0
	lastGroup := ""
	for hit := range proxyBodyTextTargets(hits) {
		if !strings.HasPrefix(hit.ID, "node.") {
			continue
		}
		ordinal, exists := seen[hit.ID]
		if !exists {
			group, _, _ := strings.Cut(hit.ID[len("node."):], ".")
			if group != lastGroup {
				groups++
				lastGroup = group
			}
			total++
			ordinal = total
			seen[hit.ID] = ordinal
		}
		if hit.Y < scroll+height && hit.Y+hit.H > scroll {
			if first == 0 || ordinal < first {
				first = ordinal
			}
			last = max(last, ordinal)
		}
	}
	return proxyMemberRange(locale, first, last, total, groups, width)
}

func proxyMemberRange(locale i18n.Localizer, first, last, total, groups, width int) string {
	if first == 0 || first == 1 && last == total {
		return ""
	}
	value := locale.T("proxies.visible_range", first, last, total)
	var label string
	if groups > 1 {
		label = locale.T("proxies.range.expanded", groups, value)
	} else {
		label = locale.T("proxies.range.group", value)
	}
	if ansi.StringWidth(label) <= width {
		return label
	}
	return value
}
