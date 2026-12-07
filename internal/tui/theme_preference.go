package tui

import (
	"cmp"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/preferences"
)

type themeSavedMsg struct {
	id    uint64
	theme string
	err   error
}

func (m *Model) changeTheme(theme string) tea.Cmd {
	if m.busy || m.quitting || m.page != "settings" || m.theme == theme {
		return nil
	}
	ctx := m.newJob("theme", notificationOperation{Key: "theme", Context: m.tr("settings.theme")})
	id, backend := m.id, m.backend
	m.message = m.tr("settings.themeSaving")
	return tea.Batch(func() tea.Msg {
		return themeSavedMsg{id, theme, backend.SaveThemePreference(ctx, theme)}
	}, m.spinner.Tick)
}

func (m *Model) applyThemePreference(theme string) tea.Cmd {
	m.theme = cmp.Or(theme, preferences.ThemeDark)
	m.terminalLight = false
	if m.theme == preferences.ThemeAuto {
		return tea.RequestBackgroundColor
	}
	return nil
}

func (m *Model) effectiveTheme() string {
	if m.theme == preferences.ThemeLight || m.theme == preferences.ThemeAuto && m.terminalLight {
		return preferences.ThemeLight
	}
	return preferences.ThemeDark
}

func (m *Model) finishThemeSave(v themeSavedMsg) tea.Cmd {
	if v.err != nil {
		m.failure, m.message = m.localizeError(v.err), ""
		return nil
	}
	cmd := m.applyThemePreference(v.theme)
	m.message = m.tr("settings.themeSaved")
	return cmd
}
