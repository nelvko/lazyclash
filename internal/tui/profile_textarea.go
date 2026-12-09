package tui

import (
	"strings"

	"charm.land/bubbles/v2/textarea"
	"charm.land/lipgloss/v2"

	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const profileTextareaInset = 2

func profileTextareaLines(area *textarea.Model, background string, width, rows int) []string {
	styleProfileTextarea(area, background, width)
	area.SetHeight(rows)
	return renderProfileTextarea(area, background)
}

func styleProfileTextarea(area *textarea.Model, background string, width int) {
	base := lipgloss.NewStyle().Foreground(lipgloss.Color(theme.Foreground)).
		Background(lipgloss.Color(background)).Padding(0, profileTextareaInset)
	muted := lipgloss.NewStyle().Foreground(lipgloss.Color(theme.Muted))
	state := textarea.StyleState{
		Base:             base,
		Placeholder:      muted,
		LineNumber:       muted,
		CursorLineNumber: muted,
		Selection:        lipgloss.NewStyle().Background(lipgloss.Color(theme.SelectionBackground)),
	}
	focused := state
	focused.CursorLineNumber = lipgloss.NewStyle().Foreground(lipgloss.Color(theme.Accent))
	area.SetStyles(textarea.Styles{Focused: focused, Blurred: state, Cursor: textarea.CursorStyle{Color: lipgloss.Color(theme.Focus)}})
	if area.ShowLineNumbers {
		// Bubbles uses MaxHeight for both line-number width and the Enter guard.
		area.MaxHeight = 99
		for area.LineCount() >= area.MaxHeight && area.MaxHeight < yamlEditorMaxLines {
			area.MaxHeight = min(yamlEditorMaxLines, area.MaxHeight*10+9)
		}
	}
	area.SetWidth(width)
}

func renderProfileTextarea(area *textarea.Model, background string) []string {
	lines := strings.Split(area.View(), "\n")
	for i, line := range lines {
		// Viewport filler cells after an ANSI reset need the editor's background.
		lines[i] = theme.Render(line, theme.Foreground, background, false)
	}
	return lines
}
