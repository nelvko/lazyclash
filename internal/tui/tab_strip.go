package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type tabLabel struct{ id, label string }

type tabStrip struct {
	items                           []tabLabel
	active, focused, hover, surface string
	dim, allTargets, focusMarker    bool
}

// The underline identifies the open pane even when the keyboard focus is
// elsewhere. Pointer targets share the same cell positions as the labels.
func (t tabStrip) layout(width, inset, gap int) dashboardBlock {
	inner := width - 2*inset
	side := min(1, inset)
	pad := strings.Repeat(" ", side)
	var block dashboardBlock
	x := inset
	for _, item := range t.items {
		label := cellCrop(item.label, inner)
		w := ansi.StringWidth(label)
		if x > inset && x+gap+w > width-inset {
			x = inset
		}
		if x == inset {
			rule := strings.Repeat(" ", inset) + themed(strings.Repeat("─", inner), divider, t.surface, t.dim)
			block.lines = append(block.lines, strings.Repeat(" ", inset-side), rule)
		} else {
			block.lines[len(block.lines)-2] += strings.Repeat(" ", gap-2*side)
			x += gap
		}
		y := len(block.lines) - 2
		ink, leftPad := muted, pad
		if item.id == t.active {
			ink = accent
			mark := themed(strings.Repeat("━", w), accent, t.surface, t.dim)
			block.lines[y+1] = ansi.Cut(block.lines[y+1], 0, x) + mark + ansi.Cut(block.lines[y+1], x+w, width)
		}
		if item.id == t.focused {
			label = lipgloss.NewStyle().Bold(true).Render(label)
			if t.focusMarker && side > 0 {
				leftPad = themed("›", focus, t.surface, t.dim)
			}
		}
		if item.id == t.hover {
			ink = focus
		}
		block.lines[y] += themed(leftPad+label+pad, ink, t.surface, t.dim)
		if w > 0 && (item.id == t.active || t.allTargets) {
			block.targets = append(block.targets, hitRegion{ID: item.id, X: x - side, Y: y, W: w + 2*side, H: 2})
		}
		x += w
	}
	for i, line := range block.lines {
		block.lines[i] = themed(cellPad(line, width), text, t.surface, t.dim)
	}
	return block
}
