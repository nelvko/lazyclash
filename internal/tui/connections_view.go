package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/table"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const connectionTableMinWidth = 85

func (m *Model) connectionNow() time.Time {
	if m.connections.paused {
		return m.connections.frozenAt
	}
	return m.connectionObservedAt()
}

func (m *Model) connectionObservedAt() time.Time {
	if observed := m.runtime.observed[app.RuntimeConnections]; !observed.IsZero() {
		return observed
	}
	if !m.runtime.snapshot.ObservedAt.IsZero() {
		return m.runtime.snapshot.ObservedAt
	}
	return time.Now()
}

func connectionDuration(c controller.Connection, now time.Time) string {
	if c.Start.IsZero() || now.Before(c.Start) {
		return "--"
	}
	d := now.Sub(c.Start)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
	default:
		return fmt.Sprintf("%dd%02dh", int(d.Hours())/24, int(d.Hours())%24)
	}
}

func connectionSpeed(n int64) string {
	if n < 0 {
		return "--"
	}
	return formatBytes(n) + "/s"
}

func connectionRule(c controller.Connection) string {
	if c.RulePayload == "" {
		return connectionValue(c.Rule)
	}
	return layout.Clean(c.Rule + "(" + c.RulePayload + ")")
}

func connectionChain(c controller.Connection) string {
	// Mihomo returns the outbound first; display the routing path from the
	// policy group to the final outbound, as in desktop connection inspectors.
	chain := make([]string, len(c.Chains))
	for i, name := range c.Chains {
		chain[len(chain)-1-i] = layout.Clean(name)
	}
	return connectionValue(strings.Join(chain, " → "))
}

func connectionChainCell(c controller.Connection, width int) string {
	chain := connectionChain(c)
	if ansi.StringWidth(chain) <= width || len(c.Chains) == 0 {
		return layout.Crop(chain, width)
	}
	// The outbound is the meaningful end of a routed chain. Drop intermediate
	// groups before shortening its name; details retain the complete path.
	outbound := connectionValue(c.Chains[0])
	if ansi.StringWidth(outbound)+4 <= width {
		return "… → " + outbound
	}
	return layout.Crop(outbound, width)
}

func connectionValue(s string) string {
	if strings.TrimSpace(s) == "" {
		return "--"
	}
	return layout.Clean(s)
}

func (m *Model) connectionControls() layout.Block {
	o := m.searchControlOptions("conn.sort")
	o.Kind, o.Selectable = components.ButtonText, true
	o.Disabled = m.busy || m.quitting || !m.canSortConnections()
	o.Compact, o.AlignLeft = true, true
	o.Width = m.connectionSortLabelWidth()
	value := components.Button(m.connectionSortLabel(), o)
	b := layout.Block{Lines: []string{value}}
	if !o.Disabled {
		b.Targets = []layout.Region{{ID: "conn.sort", W: ansi.StringWidth(value), H: 1}}
	}
	return b
}

func (m *Model) connectionToolbarRows(width int) int {
	rows := m.connectionSearchToolbar(width).Rows(width) + 1
	if status, _ := m.connectionStatus(); status != "" {
		rows++
	}
	return rows
}

func (m *Model) connectionSearchWidth(width int) int {
	fieldWidth, _ := m.connectionSearchGeometry(width)
	return components.InputFieldTextWidth(fieldWidth, components.SearchControlWidth(m.connectionFilterButtons()), true)
}

func (m *Model) connectionsToolbar(width, rows int) layout.Block {
	b := m.connectionFilterBar(width)
	status, color := m.connectionStatus()
	if status != "" {
		b.Lines = append(b.Lines, theme.Render(layout.Crop(status, width), color, theme.Background, false))
	}
	if width >= connectionTableMinWidth {
		b.Append(m.connectionTable(nil, width))
	} else {
		b.Lines = append(b.Lines, theme.Render(strings.Repeat("─", width), theme.Divider, theme.Background, false))
	}
	b.Lines = b.Lines[:min(rows, len(b.Lines))]
	var visible []layout.Region
	for _, hit := range b.Targets {
		if clipped, ok := layout.Clip(hit, 0, 0, width, len(b.Lines)); ok {
			visible = append(visible, clipped)
		}
	}
	b.Targets = visible
	return b
}

func connectionNumberCell(value string, width int) string {
	value = layout.Crop(value, width)
	return strings.Repeat(" ", max(0, width-ansi.StringWidth(value))) + value
}

func (m *Model) connectionRowSelected(c controller.Connection) bool {
	if detail := m.connections.detail; detail != nil {
		// The list may select a neighbor when the inspected connection ends.
		return m.connections.detailGeneration == m.connections.history.Generation() &&
			detail.ID == c.ID && detail.Start.Equal(c.Start)
	}
	return m.connectionRowKey(c) == m.connections.selected
}

