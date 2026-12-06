package tui

import (
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

type Segment struct {
	ID, Label, Count string
	Disabled         bool
}

// SegmentedControl displays one page-owned selection. Moving keyboard focus
// never changes that selection. Each hit region covers the whole segment.
type SegmentedControl struct {
	Items                      []Segment
	Selected, Focused, Hovered string
	Disabled, Plain, Dim       bool
}

func (s SegmentedControl) index(id string) int {
	return slices.IndexFunc(s.Items, func(item Segment) bool { return item.ID == id })
}

func (s SegmentedControl) enabled(id string) bool {
	i := s.index(id)
	return !s.Disabled && i >= 0 && !s.Items[i].Disabled
}

func (s SegmentedControl) nextFocus(step int) string {
	i := s.index(s.Focused)
	if i < 0 || s.Disabled {
		return ""
	}
	for range s.Items {
		i = (i + step + len(s.Items)) % len(s.Items)
		if !s.Items[i].Disabled {
			return s.Items[i].ID
		}
	}
	return ""
}

// Equal segments wrap in reading order. Keep two count cells even on wrapped
// rows so a second digit cannot move a label, a hit region or a nearby input.
func (s SegmentedControl) dimensions(width int) (segmentWidth, perRow int) {
	if width <= 0 || len(s.Items) == 0 {
		return 0, 0
	}
	contentWidth := 0
	for _, item := range s.Items {
		w := ansi.StringWidth(item.Label)
		if item.Count != "" {
			w += 1 + max(2, ansi.StringWidth(item.Count))
		}
		contentWidth = max(contentWidth, w)
	}
	segmentWidth = min(width, contentWidth+2) // focus gutter and trailing padding
	return segmentWidth, width / segmentWidth
}

func (s SegmentedControl) rows(width int) int {
	_, perRow := s.dimensions(width)
	if perRow == 0 {
		return 0
	}
	return (len(s.Items) + perRow - 1) / perRow
}

func (s SegmentedControl) layout(width int) dashboardBlock {
	var b dashboardBlock
	w, perRow := s.dimensions(width)
	if perRow == 0 {
		return b
	}
	for start := 0; start < len(s.Items); start += perRow {
		var row strings.Builder
		for col, item := range s.Items[start:min(start+perRow, len(s.Items))] {
			row.WriteString(s.face(item, w))
			if !s.Disabled && !item.Disabled {
				b.targets = append(b.targets, hitRegion{ID: item.ID, X: col * w, Y: len(b.lines), W: w, H: 1})
			}
		}
		b.lines = append(b.lines, row.String())
	}
	return b
}

func (s SegmentedControl) face(item Segment, width int) string {
	selected := item.ID == s.Selected
	blocked := s.Disabled || item.Disabled
	hovered := item.ID == s.Hovered && !blocked
	ink, surface := muted, filledFieldSurface(hovered, blocked)
	marker := " "
	if selected {
		ink, surface = text, buttonSelectedBackground
		if hovered {
			surface = buttonSelectedHoverBackground
		}
		if s.Plain {
			marker = "*"
		}
	} else if blocked {
		ink = disabled
	}
	if item.ID == s.Focused && !blocked {
		marker = "›"
		if selected && s.Plain {
			marker = "+"
		}
	}

	// At tiny widths give the label space first. A truncated count could be
	// mistaken for a real observation, so only display complete counts.
	inner := max(1, width-2)
	count, countWidth := "", 0
	if item.Count != "" && inner >= min(3, ansi.StringWidth(item.Label))+1+ansi.StringWidth(item.Count) {
		count = " " + item.Count
		countWidth = min(inner-1, max(3, ansi.StringWidth(count)))
	}
	label := cellCrop(item.Label, inner-countWidth)
	left := (inner - countWidth - ansi.StringWidth(label)) / 2
	padding := strings.Repeat(" ", left)
	if width > 1 {
		padding += marker
	}
	right := width - ansi.StringWidth(padding+label+count)
	if selected {
		label = ansi.NewStyle().Bold().Styled(label)
	}
	return themed(padding, focus, surface, s.Dim) + themed(label, ink, surface, s.Dim) +
		themed(count+strings.Repeat(" ", right), muted, surface, s.Dim)
}
