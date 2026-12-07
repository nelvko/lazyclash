package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	proxies "github.com/nelvko/lazyclash/internal/tui/pages/proxies"
)

func TestKeyHintsKeepToggleVisibleOnEveryPage(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{20, 40, 60, 80, 120} {
			for _, page := range navPages() {
				t.Run(fmt.Sprintf("%s/%s/%d", language, page, width), func(t *testing.T) {
					m := ready(&fakeBackend{})
					m.locale, m.page, m.focus = i18n.New(language), page, "content"
					if page == "overview" {
						m.focus = "overview.card.core"
					}
					o := dashboardOptions{Locale: m.locale, Width: width, Height: 24, Page: page, Help: m.contextHelp()}
					screen, _, _ := renderDashboard(o)
					footer := strings.TrimSpace(ansi.Strip(strings.Split(screen, "\n")[23]))
					toggle := m.tr("dashboard.footer.hideHints")
					if strings.Count(footer, toggle) != 1 || strings.Contains(footer, "…") {
						t.Fatalf("toggle missing, duplicated, or hints cut mid-item: %q", footer)
					}
					tail := toggle
					if width >= 40 {
						tail += " · " + m.tr("dashboard.footer.quit")
					}
					if !strings.HasSuffix(footer, tail) {
						t.Fatalf("toggle is not pinned at the right: %q", footer)
					}
					assertCanvas(t, screen, width, 24)
				})
			}
		}
	}
}

func TestKeyHintsPreferActivationAndDropWholeSecondaryHints(t *testing.T) {
	o := dashboardOptions{Width: 40, Help: "s Sort · t Test · ↑↓ Move · Enter Select · / Search · Esc Back · Ctrl+T Hide bar"}
	line, _ := dashboardKeyHints(o)
	footer := ansi.Strip(line)
	if !strings.HasPrefix(footer, "Enter Select") || strings.Contains(footer, "Sort") || strings.Contains(footer, "Test") {
		t.Fatalf("secondary keys displaced the current action: %q", footer)
	}
	o.Width = 80
	line, _ = dashboardKeyHints(o)
	footer = ansi.Strip(line)
	if !strings.HasPrefix(footer, "Enter Select · / Search · ↑↓ Move · Esc Back") {
		t.Fatalf("wider footer did not restore primary hints in order: %q", footer)
	}
	for width := 20; width <= 180; width++ {
		o.Width = width
		line, _ = dashboardKeyHints(o)
		footer = ansi.Strip(line)
		if ansi.StringWidth(footer) != width-4 || strings.Contains(footer, "…") {
			t.Fatalf("width %d has clipped or overflowing hints: %q", width, footer)
		}
		left, _, _ := strings.Cut(footer, "Ctrl+T")
		for _, item := range strings.Split(strings.TrimSpace(left), " · ") {
			if item != "" && !strings.Contains(o.Help, item+" · ") {
				t.Fatalf("width %d retained a partial hint %q in %q", width, item, footer)
			}
		}
	}
}

func TestKeyHintsKeepProxyEntryAndEscapeVisibleInNarrowView(t *testing.T) {
	o := dashboardOptions{
		Page:  "proxies",
		Width: 80,
		Help:  "Enter Select · o Open group · / Search · ↑↓ Move · ←→ Columns · s Sort · Esc Back",
	}
	line, _ := dashboardKeyHints(o)
	if footer := ansi.Strip(line); !strings.HasPrefix(footer, "Enter Select · o Open group · / Search · Esc Back") {
		t.Fatalf("secondary hints displaced the group entry or return shortcuts: %q", footer)
	}
	o.Help = "/ Search · ↑↓ Move · f Locate · ←→ Columns · s Sort · t Test node · T Test group · Esc Back"
	line, _ = dashboardKeyHints(o)
	if footer := ansi.Strip(line); !strings.HasPrefix(footer, "/ Search · Esc Back · f Locate · t Test node") {
		t.Fatalf("secondary hints displaced the locate, node test, or return shortcuts: %q", footer)
	}
	o.Width = 90
	line, _ = dashboardKeyHints(o)
	if footer := ansi.Strip(line); !strings.HasPrefix(footer, "/ Search · Esc Back · f Locate · t Test node · T Test group") {
		t.Fatalf("secondary hints displaced the test or return shortcuts: %q", footer)
	}
}

