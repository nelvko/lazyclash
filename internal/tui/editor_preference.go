package tui

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

type editorPreferenceSavedMsg struct {
	id    uint64
	value string
	err   error
}

func (m *Model) openEditorPreference() tea.Cmd {
	if m.busy || m.quitting || m.page != "settings" {
		return nil
	}
	m.form, m.failure = "editor-preference", ""
	m.input.Reset()
	m.input.EchoMode = textinput.EchoNormal
	m.input.Placeholder = m.tr("settings.editorAuto")
	m.input.SetValue(m.editorPreference)
	return m.focusFormInput(formInputID)
}

func (m *Model) saveEditorPreference() tea.Cmd {
	value := strings.TrimSpace(m.input.Value())
	if value == m.editorPreference {
		m.closeEditorPreference()
		return nil
	}
	ctx := m.newJob("editor-preference")
	id, backend := m.id, m.backend
	return func() tea.Msg {
		return editorPreferenceSavedMsg{id, value, backend.SaveEditorPreference(ctx, value)}
	}
}

func (m *Model) closeEditorPreference() {
	m.form, m.failure, m.focus = "", "", "editor.configure"
	m.input.Reset()
	m.input.Blur()
}

func (m *Model) renderEditorPreference(base string) (string, []hitRegion) {
	available := m.modalHeight()
	if m.width < 24 || available < 6 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	width := min(56, max(24, m.width-2*modalPaddingX))
	inner := width - 2*modalPaddingX
	message, color := m.tr("settings.editorHint"), muted
	if m.failure != "" {
		message, color = m.failure, errorColor
	}
	notes := strings.Split(wrapText(message, inner), "\n")
	footer := m.singleInputFooter(inner)
	bodyY := 3
	compact := available < bodyY+3+len(notes)+len(footer.lines)+2
	if compact {
		bodyY = 2
	}
	body := m.formInputField(inner, compact, m.hover)
	room := available - bodyY - len(body.lines) - len(footer.lines) - 1
	for i, line := range notes[:min(len(notes), room)] {
		if i == room-1 && len(notes) > room {
			line = cellCrop(line+"…", inner)
		}
		body.lines = append(body.lines, themed(line, color, modalBackground, false))
	}
	if len(notes) < room {
		body.blank()
	}
	surface := m.newModalSurface(width, bodyY+len(body.lines)+len(footer.lines)+1)
	title := lipgloss.NewStyle().Bold(true).Render(m.tr("settings.editorCommand"))
	surface.put(modalPaddingX, 1, themed(title, pageTitleForeground, modalBackground, false))
	if !compact {
		surface.divider(2)
	}
	hits := surface.putBlock(modalPaddingX, bodyY, body)
	footerY := bodyY + len(body.lines)
	if len(notes) < room {
		surface.divider(footerY - 1)
	}
	hits = append(hits, surface.putBlock(modalPaddingX, footerY, footer)...)
	return surface.render(base), hits
}

func (m *Model) finishEditorPreferenceSave(v editorPreferenceSavedMsg) {
	if v.err != nil {
		m.failure = m.localizeError(v.err)
	} else {
		m.editorPreference = v.value
		m.closeEditorPreference()
	}
}
