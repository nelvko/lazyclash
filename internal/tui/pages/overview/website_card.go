package overview

import (
	"context"
	"errors"
	"fmt"
	"image"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const (
	WebsiteDragPrefix = "website.drag."
	websiteDropPrefix = "website.drop."
)

func WebsiteDragID(site preferences.Website) string {
	return WebsiteDragPrefix + site.URL
}

func overviewWebsiteCard(o View, width int) cardBlock {
	inner := overviewInnerWidth(width)
	visible := o.websites[:min(len(o.websites), WebsiteCapacity(inner))]
	heading := overviewWebsiteHeading(o, inner)
	grid := o.websiteGrid(visible, inner, theme.Panel)
	bodyHeight := max(len(grid.Lines), o.overviewPairedBodyHeight(heading))
	if len(visible) == 0 {
		return overviewEmptyPanel(o, width, heading, grid, bodyHeight)
	}
	var content layout.Block
	if len(visible) <= WebsiteColumns(inner) {
		for range (bodyHeight - len(grid.Lines)) / 2 {
			content.Blank()
		}
	}
	content.Append(grid)
	for len(content.Lines) < bodyHeight {
		content.Blank()
	}
	card := overviewPanel(o, width, heading, content, nil)
	o.paintWebsiteDropArrow(&card.Block, width, theme.Panel)
	return card
}

func (o View) websiteGrid(sites []preferences.Website, inner int, surface string) layout.Block {
	if len(sites) == 0 {
		return overviewTextBlock([]string{theme.Render(o.Locale.T("dashboard.website.empty"), theme.Muted, surface, o.Dim)}, inner)
	}
	var content layout.Block
	if !o.WebsiteProxyAvailable() {
		message := o.Locale.T("dashboard.ip.unavailable")
		if _, state := o.coreStatus(); state == "OFF" {
			message = o.Locale.T("dashboard.website.afterStart")
		}
		for _, line := range strings.Split(layout.Wrap(message, inner), "\n") {
			padding := strings.Repeat(" ", max(0, (inner-ansi.StringWidth(line))/2))
			content.Lines = append(content.Lines, theme.Render(padding+line, theme.Muted, surface, o.Dim))
		}
	}
	cols := WebsiteColumns(inner)
	cellWidth := (inner - 2*(cols-1)) / cols
	for row := range slices.Chunk(sites, cols) {
		if len(content.Lines) > 0 {
			content.Blank()
		}
		var cells []layout.Block
		for _, site := range row {
			cells = append(cells, o.websiteCell(site, cellWidth, surface))
		}
		content.Append(components.Join(2, cells...))
	}
	return content
}

func (o View) paintWebsiteDropArrow(card *layout.Block, width int, surface string) {
	drag := o.websiteDrag
	if drag.direction == "" {
		return
	}
	for _, name := range card.Targets {
		if name.ID == WebsiteDragID(drag.neighbor) {
			if o.WebsiteProxyAvailable() {
				name.H = 2 // Include the result row below the name.
			}
			components.PaintGridDropArrow(card, width, name, websiteDropPrefix+drag.neighbor.URL, drag.direction, surface, o.Dim)
			return
		}
	}
}

func overviewWebsiteHeading(o View, width int) layout.Block {
	title := overviewHeading(o, o.Locale.T("dashboard.website.title"))
	add := overviewControlButton{id: "website.add", label: "＋", enabled: !o.Busy}
	all := overviewControlButton{id: "website.all", label: components.IconTest}
	batchPending := o.WebsiteProxyAvailable() && o.websiteTests.batchPending()
	if batchPending {
		all.label = theme.Render(o.probeFrame(), theme.ProxyNodeEmphasizedBlue, theme.Panel, o.Dim)
	}
	canTestAll := o.websiteTests.canTestAll(o.websites)
	all.enabled = o.WebsiteTestsAvailable() && len(o.websites) > 0 && (canTestAll || o.Focus == all.id)
	// Reserve the overflow action's space even when hidden. Crossing the
	// two-row limit must not move the neighboring cards on compact terminals.
	more := overviewControlButton{id: "website.viewAll", label: o.Locale.T("dashboard.website.viewAll"), enabled: !o.Busy}
	overflow := len(o.websites) > WebsiteCapacity(width)
	moreFace := overviewButton(o, more, components.ButtonIcon)
	iconFace := func(button overviewControlButton) string {
		options := buttonOptions(button.id, o, false, theme.Panel)
		options.Kind, options.Width, options.Disabled = components.ButtonInlineIcon, 3, !button.enabled
		options.TextColor, options.InlineIconHoverColor = theme.Muted, theme.Accent
		options.Busy = button.id == all.id && batchPending
		return components.Button(" "+button.label, options)
	}
	addFace, allFace := iconFace(add), iconFace(all)
	counted := more
	counted.label = fmt.Sprintf("%s %d", more.label, len(o.websites))
	if face := overviewButton(o, counted, components.ButtonIcon); ansi.StringWidth(title+face+addFace+allFace)+2 <= width {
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
	var rows []layout.Block
	for end := len(slots); end > 0; {
		start := end - 1
		face := layout.Crop(slots[start].face, width)
		for start > 0 && ansi.StringWidth(slots[start-1].face+face) <= width {
			start--
			face = slots[start].face + face
		}
		x := width - ansi.StringWidth(face)
		row := layout.Block{Lines: []string{strings.Repeat(" ", x) + face}}
		if start == 0 {
			row = overviewLabelSlot(o, width, title, face, "", true)
		}
		for _, action := range slots[start:end] {
			w := min(width, ansi.StringWidth(action.face))
			if action.control.enabled {
				hit := layout.Region{ID: action.control.id, X: x, Y: len(row.Lines) - 1, W: w, H: 1}
				if hit.ID == add.id {
					hit = hit.WithTooltip("dashboard.website.add")
				}
				if o.Tooltips && hit.ID == all.id && canTestAll {
					hit.Tooltip = layout.Tooltip{Owner: all.id, Text: o.Locale.T("dashboard.website.allTooltip"), OnFocus: true}
				}
				row.Targets = append(row.Targets, hit)
			}
			x += w
		}
		rows = append(rows, row)
		end = start
	}
	var b layout.Block
	for _, row := range slices.Backward(rows) {
		b.Append(row)
	}
	return b
}

func (o View) WebsiteTestsAvailable() bool {
	return !o.Busy && o.WebsiteProxyAvailable()
}

func (o View) WebsiteProxyAvailable() bool {
	return !o.StateUnavailable && ProxyAvailable(o.Snapshot)
}

func (o View) websiteCell(site preferences.Website, width int, background string) layout.Block {
	dragID := WebsiteDragID(site)
	id := WebsiteActionID(site)
	showResult := o.WebsiteProxyAvailable()
	inset := min(2, max(0, (width-1)/2))
	surface, style := background, lipgloss.NewStyle()
	source := o.websiteDrag.source == site
	hovered := !o.websiteDrag.active() && !o.Busy && o.Hover == dragID && len(o.websites) > 1
	marker := ""
	if inset == 2 {
		marker = components.DragGrip(source, hovered, background, o.Dim)
	}
	if !showResult && o.Focus == id && marker == "" && inset > 0 {
		marker = theme.Render(components.IconFocus, theme.Focus, background, o.Dim)
	}
	switch {
	case source:
		surface, style = theme.SelectionBackground, style.Bold(true)
	case o.websiteDrag.neighbor == site:
		surface, style = theme.HoverBackground, style.Underline(true)
	}
	name := layout.Crop(layout.Clean(site.Name), max(1, width-2*inset))
	nameWidth := ansi.StringWidth(name)
	nameStart := (width - nameWidth) / 2
	markerStart := nameStart - inset
	face := strings.Repeat(" ", markerStart) + layout.Pad(marker, inset) + theme.Render(style.Render(name), theme.Foreground, surface, o.Dim)
	b := layout.Block{Lines: []string{layout.Pad(face, width)}}
	if !o.Busy && nameWidth > 0 {
		hit := layout.Region{ID: dragID, X: nameStart, W: nameWidth, H: 1}
		if marker != "" {
			hit.X, hit.W = markerStart, inset+nameWidth
			if hovered {
				hit = hit.WithTooltip("dashboard.website.dragName")
				hit.Tooltip.TextAnchor = image.Rect(0, 0, ansi.StringWidth(marker), 1)
			}
		}
		b.Targets = append(b.Targets, hit)
		if !showResult {
			// Keyboard management follows the name. Mouse presses on it still
			// use the drag region first, and right-click opens the same menu.
			b.Targets = append(b.Targets, layout.Region{ID: id, X: nameStart, W: nameWidth, H: 1})
		}
	}
	if !showResult {
		return b
	}

	status, color := o.websiteTestStatus(site.URL)
	focused := o.Focus == id
	available := o.WebsiteTestsAvailable()
	statusBudget := width - 2*inset
	value := layout.Crop(status, statusBudget)
	if available && o.Hover == id && value == components.IconTest {
		color = theme.Accent
	} else if !available && !focused && !o.websiteTests.rows[site.URL].pending() {
		color = theme.Disabled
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
		focusMarker = strings.Repeat(" ", focusX) + theme.Render(components.IconFocus, theme.Focus, background, o.Dim)
	}
	line := layout.Pad(focusMarker, start) + theme.Render(value, color, background, o.Dim)
	b.Lines = append(b.Lines, theme.Render(layout.Pad(line, width), theme.Foreground, background, o.Dim))
	if !o.Busy && valueWidth > 0 {
		hit := layout.Region{ID: id, X: start, Y: 1, W: valueWidth, H: 1}
		if value == components.IconTest {
			hit = hit.WithTooltip("tooltip.testLatency")
		}
		b.Targets = append(b.Targets, hit)
	}
	return b
}

func (o View) websiteTestStatus(site string) (label, foreground string) {
	tr := o.Locale.T
	row := o.websiteTests.rows[site]
	switch {
	case row.queued:
		return o.probeFrame(), theme.Muted
	case row.pending():
		return o.probeFrame(), theme.ProxyNodeEmphasizedBlue
	case row.result.StatusCode > 0:
		ms := max(1, row.result.Duration.Milliseconds())
		color := theme.Success
		if ms >= 500 {
			color = theme.WebsiteSlowLatency
		}
		return fmt.Sprint(ms), color
	case errors.Is(row.err, context.DeadlineExceeded):
		return tr("dashboard.website.timeout"), theme.Error
	case row.err != nil:
		return tr("dashboard.status.failed"), theme.Error
	default:
		return components.IconTest, theme.Muted
	}
}

func (o View) WebsiteList(width int, surface string) layout.Block {
	b := o.websiteGrid(o.websites, width, surface)
	if o.websiteDrag.direction != "" {
		for i, line := range b.Lines {
			b.Lines[i] = layout.Pad(line, width)
		}
		o.paintWebsiteDropArrow(&b, width, surface)
	}
	return b
}

func (o View) ShowTestAll() bool {
	return o.WebsiteTestsAvailable() && (o.websiteTests.canTestAll(o.websites) || (o.websiteTests.batchPending() && o.Focus == "website.all"))
}
