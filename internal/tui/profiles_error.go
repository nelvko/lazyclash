package tui

import "strings"

// An unreadable library is not an empty library. Keep the first-load failure
// separate from the last successful snapshot, which survives refresh errors.
func (m *Model) unavailableProfiles(width int) (string, []hitRegion) {
	height := dashboardGeometry(m.dashboardOptions()).height
	state := m.initialSnapshotState()
	state.Title = m.tr("profiles.loading")
	if state.Error {
		state.Title = m.tr("profiles.unavailable")
		state.ActionID, state.ActionLabel = "page.refresh", m.tr("profiles.retry")
	}
	body := m.emptyState(width, height, state)
	return strings.Join(body.lines, "\n"), body.targets
}
