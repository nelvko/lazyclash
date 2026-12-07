package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

func redesignedLogsModel(width, height, count int) Model {
	m := logsModel()
	m.width, m.height = width, height
	for n := 0; n < count; n++ {
		m.logs.appendEntries([]controller.LogEntry{{Time: time.Unix(int64(n), 0), Level: "info", Message: fmt.Sprintf("event-%03d 中文🚀", n)}})
	}
	m.syncRuntime()
	primeLogRuntime(&m)
	m.layout()
	return m
}

func logReadingView(m Model) string {
	width := dashboardBodyWidth(m.dashboardOptions())
	v := m.logs.viewportFor(m.logs.documentAtWidth(width), width, m.logsCapacity(width))
	return ansi.Strip(v.View())
}

func TestLogsReuseDocumentWhileReadingFrozenEntries(t *testing.T) {
	m := redesignedLogsModel(120, 32, retainedLogLimit)
	defer m.stopRuntime()
	width := dashboardBodyWidth(m.dashboardOptions())
	m.pauseLogs()
	frozen := m.logs.documentAtWidth(width)
	m.logsScroll(-5)
	m.logs.appendEntries([]controller.LogEntry{{Level: "warning", Message: "newest event"}})
	if m.logs.documentAtWidth(width) != frozen {
		t.Fatal("browsing or live ring eviction rebuilt the paused log document")
	}
	m.resumeLogs()
	live := m.logs.documentAtWidth(width)
	if live == frozen || !strings.Contains(live.lines[len(live.lines)-1], "newest event") {
		t.Fatal("resuming did not render the new live tail")
	}
	m.logs.search.SetValue("missing")
	if filtered := m.logs.documentAtWidth(width); filtered == live || filtered.matched != 0 {
		t.Fatal("search retained stale cached rows")
	}
}

func TestLogsBrowsingPinsVisibleRowsWhileCaptureContinuesAndEntriesExpire(t *testing.T) {
	m := redesignedLogsModel(120, 32, retainedLogLimit)
	defer m.stopRuntime()
	ctx, generation := m.runtime.ctx, m.runtime.generation
	m.logsScroll(-20)
	before := logReadingView(m)
	anchor := m.logs.anchor
	for n := retainedLogLimit; n < retainedLogLimit+12; n++ {
		acceptLogFixture(&m, generation, controller.LogEntry{Level: "info", Message: fmt.Sprintf("event-%03d", n)})
	}
	if got := logReadingView(m); got != before || m.logs.anchor != anchor {
		t.Fatalf("incoming entries moved the pinned reading view:\nbefore:\n%s\nafter:\n%s", before, got)
	}
	if !m.runtime.active || m.logs.paused || ctx.Err() != nil || m.runtime.generation != generation || m.logs.unread != 12 {
		t.Fatal("browsing changed capture ownership or failed to count new events")
	}
	if cmd := m.logsActivate("logs.latest"); cmd != nil || m.logs.holding || m.logs.unread != 0 || m.runtime.generation != generation {
		t.Fatal("returning to the live tail restarted capture or kept the unread state")
	}
	if !strings.Contains(logReadingView(m), "event-211") {
		t.Fatal("returning to latest did not reveal the newest event")
	}
	m.logsKey(special(tea.KeyHome))
	m.logs.appendEntries([]controller.LogEntry{{Level: "info", Message: "event-212"}, {Level: "info", Message: "event-213"}})
	got := logReadingView(m)
	if !strings.Contains(got, "event-014") || strings.Contains(got, "event-212") {
		t.Fatalf("expired anchor did not fall back to the oldest retained event:\n%s", got)
	}
	m.logs.appendEntries(make([]controller.LogEntry, retainedLogLimit+20))
	if m.logs.unread != retainedLogLimit || len(m.logs.entries) != retainedLogLimit {
		t.Fatal("unread count or retained storage grew beyond the visible retention bound")
	}
}

