package components

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const TooltipIcon = "ⓘ"

func TooltipLabel(b layout.Tooltip, label, surface string, width int, hover string, dim, interactive bool) layout.Block {
	lines := strings.Split(lipgloss.Wrap(label+" "+TooltipIcon, max(1, width), "/"), "\n")
	last := len(lines) - 1
	iconWidth := ansi.StringWidth(TooltipIcon)
	x := ansi.StringWidth(lines[last]) - iconWidth
	iconColor := theme.Muted
	if hover == b.ID() {
		iconColor = theme.Accent
	}
	for y, line := range lines {
		if y == last {
			line = ansi.Cut(line, 0, x) + theme.Render(TooltipIcon, iconColor, surface, dim)
		}
		lines[y] = theme.Render(line, theme.Foreground, surface, dim)
	}
	block := layout.Block{Lines: lines}
	// Only the screen layout collects pointer targets. Keyboard navigation
	// measures the same labels without adding a stop for the icon.
	if interactive {
		block.Targets = []layout.Region{{ID: b.ID(), Tooltip: b, X: x, Y: last, W: iconWidth, H: 1}}
	}
	return block
}
