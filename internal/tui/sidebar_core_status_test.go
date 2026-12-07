package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/internal/traffic"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	rulepage "github.com/nelvko/lazyclash/internal/tui/pages/rules"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func sidebarRowContaining(t *testing.T, screen, value string) int {
	t.Helper()
	for y, row := range strings.Split(screen, "\n") {
		if strings.Contains(ansi.Strip(ansi.Cut(row, 0, sidebarWidth)), value) {
			return y
		}
	}
	t.Fatalf("sidebar does not contain %q:\n%s", value, sidebarText(screen))
	return -1
}

func TestSidebarRatesFollowTheGlobalTrafficStreamOnEveryPage(t *testing.T) {
	now := time.Now()
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, plain := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/plain=%t", language, plain), func(t *testing.T) {
				m := headerModel("logs", 160, 45)
				m.locale, m.noColor = i18n.New(language), plain
				m.acceptRuntimeEvent(app.RuntimeEvent{Source: app.RuntimeStatus, Instance: 1, ObservedAt: now.Add(-time.Second),
					Snapshot: app.RuntimeSnapshot{State: "ready", Service: service.Status{Active: true, State: "active", PID: 42}}})
				m.acceptRuntimeEvent(app.RuntimeEvent{Source: app.RuntimeTraffic, Instance: 1, ObservedAt: now,
					Traffic: &controller.Traffic{Up: 128 << 10, Down: 4096}})
				m.layout()
				if head := headerText(m); strings.Contains(head, "●") || !strings.Contains(head, m.tr("header.paused")) {
					t.Fatalf("log header lost its own state or repeated global status: %q", head)
				}
				o := m.navigationOptions()
				o.Now = now
				status := "● " + m.tr("dashboard.status.running")
				for _, page := range navPages() {
					o.Page = page
					screen, targets, _ := renderDashboard(o)
					rows := strings.Split(screen, "\n")
					y := sidebarRowContaining(t, screen, status)
					wantX := (sidebarWidth - ansi.StringWidth(status) + 1) / 2
					if x := strings.Index(ansi.Strip(rows[y]), status); x != wantX {
						t.Fatalf("%s: sidebar status at x=%d, want %d", page, x, wantX)
					}
					for i, want := range []string{"  ↑   128.0  KiB/s  ", "  ↓     4.0  KiB/s  "} {
						row := ansi.Strip(ansi.Cut(rows[y+1+i], 0, sidebarWidth))
						if row != want {
							t.Fatalf("%s: sidebar rate %q, want %q", page, row, want)
						}
					}
					for _, hit := range targets {
						if layout.Overlap(hit, layout.Region{Y: y, W: sidebarWidth, H: 3}) {
							t.Fatalf("read-only footer acquired an interaction target: %+v", hit)
						}
					}
				}
			})
		}
	}
}

