package tui

import (
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const (
	retainedLogLimit    = 200
	maxLogScrollRows    = 1 << 20
	logRecoveryDuration = 3 * time.Second
)

type logRecoveryExpiredMsg struct{ until time.Time }

type logsState struct {
	entries                         []controller.LogEntry
	document                        *logDocument
	search                          textinput.Model
	editing, paused                 bool
	live                            bool // The current log stream has completed its handshake.
	err                             error
	reconnecting                    bool
	recoveryUntil                   time.Time
	frozen                          []controller.LogEntry
	frozenFirst                     uint64
	caseSensitive, wholeWord, regex bool
	levelMenu                       bool
	level                           int // local display filter: all, info, warning, error
	singleLine, holding             bool
	first                           uint64 // identity of the oldest retained entry
	anchor                          logPosition
	unread                          int
}

func newLogsState(locales ...i18n.Localizer) logsState {
	var locale i18n.Localizer
	if len(locales) > 0 {
		locale = locales[0]
	}
	search := components.NewSearchInput(locale.T("logs.placeholder"), 256, theme.Background)
	return logsState{search: search}
}

func (s *logsState) appendEntries(entries []controller.LogEntry) {
	if s.canJumpToLatest() {
		s.unread = min(retainedLogLimit, s.unread+len(entries))
	}
	for _, entry := range entries {
		// The application owns secret redaction; sanitize terminal controls again
		// at the display boundary. A faulty backend cannot grow the UI unbounded.
		entry.Level = layout.Crop(layout.Clean(entry.Level), 16)
		message := layout.Clean(entry.Message)
		if len(message) > 4096 {
			message = string([]rune(message)[:min(1024, len([]rune(message)))]) + "…"
		}
		entry.Message = message
		s.entries = append(s.entries, entry)
	}
	if len(s.entries) > retainedLogLimit {
		s.first += uint64(len(s.entries) - retainedLogLimit)
		copy(s.entries, s.entries[len(s.entries)-retainedLogLimit:])
		s.entries = s.entries[:retainedLogLimit]
	}
}

// Freeze an independent bounded display snapshot; the live session keeps
// accepting events even when its ring evicts entries shown in this snapshot.
func (m *Model) pauseLogs() {
	if m.logs.paused {
		return
	}
	m.logs.frozen = append([]controller.LogEntry(nil), m.logs.entries...)
	m.logs.frozenFirst = m.logs.first
	m.logs.paused = true
	m.logsScroll(0)
}

func (s *logsState) canJumpToLatest() bool {
	return s.holding || s.paused
}

func (m *Model) canToggleLogPause() bool {
	if m.logs.paused {
		return true // Releasing the local display snapshot never needs a stream.
	}
	state, _ := m.corePageState()
	return m.snapshotReady && state == "" && m.runtime.active && m.logs.live
}

func (s *logsState) canClear() bool {
	return len(s.entries) > 0 || len(s.frozen) > 0
}

func (m *Model) resumeLogs() tea.Cmd {
	m.logs.paused, m.logs.frozen = false, nil
	m.resetLogsView()
	return nil
}

func (m *Model) reconnectLogs() tea.Cmd {
	if m.coreListIdle() {
		return nil
	}
	m.logs.startReconnect(nil)
	return tea.Batch(m.retryRuntime(), m.refreshCoreStatus())
}

func (s *logsState) startReconnect(err error) {
	s.live, s.reconnecting, s.err = false, true, err
	s.recoveryUntil = time.Time{}
}

func (s *logsState) resetConnection() {
	s.live, s.reconnecting, s.err = false, false, nil
	s.recoveryUntil = time.Time{}
}

func (s *logsState) connected(now time.Time) {
	if s.reconnecting {
		s.recoveryUntil = now.Add(logRecoveryDuration)
	}
	s.live, s.reconnecting, s.err = true, false, nil
}

func (s *logsState) displayEntries() ([]controller.LogEntry, uint64) {
	if s.paused {
		return s.frozen, s.frozenFirst
	}
	return s.entries, s.first
}

func (m *Model) logsActivate(id string) tea.Cmd {
	if id != "logs.search" && id != "logs.reset-search" {
		m.logs.editing = false
		m.logs.search.Blur()
	}
	switch id {
	case "logs.follow":
		if !m.canToggleLogPause() {
			return nil
		}
		if !m.logs.paused {
			m.pauseLogs()
			return nil
		}
		return m.resumeLogs()
	case "logs.search":
		m.logs.editing, m.focus, m.scroll = true, "logs.search", 0
		return m.logs.search.Focus()
	case "logs.level":
		m.openLogLevelMenu()
	case "logs.case", "logs.word", "logs.regex":
		m.toggleLogFilter(id)
	case "logs.clear":
		if !m.logs.canClear() {
			return nil
		}
		m.logs.first += uint64(len(m.logs.entries))
		m.logs.entries, m.logs.frozen = nil, nil
		m.logs.frozenFirst = m.logs.first
		m.logs.recoveryUntil = time.Time{}
		m.resetLogsView()
	case "logs.reset-filters":
		m.logs.search.Reset()
		m.logs.level = 0
		m.logs.caseSensitive, m.logs.wholeWord, m.logs.regex = false, false, false
		m.resetLogsView()
		m.focus = "logs.list"
	case "logs.reset-search":
		m.logs.search.Reset()
		m.resetLogsView()
		return m.logsActivate("logs.search")
	case "logs.latest":
		return m.resumeLogs()
	}
	return nil
}

func (m *Model) resetLogsView() {
	m.logs.holding, m.logs.unread, m.scroll = false, 0, 0
	if !m.logs.paused && m.focus == "logs.latest" {
		m.focus = "logs.list"
	}
}

func (m *Model) logsSearchKey(k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "enter", "esc", "tab", "shift+tab":
		m.logs.editing = false
		m.logs.search.Blur()
		m.focus = "logs.list"
		if k.String() == "tab" {
			m.focus = "logs.search"
			m.cycleFocus(1)
		} else if k.String() == "shift+tab" {
			m.focus = "logs.search"
			m.cycleFocus(-1)
		}
		return nil
	}
	before := m.logs.search.Value()
	var cmd tea.Cmd
	m.logs.search, cmd = m.logs.search.Update(k)
	if before != m.logs.search.Value() {
		m.resetLogsView()
	}
	return cmd
}

