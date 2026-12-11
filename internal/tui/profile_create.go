package tui

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const (
	profileCreateName = iota
	profileCreateDescription
	profileCreateSource
	profileCreateUserAgent
	profileCreateProxyUpdates
	profileCreateSave
	profileCreateCancel
)

type profileCreateState struct {
	name            textinput.Model
	description     textinput.Model
	source          textinput.Model
	userAgent       textinput.Model
	proxyUpdates    bool
	field           int
	submitting      bool
	resultOperation uint64
	settings        *app.ProfileSettings
	firstRow        int
	pageRows        int
	manualScroll    bool
	scrollable      bool
}

func newProfileCreateState() profileCreateState {
	name := textinput.New()
	description := textinput.New()
	source := textinput.New()
	userAgent := textinput.New()
	name.CharLimit = profile.MaxNameRunes
	description.CharLimit = profile.MaxDescriptionRunes
	source.CharLimit = 8192
	for _, input := range []*textinput.Model{&name, &description, &source, &userAgent} {
		input.Prompt = ""
		input.SetVirtualCursor(false)
	}
	return profileCreateState{name: name, description: description, source: source, userAgent: userAgent}
}

func (p *profileCreateState) remoteSource() bool {
	return profile.IsRemoteSource(strings.TrimSpace(p.source.Value()))
}

func (p *profileCreateState) effectiveUserAgent() string {
	if p.remoteSource() {
		return p.userAgent.Value()
	}
	return ""
}

func (m *Model) openProfileCreate() tea.Cmd {
	if m.profilesNeedCore() {
		return nil
	}
	m.openProfileFields("profile-create", profileCreateSource)
	m.profileDialogs.fields.name.Placeholder = m.tr("profiles.create_name_placeholder")
	return textinput.Blink
}

func (m *Model) openProfileFields(form string, initialField int) {
	m.form = form
	m.failure = ""
	m.profileDialogs.fields = newProfileCreateState()
	m.profileDialogs.fields.source.Placeholder = m.tr("profiles.create_source_placeholder")
	components.StyleInput(&m.profileDialogs.fields.name, theme.InputBackground, false)
	components.StyleInput(&m.profileDialogs.fields.description, theme.InputBackground, false)
	components.StyleInput(&m.profileDialogs.fields.source, theme.InputBackground, false)
	components.StyleInput(&m.profileDialogs.fields.userAgent, theme.InputBackground, false)
	m.profileCreateSetField(initialField)
}

func (m *Model) profileCreateNotice() *Notification {
	if id := m.profileDialogs.fields.resultOperation; id != 0 {
		if i := m.notification.itemIndex(id, ""); i >= 0 {
			return &m.notification.items[i]
		}
	}
	return nil
}

func (m *Model) closeProfileCreate() {
	if notice := m.profileCreateNotice(); notice != nil && !notice.Critical {
		m.dismissNotificationID(notice.ID)
	}
	id := m.name
	settings := m.form == "profile-settings"
	m.name = ""
	m.form = ""
	m.failure = ""
	m.profileDialogs.fields = profileCreateState{}
	m.paths.reset()
	m.focus = "profiles.create"
	if settings {
		m.focusProfileByID(id)
	}
}

func (m *Model) profileCreateActive() *textinput.Model {
	return m.profileDialogs.fields.input(m.profileDialogs.fields.field)
}

func (p *profileCreateState) input(field int) *textinput.Model {
	switch field {
	case profileCreateDescription:
		return &p.description
	case profileCreateSource:
		return &p.source
	case profileCreateUserAgent:
		return &p.userAgent
	case profileCreateName:
		return &p.name
	}
	return nil
}

func (m *Model) profileFieldOrder() []int {
	order := []int{profileCreateName, profileCreateDescription, profileCreateSource}
	if m.profileDialogs.fields.remoteSource() || (m.form == "profile-create" && strings.TrimSpace(m.profileDialogs.fields.source.Value()) == "") {
		order = append(order, profileCreateUserAgent)
	}
	if m.profileProxyUpdatesVisible() {
		order = append(order, profileCreateProxyUpdates)
	}
	for _, action := range m.profileFormActions() {
		order = append(order, action.field)
	}
	return order
}

type profileFormAction struct {
	field int
	label string
}

