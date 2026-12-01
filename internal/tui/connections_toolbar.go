package tui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

func (m *Model) connectionTabs(width int) dashboardBlock {
	return m.connectionTextTabs().layout(width)
}

func (m *Model) connectionTextTabs() TextTabs {
	active := "--"
	if snapshot := m.connectionSnapshot(); snapshot != nil {
		active = fmt.Sprint(len(snapshot.Connections))
	}
	closed := strconv.Itoa(len(m.connectionClosedEntries()))
	disabled := m.busy || m.quitting
	tabs := TextTabs{
		Items: []TextTab{
			{ID: "conn.active", Label: m.tr("connections.tab_active"), Count: active, CountWidth: 4, Disabled: disabled},
			{ID: "conn.closed", Label: m.tr("connections.tab_closed"), Count: closed,
				CountWidth: len(strconv.Itoa(connectionHistoryLimit)), Disabled: disabled},
		},
		Selected: "conn.active", Focused: m.focus, Dim: m.dashboardDimmed(), Plain: m.monochrome(),
		Compact: m.height < textTabMinBarHeight, OnSelect: m.selectConnectionView,
	}
	if m.connections.closedView {
		tabs.Selected = "conn.closed"
	}
	return tabs
}

func (m *Model) connectionSearchToolbar(width int) listSearchToolbar {
	tabs := m.connectionTextTabs()
	bar := listSearchToolbar{scope: tabs.layout(width), scopeRowHeight: tabs.rowHeight(),
		countWidth: m.connectionCountWidth(), matchingWidth: searchControlWidth(m.connectionFilterButtons())}
	if width < connectionTableMinWidth {
		bar.functions, bar.stacked = m.connectionControls(), true
	}
	return bar
}

func (m *Model) connectionSearchGeometry(width int) (fieldWidth, offset int) {
	return m.connectionSearchToolbar(width).searchGeometry(width)
}

func (m *Model) connectionTotalCount() (int, bool) {
	if m.connections.closedView {
		return len(m.connectionClosedEntries()), true
	}
	if snapshot := m.connectionSnapshot(); snapshot != nil {
		return len(snapshot.Connections), true
	}
	return 0, false
}

func (m *Model) connectionCount() string {
	total, available := m.connectionTotalCount()
	if !available {
		return ""
	}
	if strings.TrimSpace(m.connections.search.Value()) == "" {
		return strconv.Itoa(total)
	}
	return fmt.Sprintf("%d / %d", len(m.filteredConnections()), total)
}

func (m *Model) connectionCountWidth() int {
	total, available := m.connectionTotalCount()
	if !available {
		return 0
	}
	return searchCountWidth(total)
}

func (m *Model) connectionSortLabelWidth() int {
	width := ansi.StringWidth(m.tr("connections.sort", m.tr("connections.sort_oldest")))
	for order := connectionSortNewest; order < connectionSortCount; order++ {
		width = max(width, ansi.StringWidth(m.tr("connections.sort", m.tr(order.key()))))
	}
	return width + 2 // Space and direction marker.
}

// Matching controls belong to the input; scope and sort remain outside its
// frame and move together above the search on narrow terminals.
func (m *Model) connectionFilterBar(width int) dashboardBlock {
	bar := m.connectionSearchToolbar(width)
	fieldWidth, _ := bar.searchGeometry(width)
	_, err := m.connectionMatcher()
	search := m.searchToolbar("conn.search", m.tr("connections.search_placeholder"), m.connections.search,
		m.connectionFilterButtons(), fieldWidth, err != nil)
	return bar.render(search, width, m.connectionCount())
}

func (m *Model) connectionStatus() (string, string) {
	if m.connections.closedView {
		if m.connections.paused {
			return m.tr("connections.paused"), warning
		}
		return "", muted
	}
	if !m.snapshotReady {
		if m.busy {
			return m.tr("empty.loading"), muted
		}
		return m.tr("empty.read_failed"), errorColor
	}
	if m.coreListIdle() {
		return "", muted
	}
	if state, coreStatus := m.corePageState(); state != "" {
		return coreStatus, muted
	}
	if m.connections.paused && m.connectionSnapshot() != nil {
		return m.tr("connections.paused"), warning
	}
	if m.connectionSnapshot() == nil {
		if m.runtime.received && m.runtime.snapshot.State == "ready" && m.runtime.snapshot.Connections != nil {
			return m.tr("empty.loading"), muted
		}
		status := runtimeStatus(m.runtime.snapshot, m.runtime.received, m.runtime.pending, m.snapshot.Installed, m.locale)
		return status, muted
	}
	return "", muted
}
