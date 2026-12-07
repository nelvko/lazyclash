package tui

import tea "charm.land/bubbletea/v2"

// A plain wheel event changes the viewport, not the data or keyboard focus.
// Popups and notifications keep their normal event and visibility handling.
func (m *Model) updateProxyWheel(event tea.MouseWheelMsg) bool {
	if m.page != "proxies" || m.menu.IsOpen() || m.ports.open || m.wizard.open || m.wizard.networkOpen || m.form != "" || m.notification.needsMouseUpdate() {
		return false
	}
	scroll, hover, sidebarOffset := m.scroll, m.hover, m.sidebar.viewport.YOffset()
	openTip := m.tooltip.open
	m.mouse(event)
	g := dashboardGeometry(m.dashboardOptions())
	m.scroll = min(m.scroll, max(0, m.total-g.height))
	if m.scroll != scroll || m.hover != hover || m.sidebar.viewport.YOffset() != sidebarOffset || m.tooltip.open != openTip {
		m.renderLayout()
	}
	return true
}