func TestLogsPinnedEntrySurvivesResizeAndWrapToggle(t *testing.T) {
	m := redesignedLogsModel(80, 24, 0)
	defer m.stopRuntime()
	for n := 0; n < 40; n++ {
		m.logs.appendEntries([]controller.LogEntry{{Level: "info", Message: fmt.Sprintf("event-%03d ", n) + strings.Repeat("中文🚀 segment ", 16)}})
	}
	m.logs.holding, m.logs.anchor = true, logPosition{entry: 8, row: 4}
	ctx, generation := m.runtime.ctx, m.runtime.generation
	for _, size := range [][2]int{{160, 45}, {40, 16}, {120, 32}, {5, 2}, {80, 24}} {
		m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		assertCanvas(t, m.screen, size[0], size[1])
		assertRegions(t, m.targets, size[0], size[1])
		if ctx.Err() != nil || m.runtime.generation != generation || m.logs.anchor.entry != 8 || !m.logs.holding {
			t.Fatal("resize replaced capture or the pinned event")
		}
		width := dashboardBodyWidth(m.dashboardOptions())
		doc := m.logs.documentAtWidth(width)
		view := m.logs.viewportFor(doc, width, m.logsCapacity(width))
		if got := doc.positions[view.YOffset()].entry; got != 8 {
			t.Fatalf("%v reflow skipped the anchored event: got entry %d", size, got)
		}
	}
	m, _ = update(m, key("v"))
	doc := m.logs.documentAtWidth(76)
	view := m.logs.viewportFor(doc, 76, 15)
	if !m.logs.singleLine || !strings.HasPrefix(ansi.Strip(view.View()), "--:--:--  INFO   event-008") {
		t.Fatalf("single-line layout skipped or hid the pinned event:\n%s", ansi.Strip(view.View()))
	}
	m, _ = update(m, key("v"))
	if m.logs.singleLine || m.logs.anchor.entry != 8 || m.runtime.generation != generation {
		t.Fatal("restoring wrapping discarded the pinned event or restarted capture")
	}
}

func TestLogsLevelAndTextFiltersKeepOnlyMatchingCoreEvents(t *testing.T) {
	m := logsModel()
	for _, entry := range []controller.LogEntry{
		{Level: "info", Message: "Alpha message"}, {Level: "warning", Message: "Alpha warning"},
		{Level: "warn", Message: "Alpha alias"}, {Level: "error", Message: "Alpha error"},
		{Level: "fatal", Message: "Alpha fatal"}, {Level: "debug", Message: "Alpha debug"},
	} {
		m.logs.appendEntries([]controller.LogEntry{entry})
	}
	for _, tc := range []struct {
		level int
		query string
		want  []string
	}{
		{0, "aLpHa", []string{"info", "warning", "warn", "error", "fatal", "debug"}},
		{1, "", []string{"info"}},
		{2, "", []string{"warning", "warn"}},
		{3, "alpha", []string{"error", "fatal"}},
		{3, "nonexistent", nil},
	} {
		m.logs.level = tc.level
		m.logs.search.SetValue(tc.query)
		var got []string
		for _, entry := range m.logs.entries {
			if m.logs.matches(entry) {
				got = append(got, entry.Level)
			}
		}
		if strings.Join(got, ",") != strings.Join(tc.want, ",") {
			t.Fatalf("level=%d query=%q: got %v; want %v", tc.level, tc.query, got, tc.want)
		}
	}

}

