package tui

import (
	tea "charm.land/bubbletea/v2"

	overview "github.com/nelvko/lazyclash/internal/tui/pages/overview"
)

func (m *Model) overviewWebsiteDragMouse(event tea.MouseMsg) (bool, tea.Cmd) {
	if _, wheel := event.(tea.MouseWheelMsg); wheel && m.form == "website-list" {
		return false, nil
	}
	width := m.websiteCardInnerWidth()
	if m.form == "website-list" {
		width = m.websiteListInnerWidth()
	}
	p := event.Mouse()
	result := m.overview.DragMouse(event, m.dragHit(p.X, p.Y).ID, overview.WebsiteColumns(width), m.websiteInteractionsAvailable() && !m.menu.IsOpen())
	if result.Focus != "" {
		m.tooltip.dismiss()
		m.hover, m.focus = "", result.Focus
	}
	if result.Release {
		m.hover = result.Hover
	}
	if result.From.URL != "" {
		return true, m.relocateWebsite(result.From, result.To, result.After)
	}
	return result.Handled, nil
}
