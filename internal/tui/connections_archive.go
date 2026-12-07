package tui

import (
	"time"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/internal/connections"
)

func (m *Model) connectionClosedEntries() connections.Rows {
	if m.connections.paused {
		return m.connections.frozenClosed
	}
	return m.connections.history.Rows()
}

func (m *Model) connectionRowKey(c controller.Connection) string {
	if m.connections.closedView {
		return "closed." + c.ID + "." + c.Start.UTC().Format(time.RFC3339Nano)
	}
	return c.ID
}

func (m *Model) connectionRowTime(c controller.Connection) time.Time {
	if m.connections.closedView {
		if entry, ok := m.connectionClosedEntries().Find(c); ok {
			return entry.ClosedAt
		}
	}
	return m.connectionNow()
}

func (m *Model) connectionRowRate(c controller.Connection) connections.Rate {
	if m.connections.closedView {
		return connections.Rate{Upload: -1, Download: -1}
	}
	return m.displayedConnectionRates().For(c.ID)
}

func (m *Model) filteredConnections() []controller.Connection {
	match, err := m.connectionMatcher()
	if err != nil {
		return nil
	}
	now := m.connectionNow()
	rates := m.displayedConnectionRates()
	order := m.connections.sort
	var rows []connectionSortRow
	add := func(c *controller.Connection, closedAt time.Time) {
		if match(*c) {
			rows = append(rows, order.row(c, now, closedAt, rates))
		}
	}
	if m.connections.closedView {
		// A live rate for a reused ID does not belong to a historical row.
		rates = connections.Rates{}
		entries := m.connectionClosedEntries()
		for i := range entries {
			add(&entries[i].Connection, entries[i].ClosedAt)
		}
	} else if snapshot := m.connectionSnapshot(); snapshot != nil {
		for i := range snapshot.Connections {
			add(&snapshot.Connections[i], time.Time{})
		}
	}
	return order.sorted(rows, m.connections.sortReversed)
}
