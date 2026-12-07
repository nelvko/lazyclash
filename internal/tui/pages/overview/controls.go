package overview

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type overviewControlButton struct {
	id, label         string
	enabled, selected bool
	primary           bool
}

func (b overviewControlButton) selectable() bool {
	return strings.HasPrefix(b.id, "mode.")
}

func overviewSelectionWidth(buttons []overviewControlButton) int {
	width := 0
	for _, button := range buttons {
		if button.selectable() {
			width = max(width, 6, ansi.StringWidth(button.label))
		}
	}
	return width
}

func overviewTextBlock(lines []string, width int) layout.Block {
	var b layout.Block
	for _, line := range lines {
		b.Lines = append(b.Lines, strings.Split(layout.Wrap(line, max(1, width)), "\n")...)
	}
	return b
}

func overviewButton(o View, button overviewControlButton, kind components.ButtonKind) string {
	options := buttonOptions(button.id, o, button.primary, theme.Panel)
	if !button.primary {
		options.Kind = kind
	}
	options.Disabled, options.Selected = !button.enabled, button.selected
	options.Selectable = button.selectable()
	options.Compact = kind == components.ButtonIcon || kind == components.ButtonCardIcon
	return components.Button(button.label, options)
}

// Labels and actions share a line when they fit. Narrow cards keep the whole
// label and put the action on the following line, with its own hit region.
func overviewLabelControl(o View, width int, label string, button overviewControlButton, kind components.ButtonKind) layout.Block {
	id := ""
	if button.enabled {
		id = button.id
	}
	return overviewLabelSlot(o, width, label, overviewButton(o, button, kind), id, false)
}

func overviewLabelSlot(o View, width int, label, face, id string, rightAlignWrapped bool) layout.Block {
	width = max(1, width)
	value := layout.Crop(face, width)
	buttonWidth := ansi.StringWidth(value)
	b := overviewTextBlock([]string{label}, width)
	x, y := 0, len(b.Lines)
	if gap := width - ansi.StringWidth(label) - buttonWidth; gap >= 2 {
		x, y = width-buttonWidth, 0
		b.Lines[0] = label + theme.Render(strings.Repeat(" ", gap), theme.Foreground, theme.Panel, o.Dim) + value
	} else {
		if rightAlignWrapped {
			x = width - buttonWidth
		}
		b.Lines = append(b.Lines, strings.Repeat(" ", x)+value)
	}
	if id != "" && buttonWidth > 0 {
		b.Targets = append(b.Targets, layout.Region{ID: id, X: x, Y: y, W: buttonWidth, H: 1})
	}
	return b
}

func overviewButtons(o View, width int, buttons []overviewControlButton) layout.Block {
	width = max(1, width)
	selectionWidth := overviewSelectionWidth(buttons)
	var b layout.Block
	row, x := "", 0
	for _, button := range buttons {
		options := buttonOptions(button.id, o, button.primary, theme.Panel)
		options.Disabled, options.Selected = !button.enabled, button.selected
		options.Selectable = button.selectable()
		if options.Selectable {
			options.Width = selectionWidth
		}
		value := layout.Crop(components.Button(button.label, options), width)
		buttonWidth := ansi.StringWidth(value)
		if x > 0 && x+buttonWidth > width {
			b.Lines = append(b.Lines, row)
			row, x = "", 0
		}
		if button.enabled && strings.TrimSpace(ansi.Strip(value)) != "" {
			b.Targets = append(b.Targets, layout.Region{ID: button.id, X: x, Y: len(b.Lines), W: buttonWidth, H: 1})
		}
		row += value
		x += buttonWidth
	}
	if len(buttons) > 0 {
		b.Lines = append(b.Lines, row)
	}
	return b
}

func overviewInnerWidth(width int) int {
	if width < 4 {
		return max(1, width)
	}
	return max(1, width-4)
}

func (o View) overviewPairedBodyHeight(heading layout.Block) int {
	return max(0, o.overviewCardHeight-len(heading.Lines)-3)
}

