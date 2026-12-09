package components

import (
	"cmp"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// Pages supply their existing controls and Bubbles input. Reserve space for
// the longest count so typing does not shift the toolbar.
type SearchToolbar struct {
	Scope, Functions          layout.Block
	CountWidth, MatchingWidth int
	Stacked                   bool
	Surface, CountID          string
}

func (bar SearchToolbar) SearchGeometry(width int) (fieldWidth, offset int) {
	width = max(1, width)
	offset = SearchControlWidth(bar.Scope) + 2
	suffix := 0
	if len(bar.Functions.Lines) > 0 {
		suffix = SearchControlWidth(bar.Functions) + 2
	}
	if bar.CountWidth > 0 {
		suffix += bar.CountWidth + 2
	}
	fieldWidth = min(MaxInputWidth, width-offset-suffix)
	if !bar.Stacked && len(bar.Scope.Lines) == 1 && fieldWidth >= 24 &&
		(bar.MatchingWidth == 0 || inputFieldInlineTrailing(fieldWidth, bar.MatchingWidth, true)) {
		return fieldWidth, offset
	}
	// Keep the entire input on the next row. Reserve an inline count only
	// when doing so leaves useful text space and the matching options fit.
	fieldWidth = width - bar.CountWidth - 2
	if bar.CountWidth == 0 || fieldWidth < 12 ||
		bar.MatchingWidth > 0 && !inputFieldInlineTrailing(fieldWidth, bar.MatchingWidth, true) {
		fieldWidth = width
	}
	return min(MaxInputWidth, fieldWidth), 0
}

func (bar SearchToolbar) stackedFunctionPosition(width int) (x, y int) {
	y = max(0, len(bar.Scope.Lines)-1)
	if len(bar.Scope.Lines) > 0 {
		x = ansi.StringWidth(bar.Scope.Lines[y]) + 2
	}
	if x+SearchControlWidth(bar.Functions) > width {
		x, y = 0, len(bar.Scope.Lines)
	}
	return x, y
}

// Height queries use the same geometry without rendering another Bubbles
// viewport or matching the retained records on every dashboard layout pass.
func (bar SearchToolbar) Rows(width int) int {
	width = max(1, width)
	fieldWidth, offset := bar.SearchGeometry(width)
	rows := InputFieldRows(fieldWidth, bar.MatchingWidth, true)
	if offset == 0 {
		_, y := bar.stackedFunctionPosition(width)
		rows += max(len(bar.Scope.Lines), y+len(bar.Functions.Lines))
	}
	if bar.CountWidth > 0 && offset+fieldWidth+2+bar.CountWidth > width {
		rows++
	}
	return rows
}

func (bar SearchToolbar) Render(search layout.Block, width int, count string) layout.Block {
	width = max(1, width)
	fieldWidth, offset := bar.SearchGeometry(width)
	surface := cmp.Or(bar.Surface, theme.Background)
	countBlock := func(room int) layout.Block {
		text := layout.Crop(count, room)
		block := layout.Block{Lines: []string{theme.Render(text, theme.Muted, surface, false)}}
		if bar.CountID != "" && text != "" {
			block.Targets = []layout.Region{{ID: bar.CountID, W: ansi.StringWidth(text), H: 1}}
		}
		return block
	}
	if bar.CountWidth > 0 && offset == 0 {
		if fieldWidth+2+bar.CountWidth > width {
			search.Append(countBlock(width))
		} else if count != "" {
			x := fieldWidth + 2
			block := countBlock(width - x)
			search.Lines[1] += theme.Render("  ", theme.Muted, surface, false) + block.Lines[0]
			for _, target := range block.Targets {
				target.X, target.Y = x, 1
				search.Targets = append(search.Targets, target)
			}
		}
	}
	var b layout.Block
	place := func(block layout.Block, x, y int) {
		for i, line := range block.Lines {
			for len(b.Lines) <= y+i {
				b.Lines = append(b.Lines, "")
			}
			b.Lines[y+i] = theme.Render(layout.Pad(b.Lines[y+i], x), theme.Foreground, surface, false) + line
		}
		for _, target := range block.Targets {
			target.X += x
			target.Y += y
			b.Targets = append(b.Targets, target)
		}
	}
	if offset > 0 {
		place(bar.Scope, 0, 1)
		place(search, offset, 0)
		x := offset + fieldWidth + 2
		if len(bar.Functions.Lines) > 0 {
			place(bar.Functions, x, 1)
			x += SearchControlWidth(bar.Functions) + 2
		}
		if count != "" {
			place(countBlock(width-x), x, 1)
		}
	} else {
		place(bar.Scope, 0, 0)
		x, y := bar.stackedFunctionPosition(width)
		place(bar.Functions, x, y)
		b.Append(search)
	}
	for i, line := range b.Lines {
		b.Lines[i] = layout.Crop(line, width)
	}
	return b
}
