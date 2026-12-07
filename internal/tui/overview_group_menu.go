package tui

import (
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

const overviewRouteGroupTarget = "overview.routeGroup"

func (o dashboardOptions) overviewRuleGroupDropdown() dropdown {
	index, canChoose := o.overviewRouteGroup()
	if !canChoose {
		return dropdown{}
	}
	d := dropdown{Value: o.Snapshot.Groups[index].Name, CenterPopup: true, ShowCursor: true}
	for _, group := range o.Snapshot.Groups {
		if group.Name != "GLOBAL" {
			d.Items = append(d.Items, menuItem{ID: group.Name, Label: group.Name})
		}
	}
	return d
}

func (m *Model) applyOverviewGroupChoice(result menuResult) {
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
	d := m.navigationOptions().overviewRuleGroupDropdown()
	for _, item := range d.Items {
		if item.ID == result.Action {
			m.overview.group = item.ID
			m.revealOverviewGroupSelection()
			return
		}
	}
}

func (m *Model) revealOverviewGroupSelection() {
	o := m.navigationOptions()
	for _, card := range overviewCardRegionsFromModel(*m) {
		if card.ID == "overview.card.dashboard.control.routingMode" {
			if card.W < dashboardBodyWidth(o) {
				o.overviewCardHeight = card.H
			}
			// Reveal the end of the displayed path, above any row padding.
			end := card.Y + len(overviewModeCard(o, card.W).Lines) - 2
			m.revealBodyTarget(layout.Region{Y: end, H: 1})
			return
		}
	}
}

func (m *Model) reconcileOverviewGroupMenu() {
	d := m.navigationOptions().overviewRuleGroupDropdown()
	if len(d.Items) < 2 || !m.pageSelectionMenuAvailable("overview") {
		m.menu.dismiss()
		m.hover = ""
		if m.focus == overviewRouteGroupTarget {
			m.focus = "overview.card.dashboard.control.routingMode"
		}
		return
	}
	d.sync(&m.menu)
}
