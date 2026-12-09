package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const (
	profileEditorText     = "profile-editor.text"
	profileEditorCancel   = "profile-editor.cancel"
	profileEditorSave     = "profile-editor.save"
	profileEditorExternal = "profile-editor.external"
	profileEditorContinue = "profile-editor.continue"
	profileEditorDiscard  = "profile-editor.discard"
)

type inlineProfileEditor struct {
	area     *yamlEditor
	original string
	focus    string
	crlf     bool
	dirty    bool
}

func (e *inlineProfileEditor) discardPrompt() bool {
	return e.focus == profileEditorContinue || e.focus == profileEditorDiscard
}

func newInlineProfileEditor(raw []byte) *inlineProfileEditor {
	text := string(raw)
	if strings.Count(text, "\n") >= yamlEditorMaxLines {
		return &inlineProfileEditor{focus: profileEditorCancel}
	}
	crlf := strings.Contains(text, "\r\n") && strings.Count(text, "\r\n") == strings.Count(text, "\n")
	if crlf {
		text = strings.ReplaceAll(text, "\r\n", "\n")
	}
	area := newYAMLEditor(text)
	if area.Value() != text {
		return &inlineProfileEditor{focus: profileEditorCancel}
	}
	return &inlineProfileEditor{area: &area, original: text, focus: profileEditorText, crlf: crlf}
}

func (m *Model) focusInlineProfileEditor(id string) tea.Cmd {
	e := m.profileDialogs.editor.inline
	m.endProfileTextareaSelection()
	e.focus = id
	if e.area == nil {
		return nil
	}
	if id == profileEditorText {
		return e.area.Focus()
	}
	e.area.Blur()
	return nil
}

func (m *Model) inlineProfileEditorInput(msg tea.Msg) tea.Cmd {
	e := m.profileDialogs.editor.inline
	if e == nil || e.area == nil || e.focus != profileEditorText || m.busy || m.quitting || len(m.targets) == 0 {
		return nil
	}
	before := e.area.Value()
	cmd, failure := e.area.update(msg, before)
	if failure != "" {
		m.failure = m.tr(failure)
		return nil
	}
	if next := e.area.Value(); next != before {
		e.dirty = next != e.original
		m.failure = ""
	}
	return cmd
}

func (m *Model) inlineProfileEditorActivate(id string) tea.Cmd {
	e := m.profileDialogs.editor.inline
	if e.discardPrompt() {
		switch id {
		case profileEditorContinue:
			return m.focusInlineProfileEditor(profileEditorText)
		case profileEditorDiscard:
			m.closeProfileEditor()
		}
		return nil
	}
	switch id {
	case profileEditorCancel:
		if e.dirty {
			m.hover = ""
			return m.focusInlineProfileEditor(profileEditorContinue)
		}
		m.closeProfileEditor()
	case profileEditorExternal:
		if e.area == nil {
			profileID := m.name
			m.closeProfileEditor()
			return m.openProfileEditor(profileID, app.ProfileConfiguration)
		}
	case profileEditorSave:
		if e.area != nil && e.dirty {
			text := e.area.Value()
			if e.crlf {
				text = strings.ReplaceAll(text, "\n", "\r\n")
			}
			return m.saveProfileEditor([]byte(text))
		}
	}
	return nil
}

func (m *Model) inlineProfileEditorKey(key tea.KeyPressMsg) tea.Cmd {
	e := m.profileDialogs.editor.inline
	name := key.String()
	if e.discardPrompt() {
		if name == "esc" {
			return m.inlineProfileEditorActivate(profileEditorContinue)
		}
		if len(m.targets) == 0 {
			return nil
		}
		switch name {
		case "tab", "shift+tab", "left", "right", "up", "down":
			next := profileEditorContinue
			if e.focus == profileEditorContinue {
				next = profileEditorDiscard
			}
			return m.focusInlineProfileEditor(next)
		case "enter", "space", " ":
			return m.inlineProfileEditorActivate(e.focus)
		}
		return nil
	}
	if name == "esc" {
		return m.inlineProfileEditorActivate(profileEditorCancel)
	}
	if len(m.targets) == 0 {
		return nil
	}
	switch name {
	case "tab", "shift+tab":
		var ids []string
		if e.area != nil {
			ids = append(ids, profileEditorText)
		}
		for _, button := range m.inlineProfileEditorButtons() {
			if !button.Options.Disabled {
				ids = append(ids, button.ID)
			}
		}
		delta := 1
		if name == "shift+tab" {
			delta = -1
		}
		return m.focusInlineProfileEditor(ids[(max(0, slices.Index(ids, e.focus))+delta+len(ids))%len(ids)])
	case "ctrl+s":
		return m.inlineProfileEditorActivate(profileEditorSave)
	}
	if e.focus == profileEditorText {
		return m.inlineProfileEditorInput(key)
	}
	if name == "enter" || name == "space" || name == " " {
		return m.inlineProfileEditorActivate(e.focus)
	}
	return nil
}

