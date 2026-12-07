package tui

import (
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/pages/connections"
)

// Live zero-row samples may be sorted in advance. Offline history can be sorted
// as long as this session has retained entries.
func (m *Model) canSortConnections() bool {
	return !m.coreListIdle() || (m.connections.closedView && len(m.connectionClosedEntries()) > 0)
}

// Keep keyboard focus on an actionable control if a resize hides its column.
func (m *Model) resizeConnectionSortFocus() {
	if m.focus != "conn.sort" && !strings.HasPrefix(m.focus, "conn.sort.") {
		return
	}
	if !m.canSortConnections() {
		m.focus = "conn.active"
		if m.connections.closedView {
			m.focus = "conn.closed"
		}
		return
	}
	width := dashboardBodyWidth(m.dashboardOptions())
	if width < connections.TableMinWidth {
		m.focus = "conn.sort"
		return
	}
	if _, ok := connections.SortColumn(m.focus, width, m.connections.closedView); ok {
		return
	}
	m.focus = m.connections.sort.Target(width)
	if m.focus == "" {
		m.focus = "conn.sort.destination"
	}
}

func (m *Model) changeConnectionSort(id string) {
	if m.busy || m.quitting || m.connections.detail != nil || m.connections.confirming || !m.canSortConnections() {
		return
	}
	width := dashboardBodyWidth(m.dashboardOptions())
	order := m.connections.sort
	switch id {
	case "conn.reverse-sort":
		m.connections.sortReversed = !m.connections.sortReversed
	case "conn.sort":
		// Compact cards have no headers. The next-field shortcut there can
		// also reach columns that only fit in a wider table.
		order = order.Next(width, m.connections.closedView)
		m.connections.sort, m.connections.sortReversed = order, false
		if target := m.connections.sort.Target(width); target != "" && strings.HasPrefix(m.focus, "conn.sort.") {
			m.focus = target
		}
	default:
		if choice, ok := connections.SortColumn(id, width, m.connections.closedView); ok {
			switch {
			case choice != order:
				m.connections.sort, m.connections.sortReversed = choice, false
			case !m.connections.sortReversed:
				m.connections.sortReversed = true
			default:
				m.connections.sort, m.connections.sortReversed = connections.ByNewest, false
			}
			m.reconcileConnections()
			m.scroll = 0
		}
		return
	}
	m.reconcileConnections()
	// A click should show the start of the new order. When sorting from
	// a focused row, keep the same connection in view.
	if strings.HasPrefix(m.focus, "connection.") {
		m.revealConnection(0)
	} else {
		m.scroll = 0
	}
}
