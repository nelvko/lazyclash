package proxies

import (
	"fmt"
	"image"
	"strconv"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type HeaderColumns struct{ Name, Kind, Count, TestButton int }

func proxyFocusMarker(focused bool) string {
	if focused {
		return components.IconFocus
	}
	return " "
}

func (m *Frame) testProgressLabel(done, total int, canceled bool) string {
	if canceled {
		return m.tr("proxies.test.canceled", done, total)
	}
	return fmt.Sprintf("%s %d/%d", m.tr("proxies.cancel_test"), done, total)
}

func (m *Frame) HeaderColumns() HeaderColumns {
	var cols HeaderColumns
	maxMembers := 0
	for _, g := range m.Snapshot.Groups {
		cols.Name = max(cols.Name, ansi.StringWidth(layout.Clean(g.Name)))
		cols.Kind = max(cols.Kind, ansi.StringWidth(m.GroupTypeLabel(g.Type)))
		maxMembers = max(maxMembers, len(g.All))
	}
	cols.Count = len(strconv.Itoa(maxMembers))
	if !m.Narrow() {
		// Measure once for the directory so idle, running and canceled groups
		// share the same type column, including the button's focus gutter.
		for _, canceled := range []bool{false, true} {
			label := m.testProgressLabel(maxMembers, maxMembers, canceled)
			cols.TestButton = max(cols.TestButton, ansi.StringWidth(components.Button(label, components.ButtonOptions{Kind: components.ButtonText})))
		}
	}
	return cols
}

func (m *Frame) GroupHeader(gi, width int, cols HeaderColumns) layout.Block {
	g := m.Snapshot.Groups[gi]
	id := fmt.Sprintf("group.%d", gi)
	locateID := fmt.Sprintf("%s%d", LocatePrefix, gi)
	testID, sortID := fmt.Sprintf("proxies.test.%d", gi), fmt.Sprintf("proxies.sort.%d", gi)
	expanded := m.ExpandedGroup(g.Name)
	marker := proxyFocusMarker(m.Focus == id && m.Dropdown != id) + " "
	arrow := disclosureIcon(expanded)
	color := theme.Foreground
	if expanded {
		color = theme.Accent
	}
	surface := theme.Background
	if m.Hover == id || m.Hover == locateID || m.Hover == testID || m.Hover == sortID {
		surface = theme.HoverBackground
		if m.Theme == preferences.ThemeDark {
			surface = theme.Raised
		}
	}
	summary, _ := m.GroupSummary(g)
	summary = layout.Clean(summary)
	count := fmt.Sprintf("%*d", cols.Count, len(g.All))
	trailing := "  " + count + "  " + arrow + " "
	arrowX := width - 2
	if width < 32 {
		trailing = " " + count + " " + arrow
		arrowX = width - 1
	}
	// The wide columns depend only on the directory and available width, so
	// opening a group or updating its test progress never shifts its identity.
	kind := m.GroupTypeLabel(g.Type)
	nodeGap := "    "
	nameWidth := min(max(cols.Name, 18), 24, width/5)
	minTitle := 2 + nameWidth + len(nodeGap) + 6
	rightWidth := ansi.StringWidth(trailing)
	actionEnd := width - rightWidth
	wide := !m.Narrow()
	if !wide {
		nodeGap = "  "
		nameWidth = min(max(cols.Name, 6), 24, width/3)
		minTitle = 2 + min(ansi.StringWidth(kind), 16, width/2)
		actionEnd = width
	}
	actionBudget := max(0, actionEnd-minTitle)
	typeX := 0
	const iconFaceWidth = 3
	const iconButtonWidth = iconFaceWidth + 2
	if wide {
		actionColumns := max(iconButtonWidth, cols.TestButton) + 2*iconButtonWidth
		typeWidth := min(cols.Kind, 16)
		actionBudget = min(actionColumns, max(0, actionBudget-typeWidth-4))
		typeX = actionEnd - actionBudget - typeWidth - 2
	}
	sortable := m.Sortable(g)
	sortOrder := m.SortOrder(g.Name)
	locateValue := ""
	sortValue := ""
	testValue := ""
	const sortBudget = 1 // Keep the sort indicator even when the full button cannot fit.
	// Leave room for both trailing buttons and a complete count before using
	// equal-width faces. The compact layout keeps the text and controls usable.
	countWidth := 2*cols.Count + 1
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
	progress := m.Model.Latency.Groups[g.Name]
	testing, showCanceled := progress.Testing, progress.Canceled
	testOptions := m.buttonOptions(testID, surface)
	testOptions.Kind, testOptions.Disabled = components.ButtonInlineIcon, m.Busy || m.Quitting
	if testing || showCanceled || m.groupHasTestAction(g) {
		testValue = layout.Crop(renderIcon(components.IconTest, testOptions), actionBudget-sortBudget)
	}

	// Place the controls to the right using the idle test width. During a test,
	// its label can use extra space to their left without displacing them.
	available := actionBudget - ansi.StringWidth(testValue)
	if m.visibleCurrentMember(g) >= 0 {
		o := m.buttonOptions(locateID, surface)
		o.Kind, o.Disabled = components.ButtonInlineIcon, m.Busy || m.Quitting
		o.Bold = true
		button := renderIcon(IconLocate, o)
		if buttonWidth := ansi.StringWidth(button); available-sortBudget >= buttonWidth {
			locateValue = button
			available -= buttonWidth
		}
	}
	if available > 0 {
		o := m.buttonOptions(sortID, surface)
		o.Kind, o.Disabled = components.ButtonInlineIcon, !sortable || m.Busy || m.Quitting
		o.AlignLeft = !equalButtons
		o.Width = iconFaceWidth
		icon := IconSortDefault
		switch sortOrder {
		case "name":
			icon = IconSortName
		case "delay":
			icon = IconSortDelay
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
		label := m.testProgressLabel(progress.Completed, progress.Total, showCanceled)
		if showCanceled {
			testOptions.TextColor = theme.Muted
		}
		testValue = components.Button(label, testOptions)
		if ansi.StringWidth(testValue) > testBudget {
			count := fmt.Sprintf("%d/%d", progress.Completed, progress.Total)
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
		left := layout.Pad(title, max(0, typeX-2)) + "  " + theme.Render(layout.Crop(kind, min(cols.Kind, 16)), theme.Muted, surface, false)
		b.Lines = []string{layout.Pad(left, leftWidth) + actions + countAndArrow}
	} else {
		b.Lines = []string{layout.Pad(title, width-rightWidth) + countAndArrow, layout.Pad(meta, leftWidth) + actions}
	}
	actionY := m.HeaderPadding()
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
		arrowY := m.HeaderPadding()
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
	if !m.Busy && !m.Quitting {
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

func Selectable(group controller.Group) bool {
	return group.Type == "Selector"
}

// Mihomo's control API and YAML configuration use different names for these types.
func ConfigType(apiType string) string {
	switch apiType {
	case "Selector":
		return "select"
	case "URLTest":
		return "url-test"
	case "Fallback":
		return "fallback"
	case "LoadBalance":
		return "load-balance"
	case "Relay":
		return "relay"
	}
	return ""
}

func (m *Frame) GroupTypeLabel(apiType string) string {
	if name := layout.Clean(apiType); name != "" {
		return name
	}
	return m.tr("proxies.unknown_type")
}
