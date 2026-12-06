package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

type footerButton struct {
	id, label string
	options   buttonOptions
}

func (m *Model) modalButton(id, label string, kind buttonKind, focusID string) footerButton {
	return modalFooterButton(id, label, buttonOptions{Kind: kind,
		Focused: focusID == id, Hovered: m.hover == id, Plain: m.buttonPlain()})
}

func modalFooterButton(id, label string, options buttonOptions) footerButton {
	options.Surface = modalBackground
	if options.Kind == buttonSecondary {
		options.Kind = buttonModalSecondary
	}
	return footerButton{id, label, options}
}

func (b footerButton) frameWidth() int {
	return ansi.StringWidth(b.options.focusGutter()) + 2 // Face padding on either side of the label.
}

func (b footerButton) width() int {
	return b.frameWidth() + max(ansi.StringWidth(b.label), b.options.Width)
}

func (b footerButton) gapBefore(index int) int {
	if index > 0 && b.options.Compact {
		return 1 // A compact button only reserves the marker itself.
	}
	return 0
}

// Render the supplied reading order as a trailing row or one trailing column.
// Button faces and mouse targets use the same terminal-cell measurements.
func renderFooterButtons(width int, buttons ...footerButton) dashboardBlock {
	var block dashboardBlock
	if width <= 0 || len(buttons) == 0 {
		return block
	}
	groupWidth, longest := 0, 0
	for i, b := range buttons {
		w := b.width()
		groupWidth += b.gapBefore(i) + w
		longest = max(longest, w)
	}
	stacked := groupWidth > width
	if stacked {
		groupWidth = min(longest, width)
	}
	left := width - groupWidth
	x := left
	for i, b := range buttons {
		if i == 0 || stacked {
			x = left
			block.lines = append(block.lines, strings.Repeat(" ", x))
		} else if gap := b.gapBefore(i); gap > 0 {
			block.lines[0] += strings.Repeat(" ", gap)
			x += gap
		}
		if stacked {
			b.options.Width = max(0, groupWidth-b.frameWidth())
			b.label = cellCrop(b.label, b.options.Width)
		}
		value := cellCrop(renderButton(b.label, b.options), width)
		w := ansi.StringWidth(value)
		y := len(block.lines) - 1
		block.lines[y] += value
		if b.id != "" && !b.options.Disabled && !b.options.Busy {
			block.targets = append(block.targets, hitRegion{ID: b.id, X: x, Y: y, W: w, H: 1})
		}
		x += w
	}
	return block
}
