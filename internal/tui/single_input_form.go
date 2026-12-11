package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

const (
	formInputID  = "import-input"
	formClearID  = formInputID + ".clear"
	formCancelID = "form.cancel"
	formSubmitID = "form.submit"
)

func (m *Model) focusFormInput(id string) tea.Cmd {
	m.inputFocus = id
	if id == formInputID {
		return m.input.Focus()
	}
	m.input.Blur()
	return nil
}

func (m *Model) formSubmitLabel() string {
	if m.form == "editor-preference" || m.form == clientPreferenceForm {
		return m.tr("profile_settings.save")
	}
	return m.tr("profiles.add")
}

func (m *Model) singleInputFooter(width int) layout.Block {
	cancel := m.modalButton(formCancelID, m.tr("profiles.create_cancel"), components.ButtonSecondary, m.inputFocus)
	submit := m.modalButton(formSubmitID, m.formSubmitLabel(), components.ButtonPrimary, m.inputFocus)
	cancel.Options.Disabled, submit.Options.Disabled = m.busy || m.quitting, m.busy || m.quitting
	return components.FooterButtons(width, cancel, submit)
}

func (m *Model) singleInputHelp() string {
	if m.busy || m.quitting {
		return m.tr("navigation.hints.quit")
	}
	label := m.formSubmitLabel()
	switch m.inputFocus {
	case formClearID:
		label = m.tr("navigation.hints.clear")
	case formCancelID:
		label = m.tr("profiles.create_cancel")
	case formInputID:
		if m.pathForm() {
			if value, ok := m.paths.selectedPath(); ok && value != strings.TrimSpace(m.input.Value()) {
				return m.tr("navigation.hints.completePath")
			}
		}
	}
	return m.tr("navigation.hints.form", label)
}

func (m *Model) singleInputKey(k tea.KeyPressMsg) tea.Cmd {
	key := k.String()
	if m.busy || m.quitting {
		return nil
	}
	if key == "esc" {
		return m.singleInputAction(formCancelID)
	}
	if m.width < 24 || m.modalHeight() < 6 {
		return nil
	}
	switch key {
	case "tab", "shift+tab":
		if key == "tab" && m.input.Focused() && m.pathForm() {
			if value, ok := m.paths.selectedPath(); ok && value != strings.TrimSpace(m.input.Value()) {
				m.setPathInputValue(value)
				m.failure = ""
				return nil
			}
		}
		controls := []string{formInputID}
		if m.input.Value() != "" {
			controls = append(controls, formClearID)
		}
		controls = append(controls, formCancelID, formSubmitID)
		delta := 1
		if key == "shift+tab" {
			delta = -1
		}
		i := slices.Index(controls, m.inputFocus)
		return m.focusFormInput(controls[(i+delta+len(controls))%len(controls)])
	case "enter":
		if m.input.Focused() {
			return m.singleInputAction(formSubmitID)
		}
		return m.singleInputAction(m.inputFocus)
	case "up", "down":
		if m.input.Focused() && m.pathForm() {
			delta := 1
			if key == "up" {
				delta = -1
			}
			m.paths.move(delta)
			return nil
		}
	}
	if !m.input.Focused() {
		return nil
	}
	before := m.input.Value()
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(k)
	if before != m.input.Value() {
		m.failure = ""
	}
	return cmd
}

func (m *Model) singleInputAction(id string) tea.Cmd {
	if m.busy || m.quitting {
		return nil
	}
	switch id {
	case formInputID:
		return m.focusFormInput(id)
	case formClearID:
		_, cmd := m.clearInputField(id)
		return cmd
	case formCancelID:
		if m.form == clientPreferenceForm {
			m.closeClientSetting()
		} else if m.form == "editor-preference" {
			m.closeEditorPreference()
		} else {
			m.closeProfileForm()
			m.message, m.failure = "", ""
		}
	case formSubmitID:
		if m.form == clientPreferenceForm {
			return m.saveClientSetting()
		}
		if m.form == "editor-preference" {
			return m.saveEditorPreference()
		}
		return m.submitPathForm()
	}
	return nil
}

func (m *Model) submitPathForm() tea.Cmd {
	if m.profilesNeedCore() {
		m.failure = m.tr("profiles.install_required")
		return nil
	}
	if m.browsePathDirectory() {
		return m.focusFormInput(formInputID)
	}
	value := strings.TrimSpace(m.input.Value())
	if value == "" {
		m.failure = m.tr("profiles.source_required")
		return m.focusFormInput(formInputID)
	}
	source, err := resolveLocalPath(value)
	if err != nil {
		m.failure = m.localizeError(err)
		return m.focusFormInput(formInputID)
	}
	if err := validateProfileSource(source); err != nil {
		m.failure = m.localizeError(err)
		return m.focusFormInput(formInputID)
	}
	m.closeProfileForm()
	return m.beginProfileImport(app.ProfileDraft{Address: source}, "profile.add")
}
