package tui

import (
	"context"
	"fmt"
	"net"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/connections"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type connectionCloseRequest struct {
	start        time.Time
	job          uint64
	acknowledged time.Time
}

type connectionsState struct {
	search                          textinput.Model
	editing                         bool
	caseSensitive, wholeWord, regex bool

	selected         string
	selectedIndex    int
	detailViewport   *viewport.Model
	detailBounds     layout.Region
	detail           *controller.Connection
	confirming       bool
	closeRequests    map[string]connectionCloseRequest
	closedView       bool
	history          connections.History
	frozenClosed     connections.Rows
	detailHistorical bool
	detailClosedAt   time.Time
	detailGeneration uint64
	sort             connectionSort
	sortReversed     bool
	rates            connections.Rates
	paused           bool
	frozen           *controller.ConnectionSnapshot
	frozenRates      connections.Rates
	frozenAt         time.Time
	frozenPID        int
	frozenVersion    string
}

func newConnectionsState(locale i18n.Localizer) connectionsState {
	return connectionsState{search: components.NewSearchInput(locale.T("model.connection_search"), 256, theme.Background)}
}

func (m *Model) observeConnections(at time.Time) {
	snapshot := m.runtime.snapshot
	if observed := m.runtime.observed[app.RuntimeConnections]; !observed.IsZero() {
		snapshot.ObservedAt = observed
	}
	m.connections.observe(snapshot, at, m.runtime.installation)
	m.reconcileConnections()
}

func (s *connectionsState) observe(snapshot app.RuntimeSnapshot, at time.Time, installation string) {
	generation := s.history.Generation()
	s.history.Observe(snapshot, at, installation)
	if generation != s.history.Generation() {
		clear(s.closeRequests)
	}
	if s.paused {
		stale := generation != s.history.Generation() || snapshot.State != "ready" || snapshot.Connections == nil || s.frozenPID != snapshot.Service.PID || s.frozenVersion != snapshot.RunningVersion
		if !stale && s.frozen != nil {
			stale = snapshot.Connections.UploadTotal < s.frozen.UploadTotal ||
				snapshot.Connections.DownloadTotal < s.frozen.DownloadTotal ||
				s.rates.CountersReset(snapshot.Connections)
		}
		if stale {
			s.paused, s.frozen = false, nil
			s.frozenClosed = nil
			s.frozenRates = connections.Rates{}
		}
	}
	s.rates.Observe(snapshot, at)
}

// A fresh observation after DELETE can rearm a still-active connection.
func (s *connectionsState) allowCloseRetry(at time.Time) {
	for id, request := range s.closeRequests {
		if !request.acknowledged.IsZero() && at.After(request.acknowledged) {
			delete(s.closeRequests, id)
		}
	}
}

func (s *connectionsState) finishCloseRequest(result resultMsg) {
	for id, request := range s.closeRequests {
		if request.job != result.id {
			continue
		}
		if result.actionSucceeded {
			request.acknowledged = time.Now()
			s.closeRequests[id] = request
		} else {
			delete(s.closeRequests, id)
		}
	}
}

// A foreground service read can observe a stop or replacement before the stream
// receives the corresponding status event and clears its previous sample.
func (m *Model) liveConnectionSnapshot() *controller.ConnectionSnapshot {
	sample := &m.runtime.snapshot
	if !m.runtime.received || sample.State != "ready" || sample.Connections == nil {
		return nil
	}
	if m.snapshotReady {
		if state, _ := m.corePageState(); state != "" {
			return nil
		}
		current, observed := m.snapshot.Service, sample.Service
		if current.PID > 0 && observed.PID > 0 && current.PID != observed.PID {
			return nil
		}
		if current.StartTimestampMonotonic > 0 && observed.StartTimestampMonotonic > 0 && current.StartTimestampMonotonic != observed.StartTimestampMonotonic {
			return nil
		}
	}
	return sample.Connections
}

// Pause freezes the displayed sample. Close actions still use the live one.
func (m *Model) connectionSnapshot() *controller.ConnectionSnapshot {
	snapshot := m.liveConnectionSnapshot()
	if snapshot == nil {
		return nil
	}
	if m.connections.paused {
		return m.connections.frozen
	}
	return snapshot
}

func (m *Model) displayedConnectionRates() connections.Rates {
	if m.connections.paused {
		return m.connections.frozenRates
	}
	return m.connections.rates
}

