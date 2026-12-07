package tui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func (m *Model) connectionViewControl() components.SegmentedControl {
	active := "--"
	if snapshot := m.connectionSnapshot(); snapshot != nil {
		active = fmt.Sprint(len(snapshot.Connections))
	}
	closed := strconv.Itoa(len(m.connectionClosedEntries()))
	control := components.SegmentedControl{
		Items: []components.Segment{
			{ID: "conn.active", Label: m.tr("connections.tab_active"), Count: active},
			{ID: "conn.closed", Label: m.tr("connections.tab_closed"), Count: closed},
		},
		Selected: "conn.active", Focused: m.focus, Hovered: m.hover, Disabled: m.busy || m.quitting,
		Dim: m.dashboardDimmed(), Plain: m.monochrome(),
	}
	if m.connections.closedView {
		control.Selected = "conn.closed"
	}
	return control
}

func (m *Model) connectionSearchToolbar(width int) components.SearchToolbar {
	bar := components.SearchToolbar{Scope: m.connectionViewControl().Layout(width),
		CountWidth: m.connectionCountWidth(), MatchingWidth: components.SearchControlWidth(m.connectionFilterButtons())}
	if width < connectionTableMinWidth {
		bar.Stacked = true
		if !m.coreListIdle() || len(m.connectionClosedEntries()) > 0 {
			bar.Functions = m.connectionControls()
		}
	}
	return bar
}

func (m *Model) connectionSearchGeometry(width int) (fieldWidth, offset int) {
	return m.connectionSearchToolbar(width).SearchGeometry(width)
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
	total := len(m.connectionClosedEntries())
	if snapshot := m.connectionSnapshot(); snapshot != nil {
		total = max(total, len(snapshot.Connections))
	}
	return components.SearchCountWidth(total)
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
func (m *Model) connectionFilterBar(width int) layout.Block {
	bar := m.connectionSearchToolbar(width)
	fieldWidth, _ := bar.SearchGeometry(width)
	_, err := m.connectionMatcher()
	search := m.searchToolbar("conn.search", m.tr("connections.search_placeholder"), m.connections.search,
		m.connectionFilterButtons(), fieldWidth, err != nil)
	return bar.Render(search, width, m.connectionCount())
}

func (m *Model) connectionStatus() (string, string) {
	if m.connections.paused && (m.connections.closedView || m.connectionSnapshot() != nil) {
		return m.tr("connections.paused"), theme.Warning
	}
	return "", theme.Muted
}
