package tui

import (
	"strings"
	"unicode/utf8"

	bubbleskey "charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/atotto/clipboard"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// Bubbles textarea v2.2.2 bounds loaded and pasted text to this many lines.
const yamlEditorMaxLines = 10000

type yamlEditor struct {
	*textarea.Model
	source    string
	styled    []string
	browsing  bool
	browseTop int
}

func newYAMLEditor(text string) yamlEditor {
	area := newAccessTextarea(text, "", 5)
	area.ShowLineNumbers = true
	area.MoveToBegin()
	return yamlEditor{Model: area}
}

func (e *yamlEditor) SetValue(text string) {
	e.browsing = false
	e.Model.SetValue(text)
}

func (e *yamlEditor) scroll(delta int) bool {
	before := e.ScrollYOffset()
	e.scrollTo(before + delta)
	top := e.ScrollYOffset()
	if top == before {
		return false
	}
	e.browsing, e.browseTop = true, top
	return true
}

func (e *yamlEditor) scrollTo(top int) {
	row := top - e.ScrollYOffset()
	if row == 0 {
		return
	}
	if row > 0 {
		row += e.Height() - 1
	}
	// Bubbles v2.2.2 keeps the caret in view after a direct wheel event.
	// A model copy shares its viewport. Reveal a temporary position on
	// the copy without changing the actual caret or selection.
	view := *e.Model
	view.BeginSelection(0, row)
	view.SetHeight(view.Height())
}

func (e *yamlEditor) clampScrollEnd() {
	top := e.ScrollYOffset()
	if top == 0 {
		return
	}
	// PositionAt resolves a filler row to EOF. Use that row to keep the
	// viewport full after deleting text or growing the visible area.
	view := *e.Model
	bottom := view.Height() - 1
	view.BeginSelection(0, bottom)
	if view.Line() != view.LineCount()-1 {
		return
	}
	view.SetVirtualCursor(false)
	view.Focus()
	end := view.Cursor().Position.Y
	if end < bottom {
		e.scrollTo(max(0, top+end-bottom))
	}
}

type yamlClipboardMsg struct {
	editor  *textarea.Model
	content string
	err     error
}

func (e *yamlEditor) update(msg tea.Msg, before string) (tea.Cmd, string) {
	if k, ok := msg.(tea.KeyPressMsg); ok && bubbleskey.Matches(k, e.KeyMap.Paste) {
		// Read before forwarding the paste so a failed or oversized clipboard
		// read cannot delete the selection or truncate a document.
		editor := e.Model
		return func() tea.Msg {
			content, err := clipboard.ReadAll()
			return yamlClipboardMsg{editor, content, err}
		}, ""
	}
	if clip, ok := msg.(yamlClipboardMsg); ok {
		if clip.editor != e.Model {
			return nil, ""
		}
		if clip.err != nil {
			return nil, "profiles.clipboard_unavailable"
		}
		if clip.content == "" {
			return nil, ""
		}
		msg = tea.PasteMsg{Content: clip.content}
	}
	if paste, ok := msg.(tea.PasteMsg); ok {
		paste.Content = strings.ReplaceAll(strings.ReplaceAll(paste.Content, "\r\n", "\n"), "\r", "\n")
		selected := e.SelectedText()
		if len(before)-len(selected)+len(paste.Content) > profile.MaxDocumentSize ||
			e.LineCount()-strings.Count(selected, "\n")+strings.Count(paste.Content, "\n") > yamlEditorMaxLines {
			return nil, "profile_editor.inline_paste_limit"
		}
		msg = paste
	}
	row, col := e.Line(), e.Column()
	var cmd tea.Cmd
	*e.Model, cmd = e.Model.Update(msg)
	if e.browsing && (e.Line() != row || e.Column() != col || e.Value() != before) {
		e.browsing = false
	}
	return cmd, ""
}

func (e *yamlEditor) lines(width, rows int) []string {
	previousWidth := e.Width()
	styleProfileTextarea(e.Model, theme.YAMLEditorBackground, width)
	resized := e.Width() != previousWidth || e.Height() != rows
	if !e.browsing || resized {
		e.SetHeight(rows)
	}
	if e.browsing {
		e.scrollTo(e.browseTop)
	}
	source := e.Value()
	changed := source != e.source
	if resized || changed {
		e.clampScrollEnd()
	}
	if e.browsing {
		e.browseTop = e.ScrollYOffset()
	}
	lines := renderProfileTextarea(e.Model, theme.YAMLEditorBackground)
	if changed {
		e.source = source
		e.styled = nil
		if styled := highlightYAML(source); styled != source {
			e.styled = strings.Split(styled, "\n")
		}
	}
	if e.styled == nil {
		return lines
	}
	textX := width - e.Width() - profileTextareaInset
	for y, line := range lines {
		pos := e.PositionAt(0, y)
		lines[y] = paintYAMLEditorLine(line, e.styled[pos.Row], textX, pos.Col)
	}
	return lines
}

// Color the cells already laid out by Bubbles. Keep its gutter, wrapping,
// cursor, and selection styles so display and mouse positions stay in sync.
func paintYAMLEditorLine(visible, styled string, x, offset int) string {
	if !strings.ContainsRune(styled, '\x1b') {
		return visible
	}
	source := uv.NewStyledString(styled).Lines(ansi.GraphemeWidth)[0]
	for len(source) > 0 && offset > 0 {
		offset -= utf8.RuneCountInString(source[0].Content)
		source = source[1:]
	}
	if offset != 0 {
		return visible
	}
	line := uv.NewStyledString(visible).Lines(ansi.GraphemeWidth)[0]
	foreground := lipgloss.Color(theme.Foreground)
	background := lipgloss.Color(theme.YAMLEditorBackground)
	column := 0
	for i := range line {
		cell := &line[i]
		if column >= x {
			if len(source) == 0 || cell.Content != source[0].Content || cell.Width != source[0].Width {
				break
			}
			if cell.Style.Fg == foreground && cell.Style.Bg == background && source[0].Style.Fg != nil {
				cell.Style.Fg = source[0].Style.Fg
			}
			source = source[1:]
		}
		column += cell.Width
	}
	return line.Render()
}