func TestEditingHintExplainsHowToToggleHints(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, page := range []string{"proxies", "profiles", "connections", "rules", "logs"} {
			m, _ := proxiesModel(t, 80, 24)
			m.locale, m.page, m.width, m.height = i18n.New(language), page, 80, 24
			switch page {
			case "proxies":
				m.focusProxySearch()
			case "profiles":
				m.focus, m.profilesUI.Editing = "profiles.url", true
			case "connections":
				m.focus, m.connections.editing = "conn.search", true
			case "rules":
				m.focus, m.rules.Editing = "rules.search", true
			case "logs":
				m.logsActivate("logs.search")
			}
			m.layout()
			footer := strings.TrimSpace(ansi.Strip(strings.Split(m.screen, "\n")[23]))
			if !strings.HasSuffix(footer, "Esc → "+m.tr("dashboard.footer.hideHints")) || strings.Contains(footer, m.tr("dashboard.footer.quit")) {
				t.Fatalf("%s/%s: editing advertises a shortcut owned by input: %q", language, page, footer)
			}
		}
	}
}

func TestProxiesHintsDescribeFocusedAction(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		m, _ := proxiesModel(t, 160, 40)
		m.locale = i18n.New(language)
		for _, tc := range []struct {
			focus, group, action string
			width                int
		}{
			{"group.0", "", "expand", 160},
			{"group.0", "PROXY", "collapse", 160},
			{"group.0", "PROXY", "directory", 80},
			{"node.0.1", "PROXY", "selectNode", 160},
			{"node.1.0", "AUTO", "", 160},
			{"proxies.delay.0.1", "PROXY", "testNode", 160},
			{"proxies.sort.0", "PROXY", "sort", 160},
			{"proxies.test.0", "PROXY", "testGroup", 160},
			{"proxies.back", "PROXY", "back", 160},
			{"proxies.directory", "PROXY", "directory", 160},
			{"proxies.search", "PROXY", "search", 160},
			{"proxies.clear", "PROXY", "clear", 160},
		} {
			setProxyTestGroup(&m, tc.group)
			m.focus, m.width = tc.focus, tc.width
			got := m.contextHelp()
			want := m.tr("navigation.proxies.listBrowse")
			if tc.action != "" {
				want = m.tr("navigation.proxies.action." + tc.action)
			}
			if !strings.HasPrefix(got, want+" · ") {
				t.Fatalf("%s %s width %d advertises the wrong action: %q", language, tc.focus, tc.width, got)
			}
		}
		m.focus = "proxies.test.0"
		setProxyTestProgress(&m, "PROXY", 0, 7, true, false)
		if !strings.HasPrefix(m.contextHelp(), m.tr("navigation.proxies.action.cancelTest")) {
			t.Fatal("running group test did not advertise cancellation")
		}
		m.proxies.Editing = true
		if m.contextHelp() != m.tr("navigation.proxies.searching") {
			t.Fatal("search editing retained node selection hints")
		}
	}
}

func TestProxiesFooterShowsAvailableTestShortcuts(t *testing.T) {
	for _, tc := range []struct {
		language, node, group, cancel string
	}{
		{i18n.English, "t Test node", "T Test group", "T Cancel test"},
		{i18n.Chinese, "t 节点测速", "T 代理组测速", "T 取消测速"},
	} {
		t.Run(tc.language, func(t *testing.T) {
			m, _ := proxiesModel(t, 160, 40)
			defer func() { m.proxies.StopTests() }()
			m.locale = i18n.New(tc.language)
			moveProxyFrame(&m, func(frame *proxies.Frame) { frame.ExpandGroup("AUTO") })
			check := func(node, group, cancel bool) {
				t.Helper()
				m.layout()
				footer := ansi.Strip(strings.Split(m.screen, "\n")[m.height-1])
				if strings.Contains(footer, tc.node) != node || strings.Contains(footer, tc.group) != group || strings.Contains(footer, tc.cancel) != cancel {
					t.Fatalf("wrong test shortcuts at %s: %q", m.focus, footer)
				}
			}

			m.focus = "group.0"
			check(false, true, false)
			m.focus = "proxies.test.0"
			check(false, true, false)
			m.focus = "node.0.1"
			check(true, true, false)
			m.focus = "proxies.delay.0.1"
			check(true, true, false)
			m, _ = update(m, key("t"))
			check(false, true, false)
			m, _ = update(m, key("T"))
			check(false, false, true)
			m.focus = "node.1.0"
			check(false, true, false)
			m.focus = "group.0"
			m, _ = update(m, key("T"))
			check(false, true, false)
		})
	}
}
