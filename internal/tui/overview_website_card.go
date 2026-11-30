package tui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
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
	var content dashboardBlock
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
	if len(sites) == 0 {
		content.append(overviewTextBlock([]string{themed(o.Locale.T("dashboard.website.empty"), muted, surface, o.Dim)}, inner))
	}
	return content
}

// Paint in the existing gap on the incoming side, after wrapping and column
// layout have established the actual name and result positions.
func (o dashboardOptions) paintWebsiteDropArrow(card *dashboardBlock, width int, surface string) {
	drag := o.websiteDrag
	if drag.direction == "" {
		return
	}
	nameID := overviewWebsiteDragID(drag.neighbor)
	var name hitRegion
	for _, hit := range card.targets {
		if hit.ID == nameID {
			name = hit
			break
		}
	}
	if name.W == 0 {
		return
	}
	below := name.Y + 2 // Leave room for the result row.
	mark := drag.direction
	drop := hitRegion{ID: overviewWebsiteDropPrefix + drag.neighbor.URL, Y: name.Y, W: 1, H: 1}
	diagonal := false
	switch mark {
	case "→":
		drop.X, drop.W, mark = name.X-2, 2, "→ "
	case "←":
		drop.X, drop.W, mark = name.X+name.W, 2, " ←"
	case "↓":
		drop.X, drop.Y = name.X+(name.W-1)/2, name.Y-1
	case "↑":
		drop.X, drop.Y = name.X+(name.W-1)/2, below
	case "↙", "↘", "↖", "↗":
		diagonal = true
		drop.Y = name.Y - 1
		if mark == "↖" || mark == "↗" {
			drop.Y = below
		}
		if mark == "↙" || mark == "↖" {
			drop.X = name.X + name.W
		} else {
			drop.X = name.X - 1
		}
	default:
		return
	}
	if drop.X < 0 || drop.X+drop.W > width || drop.Y < 0 || drop.Y >= len(card.lines) {
		return
	}
	line := card.lines[drop.Y]
	card.lines[drop.Y] = ansi.Cut(line, 0, drop.X) + themed(mark, focus, surface, o.Dim) + ansi.Cut(line, drop.X+drop.W, width)
	if drag.direction == "↑" {
		// The result sits at the opposite edge. Keep a path from the name
		// through the blank cell immediately above the arrow while dragging.
		drop.Y--
		drop.H++
	}
	if diagonal {
		// A pointer can approach a corner horizontally or vertically first.
		// Keep the two columns straddling the name edge active up to the arrow.
		drop.X = min(drop.X, name.X+name.W-1)
		drop.W = 2
		top := min(name.Y, drop.Y)
		drop.H, drop.Y = max(name.Y, drop.Y)-top+1, top
	}
	card.targets = append(card.targets, drop)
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
	return !o.StateUnavailable && !o.Busy && overviewProxyAvailable(o.Snapshot)
}

func (o dashboardOptions) websiteCell(site app.Website, width int, background string) dashboardBlock {
	dragID := overviewWebsiteDragID(site)
	inset := min(2, max(0, (width-1)/2))
	surface, style := background, lipgloss.NewStyle()
	marker := ""
	switch {
	case o.websiteDrag.source == site:
		surface, style = selectionBackground, style.Bold(true)
		marker = themed("⠿", accent, background, o.Dim)
	case o.websiteDrag.neighbor == site:
		surface, style = hoverBackground, style.Underline(true)
	case !o.websiteDrag.active() && !o.Busy && o.Hover == dragID && len(o.websites) > 1:
		marker = themed("⠿", muted, background, o.Dim)
	}
	name := cellCrop(clean(site.Name), max(1, width-2*inset))
	face := cellPad(marker, inset) + themed(style.Render(name), text, surface, o.Dim)
	b := dashboardBlock{lines: []string{cellPad(face, width)}}
	if nameWidth := ansi.StringWidth(name); !o.Busy && nameWidth > 0 {
		hit := hitRegion{ID: dragID, X: inset, W: nameWidth, H: 1}
		if marker != "" {
			hit.X, hit.W = 0, inset+nameWidth
		}
		b.targets = append(b.targets, hit)
	}

	id := websiteActionID(site)
	status, color, alignToIcon := o.websiteTestStatus(site.URL)
	focused := o.Focus == id
	if !focused && !o.websiteTestsAvailable() && !o.websiteTests.rows[site.URL].pending() {
		color = disabled
	}
	right := width - inset
	// One-cell indicators and the last digit start where the lightning does.
	if alignToIcon && right-inset >= ansi.StringWidth(iconTestAll) {
		right -= ansi.StringWidth(iconTestAll) - 1
	}
	value := cellCrop(status, max(0, right-inset))
	valueWidth := ansi.StringWidth(value)
	start := right - valueWidth
	focusMarker := ""
	if focused {
		focusMarker = themed(iconFocus, focus, background, o.Dim)
	}
	line := cellPad(focusMarker, start) + themed(value, color, background, o.Dim)
	b.lines = append(b.lines, themed(cellPad(line, width), text, background, o.Dim))
	if !o.Busy && valueWidth > 0 {
		b.targets = append(b.targets, hitRegion{ID: id, X: start, Y: 1, W: valueWidth, H: 1})
	}
	return b
}

func (o dashboardOptions) websiteTestStatus(site string) (label, foreground string, alignToIcon bool) {
	tr := o.Locale.T
	row := o.websiteTests.rows[site]
	switch {
	case o.StateUnavailable || !overviewProxyAvailable(o.Snapshot):
		return tr("dashboard.status.unavailable"), muted, false
	case row.queued:
		return cmp.Or(o.websiteSpinnerFrame, spinner.MiniDot.Frames[0]), muted, true
	case row.pending():
		return cmp.Or(o.websiteSpinnerFrame, spinner.MiniDot.Frames[0]), proxyNodeEmphasizedBlue, true
	case row.result.StatusCode > 0:
		ms := max(1, row.result.Duration.Milliseconds())
		color := success
		if ms >= 500 {
			color = websiteSlowLatency
		}
		return fmt.Sprint(ms), color, true
	case errors.Is(row.err, context.DeadlineExceeded):
		return tr("dashboard.website.timeout"), errorColor, false
	case row.err != nil:
		return tr("dashboard.status.failed"), errorColor, false
	default:
		return iconTestAll, muted, false
	}
}
