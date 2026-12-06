package tui

import (
	"context"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/nelvko/lazyclash/internal/app"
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
	if m.form == "editor-preference" {
		return m.tr("profile_settings.save")
	}
	return m.tr("profiles.add")
}

func (m *Model) singleInputFooter(width int) dashboardBlock {
	cancel := m.modalButton(formCancelID, m.tr("profiles.create_cancel"), buttonSecondary, m.inputFocus)
	submit := m.modalButton(formSubmitID, m.formSubmitLabel(), buttonPrimary, m.inputFocus)
	cancel.options.Disabled, submit.options.Disabled = m.busy || m.quitting, m.busy || m.quitting
	return renderFooterButtons(width, cancel, submit)
}

func (m *Model) singleInputHelp() string {
	if m.busy || m.quitting {
		if m.form == "profile-overrides" {
			return m.tr("websiteEditor.cancelSave")
		}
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
		if m.busy && m.form == "profile-overrides" && key == "esc" {
			m.cancelTask(false)
		}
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
		if m.form == "editor-preference" {
			m.closeEditorPreference()
		} else {
			m.closeProfileForm()
			m.message, m.failure = "", ""
		}
	case formSubmitID:
		if m.form == "editor-preference" {
			return m.saveEditorPreference()
		}
		return m.submitPathForm()
	}
	return nil
}

func (m *Model) submitPathForm() tea.Cmd {
	if m.form == "source" && m.profilesNeedCore() {
		m.failure = m.tr("profiles.install_required")
		return nil
	}
	if m.browsePathDirectory() {
		return m.focusFormInput(formInputID)
	}
	value := strings.TrimSpace(m.input.Value())
	if value == "" {
		m.failure = m.tr("profiles.value_required")
		return m.focusFormInput(formInputID)
	}
	source, err := resolveLocalPath(value)
	if err != nil {
		m.failure = m.localizeError(err)
		return m.focusFormInput(formInputID)
	}
	if m.form == "profile-overrides" {
		name := m.name
		return m.begin(m.tr("profiles.importing_overrides"), m.tr("profiles.overrides_saved"), func(ctx context.Context) error {
			raw, err := readProfileOverrides(source)
			if err != nil {
				return err
			}
			return m.backend.SetProfileOverrides(ctx, name, raw)
		}, m.profileNotification("overrides", m.tr("profiles.overrides"), name))
	}
	if err := validateProfileSource(source); err != nil {
		m.failure = m.localizeError(err)
		return m.focusFormInput(formInputID)
	}
	m.closeProfileForm()
	return m.beginProfileImport(app.ProfileDraft{Address: source}, "profile.add", m.tr("model.fetch_config"))
}