func (m *Model) logsKey(k tea.KeyPressMsg) (bool, tea.Cmd) {
	switch k.String() {
	case "/":
		return true, m.logsActivate("logs.search")
	case "ctrl+r":
		return true, m.reconnectLogs()
	case "f":
		return true, m.logsActivate("logs.follow")
	case "l":
		return true, m.logsActivate("logs.level")
	case "v":
		m.logs.singleLine = !m.logs.singleLine
		return true, nil
	case "ctrl+l":
		return true, m.logsActivate("logs.clear")
	case "space", " ":
		if m.focus == "logs.list" {
			return true, m.logsActivate("logs.follow")
		}
	case "up", "k", "pgup", "home", "down", "j", "pgdown":
		delta := 1
		if k.String() == "pgup" || k.String() == "pgdown" {
			delta = max(1, m.logsCapacity(dashboardBodyWidth(m.dashboardOptions()))-1)
		}
		if k.String() == "home" {
			delta = maxLogScrollRows
		}
		if k.String() == "up" || k.String() == "k" || k.String() == "pgup" || k.String() == "home" {
			delta = -delta
		}
		m.logsScroll(delta)
		return true, nil
	case "end":
		return true, m.logsActivate("logs.latest")
	}
	return false, nil
}

// Browsing pins an entry and its wrapped row without affecting capture,
// so newly appended entries, eviction, resize and layout changes cannot pull the
// reader to the tail. If the anchor expires, the oldest retained row is shown.
func (m *Model) logsScroll(delta int) {
	width := dashboardBodyWidth(m.dashboardOptions())
	doc := m.logs.documentAtWidth(width)
	view := m.logs.viewportFor(doc, width, m.logsCapacity(width))
	view.ScrollDown(max(0, min(maxLogScrollRows, delta)))
	view.ScrollUp(max(0, min(maxLogScrollRows, -delta)))
	if !m.logs.paused && view.AtBottom() {
		m.resetLogsView()
		return
	}
	m.logs.holding = true
	if len(doc.positions) > 0 {
		m.logs.anchor = doc.positions[min(view.YOffset(), len(doc.positions)-1)]
	}
	m.scroll = 0
}

func (m *Model) toggleLogFilter(id string) {
	switch id {
	case "logs.case":
		m.logs.caseSensitive = !m.logs.caseSensitive
	case "logs.word":
		m.logs.wholeWord = !m.logs.wholeWord
	case "logs.regex":
		m.logs.regex = !m.logs.regex
	}
	m.resetLogsView()
}

func (s *logsState) stopFeed() {
	s.live = false
	s.recoveryUntil = time.Time{}
}

func (s *logsState) observeCoreStatus(changed, idle, ready bool) {
	if changed || idle {
		s.resetConnection()
	}
	if idle {
		s.paused, s.frozen = false, nil
	} else if !ready {
		s.startReconnect(nil)
	}
}

func (s *logsState) observeFeed(entry *controller.LogEntry, err error, now time.Time) {
	if err != nil {
		s.startReconnect(err)
	} else if entry != nil {
		s.appendEntries([]controller.LogEntry{*entry})
		s.connected(now)
	}
}

func (s *logsState) recoveryExpiry(previous time.Time) tea.Cmd {
	until := s.recoveryUntil
	if until.IsZero() || until == previous {
		return nil
	}
	return tea.Tick(time.Until(until), func(time.Time) tea.Msg { return logRecoveryExpiredMsg{until: until} })
}

func (s *logsState) expireRecovery(msg logRecoveryExpiredMsg) {
	if s.recoveryUntil == msg.until {
		s.recoveryUntil = time.Time{}
	}
}
