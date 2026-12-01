package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/service"
)

func TestOverviewTrafficRequiresAnObservedRunningCore(t *testing.T) {
	for _, tc := range []struct {
		state       string
		unavailable bool
		message     string
	}{
		{"inactive", false, "dashboard.traffic.startHint"}, {"failed", false, "dashboard.traffic.startHint"}, {"active", true, "dashboard.core.unknownHint"},
	} {
		o := dashboardOptions{Locale: i18n.New(i18n.Chinese), StateUnavailable: tc.unavailable, Snapshot: app.Snapshot{Installed: true, Service: service.Status{State: tc.state, Active: tc.state == "active"}}, Runtime: liveRuntime(), RuntimeReceived: true}
		o.TrafficHistory = []trafficPoint{{At: trafficChartTestNow(), Valid: true, Up: 1024}}
		screen := ansi.Strip(strings.Join(overviewTrafficCard(o, 96).lines, "\n"))
		if !strings.Contains(screen, o.Locale.T(tc.message)) || strings.Contains(screen, "0–") || strings.Contains(screen, o.Locale.T("dashboard.field.connections")) {
			t.Fatalf("unconfirmed/stopped service showed live traffic metrics:\n%s", screen)
		}
	}
}

func TestOverviewTrafficCardsDistinguishWaitingIdleAndFailure(t *testing.T) {
	o := dashboardOptions{
		Locale: i18n.New(i18n.Chinese), Snapshot: app.Snapshot{Installed: true, Service: service.Status{Active: true, State: "active"}},
		Runtime: app.RuntimeSnapshot{State: "ready"}, RuntimeReceived: true, Height: 45, TrafficNow: trafficChartTestNow(),
	}
	waiting, idle := o.Locale.T("dashboard.overview.trafficWaiting"), o.Locale.T("dashboard.overview.trafficIdle")
	check := func(want string) {
		t.Helper()
		for _, width := range []int{40, 100, 160} {
			card := ansi.Strip(strings.Join(overviewTrafficCard(o, width).lines, "\n"))
			if strings.Contains(card, o.Locale.T("dashboard.status.stopped")) ||
				strings.Contains(card, waiting) != (want == waiting) || strings.Contains(card, idle) != (want == idle) ||
				want == waiting && strings.Contains(card, o.Locale.T("runtime.status.partial")) {
				t.Fatalf("width %d expected chart state %q:\n%s", width, want, card)
			}
		}
	}
	check(waiting)
	o.Runtime.Traffic = &mihomo.Traffic{}
	o.TrafficHistory = []trafficPoint{{At: o.TrafficNow, Valid: true}}
	check(idle)
	o.Runtime.TrafficError = "fixture traffic stream interrupted"
	check("")
}

func TestOverviewTrafficSummaryRejectsStaleValuesForEachFailedSource(t *testing.T) {
	for _, source := range []string{"traffic", "connections", "memory"} {
		t.Run(source, func(t *testing.T) {
			runtime := liveRuntime()
			runtime.Traffic = &mihomo.Traffic{Up: 7 << 10, Down: 11 << 10, UpTotal: 3 << 20, DownTotal: 5 << 20}
			runtime.Connections.Connections = make([]mihomo.Connection, 6)
			memory := uint64(64 << 20)
			runtime.Memory = &memory
			switch source {
			case "traffic":
				runtime.TrafficError = "fixture traffic source interrupted"
			case "connections":
				runtime.ConnectionsError = "fixture connections source interrupted"
			case "memory":
				runtime.MemoryError = "fixture memory source interrupted"
			}
			o := dashboardOptions{Locale: i18n.New(i18n.English), Snapshot: app.Snapshot{Installed: true, Service: service.Status{Active: true, State: "active"}}, Runtime: runtime, RuntimeReceived: true, Height: 45}
			plain := ansi.Strip(strings.Join(overviewTrafficCard(o, 100).lines, "\n"))
			for _, value := range []string{"3.0 MiB", "5.0 MiB"} {
				if strings.Contains(plain, value) != (source != "traffic") {
					t.Fatalf("%s availability did not control %q:\n%s", source, value, plain)
				}
			}
			if strings.Contains(plain, "64.0 MiB") != (source != "memory") {
				t.Fatalf("memory source availability did not control the memory metric:\n%s", plain)
			}
			if slices.Contains(strings.Fields(plain), "6") != (source != "connections") {
				t.Fatalf("connections source availability did not control the count:\n%s", plain)
			}
			if !strings.Contains(plain, "--") || !strings.Contains(plain, "fixture "+source+" source interrupted") {
				t.Fatalf("missing-source placeholder or diagnostic omitted:\n%s", plain)
			}
		})
	}
}

func TestOverviewTrafficSummaryKeepsRunningUnavailableMetricsUnknown(t *testing.T) {
	runtime := liveRuntime()
	runtime.State, runtime.Error = "unavailable", "fixture ownership observation unavailable"
	o := dashboardOptions{Locale: i18n.New(i18n.English), Snapshot: app.Snapshot{Installed: true, Service: service.Status{Active: true, State: "active"}}, Runtime: runtime, RuntimeReceived: true, Height: 45}
	plain := ansi.Strip(strings.Join(overviewTrafficCard(o, 100).lines, "\n"))
	for _, key := range []string{"dashboard.overview.upload", "dashboard.overview.download", "dashboard.field.connections", "dashboard.field.coreMemory", "dashboard.overview.totalUpload", "dashboard.overview.totalDownload"} {
		label := o.Locale.T(key)
		if !strings.Contains(plain, label) {
			t.Fatalf("running unavailable summary omitted %q:\n%s", label, plain)
		}
	}
	for _, stale := range []string{"2.0 KiB/s", "4.0 KiB/s", "1.0 MiB", "2.0 MiB", "16.0 MiB", o.Locale.T("dashboard.traffic.startHint"), o.Locale.T("dashboard.status.stopped")} {
		if strings.Contains(plain, stale) {
			t.Fatalf("running unavailable summary retained %q:\n%s", stale, plain)
		}
	}
	if strings.Count(plain, "--") != 4 {
		t.Fatalf("running unavailable summary did not mark all four summary metrics unknown:\n%s", plain)
	}
}

