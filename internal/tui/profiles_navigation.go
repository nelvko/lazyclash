package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
)

// openProfileLibrary takes an empty-state action directly to its next step.
func (m *Model) openProfileLibrary() tea.Cmd {
	if m.busy || m.quitting {
		return nil
	}
	m.navigate("profiles")
	if m.snapshot.Applied != "" || m.profilesNeedCore() {
		return nil
	}
	if !profileview.HasSaved(m.snapshot.Profiles) {
		m.scroll = 0
		_, cmd := m.profileAction("profiles.url")
		return cmd
	}
	if !strings.HasPrefix(m.focus, "profile.") {
		m.profilesUI.Blur()
		m.focusProfileControl("profile.0")
	}
	return nil
}

func (m *Model) profileGridKey(k tea.KeyPressMsg) bool {
	if m.page != "profiles" || m.form != "" || m.profilesUI.Editing ||
		m.sidebarOpen || strings.HasPrefix(m.focus, "nav.") || m.quitting ||
		m.ports.open || m.wizard.open || m.wizard.networkOpen {
		return false
	}
	grid := m.profileView().Grid(dashboardBodyWidth(m.dashboardOptions()))
	card, ok := grid.Move(k.String(), m.focus)
	if ok {
		m.focus = card.ID
		m.revealBodyTarget(card)
	}
	return ok
}