func (m *Model) inlineProfileEditorButtons() []components.FooterButton {
	if m.busy {
		return nil
	}
	e := m.profileDialogs.editor.inline
	cancel := m.modalButton(profileEditorCancel, m.tr("wizard.cancel"), components.ButtonSecondary, e.focus)
	if e.area == nil {
		external := m.modalButton(profileEditorExternal, m.tr("profile_editor.external"), components.ButtonPrimary, e.focus)
		return []components.FooterButton{cancel, external}
	}
	save := m.modalButton(profileEditorSave, m.tr("profile_settings.save"), components.ButtonPrimary, e.focus)
	save.Options.Disabled = !e.dirty
	return []components.FooterButton{cancel, save}
}

func (m *Model) renderInlineProfileDiscard(base string) (string, []layout.Region) {
	e := m.profileDialogs.editor.inline
	width := min(60, m.width)
	const padding = components.DialogPadding
	inner := width - 2*padding
	keep := m.modalButton(profileEditorContinue, m.tr("profile_editor.continue"), components.ButtonSecondary, e.focus)
	discard := m.modalButton(profileEditorDiscard, m.tr("customization.discard"), components.ButtonDanger, e.focus)
	if inner < max(keep.Width(), discard.Width()) {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	buttons := components.FooterButtons(inner, keep, discard)
	lines := strings.Split(layout.Wrap(m.tr("customization.confirm.discard"), inner), "\n")
	height := 3 + len(lines) + len(buttons.Lines)
	if height > m.modalHeight() {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	surface := m.newModalSurface(width, height)
	for i, line := range lines {
		surface.Put(padding, 1+i, theme.Render(line, theme.Foreground, modalBackground, false))
	}
	hits := surface.PutBlock(padding, 2+len(lines), buttons)
	return surface.Render(base), hits
}

func (m *Model) renderInlineProfileEditor(base string) (string, []layout.Region) {
	e := m.profileDialogs.editor.inline
	if e.discardPrompt() {
		return m.renderInlineProfileDiscard(base)
	}
	width, height := m.width, m.modalHeight()
	if m.canFloatDocument() {
		width, height = min(112, width-10), min(34, height-4)
	}
	if width < 24 || height < 8 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	const padding = components.DialogPadding
	inner := width - 2*padding
	buttons := components.FooterButtons(inner, m.inlineProfileEditorButtons()...)
	status, color := m.failure, theme.Error
	if m.busy {
		status, color = m.message, theme.Muted
	}
	if e.area == nil {
		width = min(width, 72)
		inner = width - 2*padding
		buttons = components.FooterButtons(inner, m.inlineProfileEditorButtons()...)
		status, color = m.tr("profile_editor.inline_unavailable"), theme.Muted
		height = min(height, 4+len(buttons.Lines)+strings.Count(layout.Wrap(status, inner), "\n"))
	}
	var statusLines []string
	if status != "" {
		statusLines = strings.Split(layout.Wrap(layout.Clean(status), inner), "\n")
	}
	footerY := height - 1 - len(buttons.Lines)
	areaHeight := footerY - 3 - len(statusLines)
	if e.area != nil && areaHeight < 2 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	surface := m.newModalSurface(width, height)
	name := layout.Clean(profileview.Info(&m.snapshot, m.name).Name)
	title := m.tr("profile_editor.inline_title", name)
	surface.Put(padding, 1, lipgloss.NewStyle().Bold(true).Render(layout.Crop(title, inner)))
	var hits []layout.Region
	if e.area != nil {
		block := layout.Block{Lines: e.area.lines(inner, areaHeight)}
		if !m.busy {
			block.Targets = []layout.Region{{ID: profileEditorText, W: inner, H: len(block.Lines)}}
		}
		hits = surface.PutBlock(padding, 3, block)
	}
	for i, line := range statusLines {
		surface.Put(padding, footerY-len(statusLines)+i, theme.Render(line, color, modalBackground, false))
	}
	hits = append(hits, surface.PutBlock(padding, footerY, buttons)...)
	return surface.Render(base), hits
}
