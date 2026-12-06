package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	textTabGap       = 2
	textTabUnderline = "━"
)

type textTabsVariant uint8

const (
	textTabsMinimal textTabsVariant = iota
	textTabsLine
)

type TextTab struct {
	ID, Label, Count string
	CountWidth       int // Optional count-cell reserve when all tabs fit on one row.
	Disabled         bool
}

// TextTabs presents page-owned selection and keyboard focus. Activating an
// enabled item calls the page without changing either state in the component.
type TextTabs struct {
	Items                      []TextTab
	Selected, Focused, Hovered string
	Variant                    textTabsVariant
	Surface                    string // Optional override for tabs on a dialog surface.
	Inset                      int    // Line variant: horizontal margin.
	Gap                        int    // Space between tab slots, including the next focus marker.
	Dim, Plain, Compact        bool
	OnSelect                   func(string) tea.Cmd
}

func (t TextTabs) item(id string) (TextTab, bool) {
	for _, item := range t.Items {
		if item.ID == id {
			return item, true
		}
	}
	return TextTab{}, false
}

func (t TextTabs) selectTab(id string) tea.Cmd {
	if item, ok := t.item(id); ok && !item.Disabled && t.OnSelect != nil {
		return t.OnSelect(id)
	}
	return nil
}

func (t TextTabs) rowHeight() int {
	if t.Variant == textTabsMinimal && (t.Compact || t.Plain) {
		return 1
	}
	return 2
}

type placedTab struct {
	item                 TextTab
	x, labelWidth, width int
	label, count         string
}

type textTabsRow struct {
	tabs []placedTab
	end  int // Includes any reserved count space after the last item.
}

type textTabsLayout struct {
	width, inset, marker int
	rows                 []textTabsRow
}

// Measure in terminal cells once. The label, count, indicator and pointer
// target all use these placements, including when a group wraps.
func (t TextTabs) measure(width int) textTabsLayout {
	l := textTabsLayout{width: width}
	if width <= 0 || len(t.Items) == 0 {
		return l
	}
	gap := textTabGap
	if t.Variant == textTabsLine {
		l.inset = min(max(0, t.Inset), (width-1)/2)
	}
	start, end := max(0, l.inset-1), width-l.inset
	l.marker = min(1, end-start-1)
	if t.Variant == textTabsLine || t.Gap > 0 {
		gap = max(0, t.Gap-l.marker)
	}

	reserved := gap * (len(t.Items) - 1)
	for _, item := range t.Items {
		reserved += l.marker + ansi.StringWidth(item.Label)
		if item.Count != "" {
			reserved += 1 + max(item.CountWidth, ansi.StringWidth(item.Count))
		}
	}
	reserveCounts := reserved <= end-start
	available := end - start - l.marker
	for _, item := range t.Items {
		label, count := item.Label, ""
		if label == "" {
			continue
		}
		if item.Count != "" {
			// Show a complete count or omit it at extreme widths. A shortened
			// number could be mistaken for the real connection count.
			count = " " + item.Count
			if available-ansi.StringWidth(count) < min(3, ansi.StringWidth(label)) {
				count = ""
			}
		}
		label = cellCrop(label, available-ansi.StringWidth(count))
		labelWidth := ansi.StringWidth(label)
		faceWidth := l.marker + labelWidth + ansi.StringWidth(count)
		slot := faceWidth
		if reserveCounts && count != "" {
			slot += max(0, item.CountWidth-ansi.StringWidth(item.Count))
		}
		x := start
		last := len(l.rows) - 1
		if last < 0 || l.rows[last].end+gap+slot > end {
			l.rows = append(l.rows, textTabsRow{})
		} else {
			x = l.rows[last].end + gap
		}
		row := &l.rows[len(l.rows)-1]
		row.tabs = append(row.tabs, placedTab{item: item, x: x, labelWidth: labelWidth, width: faceWidth, label: label, count: count})
		row.end = x + slot
	}
	return l
}

func (t TextTabs) layout(width int) dashboardBlock { return t.renderLayout(t.measure(width)) }

func (t TextTabs) renderLayout(l textTabsLayout) dashboardBlock {
	height := t.rowHeight()
	var b dashboardBlock
	line := t.Variant == textTabsLine
	surface := t.Surface
	if surface == "" {
		surface = bg
		if line {
			surface = panel
		}
	}
	for _, row := range l.rows {
		y := len(b.lines)
		var labels strings.Builder
		x, markX, markWidth := 0, l.inset, 0
		for _, p := range row.tabs {
			labels.WriteString(strings.Repeat(" ", p.x-x))
			labels.WriteString(t.renderLabel(p, l.marker, surface))
			x = p.x + p.width
			if p.item.ID == t.Selected {
				markX, markWidth = p.x+l.marker, p.labelWidth
			}
			if !p.item.Disabled {
				b.targets = append(b.targets, hitRegion{ID: p.item.ID, X: p.x, Y: y, W: p.width, H: height})
			}
		}
		if line {
			labels.WriteString(strings.Repeat(" ", l.width-x))
			b.lines = append(b.lines, themed(labels.String(), text, surface, t.Dim))
		} else {
			labels.WriteString(strings.Repeat(" ", row.end-x))
			b.lines = append(b.lines, labels.String())
		}
		if height == 2 {
			b.lines = append(b.lines, t.indicator(l, surface, markX, markWidth))
		}
	}
	return b
}

func (t TextTabs) indicator(l textTabsLayout, surface string, x, width int) string {
	stroke := themed(strings.Repeat(textTabUnderline, width), accent, surface, t.Dim)
	if t.Variant == textTabsMinimal {
		return strings.Repeat(" ", x) + stroke
	}
	margin := strings.Repeat(" ", l.inset)
	rail := func(cells int) string {
		return themed(strings.Repeat("─", cells), textTabDivider, surface, t.Dim)
	}
	return themed(margin+rail(x-l.inset)+stroke+rail(l.width-l.inset-x-width)+margin, text, surface, t.Dim)
}

func (t TextTabs) renderLabel(p placedTab, markerWidth int, surface string) string {
	selected := p.item.ID == t.Selected
	ink, marker := muted, " "
	if selected {
		ink = accent
		style := ansi.NewStyle().Bold()
		if t.Variant == textTabsMinimal && t.Compact && !t.Plain {
			style = style.Underline(true)
		}
		p.label = style.Styled(p.label)
		if t.Plain {
			marker = "*"
		}
	}
	if !p.item.Disabled && p.item.ID == t.Hovered && !selected {
		ink = focus
	}
	if !p.item.Disabled && p.item.ID == t.Focused {
		marker = "›"
		if t.Plain && selected {
			marker = "+"
		}
	}
	if markerWidth == 0 {
		marker = ""
	}
	return themed(marker, focus, surface, t.Dim) + themed(p.label, ink, surface, t.Dim) + themed(p.count, muted, surface, t.Dim)
}