func (m *Model) profileFormActions() []profileFormAction {
	actions := []profileFormAction{{profileCreateCancel, "profiles.create_cancel"}}
	submit := "profiles.create_save"
	if m.form == "profile-create" && m.importingProfile() {
		submit = "profiles.importing"
	}
	if m.form == "profile-settings" {
		submit = "profile_settings.save"
	}
	return append(actions, profileFormAction{profileCreateSave, submit})
}

func (p *profileCreateState) scrollBy(rows int) {
	p.firstRow = max(0, p.firstRow+rows)
	p.manualScroll = true
}

func (m *Model) moveProfileField(delta int) {
	order := m.profileFieldOrder()
	order = slices.DeleteFunc(order, m.profileSourceReadOnly)
	type control struct {
		field int
		id    string
	}
	var controls []control
	for _, field := range order {
		// The result sits immediately before the footer actions.
		if field == profileCreateCancel && m.profileDialogs.fields.resultOperation != 0 {
			for _, target := range m.targets {
				if strings.HasPrefix(target.ID, "notification.") {
					controls = append(controls, control{field, target.ID})
				}
			}
		}
		controls = append(controls, control{field, profileCreateFieldID(field)})
	}
	i := slices.IndexFunc(controls, func(c control) bool { return c.id == m.focus })
	if i < 0 {
		i = slices.IndexFunc(controls, func(c control) bool { return c.id == profileCreateFieldID(m.profileDialogs.fields.field) })
	}
	next := controls[(i+delta+len(controls))%len(controls)]
	m.profileCreateSetField(next.field)
	if next.id != m.focus {
		m.notification.restoreFocus = m.focus
		m.focus = next.id
	}
}

func (m *Model) profileCreateSetField(field int) {
	if m.profileSourceReadOnly(field) {
		return
	}
	m.profileDialogs.fields.manualScroll = false
	m.profileDialogs.fields.name.Blur()
	m.profileDialogs.fields.description.Blur()
	m.profileDialogs.fields.source.Blur()
	m.profileDialogs.fields.userAgent.Blur()
	m.profileDialogs.fields.field = field
	if input := m.profileCreateActive(); input != nil {
		input.Focus()
	}
	m.paths.reset()
	m.focus = profileCreateFieldID(field)
	if field == profileCreateSource {
		m.profileDialogs.fields.source.CursorEnd()
	}
}

func profileCreateFieldID(field int) string {
	switch field {
	case profileCreateDescription:
		return "profile-create.description"
	case profileCreateSource:
		return "profile-create.source"
	case profileCreateUserAgent:
		return "profile-create.user-agent"
	case profileCreateProxyUpdates:
		return profileProxyUpdatesID
	case profileCreateSave:
		return "profile-create.save"
	case profileCreateCancel:
		return "profile-create.cancel"
	default:
		return "profile-create.name"
	}
}

