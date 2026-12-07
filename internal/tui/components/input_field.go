package components

import (
	"cmp"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const (
	MaxInputWidth = 60
)

// InputFieldOptions describes the presentation around a Bubbles editor. The
// caller retains editing, validation and submission; the field owns its cell
// geometry, frame, optional clear action and trailing search controls.
type InputFieldOptions struct {
	ID, ClearID, Surface       string
	ClearGlyph                 string // Defaults to x.
	Width                      int
	Focused, Hovered, Invalid  bool
	Disabled                   bool
	TrailingActiveWhenDisabled bool // A read-only editor can still offer cancellation.
	Compact                    bool
	FieldFace, Plain           bool // Single filled row for the overview installation form.
	ClearFocused, ClearHovered bool
	Trailing                   layout.Block
}

func fieldUnderline(line, edge string) string {
	open := ansi.NewStyle().Underline(true).UnderlineColor(lipgloss.Color(edge)).String()
	// Text input and clear-button spans reset SGR; carry the edge across them.
	restore := strings.NewReplacer("\x1b[0m", "\x1b[0m"+open, "\x1b[m", "\x1b[m"+open)
	return open + restore.Replace(line) + ansi.ResetStyle
}

// Bubbles reserves another cell outside Width for its cursor. Keep this cell
// even with a real terminal cursor, so resizing and wide text share one viewport.
func ResizeInput(input *textinput.Model, width int) {
	width = max(1, width)
	position := input.Position()
	if input.Width() != width {
		input.SetWidth(width)
		input.CursorEnd()
	}
	input.SetCursor(position)
}

func PrepareInput(input textinput.Model, textWidth int, surface string, invalid bool) textinput.Model {
	input.Prompt = ""
	ResizeInput(&input, textWidth)
	StyleInput(&input, surface, invalid)
	input.SetVirtualCursor(false)
	styles := input.Styles()
	styles.Cursor.Shape = tea.CursorBar
	input.SetStyles(styles)
	return input
}

func inputFieldClearWidth(width int, clear bool) int {
	if clear && width >= 12 {
		return 2
	}
	return 0
}

func inputFieldInlineTrailing(width, trailingWidth int, clear bool) bool {
	// Retain at least eight text cells before placing controls on the text row.
	return trailingWidth > 0 && width >= 4+1+8+inputFieldClearWidth(width, clear)+inputFieldSeparatorWidth(width, clear)+trailingWidth
}

func inputFieldSeparatorWidth(width int, clear bool) int {
	if inputFieldClearWidth(width, clear) > 0 {
		return 2
	}
	return 0
}

func InputFieldTextWidth(width, trailingWidth int, clear bool) int {
	available := width - 5 - inputFieldClearWidth(width, clear)
	if inputFieldInlineTrailing(width, trailingWidth, clear) {
		available -= trailingWidth + inputFieldSeparatorWidth(width, clear)
	}
	return max(1, available)
}

func InputFieldRows(width, trailingWidth int, clear bool) int {
	if trailingWidth > 0 && !inputFieldInlineTrailing(width, trailingWidth, clear) {
		return 4
	}
	return 3
}

func InputField(input textinput.Model, o InputFieldOptions) layout.Block {
	width, surface := max(1, o.Width), o.Surface
	if surface == "" {
		surface = theme.Background
		if o.FieldFace {
			surface = theme.FilledFieldSurface(o.Hovered, o.Disabled)
		}
	}
	trailing := ""
	if len(o.Trailing.Lines) > 0 {
		trailing = o.Trailing.Lines[0]
	}
	trailingWidth := ansi.StringWidth(trailing)
	inline := inputFieldInlineTrailing(width, trailingWidth, o.ClearID != "")
	textWidth := InputFieldTextWidth(width, trailingWidth, o.ClearID != "")
	input = PrepareInput(input, textWidth, surface, o.Invalid)
	value := theme.Render(layout.Pad(strings.ReplaceAll(input.View(), "\x00", ""), textWidth+1), theme.Foreground, surface, false)
	content := value
	var targets []layout.Region
	clearWidth := inputFieldClearWidth(width, o.ClearID != "")

	if clearWidth > 0 {
		clear := strings.Repeat(" ", clearWidth)
		if input.Value() != "" && !o.Disabled {
			glyph := cmp.Or(o.ClearGlyph, "x")
			label, color := " "+glyph, theme.Muted
			if o.ClearFocused {
				label, color = "›"+glyph, theme.Focus
			} else if o.ClearHovered {
				color = theme.Foreground
			}
			clear = theme.Render(label, color, surface, false)
			hit := layout.Region{ID: o.ClearID, X: 2 + ansi.StringWidth(content), Y: 1, W: clearWidth, H: 1}
			hit = hit.WithTooltip("navigation.controls.clear")
			hit.Tooltip.Owner = o.ID
			targets = append(targets, hit)
		}
		content += clear
	}
	if inline {
		if clearWidth > 0 {
			separator := "  "
			if input.Value() != "" && !o.Disabled {
				separator = " │"
			}
			content += theme.Render(separator, theme.Divider, surface, false)
		}
		x := 2 + ansi.StringWidth(content)
		content += trailing
		if !o.Disabled || o.TrailingActiveWhenDisabled {
			for _, target := range o.Trailing.Targets {
				target.X += x
				target.Y++
				targets = append(targets, target)
			}
		}
	}
	edge := theme.Border
	if o.Hovered {
		edge = theme.Foreground
	}
	if o.Focused || input.Focused() || o.ClearFocused {
		edge = theme.Accent
	}
	if o.Invalid {
		edge = theme.Error
	}
	b := layout.Block{Lines: InputFrame([]string{content}, width, edge, surface), Targets: targets}
	if width < 5 {
		b.Lines = []string{"", layout.Crop(value, width), ""}
	}
	rows := 3
	if o.Compact || o.FieldFace {
		rows = 1
		b.Lines = b.Lines[1:2]
		if o.FieldFace {
			left, right := "  ", "  "
			if o.Plain {
				left, right = "[ ", " ]"
			}
			if !o.Disabled && o.Focused {
				left = theme.Render("›", theme.Focus, surface, false) + " "
			}
			line := theme.Render(layout.Crop(left+layout.Pad(content, width-4)+right, width), theme.Foreground, surface, false)
			if o.Invalid && !o.Plain {
				line = fieldUnderline(line, edge)
			}
			b.Lines[0] = line
		}
		for i := range b.Targets {
			b.Targets[i].Y--
		}
	}
	if o.ID != "" {
		hit := layout.Region{ID: o.ID, W: width, H: rows}
		if width >= 5 {
			hit.InputWidth = textWidth
		}
		// Inner controls precede the full frame, so clicking them cannot begin
		// editing or clear text through the outer field's hit region.
		b.Targets = append(b.Targets, hit)
	}
	if trailingWidth > 0 && !inline {
		x := max(0, width-trailingWidth)
		b.Lines = append(b.Lines, theme.Render(layout.Pad(strings.Repeat(" ", x)+trailing, width), theme.Foreground, surface, false))
		if !o.Disabled || o.TrailingActiveWhenDisabled {
			for _, target := range o.Trailing.Targets {
				target.X += x
				target.Y += rows
				if clipped, ok := layout.Clip(target, 0, rows, width, 1); ok {
					b.Targets = append(b.Targets, clipped)
				}
			}
		}
	}
	return b
}

// Join complete controls so each editor, clear action and cursor keeps the
// same horizontal offset as its frame.
func Join(gap int, fields ...layout.Block) layout.Block {
	var row layout.Block
	var parts []string
	x := 0
	for i, field := range fields {
		if i > 0 {
			parts = append(parts, strings.Repeat(" ", gap))
			x += gap
		}
		for _, hit := range field.Targets {
			hit.X += x
			row.Targets = append(row.Targets, hit)
		}
		s := strings.Join(field.Lines, "\n")
		parts = append(parts, s)
		x += lipgloss.Width(s)
	}
	row.Lines = strings.Split(lipgloss.JoinHorizontal(lipgloss.Top, parts...), "\n")
	return row
}
