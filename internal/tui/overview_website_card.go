package tui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"image"
	"slices"
	"strings"

	"charm.land/bubbles/v2/spinner"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/app"
)

const (
	overviewWebsiteDragPrefix = "website.drag."
	overviewWebsiteDropPrefix = "website.drop."
)

func overviewWebsiteDragID(site app.Website) string { return overviewWebsiteDragPrefix + site.URL }

func overviewWebsiteCard(o dashboardOptions, width int) dashboardBlock {
	inner := overviewInnerWidth(width)
	visible := o.websites[:min(len(o.websites), websiteCapacity(inner))]
	heading := overviewWebsiteHeading(o, inner)
	grid := o.websiteGrid(visible, inner, panel)
	bodyHeight := max(len(grid.lines), o.overviewPairedBodyHeight(heading))
	if len(visible) == 0 {
		return overviewEmptyPanel(o, width, heading, grid, bodyHeight)
	}
	var content dashboardBlock
	if len(visible) <= websiteColumns(inner) {
		for range (bodyHeight - len(grid.lines)) / 2 {
			content.blank()
		}
	}
	content.append(grid)
	for len(content.lines) < bodyHeight {
		content.blank()
	}
	card := overviewPanel(o, width, heading, content, nil)
	o.paintWebsiteDropArrow(&card, width, panel)
	return card
}

func (o dashboardOptions) websiteGrid(sites []app.Website, inner int, surface string) dashboardBlock {
	if len(sites) == 0 {
		return overviewTextBlock([]string{themed(o.Locale.T("dashboard.website.empty"), muted, surface, o.Dim)}, inner)
	}
	var content dashboardBlock
	if !o.websiteProxyAvailable() {
		message := o.Locale.T("dashboard.ip.unavailable")
		if _, state := o.coreStatus(); state == "OFF" {
			message = o.Locale.T("dashboard.website.afterStart")
		}
		for _, line := range strings.Split(wrapText(message, inner), "\n") {
			padding := strings.Repeat(" ", max(0, (inner-ansi.StringWidth(line))/2))
			content.lines = append(content.lines, themed(padding+line, muted, surface, o.Dim))
		}
	}
	cols := websiteColumns(inner)
	cellWidth := (inner - 2*(cols-1)) / cols
	for row := range slices.Chunk(sites, cols) {
		if len(content.lines) > 0 {
			content.blank()
		}
		var cells []dashboardBlock
		for _, site := range row {
			cells = append(cells, o.websiteCell(site, cellWidth, surface))
		}
		content.append(joinDashboardBlocks(2, cells...))
	}
	return content
}

func (o dashboardOptions) paintWebsiteDropArrow(card *dashboardBlock, width int, surface string) {
	drag := o.websiteDrag
	if drag.direction == "" {
		return
	}
	for _, name := range card.targets {
		if name.ID == overviewWebsiteDragID(drag.neighbor) {
			if o.websiteProxyAvailable() {
				name.H = 2 // Include the result row below the name.
			}
			paintGridDropArrow(card, width, name, overviewWebsiteDropPrefix+drag.neighbor.URL, drag.direction, surface, o.Dim)
			return
		}
	}
}

func overviewWebsiteHeading(o dashboardOptions, width int) dashboardBlock {
	title := overviewHeading(o, o.Locale.T("dashboard.website.title"))
	add := overviewControlButton{id: "website.add", label: "＋", enabled: !o.Busy}
	all := overviewControlButton{id: "website.all", label: iconTestAll}
	canTestAll := o.websiteTests.canTestAll(o.websites)
	all.enabled = o.websiteTestsAvailable() && len(o.websites) > 0 && (canTestAll || o.Focus == all.id)
	// Reserve the overflow action's space even when hidden. Crossing the
	// two-row limit must not move the neighboring cards on compact terminals.
	more := overviewControlButton{id: "website.viewAll", label: o.Locale.T("dashboard.website.viewAll"), enabled: !o.Busy}
	overflow := len(o.websites) > websiteCapacity(width)
	moreFace := overviewButton(o, more, buttonIcon)
	iconFace := func(button overviewControlButton) string {
		options := dashboardButtonOptions(button.id, o, false, panel)
		options.Kind, options.Width, options.Disabled = buttonInlineIcon, 3, !button.enabled
		options.TextColor, options.InlineIconHoverColor = muted, accent
		return renderButton(" "+button.label, options)
	}
	addFace, allFace := iconFace(add), iconFace(all)
	counted := more
	counted.label = fmt.Sprintf("%s %d", more.label, len(o.websites))
	if face := overviewButton(o, counted, buttonIcon); ansi.StringWidth(title+face+addFace+allFace)+2 <= width {
		moreFace = face
	}
	if !overflow {
		moreFace = strings.Repeat(" ", ansi.StringWidth(moreFace))
		more.enabled = false
	}

	// Group actions from the right so Add and Test all stay adjacent when wrapping.
	type slot struct {
		control overviewControlButton
		face    string
	}
	slots := []slot{{more, moreFace}, {add, addFace}, {all, allFace}}
	var rows []dashboardBlock
	for end := len(slots); end > 0; {
		start := end - 1
		face := cellCrop(slots[start].face, width)
		for start > 0 && ansi.StringWidth(slots[start-1].face+face) <= width {
			start--
			face = slots[start].face + face
		}
		x := width - ansi.StringWidth(face)
		row := dashboardBlock{lines: []string{strings.Repeat(" ", x) + face}}
		if start == 0 {
			row = overviewLabelSlot(o, width, title, face, "", true)
		}
		for _, action := range slots[start:end] {
			w := min(width, ansi.StringWidth(action.face))
			if action.control.enabled {
				hit := hitRegion{ID: action.control.id, X: x, Y: len(row.lines) - 1, W: w, H: 1}
				if hit.ID == add.id {
					hit = hit.iconHelp("dashboard.website.add")
				}
				if o.tooltips != nil && hit.ID == all.id && canTestAll {
					hit.tip = tooltipBinding{owner: all.id, text: o.Locale.T("dashboard.website.allTooltip"), onFocus: true}
				}
				row.targets = append(row.targets, hit)
			}
			x += w
		}
		rows = append(rows, row)
		end = start
	}
	var b dashboardBlock
	for _, row := range slices.Backward(rows) {
		b.append(row)
	}
	return b
}

