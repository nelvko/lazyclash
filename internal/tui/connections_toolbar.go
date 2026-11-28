package tui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

func (m *Model) connectionTabs(width int) dashboardBlock {
	active := "--"
	if snapshot := m.connectionSnapshot(); snapshot != nil {
		active = fmt.Sprint(len(snapshot.Connections))
	}
	labels := []string{m.tr("connections.tab_active", active), m.tr("connections.tab_closed", fmt.Sprint(len(m.connectionClosedEntries())))}
	minimum := max(ansi.StringWidth(labels[0]), ansi.StringWidth(labels[1]),
		ansi.StringWidth(m.tr("connections.tab_active", "9999")), ansi.StringWidth(m.tr("connections.tab_closed", "500")))
	var b dashboardBlock
	line := ""
	for i, id := range []string{"conn.active", "conn.closed"} {
		o := m.searchControlOptions(id)
		o.Selectable, o.Selected, o.Width = true, m.connections.closedView == (i == 1), minimum
		o.Compact = true
		o.Disabled = m.busy || m.quitting
		value := renderButton(labels[i], o)
		if line != "" && ansi.StringWidth(line)+ansi.StringWidth(value) > width {
			b.lines = append(b.lines, cellCrop(line, width))
			line = ""
		}
		if !o.Disabled {
			b.targets = append(b.targets, hitRegion{ID: id, X: ansi.StringWidth(line), Y: len(b.lines), W: ansi.StringWidth(value), H: 1})
		}
		line += value
	}
	b.lines = append(b.lines, cellCrop(line, width))
	return b
}

func (m *Model) connectionSearchToolbar(width int) listSearchToolbar {
	bar := listSearchToolbar{scope: m.connectionTabs(width),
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
	if strings.TrimSpace(m.connections.search.Value()) == "" {
		return ""
	}
	total, available := m.connectionTotalCount()
	if !available {
		return ""
	}
	return fmt.Sprintf("%d / %d", len(m.filteredConnections()), total)
}

// Keep space for the filtered ratio even while it is hidden, so typing cannot
// resize the frame. Sorting reserves its longest label for the same reason.
func (m *Model) connectionCountWidth() int {
	total, available := m.connectionTotalCount()
	if !available {
		return 0
	}
	return 2*len(strconv.Itoa(total)) + 3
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
	count := m.connectionCount()
	return bar.render(search, width, count, count)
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
