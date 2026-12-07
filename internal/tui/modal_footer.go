package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

type footerButton struct {
	id, label string
	options   components.ButtonOptions
}

func (m *Model) modalButton(id, label string, kind components.ButtonKind, focusID string) footerButton {
	return modalFooterButton(id, label, components.ButtonOptions{Kind: kind,
		Focused: focusID == id, Hovered: m.hover == id, Plain: m.buttonPlain()})
}

func modalFooterButton(id, label string, options components.ButtonOptions) footerButton {
	options.Surface = modalBackground
	if options.Kind == components.ButtonSecondary {
		options.Kind = components.ButtonModalSecondary
	}
	return footerButton{id, label, options}
}

func (b footerButton) frameWidth() int {
	return ansi.StringWidth(b.options.FocusGutter()) + 2 // Face padding on either side of the label.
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
func renderFooterButtons(width int, buttons ...footerButton) layout.Block {
	var block layout.Block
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
			block.Lines = append(block.Lines, strings.Repeat(" ", x))
		} else if gap := b.gapBefore(i); gap > 0 {
			block.Lines[0] += strings.Repeat(" ", gap)
			x += gap
		}
		if stacked {
			b.options.Width = max(0, groupWidth-b.frameWidth())
			b.label = layout.Crop(b.label, b.options.Width)
		}
		value := layout.Crop(components.Button(b.label, b.options), width)
		w := ansi.StringWidth(value)
		y := len(block.Lines) - 1
		block.Lines[y] += value
		if b.id != "" && !b.options.Disabled && !b.options.Busy {
			block.Targets = append(block.Targets, layout.Region{ID: b.id, X: x, Y: y, W: w, H: 1})
		}
		x += w
	}
	return block
}
