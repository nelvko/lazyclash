package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/logs"
)

func logsToolbarFixture(language string, width int) Model {
	m := redesignedLogsModel(width, 24, 0)
	m.locale = i18n.New(language)
	for index := range 12 {
		message := "other"
		if index%2 == 0 {
			message = "match"
		}
		m.logs.Append(controller.LogEntry{Level: []string{"info", "warning", "error"}[index%3], Message: fmt.Sprintf("%s-%d", message, index)})
	}
	m.layout()
	return m
}

func visibleLogCountPosition(t *testing.T, m Model, count string) (int, int) {
	t.Helper()
	for y, line := range strings.Split(ansi.Strip(m.screen), "\n") {
		if trimmed := strings.TrimRight(line, " "); trimmed == count || strings.HasSuffix(trimmed, " "+count) {
			return ansi.StringWidth(trimmed) - ansi.StringWidth(count), y
		}
	}
	t.Fatalf("count %q was not visible:\n%s", count, ansi.Strip(m.screen))
	return 0, 0
}

func TestLogsToolbarShowsTotalOrFilteredCount(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{160, 80, 60, 40, 32} {
			t.Run(fmt.Sprint(language, "/", width), func(t *testing.T) {
				m := logsToolbarFixture(language, width)
				defer m.stopRuntime()
				for _, test := range []struct {
					name, query string
					level       int
					regular     bool
					want        string
				}{
					{name: "default", want: "12"},
					{name: "blank with matching modes", query: "  ", regular: true, want: "12"},
					{name: "text", query: "match", want: "6 / 12"},
					{name: "level", level: 2, want: "4 / 12"},
					{name: "intersection", query: "match", level: 2, want: "2 / 12"},
					{name: "invalid expression", query: "[", regular: true, want: "0 / 12"},
				} {
					setLogQuery(&m, test.query)
					changeLogFilters(&m, func(f *logs.Filters) { f.Level, f.Regex = test.level, test.regular })
					m.layout()
					if got := m.logs.Count(m.locale); got != test.want {
						t.Fatalf("%s count: got %q; want %q", test.name, got, test.want)
					}
					x, y := visibleLogCountPosition(t, m, test.want)
					field := findTarget(t, m, "logs.search")
					inline := y == field.Y+1 && x >= field.X+field.W
					if !inline && (width >= 60 || y < field.Y+field.H) {
						t.Fatalf("%s count at %dx%d overlaps or precedes the search field %+v", test.name, x, y, field)
					}
					plain := ansi.Strip(m.screen)
					if strings.Contains(plain, "Mihomo logs") || strings.Contains(plain, "Mihomo 日志") {
						t.Fatalf("%s restored the removed persistent summary:\n%s", test.name, plain)
					}
					assertCanvas(t, m.screen, width, 24)
					assertRegions(t, m.targets, width, 24)
				}
				setLogQuery(&m, "")
				setLogLevel(&m, 0)
				m.logsActivate("logs.clear")
				m.layout()
				if got := m.logs.Count(m.locale); got != "0" {
					t.Fatalf("unfiltered empty count = %q, want 0", got)
				}
				visibleLogCountPosition(t, m, "0")
			})
		}
	}
}

func TestLogsToolbarCountAndCacheGrowthKeepControlGeometry(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{160, 80, 60, 40, 32} {
			t.Run(fmt.Sprint(language, "/", width), func(t *testing.T) {
				m := logsToolbarFixture(language, width)
				defer m.stopRuntime()
				ctx, generation := m.runtime.ctx, m.runtime.generation
				baseline := map[string]layout.Region{}
				for _, id := range []string{"logs.search", "logs.level"} {
					baseline[id] = findTarget(t, m, id)
				}
				assertStable := func() {
					t.Helper()
					m.layout()
					for id, want := range baseline {
						if got := findTarget(t, m, id); got != want {
							t.Fatalf("filter or cache growth moved %s: got %+v; want %+v", id, got, want)
						}
					}
					if m.runtime.generation != generation || ctx.Err() != nil || !m.runtime.active {
						t.Fatal("local count or display filtering replaced capture")
					}
				}
				setLogQuery(&m, "match")
				assertStable()
				for _, total := range []int{99, 100, logs.RetainedLimit} {
					for m.logs.RetainedCount() < total {
						m.logs.Append(controller.LogEntry{Level: "info", Message: "match incoming"})
					}
					assertStable()
				}
				setLogQuery(&m, "")
				assertStable()
				for level := range 4 {
					setLogLevel(&m, level)
					assertStable()
				}
			})
		}
	}
}

func TestLogsToolbarCountUsesPausedSnapshotWhileLiveCacheGrows(t *testing.T) {
	m := logsToolbarFixture(i18n.English, 80)
	defer m.stopRuntime()
	pauseLogFixture(&m)
	ctx, generation := m.runtime.ctx, m.runtime.generation
	for m.logs.RetainedCount() < logs.RetainedLimit {
		m.logs.Append(controller.LogEntry{Level: "info", Message: "match incoming"})
	}
	if got := m.logs.Count(m.locale); got != "12" || m.logs.FrozenCount() != 12 || m.logs.RetainedCount() != logs.RetainedLimit {
		t.Fatalf("paused total followed the growing live cache: %q", got)
	}
	setLogQuery(&m, "match")
	if got := m.logs.Count(m.locale); got != "6 / 12" {
		t.Fatalf("paused search counted the live cache: %q", got)
	}
	setLogLevel(&m, 2)
	if m.logs.Count(m.locale) != "2 / 12" || m.runtime.generation != generation || ctx.Err() != nil || !m.logs.Paused() {
		t.Fatal("filtering the paused snapshot changed capture or used live events")
	}
}
