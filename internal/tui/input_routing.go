package tui

import tea "charm.land/bubbletea/v2"

// Forward text and Bubbles cursor messages to the active editor. Bracketed
// paste never runs shortcuts, and transient overlays can suppress paste.
func (m *Model) forwardTextInput(msg tea.Msg) tea.Cmd {
	paste, pasted := msg.(tea.PasteMsg)
	switch {
	case m.settings.Number.ID != "":
		return m.updateCoreNumber(msg)
	case pasted && (m.notification.panel.open || m.menu.IsOpen()):
		return nil
	case m.providers.open:
		if !m.providers.editing {
			return nil
		}
		var cmd tea.Cmd
		m.providers.search, cmd = m.providers.search.Update(msg)
		if pasted {
			m.providers.viewport.GotoTop()
			m.reconcileProviders()
		}
		return cmd
	case m.ports.open:
		return m.updatePortsInput(msg)
	case m.wizard.open || m.wizard.networkOpen:
		return m.updateWizardInput(msg)
	case m.inlineInputActive():
		return m.updateInlineInput(msg)
	case m.form == "website-editor":
		return m.updateWebsiteEditorInput(msg)
	case m.form == "runtime-config":
		return m.profileDialogs.runtimeConfig.updateInput(msg)
	case m.form == "website-list" || m.form == "tun-confirm" || m.form == "profile-delete" || m.form == "profile-document":
		return nil
	case m.form != "":
		return m.forwardFormInput(msg, pasted)
	case m.page == "profiles" && m.focus == "profiles.url":
		if pasted && !m.busy && !m.quitting && !m.sidebarOpen {
			return m.profilesUI.Paste(paste)
		}
		if !pasted {
			var cmd tea.Cmd
			m.profilesUI.URL, cmd = m.profilesUI.URL.Update(msg)
			return cmd
		}
	}
	return m.forwardPageSearch(msg, pasted)
}

func (m *Model) forwardFormInput(msg tea.Msg, pasted bool) tea.Cmd {
	var cmd tea.Cmd
	if m.profileFieldsForm() {
		input := m.profileCreateActive()
		if input == nil || m.busy || m.quitting {
			return nil
		}
		if !pasted {
			*input, cmd = input.Update(msg)
			return cmd
		}
		m.profileDialogs.fields.manualScroll = false
		before := input.Value()
		*input, cmd = input.Update(msg)
		if before != input.Value() {
			m.failure = ""
			if m.profileDialogs.fields.field == profileCreateSource {
				m.paths.reset()
			}
		}
		return cmd
	}
	if pasted && (!m.input.Focused() || m.busy || m.quitting) {
		return nil
	}
	before := m.input.Value()
	m.input, cmd = m.input.Update(msg)
	if pasted && before != m.input.Value() {
		m.failure = ""
	}
	return cmd
}

func (m *Model) forwardPageSearch(msg tea.Msg, pasted bool) tea.Cmd {
	var cmd tea.Cmd
	switch {
	case m.proxies.Editing:
		frame := m.proxyFrame()
		cmd = frame.UpdateSearchInput(msg, pasted)
		return tea.Batch(m.applyProxyFrame(frame), cmd)
	case m.connections.editing:
		m.connections.search, cmd = m.connections.search.Update(msg)
		if pasted {
			m.reconcileConnections()
		}
	case m.rules.Editing:
		cmd = m.rules.UpdateInput(msg)
		if pasted {
			m.reconcileRules()
		}
	case m.logs.Editing():
		cmd = m.applyLogs(m.logs.UpdateInput(msg, m.focus))
	}
	return cmd
}