func (m *Model) profileCreateKey(k tea.KeyPressMsg) (bool, tea.Cmd) {
	if !m.profileFieldsForm() {
		return false, nil
	}
	if m.busy || m.quitting {
		if k.String() == "esc" && m.busy {
			m.cancelTask(false)
		}
		return true, nil
	}
	if strings.HasPrefix(m.focus, "notification.") {
		switch k.String() {
		case "enter", "space", " ":
			m.notificationAction(m.focus)
			return true, nil
		case "esc":
			m.dismissFocusedNotification()
			return true, nil
		}
	}
	if m.profileDialogs.fields.field == profileCreateProxyUpdates {
		switch k.String() {
		case "enter", "space", " ":
			if on, ok := m.profileProxyUpdateSwitch().KeyIntent(k, m.focus == profileProxyUpdatesID); ok {
				m.setProfileProxyUpdates(on)
			}
			return true, nil
		}
	}
	switch k.String() {
	case "pgup", "pgdown":
		step := max(1, m.profileDialogs.fields.pageRows)
		if k.String() == "pgup" {
			step = -step
		}
		m.profileDialogs.fields.scrollBy(step)
		return true, nil
	case "esc":
		m.closeProfileCreate()
		m.message = ""
		return true, nil
	case "tab", "shift+tab":
		if k.String() == "tab" && m.profileDialogs.fields.field == profileCreateSource {
			if value, ok := m.paths.selectedPath(); ok && value != strings.TrimSpace(m.profileDialogs.fields.source.Value()) {
				m.profileDialogs.fields.source.SetValue(value)
				m.profileDialogs.fields.source.CursorEnd()
				m.paths.reset()
				return true, nil
			}
		}
		delta := 1
		if k.String() == "shift+tab" {
			delta = -1
		}
		m.moveProfileField(delta)
		return true, textinput.Blink
	case "up", "down":
		if m.profileDialogs.fields.field == profileCreateSource && m.paths.active {
			delta := 1
			if k.String() == "up" {
				delta = -1
			}
			m.paths.move(delta)
			return true, nil
		}
		delta := 1
		if k.String() == "up" {
			delta = -1
		}
		m.moveProfileField(delta)
		return true, textinput.Blink
	case "enter":
		switch m.profileDialogs.fields.field {
		case profileCreateCancel:
			m.closeProfileCreate()
			return true, nil
		case profileCreateDescription:
			m.profileCreateSetField(profileCreateSave)
			return true, nil
		case profileCreateUserAgent:
			if m.form == "profile-create" {
				m.profileCreateSetField(profileCreateSave)
				return true, nil
			}
			fallthrough
		case profileCreateName:
			m.moveProfileField(1)
			return true, textinput.Blink
		}
		if m.pathForm() && m.browsePathDirectory() {
			return true, nil
		}
		return true, m.submitProfileCreate()
	}
	var cmd tea.Cmd
	input := m.profileCreateActive()
	if input == nil {
		return true, nil
	}
	m.profileDialogs.fields.manualScroll = false
	before := input.Value()
	*input, cmd = input.Update(k)
	if before != input.Value() {
		m.failure = ""
		if m.profileDialogs.fields.field == profileCreateSource {
			m.paths.reset()
		}
	}
	return true, cmd
}

func (m *Model) submitProfileCreate() tea.Cmd {
	if m.busy || m.quitting || m.profileDialogs.fields.submitting {
		return nil
	}
	if m.form == "profile-settings" {
		return m.saveProfileSettings()
	}
	if notice := m.profileCreateNotice(); notice != nil {
		m.dismissNotificationID(notice.ID)
	}
	m.profileDialogs.fields.resultOperation = 0
	if m.profilesNeedCore() {
		m.failure = m.tr("profiles.install_required")
		return nil
	}
	draft := app.ProfileDraft{
		Name:        strings.TrimSpace(m.profileDialogs.fields.name.Value()),
		Description: strings.TrimSpace(m.profileDialogs.fields.description.Value()),
		Address:     strings.TrimSpace(m.profileDialogs.fields.source.Value()),
		UserAgent:   m.profileDialogs.fields.effectiveUserAgent(),
	}
	source, err := resolveLocalPath(draft.Address)
	if err == nil {
		err = validateProfileSource(source)
	}
	if err != nil {
		m.profileCreateSetField(profileCreateSource)
		if draft.Address == "" {
			m.failure = m.tr("profiles.source_required")
		} else {
			m.failure = m.localizeError(err)
		}
		return nil
	}
	draft.Address = source
	m.failure = ""
	m.profileDialogs.fields.submitting = true
	return m.beginProfileImport(draft, "profile.create")
}

func (m *Model) profileCreateMouse(id string) tea.Cmd {
	if m.form == "profile-create" && id == "profile-create.cancel" && m.importingProfile() {
		m.cancelTask(false)
		return nil
	}
	if !m.profileFieldsForm() || m.busy || m.quitting {
		return nil
	}
	if m.notificationAction(id) {
		return nil
	}
	switch id {
	case "profile-create.name":
		m.profileCreateSetField(profileCreateName)
	case "profile-create.description":
		m.profileCreateSetField(profileCreateDescription)
	case "profile-create.source":
		m.profileCreateSetField(profileCreateSource)
	case "profile-create.user-agent":
		m.profileCreateSetField(profileCreateUserAgent)
	case profileProxyUpdatesID:
		if on, ok := m.profileProxyUpdateSwitch().Intent(); ok {
			m.setProfileProxyUpdates(on)
		}
		return nil
	case "profile-create.cancel":
		m.closeProfileCreate()
	case "profile-create.save":
		return m.submitProfileCreate()
	}
	return textinput.Blink
}