// Bubbles table handles cell sizing, ANSI-aware truncation and selection. The
// dashboard retains the only scrolling viewport and maps rows to opaque IDs.
func (m *Model) connectionTable(list []controller.Connection, width int) layout.Block {
	columns, chainColumn, numericColumn := m.connectionColumns(width)
	var rows []table.Row
	for _, c := range list {
		marker := " "
		if m.connectionRowSelected(c) {
			marker = "▌"
		}
		if m.focus == "connection."+m.connectionRowKey(c) {
			marker = "›"
		}
		row := table.Row{marker, connectionDestination(c), strings.ToUpper(layout.Clean(c.Metadata.Network))}
		if width >= 125 {
			row = append(row, connectionValue(c.Metadata.Process))
		}
		row = append(row, connectionChainCell(c, columns[chainColumn].Width))
		if width >= 125 {
			row = append(row, connectionRule(c))
		}
		rate := m.connectionRowRate(c)
		row = append(row, connectionSpeed(rate.Download), connectionSpeed(rate.Upload))
		if width >= 155 {
			row = append(row, formatBytes(c.Download), formatBytes(c.Upload))
		}
		row = append(row, connectionDuration(c, m.connectionRowTime(c)))
		for index := numericColumn; index < len(row); index++ {
			row[index] = connectionNumberCell(row[index], columns[index].Width)
		}
		rows = append(rows, row)
	}
	headers, hits := m.connectionHeaders(columns, numericColumn)
	t := table.New(table.WithColumns(headers), table.WithRows(rows), table.WithWidth(width), table.WithHeight(max(2, len(rows)+1)), table.WithStyles(table.Styles{
		Header: lipgloss.NewStyle().PaddingRight(1), Cell: lipgloss.NewStyle().PaddingRight(1), Selected: lipgloss.NewStyle(),
	}))
	lines := strings.Split(t.View(), "\n")[:len(rows)+1]
	lines[0] = theme.Render(lines[0], theme.Muted, theme.Panel, false)
	for i, c := range list {
		surface := theme.Background
		if m.connectionRowSelected(c) {
			surface = theme.SelectionBackground
		}
		if m.hover == "connection."+m.connectionRowKey(c) {
			surface = theme.HoverBackground
		}
		lines[i+1] = m.connectionRowLine(lines[i+1], surface, width, m.focus == "connection."+m.connectionRowKey(c))
	}
	return layout.Block{Lines: lines, Targets: hits}
}

func (m *Model) compactConnectionRows(c controller.Connection, width int) []string {
	id, surface, marker := "connection."+m.connectionRowKey(c), theme.Background, "  "
	if m.connectionRowSelected(c) {
		surface, marker = theme.Panel, "▌ "
	}
	if m.hover == id {
		surface = theme.HoverBackground
	}
	if m.focus == id {
		marker = "› "
	}
	rate := m.connectionRowRate(c)
	first := marker + connectionDestination(c) + " · " + strings.ToUpper(layout.Clean(c.Metadata.Network))
	second := "  ↓ " + connectionSpeed(rate.Download) + " ↑ " + connectionSpeed(rate.Upload) + " · " + connectionValue(c.Metadata.Process) + " · " + connectionChain(c) + " · " + connectionRule(c) + " · " + connectionDuration(c, m.connectionRowTime(c))
	return []string{m.connectionRowLine(first, surface, width, m.focus == id), theme.Render(layout.Pad(second, width), theme.Muted, surface, false)}
}

func (m *Model) connectionRowLine(line, surface string, width int, focused bool) string {
	line = layout.Pad(line, width)
	if !focused {
		return theme.Render(line, theme.Foreground, surface, false)
	}
	if m.effectiveTheme() == preferences.ThemeDark {
		return theme.Render(line, theme.Focus, surface, false)
	}
	// Both layouts reserve the first cell for the focus marker.
	return theme.Render(ansi.Cut(line, 0, 1), theme.Focus, surface, false) + theme.Render(ansi.Cut(line, 1, width), theme.Foreground, surface, false)
}