func TestSidebarRatesDistinguishIdleFromMissingAndStaleTraffic(t *testing.T) {
	now := time.Now()
	s := service.Status{Active: true, State: "active", PID: 42, StartTimestampMonotonic: 123}
	o := dashboardOptions{Width: 120, Height: 32, Page: "settings", Now: now, Snapshot: app.Snapshot{Installed: true, Service: s},
		RuntimeReceived: true, Runtime: app.RuntimeSnapshot{State: "ready", Service: s, Traffic: &controller.Traffic{}},
		TrafficHistory: []traffic.Point{{At: now, Valid: true}}}
	for _, tc := range []struct {
		name, want string
		change     func(*dashboardOptions)
	}{
		{"measured idle", "0 B/s", func(*dashboardOptions) {}},
		{"rounded unit boundary", "1024.0 KiB/s", func(o *dashboardOptions) {
			const rate = (1 << 20) - 1
			o.TrafficHistory = []traffic.Point{{At: now, Up: rate, Down: rate, Valid: true}}
		}},
		{"next unit", "1.0 MiB/s", func(o *dashboardOptions) {
			const rate = 1 << 20
			o.TrafficHistory = []traffic.Point{{At: now, Up: rate, Down: rate, Valid: true}}
		}},
		{"no sample", "—", func(o *dashboardOptions) { o.TrafficHistory = nil }},
		{"stale sample", "—", func(o *dashboardOptions) { o.Now = now.Add(traffic.MaxGap + time.Second) }},
		{"new process", "—", func(o *dashboardOptions) { o.Snapshot.Service.PID++ }},
		{"reused pid", "—", func(o *dashboardOptions) { o.Snapshot.Service.StartTimestampMonotonic++ }},
		{"traffic stream failure", "—", func(o *dashboardOptions) { o.Runtime.TrafficError = "stream closed" }},
		{"monitor unavailable", "—", func(o *dashboardOptions) { o.Runtime.State = "unavailable" }},
		{"other endpoint failure", "0 B/s", func(o *dashboardOptions) { o.Runtime.MemoryError = "unavailable" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opt := o
			tc.change(&opt)
			screen, _, _ := renderDashboard(opt)
			rows := strings.Split(screen, "\n")
			y := sidebarRowContaining(t, screen, "● Running")
			view := uv.NewScreenBuffer(opt.Width, opt.Height)
			uv.NewStyledString(screen).Draw(view, view.Bounds())
			for i, arrow := range []string{"↑", "↓"} {
				r := y + 1 + i
				row := ansi.Strip(ansi.Cut(rows[r], 0, sidebarWidth))
				number, unit, _ := strings.Cut(tc.want, " ")
				want := fmt.Sprintf("  %s  %6s  %-5s  ", arrow, number, unit)
				if row != want {
					t.Fatalf("rate row %q, want %q", row, want)
				}
				numberX := 11 - ansi.StringWidth(number)
				color := theme.Foreground
				if tc.want == "0 B/s" {
					color = theme.Muted
				}
				expectThemeColor(t, "rate number", view.CellAt(numberX, r).Style.Fg, color)
				if unit != "" {
					expectThemeColor(t, "rate unit", view.CellAt(13, r).Style.Fg, color)
				}
			}
		})
	}
}

func TestSidebarCoreStatusKeepsCompleteStateLabels(t *testing.T) {
	for _, tc := range []struct {
		name, state, action, symbol, label string
		installed, active, unavailable     bool
		err                                string
	}{
		{name: "running", state: "active", installed: true, active: true, symbol: "●", label: "Running"},
		{name: "stopped", state: "inactive", installed: true, symbol: "○", label: "Stopped"},
		{name: "starting", state: "activating", installed: true, symbol: "◌", label: "Starting"},
		{name: "stopping", state: "active", installed: true, active: true, action: "stop", symbol: "◌", label: "Stopping"},
		{name: "failed", state: "failed", installed: true, symbol: "!", label: "Failed"},
		{name: "unknown", state: "unknown", installed: true, symbol: "?", label: "Unknown"},
		{name: "unavailable", state: "unknown", installed: true, err: "fixture unavailable", symbol: "!", label: "Unknown"},
		{name: "unsupported", state: "unsupported", installed: true, symbol: "!", label: "Unavailable"},
		{name: "not installed", symbol: "−", label: "Not installed"},
		{name: "initial observation", unavailable: true, symbol: "?", label: "Unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := dashboardOptions{Width: 120, Height: 32, Page: "profiles", Locale: i18n.New(i18n.English),
				Snapshot:   app.Snapshot{Installed: tc.installed, ServiceError: tc.err, Service: service.Status{State: tc.state, Active: tc.active}},
				CoreAction: tc.action, StateUnavailable: tc.unavailable}
			screen, targets, _ := renderDashboard(o)
			y := sidebarRowContaining(t, screen, tc.label)
			row := strings.TrimSpace(ansi.Strip(ansi.Cut(strings.Split(screen, "\n")[y], 0, sidebarWidth)))
			if row != tc.symbol+" "+tc.label || (tc.name == "running") != strings.Contains(sidebarText(screen), "↓") {
				t.Fatalf("unexpected state or traffic visibility: row=%d %q", y, row)
			}
			assertCanvas(t, screen, o.Width, o.Height)
			assertRegions(t, targets, o.Width, o.Height)
		})
	}
}

