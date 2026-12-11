package components

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// Select is a single-choice field. Its trigger and popup use the same
// options, value and cell widths. Menu owns the transient navigation.
type Select struct {
	Items           []MenuItem
	Value           string
	Placeholder     string
	CenterPopup     bool
	ShowCursor      bool
	FieldFace       bool // Paint the entire field column and anchor its menu to the painted edge.
	MatchFieldWidth bool // Keep the popup within the field column, wrapping long labels in the detail area.
}

const SelectGutter = 2

// Marked dropdowns use a visible boundary around the option list. Internal
// separators stay subtle so they don't compete with the pending choice.
func SelectFrameColor(markFocus bool) string {
	if markFocus {
		return theme.Border
	}
	return theme.Divider
}

func (d Select) Label() string {
	for _, item := range d.Items {
		if item.ID == d.Value {
			return layout.Clean(item.Label)
		}
	}
	if d.Placeholder != "" {
		return layout.Clean(d.Placeholder)
	}
	return layout.Clean(d.Value)
}

// The regular face reserves one cell on each side, a gap and the chevron.
// The external keyboard-focus gutter and the popup size are separate.
func (d Select) Width() int {
	longest := d.longestLabelWidth()
	if d.FieldFace {
		return min(48, d.popupWidth(longest))
	}
	return min(48, longest+4)
}

func (d Select) popupWidth(w int) int {
	if d.ShowCursor {
		w++ // A space separates the visible cursor from the option label.
	}
	return w + 6
}

func (d Select) longestLabelWidth() int {
	w := ansi.StringWidth(layout.Clean(d.Placeholder))
	found := false
	for _, item := range d.Items {
		w = max(w, ansi.StringWidth(item.Text()))
		found = found || item.ID == d.Value
	}
	if !found && d.Placeholder == "" {
		w = max(w, ansi.StringWidth(layout.Clean(d.Value)))
	}
	return w
}

func (d Select) Render(id string, o ButtonOptions, expanded bool, width int) (string, layout.Region) {
	ideal := d.Width()
	arrow := "▾"
	if expanded {
		arrow = "▴"
		o.Focused, o.Hovered = false, false
	}
	if d.FieldFace {
		if width <= 0 {
			width = ideal
		}
		face := d.renderField(o, arrow, width)
		if o.Disabled || o.Busy {
			return face, layout.Region{}
		}
		return face, layout.Region{ID: id, W: width, H: 1}
	}
	total := ideal + SelectGutter
	if width > 0 {
		total = min(width, total)
	}
	o.Kind, o.Compact, o.Width = ButtonSecondary, false, 0
	faceWidth := total - SelectGutter
	var value string
	if faceWidth < 3 {
		// Even a single visible cell should still advertise the selector.
		value = theme.Render(layout.Pad(arrow, total), theme.Foreground, o.Surface, o.Dim)
	} else if faceWidth == 3 {
		value = Button(arrow, o)
	} else {
		value = Button(layout.Pad(d.Label(), faceWidth-4)+" "+arrow, o)
	}
	hit := layout.Region{}
	if !o.Disabled && !o.Busy {
		hit = layout.Region{ID: id, W: ansi.StringWidth(value), H: 1}
	}
	return value, hit
}

func (d Select) renderField(o ButtonOptions, arrow string, width int) string {
	inactive := o.Disabled || o.Busy
	surface := theme.FilledFieldSurface(o.Hovered, inactive)
	if o.Surface != "" && !o.Hovered && !inactive {
		surface = o.Surface
	}
	ink := theme.Foreground
	left, right := " ", " "
	if o.Plain && !inactive {
		left, right = "[", "]"
	}
	if inactive {
		ink = theme.Disabled
	} else if o.Focused {
		left = theme.Render("›", theme.Focus, surface, false)
	}
	line := arrow
	if width >= 4 {
		inset := 1
		if d.FieldFace && width >= 8 {
			// Align with the popup frame and its reserved cursor column when
			// there is room; a narrow field keeps as much of its value as it can.
			inset = 1 + d.optionLeading(width-2)
		}
		line = left + strings.Repeat(" ", inset-1) + layout.Pad(d.Label(), width-inset-3) + " " + arrow + right
	} else if width == 3 {
		line = left + arrow + right
	} else if width == 2 {
		line = left + arrow
	}
	return theme.Render(line, ink, surface, o.Dim)
}

func (d Select) Show(menu *Menu, anchor layout.Region) {
	*menu = Menu{open: len(d.Items) > 0, selected: -1}
	d.Sync(menu)
	menu.SetAnchor(anchor)
	for i, item := range menu.items {
		if item.Checked && item.DisabledReason == "" {
			menu.selected = i
			break
		}
	}
}

// Refresh the checked value without moving a user browsing another option.
func (d Select) Sync(menu *Menu) {
	menu.SetItems(d.Items)
	menu.selector = &d
	for i := range menu.items {
		menu.items[i].Checked = menu.items[i].ID == d.Value
	}
}

func (m Menu) SelectOpen(id string) bool {
	return m.open && m.selector != nil && m.anchor.ID == id
}