func (m *Model) connectionsBody(width int) (string, []layout.Region) {
	var lines []string
	var hits []layout.Region
	addText := func(s, color string) {
		lines = append(lines, strings.Split(layout.Wrap(theme.Render(layout.Clean(s), color, theme.Background, false), max(1, width)), "\n")...)
	}
	if m.dashboardOptions().BodyTopRows == 0 {
		bar := m.connectionsToolbar(width, m.connectionToolbarRows(width))
		lines, hits = bar.Lines, bar.Targets
	}
	list := m.filteredConnections()
	if len(list) == 0 {
		body := m.emptyState(width, max(2, dashboardGeometry(m.dashboardOptions()).height-len(lines)), m.connectionsEmptyState())
		for _, target := range body.Targets {
			target.Y += len(lines)
			hits = append(hits, target)
		}
		lines = append(lines, body.Lines...)
		return strings.Join(lines, "\n"), hits
	}
	for _, diagnostic := range []struct {
		message string
		err     error
	}{{m.runtime.snapshot.Error, m.runtime.snapshot.Diagnostic}, {m.runtime.snapshot.ConnectionsError, m.runtime.snapshot.ConnectionsDiagnostic}} {
		if !m.connections.closedView && diagnostic.message != "" {
			addText(m.locale.Diagnostic(diagnostic.message, diagnostic.err), theme.Error)
		}
	}
	// Keep logical rows and hit regions for the dashboard's shared navigation,
	// but let Bubbles size and render only the visible part of a busy list.
	rowHeight := 1
	if width < connectionTableMinWidth {
		rowHeight = 2
	}
	prefix := len(lines)
	height := max(1, dashboardGeometry(m.dashboardOptions()).height)
	start := max(0, min(m.scroll, max(0, prefix+len(list)*rowHeight-height)))
	first := min(len(list), max(0, (start-prefix)/rowHeight))
	end := min(len(list), max(first, (start+height-prefix+rowHeight-1)/rowHeight))
	var tableRows []string
	if width >= connectionTableMinWidth && end > first {
		tableRows = m.connectionTable(list[first:end], width).Lines[1:]
	}
	for i, c := range list {
		row := len(lines)
		if i < first || i >= end {
			lines = append(lines, make([]string, rowHeight)...)
		} else if width >= connectionTableMinWidth {
			lines = append(lines, tableRows[i-first])
		} else {
			lines = append(lines, m.compactConnectionRows(c, width)...)
		}
		hits = append(hits, layout.Region{ID: "connection." + m.connectionRowKey(c), Y: row, W: width, H: len(lines) - row})
	}
	return strings.Join(lines, "\n"), hits
}

func (m *Model) connectionsEmptyState() components.EmptyStateOptions {
	state := components.EmptyStateOptions{Title: m.tr("connections.empty")}
	if m.connections.closedView {
		state.Title = m.tr("connections.closed_empty")
	}
	if strings.TrimSpace(m.connections.search.Value()) != "" {
		if _, err := m.connectionMatcher(); err != nil {
			return components.EmptyStateOptions{Title: m.tr("connections.invalid_regex"), Error: true,
				ActionID: "conn.reset-filter", ActionLabel: m.tr("empty.clear_filters")}
		}
		if total, _ := m.connectionTotalCount(); total > 0 {
			state = components.EmptyStateOptions{Title: m.tr("connections.no_matches"),
				ActionID: "conn.reset-filter", ActionLabel: m.tr("empty.clear_filters")}
		}
	}
	if m.connections.closedView {
		return state
	}
	if m.coreListIdle() {
		return components.EmptyStateOptions{Title: m.tr("connections.core_idle")}
	}
	if core, ok := m.coreEmptyState(); ok {
		if core.Error {
			core.InlineAction = true
			if core.ActionID == "" {
				core.ActionID, core.ActionLabel, core.Disabled = "conn.retry", m.tr("empty.retry"), m.runtime.pending
			}
		}
		return core
	}
	for _, diagnostic := range []struct {
		message string
		err     error
	}{{m.runtime.snapshot.Error, m.runtime.snapshot.Diagnostic}, {m.runtime.snapshot.ConnectionsError, m.runtime.snapshot.ConnectionsDiagnostic}} {
		if diagnostic.message != "" {
			return components.EmptyStateOptions{Title: m.tr("empty.read_failed"), Detail: m.locale.Diagnostic(diagnostic.message, diagnostic.err),
				ActionID: "conn.retry", ActionLabel: m.tr("empty.retry"), InlineAction: true, Error: true, Disabled: m.runtime.pending}
		}
	}
	if m.connectionSnapshot() == nil {
		state.Title = m.tr("connections.loading")
		if m.runtime.received && (m.runtime.snapshot.State == "unavailable" || m.runtime.snapshot.State == "unsupported") {
			state.Title, state.Error = m.tr("empty.read_failed"), true
			state.Detail = m.tr("connections.unavailable_hint")
			state.ActionID, state.ActionLabel, state.Disabled = "conn.retry", m.tr("empty.retry"), m.runtime.pending
			state.InlineAction = true
		}
		return state
	}
	return state
}