func TestLogsClearOnlyRemovesRetainedEntriesAndPreservesStreamAndFilters(t *testing.T) {
	m := redesignedLogsModel(120, 32, 20)
	defer m.stopRuntime()
	m.logs.search.SetValue("Needle")
	m.logs.level, m.logs.singleLine = 3, true
	m.logs.holding, m.logs.unread = true, 7
	ctx, generation := m.runtime.ctx, m.runtime.generation
	if cmd := m.logsActivate("logs.clear"); cmd != nil {
		t.Fatal("clear unexpectedly started a backend operation")
	}
	if len(m.logs.entries) != 0 || m.logs.holding || m.logs.unread != 0 || m.logs.search.Value() != "Needle" || m.logs.level != 3 || !m.logs.singleLine {
		t.Fatal("clear did not reset only retained log data and reading state")
	}
	if ctx.Err() != nil || !m.runtime.active || m.logs.paused || m.runtime.generation != generation || m.logs.first != 20 {
		t.Fatal("clear interrupted capture or reused expired entry identities")
	}
	acceptLogFixture(&m, generation-1, controller.LogEntry{Level: "error", Message: "Needle stale"})
	acceptLogFixture(&m, generation, controller.LogEntry{Level: "error", Message: "Needle current"})
	if len(m.logs.entries) != 1 || m.logs.entries[0].Message != "Needle current" || !strings.Contains(logReadingView(m), "Needle current") {
		t.Fatal("clear accepted an old stream result or failed to continue the existing stream")
	}
	m.logsActivate("logs.reset-search")
	if m.logs.search.Value() != "" || m.logs.level != 3 || !m.logs.singleLine || len(m.logs.entries) != 1 {
		t.Fatal("search reset cleared filters, layout or retained events")
	}
	m.pauseLogs()
	m.logsActivate("logs.clear")
	if !m.logs.paused || !m.runtime.active || len(m.logs.frozen) != 0 {
		t.Fatal("clearing paused display changed capture or retained its frozen records")
	}
}

func TestLogsIdleFilteringAndFailureHaveDistinctStates(t *testing.T) {
	m := redesignedLogsModel(120, 32, 0)
	defer m.stopRuntime()
	if got := ansi.Strip(m.screen); !strings.Contains(got, m.tr("logs.waiting")) || m.logsEmptyState().Detail != "" || hasAction(m.targets, "logs.latest") || strings.Contains(got, "Start Mihomo") {
		t.Fatalf("healthy idle capture gave misleading guidance:\n%s", got)
	}
	body, _ := m.logsBody(dashboardBodyWidth(m.dashboardOptions()))
	if got := strings.TrimSpace(ansi.Strip(body)); got != m.tr("logs.waiting") {
		t.Fatalf("unexpected idle log body: %q", got)
	}
	m.logs.appendEntries([]controller.LogEntry{{Level: "info", Message: "first event"}})
	m.layout()
	m, _ = update(m, special(tea.KeyUp))
	if m.logs.holding || hasAction(m.targets, "logs.latest") || !strings.Contains(ansi.Strip(m.screen), m.tr("logs.capturing")) {
		t.Fatal("a log that fits on screen should stay at the live tail")
	}
	m.logs.search.SetValue("no-such-event")
	m.layout()
	if got := ansi.Strip(m.screen); !strings.Contains(got, m.tr("logs.no_matches")) || !m.runtime.active {
		t.Fatal("empty filtered view looked like a stopped capture")
	}
	m.acceptRuntimeEvent(app.RuntimeEvent{Source: app.RuntimeLogs, Instance: m.runtime.instance, ObservedAt: time.Now(), Err: errors.New("fixture disconnected")})
	m.layout()
	if got := ansi.Strip(m.screen); !strings.Contains(got, "fixture disconnected") || !strings.Contains(got, m.tr("logs.reconnecting")) || m.syncRuntime() != nil {
		t.Fatal("failed capture concealed the failure or spawned a duplicate session")
	}
}