func TestSidebarRatesYieldToNavigation(t *testing.T) {
	for _, height := range []int{9, 10, 11, 12, 24, 26, 27, 28, 45} {
		o := dashboardOptions{Width: 120, Height: height, Page: "profiles", Snapshot: app.Snapshot{Installed: true,
			Service: service.Status{State: "active", Active: true, PID: 42}}}
		screen, targets, _ := renderDashboard(o)
		y := sidebarRowContaining(t, screen, "● Running")
		visible := visibleSidebarTargets(targets)
		last := visible[len(visible)-1]
		if height >= 10 && len(visible) != len(navPages()) || last.Y+last.H > y {
			t.Fatalf("height %d: footer displaced navigation", height)
		}
		wantRates := len(visible) == len(navPages()) && dashboardContentBottom(o)-(last.Y+last.H) >= 3
		if (strings.Count(sidebarText(screen), "—") == 2) != wantRates {
			t.Fatalf("height %d: unexpected footer rows:\n%s", height, sidebarText(screen))
		}
		assertCanvas(t, screen, o.Width, o.Height)
		assertRegions(t, targets, o.Width, o.Height)
	}
}

func TestPopupNavigationDoesNotDuplicateCompactHeaderCoreStatus(t *testing.T) {
	now := time.Now()
	for _, height := range []int{9, 24, 45} {
		o := dashboardOptions{Width: 80, Height: height, Page: "profiles", SidebarOpen: true, Now: now,
			Snapshot: app.Snapshot{Installed: true, Service: service.Status{State: "active", Active: true, PID: 42, StartedAt: now.Add(-time.Hour)}}}
		screen, targets, _ := renderDashboard(o)
		if count := strings.Count(ansi.Strip(screen), "● Running"); count != 1 {
			t.Fatalf("80x%d rendered %d compact header badges", height, count)
		}
		if strings.Contains(ansi.Strip(screen), "01:00:00") {
			t.Fatal("compact header or popup showed fixed-sidebar uptime")
		}
		assertCanvas(t, screen, o.Width, o.Height)
		assertRegions(t, targets, o.Width, o.Height)
	}
}

func TestCoreStatusMovesAcrossSidebarBreakpointWithoutResettingBody(t *testing.T) {
	m := headerModel("rules", 120, 24)
	m.rules.Active = true
	m.rules.Source = rulepage.SourceOf(m.snapshot)
	m.rules.Snapshot.Rules = nil
	for index := range 60 {
		m.rules.Snapshot.Rules = append(m.rules.Snapshot.Rules, controller.Rule{Index: index, Type: "Domain", Payload: fmt.Sprintf("r%d.invalid", index), Proxy: "DIRECT", Size: -1})
	}
	m.rules.SelectedIndex = 20
	m.rules.Selected = rulepage.Identity(m.rules.Snapshot.Rules[20])
	m.focus, m.scroll = "rule.20", 15
	m.layout()
	before := m.scroll
	if before == 0 || !hasAction(m.targets, m.focus) {
		t.Fatal("fixture did not start in a scrolled body with a visible focus")
	}
	for _, width := range []int{114, 115, 160, 114, 120} {
		m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 24})
		if m.focus != "rule.20" || m.scroll != before || m.sidebarOpen {
			t.Fatalf("width %d moved body state: focus=%s scroll=%d open=%v", width, m.focus, m.scroll, m.sidebarOpen)
		}
		if sidebarVisible(width, m.height) {
			sidebarRowContaining(t, m.screen, "● Running")
			if strings.Contains(headerText(m), "● Running") {
				t.Fatal("expanding sidebar retained the title badge")
			}
		} else if !strings.Contains(headerText(m), "● Running") {
			t.Fatal("folding sidebar hid the global core state")
		}
		assertCanvas(t, m.screen, width, 24)
		assertRegions(t, m.targets, width, 24)
	}
}