func (d Select) popupGeometry(anchor layout.Region, screenWidth int) (x, width, longest int) {
	longest = d.longestLabelWidth()
	width = min(screenWidth, d.popupWidth(longest))
	if d.MatchFieldWidth && anchor.W > 0 {
		width = min(screenWidth, anchor.W)
	}
	// Match the regular trigger's label column. The framed popup is a cell
	// wider than its face on each side at natural widths without a cursor gap.
	x = anchor.X
	if !d.FieldFace {
		inset := SelectGutter - d.optionLeading(width-2)
		x += min(inset, max(0, anchor.W-1))
	}
	if d.CenterPopup {
		x = (2*anchor.X + anchor.W - width) / 2
	} else if anchor.SelectRight && (d.FieldFace || width != anchor.W) {
		// A wider popup on the trailing edge grows to the left rather than
		// running over the edge of a settings card.
		x = anchor.X + anchor.W - width
	}
	return max(0, min(x, screenWidth-width)), width, longest
}

// Long values have a separate reading area. The option list keeps one physical
// row per item, so hovering a long value never inserts rows under the pointer.
type selectDetail struct {
	id                string
	offset, maxOffset int
	y                 int
	lines             []string
	inline, divider   bool
}

func (p *selectDetail) scroll(delta int) {
	p.offset = max(0, min(p.maxOffset, p.offset+delta))
}

func (p *selectDetail) contains(y int) bool {
	return y >= p.y && y < p.y+len(p.lines)
}

func (d Select) optionLeading(inner int) int {
	if d.ShowCursor && inner >= 4 {
		return 2 // Cursor and a separating space.
	}
	return 1
}

func (d Select) labelColumns(inner int) int {
	trailing := 1
	if inner >= 8 {
		trailing = 3
	}
	return max(0, inner-d.optionLeading(inner)-trailing)
}

// Cap the reserved reading area to about half the menu when there are many
// choices. A short option needs no reading area, but keeps its list position.
func (m *Menu) layoutDetail(inner, height, longest int) int {
	listRows := min(len(m.items), height)
	if m.selector == nil || longest <= m.selector.labelColumns(inner) || m.selected < 0 {
		m.detail = selectDetail{}
		return listRows
	}
	width := max(1, inner)
	longestLines := (longest + width - 1) / width
	listRows = min(listRows, max(1, height/2, height-longestLines-1))
	item := m.items[m.selected]
	label := item.Text()
	if ansi.StringWidth(label) <= m.selector.labelColumns(inner) {
		m.detail = selectDetail{}
		return listRows
	}
	if m.detail.id != item.ID {
		m.detail = selectDetail{id: item.ID}
	}
	m.detail.inline = listRows == height
	if m.detail.inline && m.selector.labelColumns(inner) >= 2 {
		width = m.selector.labelColumns(inner)
	}
	lines := strings.Split(ansi.Wrap(label, width, ""), "\n")
	// With one usable row, page through the full name in the selected row.
	room := max(1, height-listRows)
	m.detail.divider = room > 1
	if m.detail.divider {
		room--
	}
	visible := min(len(lines), room)
	m.detail.maxOffset = len(lines) - visible
	m.detail.scroll(0)
	m.detail.lines = lines[m.detail.offset : m.detail.offset+visible]
	return listRows
}

// The list stays on the anchor side of the separator when the popup flips above.
func (p selectDetail) block(inner int, above bool) []string {
	if p.inline || len(p.lines) == 0 {
		return nil
	}
	var rows []string
	separator := ""
	if p.divider {
		const hint = " PgUp/PgDn "
		ruleWidth := inner
		if p.maxOffset > 0 && inner >= len(hint) {
			separator = theme.Render(hint, theme.Muted, theme.Raised, false)
			ruleWidth -= len(hint)
		}
		separator += theme.Render(strings.Repeat("─", ruleWidth), theme.Divider, theme.Raised, false)
		if !above {
			rows = append(rows, separator)
		}
	}
	for _, line := range p.lines {
		rows = append(rows, theme.Render(layout.Pad(line, inner), theme.Foreground, theme.Raised, false))
	}
	if above && p.divider {
		rows = append(rows, separator)
	}
	return rows
}

// Wrapped options share one highlight, with cursor and checkmark on their first line.
func (d Select) OptionRow(item MenuItem, width int, active, showCursor bool, line int) string {
	foreground, background := theme.Foreground, theme.Raised
	cursor := " "
	if item.DisabledReason != "" {
		foreground = theme.Disabled
	} else if active {
		background = theme.SelectionBackground
		if line == 0 && (d.ShowCursor || showCursor) {
			cursor = theme.Render("›", theme.Focus, background, false)
		}
	}
	check := " "
	if item.Checked && line == 0 {
		check = "✓"
	}
	// Drop optional padding first when the terminal cannot fit a framed row.
	gap := strings.Repeat(" ", d.optionLeading(width)-1)
	var row string
	switch {
	case width >= 8:
		row = cursor + gap + layout.Pad(item.Text(), d.labelColumns(width)) + " " + check + " "
	case width >= 2:
		row = cursor + gap + layout.Pad(item.Text(), d.labelColumns(width)) + check
	case active && (d.ShowCursor || showCursor):
		row = cursor
	case item.Checked:
		row = check
	default:
		row = layout.Pad(item.Text(), width)
	}
	return theme.Render(row, foreground, background, false)
}
