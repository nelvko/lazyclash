package tui

import (
	tea "charm.land/bubbletea/v2"
	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

func (m *Model) openCoreNumber(id string) tea.Cmd {
	_, value, enabled := settingspage.NumberSetting(id, m.snapshot.CoreSettings)
	if !enabled || !m.snapshot.Installed || !m.pageSelectionMenuAvailable("settings") {
		return nil
	}
	m.focus = id
	return m.settings.Number.Open(id, value)
}

func (m *Model) updateCoreNumber(msg tea.Msg) tea.Cmd {
	change, cmd := m.settings.Number.Update(msg, m.snapshot.CoreSettings, m.snapshot.Installed)
	if change.ID != "" {
		return m.saveCoreSetting(change.ID, change.Key, change.Previous, change.Value)
	}
	return cmd
}