func (m *Model) reconcileConnections() {
	previousIndex := m.connections.selectedIndex
	list := m.filteredConnections()
	found := false
	for index, c := range list {
		if m.connectionRowKey(c) == m.connections.selected {
			m.connections.selectedIndex, found = index, true
			break
		}
	}
	if !found {
		m.connections.selected = ""
		if len(list) > 0 {
			m.connections.selectedIndex = min(m.connections.selectedIndex, len(list)-1)
			m.connections.selected = m.connectionRowKey(list[m.connections.selectedIndex])
		}
	}
	if m.page == "connections" && m.connections.detail == nil && strings.HasPrefix(m.focus, "connection.") {
		previous := m.focus
		m.focus = "content"
		if m.connections.selected != "" {
			m.focus = "connection." + m.connections.selected
			if previous != m.focus || previousIndex != m.connections.selectedIndex {
				m.revealConnection(0)
			}
		}
	}
	if snapshot := m.liveConnectionSnapshot(); m.connections.detail != nil && snapshot != nil {
		if m.connections.detailHistorical || m.connections.detailGeneration != m.connections.history.Generation() {
			return
		}
		for _, c := range snapshot.Connections {
			if c.ID == m.connections.detail.ID && c.Start.Equal(m.connections.detail.Start) {
				copy := c
				m.connections.detail = &copy
				break
			}
		}
		if entry, ok := m.connections.history.Rows().Find(*m.connections.detail); ok {
			m.connections.detailHistorical = true
			m.connections.detailClosedAt = entry.ClosedAt
		}
	}
}
func (m *Model) detailActive() bool {
	return m.connections.detail != nil && !m.connections.detailHistorical && m.connections.detailGeneration == m.connections.history.Generation() && m.connectionActive(*m.connections.detail)
}

func (m *Model) canCloseDetail() bool {
	if m.busy || m.quitting || !m.detailActive() {
		return false
	}
	c := m.connections.detail
	r, requested := m.connections.closeRequests[c.ID]
	return !requested || !r.start.Equal(c.Start)
}

func (m *Model) connectionActive(connection controller.Connection) bool {
	snapshot := m.liveConnectionSnapshot()
	if snapshot == nil {
		return false
	}
	for _, c := range snapshot.Connections {
		if c.ID == connection.ID && c.Start.Equal(connection.Start) {
			return true
		}
	}
	return false
}
func (m *Model) canCloseAllConnections() bool {
	snapshot := m.liveConnectionSnapshot()
	return !m.connections.closedView && m.connections.detail == nil && !m.busy && !m.quitting && snapshot != nil && len(snapshot.Connections) > 0
}

func (m *Model) canClearConnectionHistory() bool {
	return m.connections.closedView && !m.busy && !m.quitting && !m.connections.confirming && m.connections.detail == nil &&
		(len(m.connections.history.Rows()) != 0 || len(m.connections.frozenClosed) != 0)
}

