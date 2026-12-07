package tui

import (
	"fmt"
	"image"
	"iter"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
)

const proxyModeHeaderMinWidth = 50

func (m *Model) proxyButton(id, label string, surface string, enabled bool) string {
	o := dashboardButtonOptions(id, m.navigationOptions(), false, surface)
	o.Kind, o.Disabled = buttonText, !enabled || m.busy || m.quitting
	return renderButton(clean(label), o)
}
func (m *Model) proxyModeControl() SegmentedControl {
	modes := routingModeControl(m.snapshot, m.locale)
	modes.Disabled = !m.proxiesReady() || m.snapshot.Mode.Error != "" || m.busy || m.quitting
	modes.Focused, modes.Hovered = m.focus, m.hover
	modes.Dim, modes.Plain = m.dashboardDimmed(), m.monochrome()
	return modes
}

func (m *Model) proxiesToolbar(width int) dashboardBlock {
	if m.width < proxyModeHeaderMinWidth {
		return m.proxyModeControl().layout(width)
	}
	return dashboardBlock{}
}
func (m *Model) proxiesBody(width int) (string, []hitRegion) {
	layout := m.layoutProxiesBody(width)
	body := m.paintProxiesBody(layout, 0, layout.total)
	return strings.Join(body.lines, "\n"), body.targets
}