func TestOverviewTrafficUsesIndependentScalesAndObservedTime(t *testing.T) {
	now := trafficChartTestNow()
	history := []trafficPoint{{At: now.Add(-70 * time.Second), Valid: true, Up: 1 << 40},
		{At: now.Add(-60 * time.Second), Valid: true, Up: 128 << 10, Down: 4 << 20},
		{At: now.Add(-59 * time.Second), Valid: true},
		{At: now.Add(-30 * time.Second)},
		{At: now, Valid: true, Up: 64 << 10, Down: 2 << 20}}
	o := dashboardOptions{Locale: i18n.New(i18n.Chinese), TrafficNow: now, TrafficHistory: history, Snapshot: settingsTestSnapshot(), Runtime: liveRuntime(), RuntimeReceived: true}
	o.Snapshot.Service = service.Status{Active: true, State: "active"}
	for _, width := range []int{8, 20, 36, 80, 132} {
		card := overviewTrafficCard(o, width)
		assertCanvas(t, strings.Join(card.lines, "\n"), width, len(card.lines))
		if width >= 36 {
			screen := ansi.Strip(strings.Join(card.lines, "\n"))
			for _, want := range []string{"0–" + makeTrafficChartScale(128<<10).top, "0–" + makeTrafficChartScale(4<<20).top, trafficChartGapMark, o.Locale.T("dashboard.overview.trafficNow")} {
				if !strings.Contains(screen, want) {
					t.Fatalf("width %d: missing %q in:\n%s", width, want, screen)
				}
			}
		}
	}
	bins := trafficBins(history, now, 61)
	if bins[0].up != 128<<10 || bins[0].down != 4<<20 || !bins[1].valid || bins[1].up != 0 || !bins[20].gap || !bins[30].gap || bins[60].up != 64<<10 {
		t.Fatalf("timestamp positions, zero or gaps were lost: %+v", bins)
	}
	// On narrow plots a valid sample, including zero, wins over a failed sample in the same cell.
	bins = trafficBins([]trafficPoint{{At: now.Add(-time.Second), Valid: true}, {At: now}}, now, 3)
	if !bins[2].valid || bins[2].gap {
		t.Fatalf("valid zero became a gap: %+v", bins)
	}
}

func TestOverviewTrafficShowsFreshRatesWhenSidebarCannotFitThem(t *testing.T) {
	now := trafficChartTestNow()
	o := dashboardOptions{Page: "overview", Locale: i18n.New(i18n.English), Now: now, TrafficNow: now, Runtime: liveRuntime(), RuntimeReceived: true}
	o.Snapshot.Installed, o.Snapshot.Service = true, o.Runtime.Service
	o.TrafficHistory = []trafficPoint{{At: now, Up: 2048, Down: 4096, Valid: true}}
	for _, size := range []struct {
		w, h     int
		fallback bool
	}{{160, 45, false}, {80, 24, true}, {160, 10, true}} {
		o.Width, o.Height = size.w, size.h
		screen := ansi.Strip(strings.Join(overviewTrafficCard(o, size.w-4).lines, "\n"))
		if strings.Contains(screen, "2.0 KiB/s") != size.fallback || strings.Contains(screen, "4.0 KiB/s") != size.fallback {
			t.Fatalf("%dx%d: rate fallback=%t:\n%s", size.w, size.h, size.fallback, screen)
		}
	}
	o.Width, o.Height = 80, 24
	o.Now = now.Add(trafficHistoryMaxGap + time.Second)
	screen := ansi.Strip(strings.Join(overviewTrafficCard(o, 76).lines, "\n"))
	if strings.Contains(screen, "2.0 KiB/s") || !strings.Contains(screen, o.Locale.T("dashboard.overview.upload")+" —") {
		t.Fatalf("compact card retained a stale rate:\n%s", screen)
	}
}

func TestOverviewTrafficKeepsMetricUnitsTogether(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for width := 28; width <= 140; width++ {
			runtime := liveRuntime()
			runtime.Traffic = &mihomo.Traffic{Up: 1023 << 20, Down: 993 << 10, UpTotal: 44238163149, DownTotal: 95133525606}
			memory := uint64(194 << 20)
			runtime.Memory = &memory
			o := dashboardOptions{Locale: i18n.New(language), Snapshot: app.Snapshot{Installed: true, Service: service.Status{Active: true, State: "active"}}, Runtime: runtime, RuntimeReceived: true, Height: 24}
			card := overviewTrafficCard(o, width)
			plain := ansi.Strip(strings.Join(card.lines, "\n"))
			for _, metric := range []string{formatBytes(runtime.Traffic.UpTotal), formatBytes(runtime.Traffic.DownTotal), formatBytes(int64(memory))} {
				if !strings.Contains(plain, metric) {
					t.Fatalf("%s width %d split metric %q:\n%s", language, width, metric, plain)
				}
			}
			assertCanvas(t, strings.Join(card.lines, "\n"), width, len(card.lines))
		}
	}
}
