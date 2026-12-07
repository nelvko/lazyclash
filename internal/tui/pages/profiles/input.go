package profiles

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

const pasteTimeout = 15 * time.Second

type PasteTimeout struct{ Deadline time.Time }

type InputAction struct {
	Command tea.Cmd
	Focus   string
	Import  bool
}

func (m *Model) InputKey(key tea.KeyPressMsg) (InputAction, bool) {
	m.Editing = true
	m.URL.Focus()
	switch key.String() {
	case "tab", "shift+tab":
		m.Blur()
		return InputAction{}, false
	case "esc":
		m.Blur()
		return InputAction{Focus: "profiles.add"}, true
	case "enter":
		return InputAction{Import: true}, true
	}
	m.PasteDeadline, m.PasteUnavailable = time.Time{}, false
	var cmd tea.Cmd
	m.URL, cmd = m.URL.Update(key)
	if m.URL.Value() != m.URLErrorValue {
		m.ClearValidation()
	}
	return InputAction{Command: cmd}, true
}

func (m *Model) Blur() {
	m.Editing = false
	m.URL.Blur()
}

func (m *Model) ClearValidation() {
	m.URLError, m.URLErrorValue = "", ""
}

func (m *Model) RequestPaste() tea.Cmd {
	m.Editing = true
	focus := m.URL.Focus()
	if !m.PasteDeadline.IsZero() {
		return focus
	}
	m.PasteUnavailable = false
	deadline := time.Now().Add(pasteTimeout)
	m.PasteDeadline = deadline
	return tea.Batch(focus, tea.ReadClipboard, tea.Tick(pasteTimeout, func(time.Time) tea.Msg {
		return PasteTimeout{Deadline: deadline}
	}))
}

func (m *Model) FinishPaste(content string, active bool) tea.Cmd {
	if m.PasteDeadline.IsZero() {
		return nil
	}
	m.PasteDeadline = time.Time{}
	if !active {
		return nil
	}
	if strings.TrimSpace(content) == "" {
		m.PasteUnavailable = true
		return nil
	}
	return m.Paste(tea.PasteMsg{Content: content})
}

func (m *Model) Paste(paste tea.PasteMsg) tea.Cmd {
	m.PasteDeadline, m.PasteUnavailable = time.Time{}, false
	m.Editing = true
	m.URL.Focus()
	var cmd tea.Cmd
	m.URL, cmd = m.URL.Update(paste)
	return cmd
}
