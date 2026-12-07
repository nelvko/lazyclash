package tui

func (m *Model) openOverviewSettings(section, target string) {
	m.browsePage("settings")
	m.settings.Shortcut = section
	m.settings.PointerFocus = false
	m.focus = target

	o := m.navigationOptions()
	left, _, _ := o.settingsView().Columns(dashboardBodyWidth(o))
	for _, card := range left.Sections {
		if card.ID == section {
			card.H = min(card.H, max(1, dashboardGeometry(o).height))
			m.revealBodyTarget(card)
			break
		}
	}
	m.revealContentFocus()
}