func (m *Model) canPauseConnections() bool {
	return !m.busy && !m.quitting && !m.connections.confirming && m.connections.detail == nil && (m.connections.paused || m.connectionSnapshot() != nil)
}
func (m *Model) focusConnectionSearch() tea.Cmd {
	m.connections.detail = nil
	m.connections.confirming = false
	m.connections.editing = true
	m.focus = "conn.search"
	m.scroll = 0
	return m.connections.search.Focus()
}
func (m *Model) connectionSearchKey(k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "enter", "esc", "tab", "shift+tab":
		m.connections.editing = false
		m.connections.search.Blur()
		m.reconcileConnections()
		if k.String() == "tab" || k.String() == "shift+tab" {
			m.focus = "conn.search"
			direction := 1
			if k.String() == "shift+tab" {
				direction = -1
			}
			m.cycleFocus(direction)
			return nil
		}
		m.focus = "connection." + m.connections.selected
		if m.connections.selected == "" {
			m.focus = "conn.search"
		}
		m.revealConnection(0)
		return nil
	}
	var cmd tea.Cmd
	m.connections.search, cmd = m.connections.search.Update(k)
	m.scroll = 0
	m.reconcileConnections()
	return cmd
}
func (m *Model) connectionKey(k tea.KeyPressMsg) (bool, tea.Cmd) {
	key := k.String()
	if m.connections.confirming {
		switch key {
		case "esc", "n":
			return true, m.connectionActivate("conn.cancel")
		case "y":
			return true, m.connectionActivate("conn.confirm")
		case "tab", "shift+tab":
			if m.focus == "conn.cancel" && m.connectionActionVisible("conn.confirm") {
				m.focus = "conn.confirm"
			} else {
				m.focus = "conn.cancel"
			}
		case "enter", "space", " ":
			return true, m.connectionActivate(m.focus)
		}
		return true, nil
	}
	if m.connections.detail != nil {
		return true, m.connectionDetailKey(k)
	}
	switch key {
	case "v":
		id := "conn.closed"
		if m.connections.closedView {
			id = "conn.active"
		}
		return true, m.connectionActivate(id)
	case "p":
		return true, m.connectionActivate("conn.pause")
	case "s":
		return true, m.connectionActivate("conn.sort")
	case "S":
		return true, m.connectionActivate("conn.reverse-sort")
	case "/":
		return true, m.focusConnectionSearch()
	case "x":
		if !m.connections.closedView {
			m.openSelectedConnection()
		}
		return true, nil
	case "down", "j", "up", "k", "home", "end", "pgup", "pgdown":
		list := m.filteredConnections()
		if len(list) == 0 {
			switch key {
			case "home", "end", "pgup", "pgdown":
				// A short terminal may put the toolbar and empty state in
				// one scrollable document. Let the shell page through it.
				return false, nil
			}
			return true, nil
		}
		index := 0
		for i, c := range list {
			if m.connectionRowKey(c) == m.connections.selected {
				index = i
				break
			}
		}
		delta := 1
		g := dashboardGeometry(m.dashboardOptions())
		page := max(1, g.height)
		if g.width < connectionTableMinWidth {
			page = max(1, page/2)
		}
		switch key {
		case "up", "k":
			delta = -1
		case "pgup":
			delta = -page
		case "pgdown":
			delta = page
		case "home":
			delta = -len(list)
		case "end":
			delta = len(list)
		}
		index = max(0, min(len(list)-1, index+delta))
		m.connections.selectedIndex = index
		m.connections.selected = m.connectionRowKey(list[index])
		m.focus = "connection." + m.connectionRowKey(list[index])
		m.revealConnection(index)
		return true, nil
	}
	return false, nil
}
func (m *Model) connectionActionVisible(id string) bool {
	return slices.ContainsFunc(m.targets, func(hit layout.Region) bool { return hit.ID == id })
}
func (m *Model) revealConnection(_ int) {
	g := dashboardGeometry(m.dashboardOptions())
	_, hits := m.connectionsBody(g.width)
	height := max(1, g.height)
	for _, hit := range hits {
		if hit.ID != "connection."+m.connections.selected {
			continue
		}
		if hit.Y < m.scroll {
			m.scroll = hit.Y
		}
		if hit.Y+hit.H > m.scroll+height {
			m.scroll = max(0, hit.Y+hit.H-height)
		}
		break
	}
}
func (m *Model) openSelectedConnection() {
	for index, c := range m.filteredConnections() {
		if m.connectionRowKey(c) == m.connections.selected {
			m.connections.selectedIndex = index
			m.connections.detailViewport = nil
			copy := c
			m.connections.detail = &copy
			m.connections.detailHistorical = m.connections.closedView
			m.connections.detailGeneration = m.connections.history.Generation()
			m.connections.detailClosedAt = time.Time{}
			if entry, ok := m.connectionClosedEntries().Find(c); m.connections.closedView && ok {
				m.connections.detailClosedAt = entry.ClosedAt
			}
			m.hover = ""
			m.focus = "conn.back"
			return
		}
	}
}
func (m *Model) selectConnectionView(id string) tea.Cmd {
	if m.connections.confirming {
		return nil
	}
	m.connections.closedView = id == "conn.closed"
	if !m.connectionSortAllowed(m.connections.sort) {
		m.connections.sort, m.connections.sortReversed = connectionSortNewest, false
	}
	m.connections.detail = nil
	m.connections.selected, m.connections.selectedIndex = "", 0
	m.scroll, m.focus = 0, id
	m.reconcileConnections()
	return nil
}

