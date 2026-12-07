package tui

import (
	"cmp"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	inputFieldMaxWidth  = 60
	inputImportMaxWidth = 72
)

// inputFieldOptions describes the presentation around a Bubbles editor. The
// caller retains editing, validation and submission; the field owns its cell
// geometry, frame, optional clear action and trailing search controls.
type inputFieldOptions struct {
	ID, ClearID, Surface       string
	ClearGlyph                 string // Defaults to x.
	Width                      int
	Focused, Hovered, Invalid  bool
	Disabled                   bool
	TrailingActiveWhenDisabled bool // A read-only editor can still offer cancellation.
	Compact                    bool
	FieldFace, Plain           bool // Single filled row for the overview installation form.
	ClearFocused, ClearHovered bool
	Trailing                   dashboardBlock
}

func fieldUnderline(line, edge string) string {
	open := ansi.NewStyle().Underline(true).UnderlineColor(lipgloss.Color(edge)).String()
	// Text input and clear-button spans reset SGR; carry the edge across them.
	restore := strings.NewReplacer("\x1b[0m", "\x1b[0m"+open, "\x1b[m", "\x1b[m"+open)
	return open + restore.Replace(line) + ansi.ResetStyle
}

// Bubbles reserves another cell outside Width for its cursor. Keep this cell
// even with a real terminal cursor, so resizing and wide text share one viewport.
func resizeInputField(input *textinput.Model, width int) {
	width = max(1, width)
	position := input.Position()
	if input.Width() != width {
		input.SetWidth(width)
		input.CursorEnd()
	}
	input.SetCursor(position)
}

func prepareInputField(input textinput.Model, textWidth int, surface string, invalid bool) textinput.Model {
	input.Prompt = ""
	resizeInputField(&input, textWidth)
	styleInput(&input, surface, invalid)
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

func inputFieldTextWidth(width, trailingWidth int, clear bool) int {
	available := width - 5 - inputFieldClearWidth(width, clear)
	if inputFieldInlineTrailing(width, trailingWidth, clear) {
		available -= trailingWidth + inputFieldSeparatorWidth(width, clear)
	}
	return max(1, available)
}

func inputFieldRows(width, trailingWidth int, clear bool) int {
	if trailingWidth > 0 && !inputFieldInlineTrailing(width, trailingWidth, clear) {
		return 4
	}
	return 3
}

func renderInputField(input textinput.Model, o inputFieldOptions) dashboardBlock {
	width, surface := max(1, o.Width), o.Surface
	if surface == "" {
		surface = bg
		if o.FieldFace {
			surface = filledFieldSurface(o.Hovered, o.Disabled)
		}
	}
	trailing := ""
	if len(o.Trailing.lines) > 0 {
		trailing = o.Trailing.lines[0]
	}
	trailingWidth := ansi.StringWidth(trailing)
	inline := inputFieldInlineTrailing(width, trailingWidth, o.ClearID != "")
	textWidth := inputFieldTextWidth(width, trailingWidth, o.ClearID != "")
	input = prepareInputField(input, textWidth, surface, o.Invalid)
	value := themed(cellPad(strings.ReplaceAll(input.View(), "\x00", ""), textWidth+1), text, surface, false)
	content := value
	var targets []hitRegion
	clearWidth := inputFieldClearWidth(width, o.ClearID != "")

	if clearWidth > 0 {
		clear := strings.Repeat(" ", clearWidth)
		if input.Value() != "" && !o.Disabled {
			glyph := cmp.Or(o.ClearGlyph, "x")
			label, color := " "+glyph, muted
			if o.ClearFocused {
				label, color = "›"+glyph, focus
			} else if o.ClearHovered {
				color = text
			}
			clear = themed(label, color, surface, false)
			hit := hitRegion{ID: o.ClearID, X: 2 + ansi.StringWidth(content), Y: 1, W: clearWidth, H: 1}
			hit = hit.iconHelp("navigation.controls.clear")
			hit.tip.owner = o.ID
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
			content += themed(separator, divider, surface, false)
		}
		x := 2 + ansi.StringWidth(content)
		content += trailing
		if !o.Disabled || o.TrailingActiveWhenDisabled {
			for _, target := range o.Trailing.targets {
				target.X += x
				target.Y++
				targets = append(targets, target)
			}
		}
	}
	edge := border
	if o.Hovered {
		edge = text
	}
	if o.Focused || input.Focused() || o.ClearFocused {
		edge = accent
	}
	if o.Invalid {
		edge = errorColor
	}
	b := dashboardBlock{lines: inputFrame([]string{content}, width, edge, surface), targets: targets}
	if width < 5 {
		b.lines = []string{"", cellCrop(value, width), ""}
	}
	rows := 3
	if o.Compact || o.FieldFace {
		rows = 1
		b.lines = b.lines[1:2]
		if o.FieldFace {
			left, right := "  ", "  "
			if o.Plain {
				left, right = "[ ", " ]"
			}
			if !o.Disabled && o.Focused {
				left = themed("›", focus, surface, false) + " "
			}
			line := themed(cellCrop(left+cellPad(content, width-4)+right, width), text, surface, false)
			if o.Invalid && !o.Plain {
				line = fieldUnderline(line, edge)
			}
			b.lines[0] = line
		}
		for i := range b.targets {
			b.targets[i].Y--
		}
	}
	if o.ID != "" {
		hit := hitRegion{ID: o.ID, W: width, H: rows}
		if width >= 5 {
			hit.InputWidth = textWidth
		}
		// Inner controls precede the full frame, so clicking them cannot begin
		// editing or clear text through the outer field's hit region.
		b.targets = append(b.targets, hit)
	}
	if trailingWidth > 0 && !inline {
		x := max(0, width-trailingWidth)
		b.lines = append(b.lines, themed(cellPad(strings.Repeat(" ", x)+trailing, width), text, surface, false))
		if !o.Disabled || o.TrailingActiveWhenDisabled {
			for _, target := range o.Trailing.targets {
				target.X += x
				target.Y += rows
				if clipped, ok := clipRegion(target, 0, rows, width, 1); ok {
					b.targets = append(b.targets, clipped)
				}
			}
		}
	}
	return b
}

// Join complete controls so each editor, clear action and cursor keeps the
// same horizontal offset as its frame.
func joinDashboardBlocks(gap int, fields ...dashboardBlock) dashboardBlock {
	var row dashboardBlock
	var parts []string
	x := 0
	for i, field := range fields {
		if i > 0 {
			parts = append(parts, strings.Repeat(" ", gap))
			x += gap
		}
		for _, hit := range field.targets {
			hit.X += x
			row.targets = append(row.targets, hit)
		}
		s := strings.Join(field.lines, "\n")
		parts = append(parts, s)
		x += lipgloss.Width(s)
	}
	row.lines = strings.Split(lipgloss.JoinHorizontal(lipgloss.Top, parts...), "\n")
	return row
}
