package tui

import (
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/pages/connections"
)

func (m *Model) connectionSource() connections.Source {
	return connections.Source{Live: m.connectionSnapshot(), Archive: m.connectionClosedEntries(),
		Closed: m.connections.closedView, Rates: m.connections.capture.DisplayRates(), ObservedAt: m.connectionNow()}
}

func (m *Model) connectionListView() connections.ListView {
	return connections.ListView{Source: m.connectionSource(), Locale: m.locale, ControlState: m.searchControls(),
		Selected: m.connections.selected, Detail: m.connections.detail, DetailCurrent: m.connections.detailGeneration == m.connections.capture.Generation(),
		Order: m.connections.sort, Reversed: m.connections.sortReversed, CanSort: m.canSortConnections(), Light: m.effectiveTheme() == preferences.ThemeLight}
}

func (m *Model) filteredConnections() []controller.Connection {
	return m.connectionSource().Filter(m.connectionFilter(), m.connections.sort, m.connections.sortReversed)
}

func (m *Model) connectionClosedEntries() connections.Rows {
	return m.connections.capture.Archive()
}

func (m *Model) connectionRowKey(c controller.Connection) string {
	return connections.RowKey(c, m.connections.closedView)
}
