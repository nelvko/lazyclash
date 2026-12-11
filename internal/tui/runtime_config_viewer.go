package tui

import (
	"cmp"
	"fmt"
	"image"
	"sort"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type runtimeConfigViewer struct {
	view     viewport.Model
	lines    []string // Terminal-safe YAML also used as the viewport's search document.
	styled   []string // Same lines with YAML token foregrounds, for display.
	surface  string   // Optional preview surface; full documents use the YAML editor background.
	digits   int
	input    textinput.Model
	query    string
	matches  []runtimeConfigMatch
	current  int // Bubbles v2.2.2 keeps its selected index private. Mirror it for the gutter and counter.
	expanded bool
	diff     *runtimeDiffModes
}

type runtimeConfigDocument struct {
	lines, styled []string
	surface       string
}

// Only expanded diffs have a second representation. Each mode keeps its
// own viewport offset, and the active search is recalculated on a switch.
type runtimeDiffModes struct {
	alternate runtimeConfigDocument
	offset    image.Point
	raw       bool
	focus     string
}

// Positions are zero-based terminal cells. The end column is exclusive.
type runtimeConfigMatch struct{ line, start, end int }

func newRuntimeConfigViewer(source string) runtimeConfigViewer {
	v := newPlainRuntimeConfigViewer(source)
	v.styled = strings.Split(highlightYAML(source), "\n")
	return v
}

func newPlainRuntimeConfigViewer(source string) runtimeConfigViewer {
	v := runtimeConfigViewer{view: viewport.New(), lines: strings.Split(source, "\n"), input: textinput.New()}
	v.input.SetVirtualCursor(false)
	v.digits = len(strconv.Itoa(len(v.lines)))
	v.view.SetContentLines(v.lines)
	v.styled = v.lines
	return v
}

func newCompactRuntimeDiffViewer(source string, replacements map[int]compactDiffReplacement) runtimeConfigViewer {
	v := newPlainRuntimeConfigViewer(source)
	v.surface = theme.GridCardBackground
	v.styled = styleCompactCustomizationDiff(v.lines, replacements)
	return v
}

func (v *runtimeConfigViewer) selectDiffMode(raw bool) {
	d := v.diff
	if d == nil {
		return
	}
	d.focus = runtimeCompactID
	if raw {
		d.focus = runtimeRawDiffID
	}
	v.input.SetValue(v.query)
	v.input.Blur()
	if d.raw == raw {
		return
	}
	next, offset := d.alternate, d.offset
	d.alternate = runtimeConfigDocument{lines: v.lines, styled: v.styled, surface: v.surface}
	d.offset = image.Pt(v.view.XOffset(), v.view.YOffset())
	d.raw = raw
	v.lines, v.styled, v.surface = next.lines, next.styled, next.surface
	v.digits = len(strconv.Itoa(len(v.lines)))
	v.view.SetContentLines(v.lines)
	v.view.SetXOffset(offset.X)
	v.view.SetYOffset(offset.Y)
	v.search()
}

func (v *runtimeConfigViewer) setSize(width, height int) {
	// Bubbles v2.2.2 clamps XOffset against Width without subtracting its
	// gutter. Scroll within the text width and add the gutter when drawing.
	if v.lines != nil {
		width -= v.digits + 3
	}
	v.view.SetWidth(width)
	v.view.SetHeight(height)
	v.view.SetYOffset(v.view.YOffset())
	v.view.SetXOffset(v.view.XOffset())
}

func runtimeLineNumbers(digits, selectedLine int, surface string) viewport.GutterFunc {
	return func(g viewport.GutterContext) string {
		if g.Soft || g.Index >= g.TotalLines {
			return strings.Repeat(" ", digits+3)
		}
		mark, ink := "│", theme.Muted
		if g.Index == selectedLine {
			mark, ink = "›", theme.Focus
		}
		return theme.Render(fmt.Sprintf("%*d %s ", digits, g.Index+1, mark), ink, surface, false)
	}
}

func (v *runtimeConfigViewer) updateInput(msg tea.Msg) tea.Cmd {
	if !v.input.Focused() {
		return nil
	}
	var cmd tea.Cmd
	v.input, cmd = v.input.Update(msg)
	return cmd
}

func (v *runtimeConfigViewer) search() {
	v.query = v.input.Value()
	v.input.Blur()
	v.matches = nil
	v.current = 0
	v.view.ClearHighlights()
	if v.query == "" {
		return
	}
	var ranges [][]int
	lineOffset := 0
	for row, line := range v.lines {
		// Advance once through the graphemes as successive byte matches are
		// found. A match inside a combining sequence selects its whole cell.
		pos, col, left := 0, 0, 0
		advance := func() {
			cluster, width := ansi.FirstGraphemeCluster(line[pos:], ansi.GraphemeWidth)
			pos += len(cluster)
			left, col = col, col+width
		}
		for offset := 0; ; {
			i := strings.Index(line[offset:], v.query)
			if i < 0 {
				break
			}
			start := offset + i
			offset = start + len(v.query)
			ranges = append(ranges, []int{lineOffset + start, lineOffset + offset})
			for pos <= start {
				advance()
			}
			startCol := left
			for pos < offset {
				advance()
			}
			v.matches = append(v.matches, runtimeConfigMatch{row, startCol, col})
		}
		lineOffset += len(line) + 1 // Source lines are separated by LF.
	}
	if len(ranges) == 0 {
		return
	}
	top := v.view.YOffset()
	v.current = sort.Search(len(v.matches), func(i int) bool { return v.matches[i].line >= top })
	v.view.SetHighlights(ranges)
	if v.current == len(v.matches) {
		// SetHighlights leaves the selection unset when every hit is above top.
		v.view.HighlightNext()
		v.current = 0
	}
	v.fitMatchWidth()
}

func (v *runtimeConfigViewer) jump(delta int) {
	count := len(v.matches)
	if count == 0 {
		return
	}
	if delta > 0 {
		v.view.HighlightNext()
	} else {
		v.view.HighlightPrevious()
	}
	v.current = (v.current + delta + count) % count
	v.fitMatchWidth()
}

func (v *runtimeConfigViewer) fitMatchWidth() {
	// The native jump positions the document. Keep as much of a long hit
	// as fits, including when the literal only matched part of a grapheme.
	hit := v.matches[v.current]
	left, width := v.view.XOffset(), v.view.Width()
	if hit.start < left || hit.end > left+width {
		v.view.SetXOffset(min(hit.start, hit.end-width))
	}
}

// Native scrolling can reselect a hit. Browse on a copy so wheel and arrow
// keys move the document while n/N continue from the last selected occurrence.
func (v *runtimeConfigViewer) scroll(msg tea.Msg) tea.Cmd {
	scroll := v.view
	scroll.ClearHighlights()
	scroll, cmd := scroll.Update(msg)
	v.view.SetXOffset(scroll.XOffset())
	v.view.SetYOffset(scroll.YOffset())
	return cmd
}

func (v *runtimeConfigViewer) documentView() string {
	return v.documentViewWithGutter(nil)
}

func (v *runtimeConfigViewer) yamlDocumentView(focused bool) string {
	surface := v.documentSurface()
	return v.documentViewWithGutter(func(ctx viewport.GutterContext) string {
		if ctx.Index >= ctx.TotalLines {
			return strings.Repeat(" ", v.digits+3)
		}
		number := ""
		if !ctx.Soft {
			number = strconv.Itoa(ctx.Index + 1)
		}
		ink := theme.Muted
		if focused {
			ink = theme.Accent
		}
		// Keep the same width as the ordinary viewport gutter, but put
		// the spare cell before the number instead of before the rule.
		return theme.Render(fmt.Sprintf(" %*s", v.digits, number), ink, surface, false) + yamlGutterDivider(surface)
	})
}

func (v *runtimeConfigViewer) documentViewWithGutter(gutter viewport.GutterFunc) string {
	view := v.view
	if v.lines == nil {
		return view.View()
	}
	// Clear only the rendering copy. Its native match paint would replace
	// the YAML foregrounds, while the live viewport retains its selection.
	view.ClearHighlights()
	selectedLine := -1
	if len(v.matches) != 0 {
		selectedLine = v.matches[v.current].line
	}
	surface := v.documentSurface()
	if gutter == nil {
		gutter = runtimeLineNumbers(v.digits, selectedLine, surface)
	}
	view.LeftGutterFunc = gutter
	view.SetWidth(view.Width() + v.digits + 3)
	view.SetXOffset(0)
	view.StyleLineFunc = v.lineStyle
	return theme.Render(view.View(), theme.Foreground, surface, false)
}

func (v *runtimeConfigViewer) documentSurface() string {
	return cmp.Or(v.surface, theme.YAMLEditorBackground)
}

func (v *runtimeConfigViewer) lineStyle(row int) lipgloss.Style {
	left := v.view.XOffset()
	right := left + v.view.Width()
	first := sort.Search(len(v.matches), func(i int) bool {
		hit := v.matches[i]
		return hit.line > row || hit.line == row && hit.end > left
	})
	hasMatch := first < len(v.matches) && v.matches[first].line == row && v.matches[first].start < right
	return lipgloss.NewStyle().Transform(func(string) string {
		line := v.styled[row]
		if left == 0 && !hasMatch {
			return line
		}
		// A partial wide character occupies one blank at the left edge.
		// Leaving it whole would make the viewport wrap the numbered row.
		line = layout.Slice(line, left, right)
		if !hasMatch {
			return line
		}
		cells := uv.NewStyledString(line).Lines(ansi.GraphemeWidth)[0]
		surface := lipgloss.Color(v.documentSurface())
		current := v.matches[v.current]
		col, i := left, first
		for j := range cells {
			cell := &cells[j]
			if cell.Style.Fg == nil {
				cell.Style.Fg = runtimeTextColor
			}
			cell.Style.Bg = surface
			for i < len(v.matches) && v.matches[i].line == row && v.matches[i].end <= col {
				i++
			}
			next := col + cell.Width
			if i < len(v.matches) && v.matches[i].line == row && v.matches[i].start < next {
				cell.Style.Bg = runtimeMatchColor
			}
			if current.line == row && current.start < next && current.end > col {
				cell.Style.Bg, cell.Style.Underline = runtimeCurrentColor, uv.UnderlineSingle
			}
			col = next
		}
		return cells.Render()
	})
}

var (
	runtimeTextColor    = lipgloss.Color(theme.Foreground)
	runtimeMatchColor   = lipgloss.Color(theme.SelectionBackground)
	runtimeCurrentColor = lipgloss.Color(theme.ButtonSelectedBackground)
)
