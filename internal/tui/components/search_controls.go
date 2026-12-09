package components

import (
	"cmp"
	"strconv"

	"charm.land/bubbles/v2/textinput"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func NewSearchInput(placeholder string, limit int, surface string) textinput.Model {
	input := textinput.New()
	input.SetVirtualCursor(false)
	input.CharLimit = limit
	input.Placeholder = placeholder
	StyleInput(&input, surface, false)
	return input
}

func SearchInputWidth(width int) int {
	return InputFieldTextWidth(min(MaxInputWidth, width), 0, true)
}

// Reserve the widest filtered count so typing does not move the frame.
func SearchCountWidth(total int) int {
	return 2*len(strconv.Itoa(total)) + 3
}

func SearchCountFieldWidth(width, total int) int {
	countWidth := SearchCountWidth(total)
	if width-countWidth-2 >= 12 {
		width -= countWidth + 2
	}
	return min(MaxInputWidth, max(1, width))
}

func AppendSearchCount(b *layout.Block, width, fieldWidth int, count, surface string) bool {
	if count == "" || fieldWidth+2+ansi.StringWidth(count) > width {
		return false
	}
	b.Lines[1] += theme.Render("  "+count, theme.Muted, surface, false)
	return true
}

func SearchControlWidth(controls layout.Block) int {
	if len(controls.Lines) == 0 {
		return 0
	}
	return ansi.StringWidth(controls.Lines[0])
}

type ControlState struct {
	Focus, Hover         string
	Surface              string
	Plain, Dim, Disabled bool
}

func (s ControlState) Button(id string) ButtonOptions {
	return ButtonOptions{Surface: cmp.Or(s.Surface, theme.Background), Focused: s.Focus == id, Hovered: s.Hover == id, Plain: s.Plain, Dim: s.Dim}
}

func MatchingButtons(state ControlState, prefix string, caseSensitive, wholeWord, regular bool) layout.Block {
	var b layout.Block
	line := ""
	for _, item := range []struct {
		id, label, help string
		selected        bool
	}{
		{prefix + ".case", "Aa", "tooltip.matchCase", caseSensitive},
		{prefix + ".word", "ab", "tooltip.wholeWord", wholeWord},
		{prefix + ".regex", ".*", "tooltip.regex", regular},
	} {
		o := state.Button(item.id)
		o.Disabled = state.Disabled
		o.Selected = item.selected
		value := renderSearchToggle(item.label, o)
		if !o.Disabled {
			hit := layout.Region{ID: item.id, X: ansi.StringWidth(line), W: ansi.StringWidth(value), H: 1}
			b.Targets = append(b.Targets, hit.WithTooltip(item.help))
		}
		line += value
	}
	b.Lines = []string{line}
	return b
}

// One status cell per toggle keeps adjacent labels one cell apart. Plain
// terminals combine selection and focus in that cell; color uses text emphasis.
// The whole-word icon is always underlined, including when the option is off.
func renderSearchToggle(label string, o ButtonOptions) string {
	foreground := theme.Muted
	if o.Selected {
		foreground = theme.Accent
	}
	if o.Hovered && !o.Disabled && !o.Selected {
		foreground = theme.Foreground
	}
	if o.Disabled {
		foreground = theme.Disabled
	}
	marker := " "
	if o.Plain && o.Selected {
		marker = "*"
	}
	if o.Focused && !o.Disabled {
		marker = "›"
		if o.Plain && o.Selected {
			marker = "+"
		}
	}
	face := lipgloss.NewStyle().Bold(o.Selected).Underline(label == "ab").Render(label)
	surface := cmp.Or(o.Surface, theme.Background)
	return theme.Render(marker, theme.Focus, surface, o.Dim) + theme.Render(face, foreground, surface, o.Dim)
}