func (m *Model) connectionActivate(id string) tea.Cmd {
	if id != "conn.search" {
		m.connections.editing = false
		m.connections.search.Blur()
	}
	switch {
	case id == "conn.active" || id == "conn.closed":
		if m.connectionViewControl().Enabled(id) {
			return m.selectConnectionView(id)
		}
	case strings.HasPrefix(id, "connection."):
		m.connections.selected = strings.TrimPrefix(id, "connection.")
		m.openSelectedConnection()
	case id == "conn.search":
		return m.focusConnectionSearch()
	case id == "conn.reset-filter":
		m.connections.caseSensitive, m.connections.wholeWord, m.connections.regex = false, false, false
		return m.connectionActivate("conn.clear")
	case id == "conn.case" || id == "conn.word" || id == "conn.regex":
		if !m.busy && !m.quitting && m.connections.detail == nil && !m.connections.confirming {
			m.toggleConnectionFilter(id)
		}
	case id == "conn.retry":
		if !m.busy && !m.quitting && !m.runtime.pending && !m.connections.closedView && m.connections.detail == nil && !m.connections.confirming && len(m.filteredConnections()) == 0 && m.connectionsEmptyState().ActionID == id {
			return tea.Batch(m.retryRuntime(), m.refreshCoreStatus())
		}
		return nil
	case id == "conn.clear":
		m.connections.search.Reset()
		m.scroll = 0
		m.reconcileConnections()
		return m.focusConnectionSearch()
	case id == "conn.sort" || id == "conn.reverse-sort" || strings.HasPrefix(id, "conn.sort."):
		m.changeConnectionSort(id)
	case id == "conn.pause":
		if !m.canPauseConnections() {
			return nil
		}
		if m.connections.paused {
			m.connections.paused, m.connections.frozen = false, nil
			m.connections.frozenClosed = nil
			m.connections.frozenRates = connections.Rates{}
		} else if snapshot := m.connectionSnapshot(); snapshot != nil {
			copy := *snapshot
			copy.Connections = append([]controller.Connection(nil), snapshot.Connections...)
			for i := range copy.Connections {
				copy.Connections[i].Chains = append([]string(nil), copy.Connections[i].Chains...)
			}
			m.connections.frozen = &copy
			m.connections.frozenRates = m.connections.rates
			m.connections.frozenClosed = m.connections.history.Snapshot()
			m.connections.frozenAt = m.connectionNow()
			m.connections.frozenPID = m.runtime.snapshot.Service.PID
			m.connections.frozenVersion = m.runtime.snapshot.RunningVersion
			m.connections.paused = true
		}
		m.reconcileConnections()
		m.revealConnection(0)
	case id == "conn.clear-history":
		if m.canClearConnectionHistory() {
			m.connections.history.Clear()
			m.connections.frozenClosed = nil
			m.connections.selected, m.connections.selectedIndex = "", 0
			m.scroll, m.focus = 0, "conn.closed"
		}
	case id == "conn.close-all":
		if !m.connections.confirming && m.canCloseAllConnections() {
			m.connections.confirming = true
			m.hover, m.focus = "", "conn.cancel"
		}
	case id == "conn.back":
		m.connections.detail = nil
		m.connections.detailViewport = nil
		m.hover = ""
		m.focus = "connection." + m.connections.selected
		m.reconcileConnections()
		if m.connections.selected == "" {
			m.focus = "conn.active"
			if m.connections.closedView {
				m.focus = "conn.closed"
			}
		} else {
			m.revealConnection(0)
		}
	case id == "conn.close":
		if !m.canCloseDetail() || !m.connectionActionVisible(id) {
			return nil
		}
		c := m.connections.detail
		id, start := c.ID, c.Start
		m.hover, m.focus = "", "conn.back"
		cmd := m.begin(m.tr("connections.closing"), m.tr("connections.close_requested"), func(ctx context.Context) error {
			return m.backend.CloseObservedConnection(ctx, id, start)
		}, notificationOperation{Key: notificationKey("connection.close", id), Context: m.tr("connections.close") + " · " + id})
		if m.connections.closeRequests == nil {
			m.connections.closeRequests = make(map[string]connectionCloseRequest)
		}
		m.connections.closeRequests[id] = connectionCloseRequest{start: start, job: m.id}
		return cmd
	case id == "conn.cancel":
		m.connections.confirming = false
		m.hover, m.focus = "", "conn.close-all"
	case id == "conn.confirm":
		if !m.connections.confirming || m.busy || !m.connectionActionVisible(id) {
			return nil
		}
		available := m.canCloseAllConnections()
		m.connectionActivate("conn.cancel")
		if !available {
			m.prepareNotification("connections.close-all", m.tr("connections.close_all"))
			m.failure = m.tr("connections.close_all_unavailable")
			return nil
		}
		// The operation affects the live core, including connections hidden by
		// filtering or pause. Resume the live view to observe its result.
		m.connections.paused, m.connections.frozen = false, nil
		m.connections.frozenClosed = nil
		m.connections.frozenRates = connections.Rates{}
		return m.begin(m.tr("connections.closing_all"), m.tr("connections.close_all_requested"), m.backend.CloseAllConnections, notificationOperation{Key: "connections.close-all", Context: m.tr("connections.close_all")})
	}
	return nil
}
func connectionDestination(c controller.Connection) string {
	host := c.Metadata.Host
	if host == "" {
		host = c.Metadata.DestinationIP
	}
	return joinAddress(host, c.Metadata.DestinationPort)
}
func joinAddress(host, port string) string {
	if host == "" {
		return "--"
	}
	if port == "" || port == "0" {
		return layout.Clean(host)
	}
	return layout.Clean(net.JoinHostPort(host, port))
}
func formatBytes[T int64 | uint64](n T) string {
	if n < 0 {
		return "--"
	}
	units := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB", "EiB"}
	v := float64(n)
	i := 0
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f %s", v, units[i])
}
