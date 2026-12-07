package tui

import (
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/layout"
)

// An unreadable library is not an empty library. Keep the first-load failure
// separate from the last successful snapshot, which survives refresh errors.
func (m *Model) unavailableProfiles(width int) (string, []layout.Region) {
	height := dashboardGeometry(m.dashboardOptions()).height
	state := m.initialSnapshotState()
	state.Title = m.tr("profiles.loading")
	if state.Error {
		state.Title = m.tr("profiles.unavailable")
		state.ActionID, state.ActionLabel = "page.refresh", m.tr("profiles.retry")
	}
	body := m.emptyState(width, height, state)
	return strings.Join(body.Lines, "\n"), body.Targets
}
