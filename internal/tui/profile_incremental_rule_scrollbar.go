package tui

import (
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

// drawIncrementalRuleScrollbar paints the reserved cell after the rule rows.
// lines includes the gaps between rules, but not the search bar or divider.
// top, visible and total count filtered rules, not terminal lines.
func drawIncrementalRuleScrollbar(lines []string, rowWidth, top, visible, total int) {
	if rowWidth < 1 {
		return
	}
	for i, cell := range components.Scrollbar(len(lines), top, visible, total, modalBackground) {
		lines[i] = layout.Pad(lines[i], rowWidth) + cell
	}
}