func (m *Model) layoutProxiesBody(width int) proxyBodyLayout {
	width = max(1, width)
	layout := proxyBodyLayout{width: width, grid: m.proxyGrid(width)}
	var b dashboardBlock
	finish := func() proxyBodyLayout {
		layout.appendBlock(b)
		return layout
	}
	if m.proxySearchVisible() && !m.proxySearchFixed(m.dashboardOptions()) {
		b = m.proxySearchBlock(width)
	}
	add := func(value, color string) {
		b.lines = append(b.lines, strings.Split(wrapText(themed(clean(value), color, bg, false), width), "\n")...)
	}
	button := func(id, label string) {
		v := m.proxyButton(id, label, bg, true)
		b.targets = append(b.targets, hitRegion{ID: id, Y: len(b.lines), W: min(width, ansi.StringWidth(v)), H: 1})
		b.lines = append(b.lines, cellCrop(v, width))
	}
	finishEmpty := func(state emptyStateOptions) proxyBodyLayout {
		height := max(1, dashboardGeometry(m.dashboardOptions()).height-len(b.lines))
		b.append(m.emptyState(width, height, state))
		return finish()
	}
	if !m.proxiesReady() {
		coreState, _ := m.corePageState()
		if coreState == "uninstalled" || coreState == "stopped" {
			return finishEmpty(emptyStateOptions{Title: m.tr("proxies.core_idle")})
		}
		if state, ok := m.coreEmptyState(); ok {
			return finishEmpty(state)
		}
		detail := m.locale.Diagnostic(m.snapshot.APIError, m.snapshot.APIDiagnostic)
		if !m.snapshot.Service.Active {
			detail = m.tr("dashboard.status.unknown")
		}
		return finishEmpty(emptyStateOptions{Title: m.tr("empty.proxies.failed"), Detail: detail, Error: true,
			ActionID: "proxies.retry", ActionLabel: m.tr("empty.retry"), InlineAction: true})
	}
	if m.snapshot.Mode.Error != "" {
		add(m.locale.Diagnostic(m.snapshot.Mode.Error, m.snapshot.Mode.ErrorDiagnostic), warning)
	}
	if actual := observedRoutingMode(m.snapshot); actual == "" || actual != m.snapshot.Mode.Desired {
		saved, running := routingModeLabels(m.snapshot, m.locale)
		add(saved+"  "+running, muted)
	}
	if m.proxiesDirect() {
		return finishEmpty(emptyStateOptions{Title: m.tr("proxies.direct.description")})
	}
	if m.proxyMembersNeedRetry() {
		b.append(m.emptyState(width, 4, emptyStateOptions{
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
	layout.memberGutter = layout.grid.rowGap
	for i, gi := range groups {
		if i > 0 && (spacedDirectory || compactGroups && m.proxyGroupExpanded(m.snapshot.Groups[groups[i-1]].Name)) {
			b.blank()
		}
		g := m.snapshot.Groups[gi]
		header := m.proxyGroupHeader(gi, width, columns)
		b.append(header)
		if m.proxyGroupExpanded(g.Name) {
			if layout.memberGutter > 0 {
				b.blank()
			}
			members := m.proxyMembers(g)
			if len(members) == 0 {
				if len(groups) == 1 {
					return finishEmpty(m.proxyEmptyMembers(gi))
				}
				b.append(m.emptyState(width, 3, m.proxyEmptyMembers(gi)))
			} else {
				layout.appendBlock(b)
				if m.proxiesNarrow() {
					header = dashboardBlock{} // The separate member page has its own fixed title.
				}
				layout.appendGrid(gi, members, header)
				b = dashboardBlock{}
			}
		}
	}
	return finish()
}

type proxyHeaderColumns struct{ name, kind, count, testButton int }

func proxyFocusMarker(focused bool) string {
	if focused {
		return iconFocus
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
		cols.name = max(cols.name, ansi.StringWidth(clean(g.Name)))
		cols.kind = max(cols.kind, ansi.StringWidth(m.proxyGroupTypeLabel(g.Type)))
		maxMembers = max(maxMembers, len(g.All))
	}
	cols.count = len(strconv.Itoa(maxMembers))
	if !m.proxiesNarrow() {
		// Measure once for the directory so idle, running and canceled groups
		// share the same type column, including the button's focus gutter.
		for _, canceled := range []bool{false, true} {
			label := m.proxyTestProgressLabel(maxMembers, maxMembers, canceled)
			cols.testButton = max(cols.testButton, ansi.StringWidth(renderButton(label, buttonOptions{Kind: buttonText})))
		}
	}
	return cols
}

func (m *Model) proxyGroupHeader(gi, width int, cols proxyHeaderColumns) dashboardBlock {
	g := m.snapshot.Groups[gi]
	id := fmt.Sprintf("group.%d", gi)
	locateID := fmt.Sprintf("%s%d", proxyLocatePrefix, gi)
	testID, sortID := fmt.Sprintf("proxies.test.%d", gi), fmt.Sprintf("proxies.sort.%d", gi)
	expanded := m.proxyGroupExpanded(g.Name)
	marker := proxyFocusMarker(m.focus == id && !m.menu.dropdownOpen(id)) + " "
	arrow := disclosureIcon(expanded)
	color := text
	if expanded {
		color = accent
	}
	surface := bg
	if m.hover == id || m.hover == locateID || m.hover == testID || m.hover == sortID {
		surface = hoverBackground
		if m.effectiveTheme() == app.ThemeDark {
			surface = raised
		}
	}
	summary, _ := m.proxyGroupSummary(g)
	summary = clean(summary)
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
	renderIcon := func(label string, options buttonOptions) string {
		options.TextColor, options.InlineIconHoverColor = muted, accent
		if equalButtons {
			options.Width = iconFaceWidth
			if ansi.StringWidth(label) == 2 {
				// A two-cell label has no exact center in a three-cell face.
				label = " " + label
			}
		}
		return renderButton(label, options)
	}
	progress := m.proxies.latency.groups[g.Name]
	testing, showCanceled := progress.testing, progress.canceled
	testOptions := dashboardButtonOptions(testID, m.navigationOptions(), false, surface)
	testOptions.Kind, testOptions.Disabled = buttonInlineIcon, m.busy || m.quitting
	if testing || showCanceled || m.proxyGroupHasTestAction(g) {
		testValue = cellCrop(renderIcon(iconTestAll, testOptions), actionBudget-sortBudget)
	}

	// Place the controls to the right using the idle test width. During a test,
	// its label can use extra space to their left without displacing them.
	available := actionBudget - ansi.StringWidth(testValue)
	if m.visibleCurrentProxyMember(g) >= 0 {
		o := dashboardButtonOptions(locateID, m.navigationOptions(), false, surface)
		o.Kind, o.Disabled = buttonInlineIcon, m.busy || m.quitting
		o.Bold = true
		button := renderIcon(iconLocateProxy, o)
		if buttonWidth := ansi.StringWidth(button); available-sortBudget >= buttonWidth {
			locateValue = button
			available -= buttonWidth
		}
	}
	if available > 0 {
		o := dashboardButtonOptions(sortID, m.navigationOptions(), false, surface)
		o.Kind, o.Disabled = buttonInlineIcon, !sortable || m.busy || m.quitting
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
			color := muted
			if o.Disabled {
				color = disabled
			} else if o.Hovered {
				color = accent
			}
			sortValue = themed(cellPad(icon, width), color, surface, o.Dim)
		}
	}
	locateWidth, sortWidth := ansi.StringWidth(locateValue), ansi.StringWidth(sortValue)
	if testing || showCanceled {
		testBudget := actionBudget - locateWidth - sortWidth
		testOptions.Kind, testOptions.Compact = buttonText, width < 52
		label := m.proxyTestProgressLabel(progress.completed, progress.total, showCanceled)
		if showCanceled {
			testOptions.TextColor = muted
		}
		testValue = renderButton(label, testOptions)
		if ansi.StringWidth(testValue) > testBudget {
			count := fmt.Sprintf("%d/%d", progress.completed, progress.total)
			testValue = renderButton(count, testOptions)
			if buttonWidth := ansi.StringWidth(testValue); buttonWidth > testBudget {
				// Trim the button padding before clipping any of the progress count.
				end := buttonWidth - 1
				testValue = ansi.Cut(testValue, end-max(testBudget, ansi.StringWidth(count)), end)
			}
		}
		testValue = cellCrop(testValue, testBudget)
	}
	testWidth := ansi.StringWidth(testValue)
	actionWidth := locateWidth + sortWidth + testWidth
	leftWidth := max(0, actionEnd-actionWidth)
	name := themed(lipgloss.NewStyle().Bold(true).Render(clean(g.Name)), color, surface, false)
	prefix := themed(marker, focus, surface, false)
	title := prefix + cellPad(name, nameWidth) + nodeGap + summary
	meta := "  " + themed(kind, muted, surface, false)
	actions := testValue + locateValue + sortValue
	countAndArrow := themed(trailing, muted, surface, false)
	var b dashboardBlock
	if wide {
		left := cellPad(title, max(0, typeX-2)) + "  " + themed(cellCrop(kind, min(cols.kind, 16)), muted, surface, false)
		b.lines = []string{cellPad(left, leftWidth) + actions + countAndArrow}
	} else {
		b.lines = []string{cellPad(title, width-rightWidth) + countAndArrow, cellPad(meta, leftWidth) + actions}
	}
	actionY := m.proxyHeaderPadding()
	if actionY > 0 {
		b.lines = append([]string{""}, b.lines...)
		b.blank()
	}
	if !wide {
		actionY++
	}
	for i, line := range b.lines {
		b.lines[i] = themed(cellPad(line, width), text, surface, false)
	}

	// The disclosure belongs to the group row. Only its glyph triggers hover help.
	groupHit := func(x, y, w, h int) hitRegion {
		hit := hitRegion{ID: id, X: x, Y: y, W: w, H: h}
		arrowY := m.proxyHeaderPadding()
		if image.Pt(arrowX, arrowY).In(image.Rect(x, y, x+w, y+h)) {
			key := "navigation.proxies.action.expand"
			if expanded {
				key = "navigation.proxies.action.collapse"
			}
			hit.tip = tooltipBinding{owner: id, text: m.tr(key), textAnchor: image.Rect(arrowX-x, arrowY-y, arrowX-x+1, arrowY-y+1)}
		}
		return hit
	}
	if actionWidth == 0 {
		b.targets = []hitRegion{groupHit(0, 0, width, len(b.lines))}
		return b
	}
	if !m.busy && !m.quitting {
		if testWidth > 0 {
			hit := hitRegion{ID: testID, X: leftWidth, Y: actionY, W: testWidth, H: 1}
			if !testing && !showCanceled {
				hit.tip = tooltipBinding{owner: testID, text: m.tr("proxies.test.tooltip"), onFocus: true}
			}
			b.targets = append(b.targets, hit)
		}
		if locateWidth > 0 {
			hit := hitRegion{ID: locateID, X: leftWidth + testWidth, Y: actionY, W: locateWidth, H: 1}
			hit.tip = tooltipBinding{owner: locateID, text: m.tr("proxies.locate.tooltip"), onFocus: true}
			b.targets = append(b.targets, hit)
		}
		if sortWidth > 0 && sortable {
			hit := hitRegion{ID: sortID, X: leftWidth + locateWidth + testWidth, Y: actionY, W: sortWidth, H: 1}
			hit.tip = tooltipBinding{owner: sortID, text: m.tr("proxies.sort.tooltip", m.tr("proxies.sort."+sortOrder)), onFocus: true}
			b.targets = append(b.targets, hit)
		}
	}
	// Keep the primary group target full-height for keyboard navigation.
	// Disabled actions reserve their cells so a click there cannot fold the group.
	b.targets = append(b.targets, groupHit(0, 0, leftWidth, len(b.lines)))
	for y := range b.lines {
		x := leftWidth
		if y == actionY {
			x += actionWidth
		}
		if x < width {
			b.targets = append(b.targets, groupHit(x, y, width-x, 1))
		}
	}
	return b
}

func (m *Model) proxyGroupBody(gi, width int) dashboardBlock {
	indices := m.proxyMembers(m.snapshot.Groups[gi])
	if len(indices) == 0 {
		return m.emptyState(width, 3, m.proxyEmptyMembers(gi))
	}
	grid := m.proxyGrid(width)
	return m.proxyGroupRows(gi, width, grid, indices, 0, (len(indices)+grid.columns-1)/grid.columns)
}

func (m *Model) proxyGroupRows(gi, width int, grid proxyGridLayout, indices []int, firstRow, endRow int) dashboardBlock {
	b := dashboardBlock{}
	for row := firstRow; row < endRow; row++ {
		first := row * grid.columns
		if row > firstRow && grid.rowGap > 0 {
			b.blank()
		}
		previousPadding := grid.cardPadding
		if row == 0 {
			previousPadding = m.proxyHeaderPadding()
		}
		aboveRows := previousPadding + grid.rowGap + grid.cardPadding
		var cells []dashboardBlock
		for c := 0; c < grid.columns && first+c < len(indices); c++ {
			cells = append(cells, m.proxyNode(gi, indices[first+c], grid.cardWidth))
		}
		rowY := len(b.lines)
		for y := range cells[0].lines {
			line := themed(strings.Repeat(" ", grid.indent), text, bg, false)
			for c, cell := range cells {
				if c > 0 {
					line += themed(strings.Repeat(" ", proxyColumnGap), text, bg, false)
				}
				line += cell.lines[y]
			}
			b.lines = append(b.lines, cellCrop(line, width))
		}
		for c, cell := range cells {
			for _, hit := range cell.targets {
				hit.X += grid.indent + c*(grid.cardWidth+proxyColumnGap)
				hit.Y += rowY
				if !hit.tip.textAnchor.Empty() {
					hit.tip.aboveRows = aboveRows
				}
				b.targets = append(b.targets, hit)
			}
		}
	}
	if len(indices) == 0 {
		b.append(m.emptyState(width, 3, m.proxyEmptyMembers(gi)))
	}
	return b
}
func (m *Model) proxyEmptyDirectory() emptyStateOptions {
	if m.proxySearchQuery() != "" && m.proxyGroupsForMode() > 0 {
		return emptyStateOptions{Title: m.tr("proxies.search_no_match")}
	}
	if m.snapshot.Mode.Actual == "global" && len(m.snapshot.Groups) > 0 {
		return emptyStateOptions{Title: m.tr("proxies.no_groups_for_mode")}
	}
	if m.snapshot.Applied != "" {
		return emptyStateOptions{Title: m.tr("proxies.no_groups")}
	}
	title := m.tr("proxies.no_profiles")
	if hasSavedProfiles(m.snapshot.Profiles) {
		title = m.tr("dashboard.profile.unselected")
	}
	return emptyStateOptions{
		Title: title, ActionID: "proxies.profiles", ActionLabel: m.tr("proxies.open_profiles"),
		Disabled: m.snapshotStale,
	}
}

func (m *Model) proxyEmptyMembers(gi int) emptyStateOptions {
	state := emptyStateOptions{Title: m.tr("proxies.empty_group")}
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
		return "—", muted, false
	}
	sample := m.proxyDelay(group, node)
	switch state := m.proxyNodeTestState(group, node); state {
	case "testing", "queued":
		label, foreground := iconProxyDelayQueued, muted
		if state == "testing" {
			label, foreground = m.latencySpinner.View(), proxyNodeEmphasizedBlue
		}
		if sample.last.Delay > 0 {
			label += " " + strconv.Itoa(sample.last.Delay)
		}
		return label, foreground, true
	}
	r := sample.result
	switch r.State {
	case "success":
		color := success
		if r.Delay >= 150 {
			color = warning
		}
		return strconv.Itoa(r.Delay), color, true
	case "timeout":
		return m.tr("proxies.timeout"), errorColor, false
	case "failed":
		return m.tr("proxies.test_failed"), errorColor, false
	case "error":
		return m.tr("proxies.test_error"), warning, false
	default:
		return iconTestAll, muted, false
	}
}

func proxyNodeForeground(foreground string, emphasized bool) string {
	if emphasized {
		switch foreground {
		case muted:
			return proxyNodeEmphasizedMeta
		case proxyCurrentMember:
			return text
		case accent:
			return proxyNodeEmphasizedBlue
		case errorColor:
			return proxyNodeEmphasizedError
		case success:
			return proxyNodeEmphasizedFast
		case warning:
			return proxyNodeEmphasizedSlow
		}
	}
	return foreground
}

type proxyNodeLayout struct {
	card, delay, reference         hitRegion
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
	layout := proxyNodeLayout{
		card:      hitRegion{ID: fmt.Sprintf("node.%d.%d", gi, ni), W: width, H: proxyCardHeight(padding)},
		nameWidth: contentWidth, metaWidth: contentWidth,
	}
	if contentWidth < 2 {
		return layout
	}

	// Keep room for the name on narrow screens. The actual value takes only
	// the cells it displays, and the summary has its own width budget.
	testable := m.proxyTestable(group.Name, node)
	value, color, alignToIcon := m.proxyDelayLabel(group.Name, node)
	if m.busy && m.proxies.pendingGroup == group.Name && m.proxies.pendingNode == node {
		value, color, alignToIcon = m.tr("proxies.switching"), accent, false
	}
	// The spinner and the final digit share the arrow's column.
	// Their trailing padding belongs to the card's hit region.
	iconWidth := min(ansi.StringWidth(iconTestAll), contentWidth/2)
	layout.value, layout.color = cellCrop(value, contentWidth/2), color
	valueWidth := ansi.StringWidth(layout.value)
	delayWidth := valueWidth
	if alignToIcon {
		delayWidth += iconWidth - 1
	}
	layout.delay = hitRegion{ID: fmt.Sprintf("proxies.delay.%d.%d", gi, ni), X: right - delayWidth, Y: padding, W: valueWidth, H: 1}
	if layout.value == iconTestAll {
		layout.delay = layout.delay.iconHelp("tooltip.testNode")
		layout.delay.tip.owner = layout.card.ID
	}
	layout.nameWidth = contentWidth - delayWidth - gap
	layout.card.W = layout.delay.X

	ready := m.proxiesReady() && !m.busy && !m.quitting
	_, delaySupported := m.backend.(proxyDelayBackend)
	layout.delayEnabled = ready && delaySupported && testable
	if m.canBrowseProxyReference(group.Name, node) {
		arrowWidth := ansi.StringWidth(iconEnterProxyGroup)
		referenceWidth := max(arrowWidth, iconWidth)
		layout.reference = hitRegion{ID: fmt.Sprintf("proxies.reference.%d.%d", gi, ni), X: right - referenceWidth, Y: padding + 1, W: arrowWidth, H: 1}
		layout.reference = layout.reference.iconHelp("tooltip.openGroup")
		layout.metaWidth = contentWidth - referenceWidth - gap
		layout.referenceEnabled = ready
		layout.card.W = min(layout.card.W, layout.reference.X)
	}
	return layout
}

func (m *Model) proxyNode(gi, ni, width int) dashboardBlock {
	g := m.snapshot.Groups[gi]
	node := g.All[ni]
	padding := m.proxyCardPadding()
	layout := m.layoutProxyNode(gi, ni, width, padding)
	id := layout.card.ID
	selected := g.Now == node && g.Type != "LoadBalance" && g.Type != "Relay"
	hovered := m.hover != "" && (m.hover == id || m.hover == layout.reference.ID || m.hover == layout.delay.ID)
	dark := m.effectiveTheme() == app.ThemeDark
	surface := gridCardBackground
	if selected {
		surface = proxyNodeSelectedBackground
	} else if hovered {
		surface = raised
		if !dark {
			surface = buttonHoverBackground
		}
	}
	emphasized := dark && (selected || hovered)
	focused := proxyCardFocus(m.focus) == id
	prefix := proxyFocusMarker(focused)
	rail, railColor, railSurface := " ", accent, surface
	if selected {
		rail = "▌"
		if padding > 0 {
			// Paint the inner half against the card while retaining the plain-text marker.
			railColor, railSurface = bg, accent
		}
	}
	edge := themed(rail, railColor, railSurface, false)
	actionIconColor := func(target hitRegion, enabled bool) string {
		if enabled && m.hover == target.ID {
			return accent
		}
		return muted
	}
	color := proxyNodeForeground(layout.color, emphasized)
	if layout.value == iconTestAll {
		color = actionIconColor(layout.delay, layout.delayEnabled)
		if !hovered && !focused {
			layout.value = strings.Repeat(" ", layout.delay.W)
		}
	}
	name := clean(node)
	if layout.nameWidth > 0 && ansi.StringWidth(name) > layout.nameWidth {
		layout.card.tip = tooltipBinding{
			owner: id, text: name,
			textAnchor: image.Rect(proxyNodeInset, padding, proxyNodeInset+layout.nameWidth, padding+1),
		}
	}
	nameLabel := lipgloss.NewStyle().Bold(true).Render(name)
	line := edge + themed(prefix, focus, surface, false) + themed(cellPad(nameLabel, layout.nameWidth), text, surface, false)
	if layout.delay.W > 0 {
		line += themed(" "+layout.value, color, surface, false)
	}
	metaColor := proxyNodeForeground(muted, emphasized)
	metadata, currentMember := m.proxyNodeMeta(g.Name, node)
	label := clean(metadata)
	if currentMember != "" {
		label += themed(clean(currentMember), proxyNodeForeground(proxyCurrentMember, emphasized), surface, false)
	}
	meta := edge + themed(" "+cellPad(label, layout.metaWidth), metaColor, surface, false)
	if layout.reference.W > 0 {
		arrowColor := actionIconColor(layout.reference, layout.referenceEnabled)
		if layout.referenceEnabled && m.focus == id && m.hover != layout.reference.ID {
			arrowColor = text
		}
		meta += themed(" ", metaColor, surface, false) + themed(iconEnterProxyGroup, arrowColor, surface, false)
	}
	b := dashboardBlock{lines: make([]string, proxyCardHeight(padding))}
	b.lines[padding] = themed(cellPad(line, width), text, surface, false)
	b.lines[padding+1] = themed(cellPad(meta, width), text, surface, false)
	if padding > 0 {
		b.lines[0], b.lines[len(b.lines)-1] = proxyCardEdges(width, surface, selected, m.dashboardDimmed())
	}
	// Keep the primary region first for keyboard navigation. The remaining
	// cells select the card, except for the two inline actions.
	b.targets = append(b.targets, layout.card)
	for y := range b.lines {
		x := layout.card.W
		action, enabled := hitRegion{}, false
		switch y {
		case padding:
			action, enabled = layout.delay, layout.delayEnabled
		case padding + 1:
			action, enabled = layout.reference, layout.referenceEnabled
		}
		if action.W > 0 {
			if action.X > x {
				b.targets = append(b.targets, hitRegion{ID: id, X: x, Y: y, W: action.X - x, H: 1})
			}
			if enabled {
				b.targets = append(b.targets, action)
			}
			x = action.X + action.W
		}
		if x < width {
			b.targets = append(b.targets, hitRegion{ID: id, X: x, Y: y, W: width - x, H: 1})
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
		top = themed("▗", accent, bg, false)
		bottom = themed("▝", accent, bg, false)
		width--
	}
	top += themed(strings.Repeat("▄", width), surface, bg, false)
	bottom += themed(strings.Repeat("▀", width), surface, bg, false)
	return top, bottom
}

// For a padded card, the full-height primary region includes both text rows.
// The other regions for that card only matter for mouse input.
func proxyBodyTextTargets(hits []hitRegion) iter.Seq[hitRegion] {
	return func(yield func(hitRegion) bool) {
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
func proxyVisibleRange(locale i18n.Localizer, hits []hitRegion, scroll, height, width int) string {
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
