package tui

import (
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/connections"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func (m *Model) connectionNow() time.Time {
	return m.connections.capture.DisplayTime(m.connectionObservedAt())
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

func (m *Model) connectionControls() layout.Block {
	o := m.searchControlOptions("conn.sort")
	o.Kind, o.Selectable = components.ButtonText, true
	o.Disabled = m.busy || m.quitting || !m.canSortConnections()
	o.Compact, o.AlignLeft = true, true
	o.Width = connections.SortLabelWidth(m.locale)
	value := components.Button(m.connections.sort.Label(m.connections.sortReversed, m.locale), o)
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
	if width >= connections.TableMinWidth {
		b.Append(m.connectionListView().Table(nil, width))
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
	body := layout.Block{Lines: lines, Targets: hits}
	view := m.connectionListView()
	view.FillViewport(&body, list, width, dashboardGeometry(m.dashboardOptions()).height, m.scroll)
	return strings.Join(body.Lines, "\n"), body.Targets
}

func (m *Model) connectionsEmptyState() components.EmptyStateOptions {
	state := components.EmptyStateOptions{Title: m.tr("connections.empty")}
	if m.connections.closedView {
		state.Title = m.tr("connections.closed_empty")
	}
	if strings.TrimSpace(m.connections.search.Value()) != "" {
		if _, err := m.connectionFilter().Matcher(); err != nil {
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
				core.ActionKind = components.ButtonPrimary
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
				ActionID: "conn.retry", ActionLabel: m.tr("empty.retry"), ActionKind: components.ButtonPrimary, InlineAction: true, Error: true, Disabled: m.runtime.pending}
		}
	}
	if m.connectionSnapshot() == nil {
		state.Title = m.tr("connections.loading")
		if m.runtime.received && (m.runtime.snapshot.State == "unavailable" || m.runtime.snapshot.State == "unsupported") {
			state.Title, state.Error = m.tr("empty.read_failed"), true
			state.Detail = m.tr("connections.unavailable_hint")
			state.ActionID, state.ActionLabel, state.Disabled = "conn.retry", m.tr("empty.retry"), m.runtime.pending
			state.ActionKind, state.InlineAction = components.ButtonPrimary, true
		}
		return state
	}
	return state
}
