package tui

import (
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// drawIncrementalRuleScrollbar paints the reserved cell after the rule rows.
// lines includes the gaps between rules, but not the search bar or divider.
// top, visible and total count filtered rules, not terminal lines.
func drawIncrementalRuleScrollbar(lines []string, rowWidth, top, visible, total int) {
	height := len(lines)
	if height == 0 || rowWidth < 1 || visible < 1 || total <= visible {
		return
	}
	thumbHeight := max(1, height*visible/total)
	lastTop := total - visible
	thumbTop := min(max(0, top), lastTop) * (height - thumbHeight) / lastTop
	// The strokes differ even when the terminal strips their colors.
	track := theme.Render("│", theme.Divider, modalBackground, false)
	thumb := theme.Render("┃", theme.Muted, modalBackground, false)
	for i, line := range lines {
		cell := track
		if i >= thumbTop && i < thumbTop+thumbHeight {
			cell = thumb
		}
		lines[i] = layout.Pad(line, rowWidth) + cell
	}
}
