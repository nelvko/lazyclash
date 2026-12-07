package tui

import (
	"cmp"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/preferences"
)

type startPageSavedMsg struct {
	id   uint64
	page string
	err  error
}

func (m *Model) changeStartPage(page string) tea.Cmd {
	if !m.pageSelectionMenuAvailable("settings") || page == cmp.Or(m.startPage, preferences.StartPageOverview) {
		return nil
	}
	ctx := m.newJob("start-page", notificationOperation{Key: "settings.startPage", Context: m.tr("settings.startPage")})
	id, backend := m.id, m.backend
	m.message = m.tr("settings.startPageSaving")
	return tea.Batch(func() tea.Msg {
		return startPageSavedMsg{id, page, backend.SaveStartPagePreference(ctx, page)}
	}, m.spinner.Tick)
}

func (m *Model) finishStartPageSave(v startPageSavedMsg) {
	if v.err != nil {
		m.failure, m.message = m.localizeError(v.err), ""
	} else {
		m.startPage = v.page
		m.message = m.tr("settings.startPageSaved")
	}
}
