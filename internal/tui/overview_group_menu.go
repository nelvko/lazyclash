package tui

import (
	"github.com/nelvko/lazyclash/internal/tui/components"
	overview "github.com/nelvko/lazyclash/internal/tui/pages/overview"
)

func (m *Model) applyOverviewGroupChoice(result components.MenuResult) {
	if !result.Closed {
		return
	}
	m.hover = ""
	if !m.pageSelectionMenuAvailable("overview") {
		return
	}
	if result.Action == "" {
		m.revealOverviewGroupSelection()
		return
	}
	d := m.overviewFrame().RuleGroupDropdown()
	for _, item := range d.Items {
		if item.ID == result.Action {
			m.overview.Group = item.ID
			m.revealOverviewGroupSelection()
			return
		}
	}
}

func (m *Model) revealOverviewGroupSelection() {
	o := m.navigationOptions()
	g := dashboardGeometry(o)
	if target, ok := o.overviewView(g).RouteEnd(g.width); ok {
		m.revealBodyTarget(target)
	}
}

func (m *Model) reconcileOverviewGroupMenu() {
	d := m.overviewFrame().RuleGroupDropdown()
	if len(d.Items) < 2 || !m.pageSelectionMenuAvailable("overview") {
		m.menu.Dismiss()
		m.hover = ""
		if m.focus == overview.RouteGroupID {
			m.focus = "overview.card.dashboard.control.routingMode"
		}
		return
	}
	d.Sync(&m.menu)
}
