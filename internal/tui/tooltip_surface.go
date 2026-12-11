package tui

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// renderTooltip leaves the anchor exposed so the pointer can stay on it.
// Notifications keep their foreground.
func (m *Model) renderTooltip(content string, anchor, area layout.Region, notifications []notificationOverlay) (string, layout.Region) {
	edge, background := 0, theme.TooltipBackground
	if m.lowColor() {
		edge, background = 1, theme.Raised
	}
	inset := 1 + edge // Always leave one padding cell between the text and either side.
	contentWidth := min(lipgloss.Width(content), 48, area.W-2*inset)
	top, bottom := area.Y, area.Y+area.H
	alignText := !anchor.Tooltip.TextAnchor.Empty()
	if alignText {
		textRect := anchor.TooltipTextRect()
		top = max(top, textRect.Min.Y-anchor.Tooltip.AboveRows)
		anchor = layout.Region{X: textRect.Min.X, Y: textRect.Min.Y, W: textRect.Dx(), H: textRect.Dy()}
	}
	avoidAbove := anchor.Tooltip.AvoidAbove
	anchor, visible := layout.Clip(anchor, area.X, top, area.W, bottom-top)
	if !visible || contentWidth < 1 {
		return m.screen, layout.Region{}
	}

	// Extend the placement bounds, but not the actual pointer/focus hitbox.
	skip := min(avoidAbove, anchor.Y-top)
	anchor.Y -= skip
	anchor.H += skip

	width := contentWidth + 2*inset
	x := anchor.X + anchor.W/2 - width/2
	if alignText {
		x = anchor.X - inset
	}
	x = max(area.X, min(x, area.X+area.W-width))
	anchorBottom := anchor.Y + anchor.H
	for _, card := range notifications {
		r := card.Bounds
		if slices.ContainsFunc(card.Targets, func(hit layout.Region) bool { return hit.ID == anchor.ID }) {
			// Place help for a notification control outside its own card.
			anchor.Y, anchorBottom = r.Y, r.Y+r.H
			continue
		}
		if layout.Overlap(anchor, r) {
			return m.screen, layout.Region{}
		}
		if r.X >= x+width || r.X+r.W <= x {
			continue
		}
		if r.Y < anchor.Y {
			top = max(top, min(anchor.Y, r.Y+r.H))
		}
		if r.Y+r.H > anchorBottom {
			bottom = min(bottom, max(anchorBottom, r.Y))
		}
	}

	lines := strings.Split(lipgloss.Wrap(content, contentWidth, "/"), "\n")
	rowsAbove, rowsBelow := anchor.Y-top-2*edge, bottom-anchorBottom-2*edge
	bodyRows := min(len(lines), rowsBelow)
	y := anchorBottom
	// A name only uses the gap above if the entire tooltip fits there.
	// Other controls may use a partial hint above if even one line won't fit below.
	if len(lines) <= rowsAbove || (!alignText && rowsBelow < 1) {
		bodyRows = min(len(lines), rowsAbove)
		y = anchor.Y - bodyRows - 2*edge
	}
	if bodyRows < 1 {
		return m.screen, layout.Region{}
	}
	bounds := layout.Region{X: x, Y: y, W: width, H: bodyRows + 2*edge}
	surface := components.NewSurface(bounds, m.width, m.height, background, edge != 0)
	for i, line := range lines[:bodyRows] {
		if i == bodyRows-1 && len(lines) > bodyRows {
			line += "…"
		}
		surface.Put(inset, i+edge, layout.Crop(line, contentWidth))
	}
	return surface.Render(m.screen), bounds
}