func (o dashboardOptions) websiteTestsAvailable() bool {
	return !o.Busy && o.websiteProxyAvailable()
}

func (o dashboardOptions) websiteProxyAvailable() bool {
	return !o.StateUnavailable && overviewProxyAvailable(o.Snapshot)
}

func (o dashboardOptions) websiteCell(site app.Website, width int, background string) dashboardBlock {
	dragID := overviewWebsiteDragID(site)
	id := websiteActionID(site)
	showResult := o.websiteProxyAvailable()
	inset := min(2, max(0, (width-1)/2))
	surface, style := background, lipgloss.NewStyle()
	source := o.websiteDrag.source == site
	hovered := !o.websiteDrag.active() && !o.Busy && o.Hover == dragID && len(o.websites) > 1
	marker := ""
	if inset == 2 {
		marker = dragGrip(source, hovered, background, o.Dim)
	}
	if !showResult && o.Focus == id && marker == "" && inset > 0 {
		marker = themed(iconFocus, focus, background, o.Dim)
	}
	switch {
	case source:
		surface, style = selectionBackground, style.Bold(true)
	case o.websiteDrag.neighbor == site:
		surface, style = hoverBackground, style.Underline(true)
	}
	name := cellCrop(clean(site.Name), max(1, width-2*inset))
	nameWidth := ansi.StringWidth(name)
	nameStart := (width - nameWidth) / 2
	markerStart := nameStart - inset
	face := strings.Repeat(" ", markerStart) + cellPad(marker, inset) + themed(style.Render(name), text, surface, o.Dim)
	b := dashboardBlock{lines: []string{cellPad(face, width)}}
	if !o.Busy && nameWidth > 0 {
		hit := hitRegion{ID: dragID, X: nameStart, W: nameWidth, H: 1}
		if marker != "" {
			hit.X, hit.W = markerStart, inset+nameWidth
			if hovered {
				hit = hit.iconHelp("dashboard.website.dragName")
				hit.tip.textAnchor = image.Rect(0, 0, ansi.StringWidth(marker), 1)
			}
		}
		b.targets = append(b.targets, hit)
		if !showResult {
			// Keyboard management follows the name. Mouse presses on it still
			// use the drag region first, and right-click opens the same menu.
			b.targets = append(b.targets, hitRegion{ID: id, X: nameStart, W: nameWidth, H: 1})
		}
	}
	if !showResult {
		return b
	}

	status, color := o.websiteTestStatus(site.URL)
	focused := o.Focus == id
	available := o.websiteTestsAvailable()
	statusBudget := width - 2*inset
	value := cellCrop(status, statusBudget)
	if available && o.Hover == id && value == iconTestAll {
		color = accent
	} else if !available && !focused && !o.websiteTests.rows[site.URL].pending() {
		color = disabled
	}
	valueWidth := ansi.StringWidth(value)
	start := (width - valueWidth) / 2
	focusMarker := ""
	if focused && start > 0 {
		// Reserve room for the localized statuses and four-digit probe times.
		tr := o.Locale.T
		statusWidth := min(statusBudget, max(4,
			ansi.StringWidth(tr("dashboard.website.timeout")),
			ansi.StringWidth(tr("dashboard.status.failed")),
			ansi.StringWidth(tr("dashboard.status.unavailable"))))
		focusX := max(0, min(start, (width-statusWidth)/2)-1)
		focusMarker = strings.Repeat(" ", focusX) + themed(iconFocus, focus, background, o.Dim)
	}
	line := cellPad(focusMarker, start) + themed(value, color, background, o.Dim)
	b.lines = append(b.lines, themed(cellPad(line, width), text, background, o.Dim))
	if !o.Busy && valueWidth > 0 {
		hit := hitRegion{ID: id, X: start, Y: 1, W: valueWidth, H: 1}
		if value == iconTestAll {
			hit = hit.iconHelp("tooltip.testSite")
		}
		b.targets = append(b.targets, hit)
	}
	return b
}

func (o dashboardOptions) websiteTestStatus(site string) (label, foreground string) {
	tr := o.Locale.T
	row := o.websiteTests.rows[site]
	switch {
	case row.queued:
		return cmp.Or(o.websiteSpinnerFrame, spinner.MiniDot.Frames[0]), muted
	case row.pending():
		return cmp.Or(o.websiteSpinnerFrame, spinner.MiniDot.Frames[0]), proxyNodeEmphasizedBlue
	case row.result.StatusCode > 0:
		ms := max(1, row.result.Duration.Milliseconds())
		color := success
		if ms >= 500 {
			color = websiteSlowLatency
		}
		return fmt.Sprint(ms), color
	case errors.Is(row.err, context.DeadlineExceeded):
		return tr("dashboard.website.timeout"), errorColor
	case row.err != nil:
		return tr("dashboard.status.failed"), errorColor
	default:
		return iconTestAll, muted
	}
}