func overviewHeading(o View, title string) string {
	return theme.Render(lipgloss.NewStyle().Bold(true).Render(title), theme.Foreground, theme.Panel, o.Dim)
}

func overviewEmptyPanel(o View, width int, heading, notice layout.Block, minBodyHeight int) cardBlock {
	body := layout.Center(notice, overviewInnerWidth(width), max(len(notice.Lines), minBodyHeight))
	card := overviewPanel(o, width, heading, body, nil)
	card.emptyBodyY = len(card.Lines) - len(body.Lines) - 1
	return card
}

func overviewControlPanel(o View, width int, title string, lines []string, buttons []overviewControlButton) cardBlock {
	inner := overviewInnerWidth(width)
	heading := overviewTextBlock([]string{overviewHeading(o, title)}, inner)
	return overviewPanel(o, width, heading, overviewTextBlock(lines, inner), buttons)
}

func overviewPanel(o View, width int, heading, content layout.Block, buttons []overviewControlButton, footerRow ...int) cardBlock {
	b := cardBlock{Block: heading}
	left, top := 2, 1
	if width < 4 {
		left, top = 0, 0
	}
	b.Blank()
	if len(footerRow) > 0 && footerRow[0] > 0 {
		b.footerY = top + len(b.Lines) + footerRow[0]
	}
	b.Append(content)
	if len(buttons) > 0 {
		b.Blank()
		b.footerY = top + len(b.Lines)
		b.Append(overviewButtons(o, overviewInnerWidth(width), buttons))
	}
	b.Lines = overviewSurface(b.Lines, width, len(b.Lines)+2, o)
	visible := b.Targets[:0]
	for _, target := range b.Targets {
		target.X += left
		target.Y += top
		if target, ok := layout.Clip(target, 0, 0, width, len(b.Lines)); ok {
			visible = append(visible, target)
		}
	}
	b.Targets = visible
	return b
}

type overviewControl struct {
	face, id string
}

// Place a face and its per-line hit regions together. Very narrow cards wrap the label
// independently of the two-cell focus marker, so tabbing never reflows a row.
func (c overviewControl) place(b *layout.Block, x, y, width int) {
	available := width - x
	lines := []string{c.face}
	if cells := ansi.StringWidth(c.face); cells > available {
		gutter := min(2, max(0, available-2))
		marker := ansi.Cut(c.face, 2-gutter, 2)
		lines = overviewTextBlock([]string{ansi.Cut(c.face, 2, cells)}, available-gutter).Lines
		for i, line := range lines {
			lines[i] = marker + line
			marker = strings.Repeat(" ", gutter)
		}
	}
	for i, line := range lines {
		if y+i == len(b.Lines) {
			b.Blank()
		}
		b.Lines[y+i] = layout.Pad(b.Lines[y+i], x) + line
		if cells := ansi.StringWidth(line); c.id != "" && cells > 0 {
			b.Targets = append(b.Targets, layout.Region{ID: c.id, X: x, Y: y + i, W: cells, H: 1})
		}
	}
}

func (o View) switchControl(id string, control components.Switch) overviewControl {
	face := control.View(o.switchOptions(id, theme.Panel))
	if !control.Enabled() {
		id = ""
	}
	return overviewControl{id: id, face: face}
}
func (o View) Switch(id string) (components.Switch, bool) {
	switch id {
	case "core.toggle":
		control, _ := o.coreStatus()
		return control, true
	case "system.toggle":
		return o.network().DesktopSwitch(), true
	case "terminal.toggle":
		return o.network().TerminalSwitch(), true
	case "tun.toggle":
		return o.network().TUNSwitch(), true
	default:
		return components.Switch{}, false
	}
}

func (o View) switchOptions(id, surface string) components.SwitchOptions {
	return components.SwitchOptions{Surface: surface, Focused: o.Focus == id, Hovered: o.Hover == id, Plain: o.PlainButtons, Dim: o.Dim}
}