func TestLogsLatestActionWhileBrowsingOrPaused(t *testing.T) {
	for _, width := range []int{40, 120} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m := redesignedLogsModel(width, 24, 60)
			defer m.stopRuntime()
			assertFooter := func(status, latest string) {
				t.Helper()
				body, _ := m.logsBody(dashboardBodyWidth(m.dashboardOptions()))
				lines := strings.Split(ansi.Strip(body), "\n")
				footer := strings.TrimSpace(lines[len(lines)-1])
				wantButton := latest != ""
				if latest == "" && footer != status || latest != "" && !strings.Contains(footer, latest) {
					t.Fatalf("unexpected footer %q for status %q and action %q", footer, status, latest)
				}
				if hasAction(m.targets, "logs.latest") != wantButton || hasAction(m.focusTargets(), "logs.latest") != wantButton || hintHasKey(m.logsContextHelp(), "End") != wantButton {
					t.Fatalf("mouse, Tab or End availability did not match footer %q", footer)
				}
			}
			label := m.tr("logs.latest")
			if width == 40 {
				label = "↓"
			}
			m, _ = update(m, special(tea.KeyDown))
			assertFooter(m.tr("logs.capturing"), "")
			list := findTarget(t, m, "logs.list")
			m, _ = update(m, tea.MouseWheelMsg{X: list.X, Y: list.Y, Button: tea.MouseWheelUp})
			assertFooter(m.tr("logs.browsing"), label)
			m.logs.appendEntries([]controller.LogEntry{{Level: "info", Message: "incoming"}})
			m.layout()
			assertFooter(m.tr("logs.browsing"), label+" +1")
			m, _ = update(m, special(tea.KeyPgDown))
			assertFooter(m.tr("logs.capturing"), "")
			if m.logs.holding || m.logs.unread != 0 {
				t.Fatal("scrolling to the live tail did not restore following")
			}

			m, _ = update(m, key("f"))
			m, _ = update(m, special(tea.KeyUp))
			m, _ = update(m, special(tea.KeyPgDown))
			assertFooter(m.tr("logs.display_paused"), label)
			m, _ = click(m, findTarget(t, m, "logs.latest"))
			assertFooter(m.tr("logs.capturing"), "")
			if m.logs.paused || m.focus != "logs.list" {
				t.Fatalf("clicking Latest did not resume on the log list: focus=%s", m.focus)
			}
		})
	}
}

func TestLogsToolbarKeepsKeyboardOrderAndMouseTargetsWhileBrowsing(t *testing.T) {
	for _, size := range [][2]int{{160, 45}, {80, 24}, {60, 20}, {40, 16}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			m := redesignedLogsModel(size[0], size[1], 50)
			defer m.stopRuntime()
			ctx, generation := m.runtime.ctx, m.runtime.generation
			search := findTarget(t, m, "logs.search")
			m, _ = update(m, special(tea.KeyHome))
			m, _ = update(m, special(tea.KeyDown))
			anchor := m.logs.anchor
			if got := findTarget(t, m, "logs.search"); got != search {
				t.Fatal("reading history moved the fixed search toolbar")
			}
			m, _ = click(m, search)
			if !m.logs.editing || !m.logs.search.Focused() || m.logs.paused || !m.runtime.active || m.logs.anchor != anchor {
				t.Fatal("search focus interrupted capture or the reading position")
			}
			order := []string{"logs.case", "logs.word", "logs.regex", "logs.list", "logs.latest"}
			for _, id := range order {
				m, _ = update(m, special(tea.KeyTab))
				if m.focus != id || m.logs.editing || m.logs.search.Focused() {
					t.Fatalf("Tab should visit %s; got %s (editing=%t)", id, m.focus, m.logs.editing)
				}
			}
			m, _ = click(m, findTarget(t, m, "logs.level"))
			if !m.menu.IsOpen() || m.logs.level != 0 {
				t.Fatal("level click did not open a selector without changing the filter")
			}
			m, _ = update(m, special(tea.KeyDown))
			m, _ = update(m, special(tea.KeyEnter))
			if m.logs.level != 1 || ctx.Err() != nil || m.runtime.generation != generation {
				t.Fatal("level click changed capture instead of only filtering display")
			}
			assertCanvas(t, m.screen, size[0], size[1])
			assertRegions(t, m.targets, size[0], size[1])
		})
	}
}
