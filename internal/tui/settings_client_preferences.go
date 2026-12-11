package tui

import (
	"strconv"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/preferences"
)

const clientPreferenceForm = "client-preference"

type clientSettingSaved struct {
	id    uint64
	value preferences.ClientSettings
	err   error
}

func (m *Model) openClientSetting(key preferences.ClientSetting) tea.Cmd {
	if m.busy || m.quitting || m.page != "settings" {
		return nil
	}
	m.form, m.failure, m.clientSetting = clientPreferenceForm, "", key
	m.input.Reset()
	m.input.EchoMode = textinput.EchoNormal
	defaults := preferences.ClientSettings{}
	switch key {
	case preferences.SubscriptionUserAgent:
		m.input.Placeholder = defaults.UserAgent()
	case preferences.SubscriptionTimeout:
		m.input.Placeholder = strconv.Itoa(defaults.TimeoutSeconds())
	case preferences.ManualDelayEndpoint:
		m.input.Placeholder = defaults.DelayURL()
	}
	m.input.SetValue(m.snapshot.ClientSettings.Value(key))
	return m.focusFormInput(formInputID)
}

func (m *Model) saveClientSetting() tea.Cmd {
	key, input := m.clientSetting, m.input.Value()
	next, err := m.snapshot.ClientSettings.With(key, input)
	if err != nil {
		m.failure = m.localizeError(err)
		return m.focusFormInput(formInputID)
	}
	if next == m.snapshot.ClientSettings {
		m.closeClientSetting()
		return nil
	}
	ctx := m.newJob("client-preference")
	id, backend := m.id, m.backend
	return func() tea.Msg {
		saved, err := backend.SaveClientSetting(ctx, key, input)
		return clientSettingSaved{id, saved, err}
	}
}

func (m *Model) closeClientSetting() {
	m.form, m.failure, m.focus = "", "", string(m.clientSetting)
	m.clientSetting = ""
	m.input.Reset()
	m.input.Blur()
	m.revealContentFocus()
}

func (m *Model) acceptClientSetting(v clientSettingSaved) {
	if v.err != nil {
		m.failure = m.localizeError(v.err)
		return
	}
	m.snapshot.ClientSettings = v.value
	m.closeClientSetting()
}
