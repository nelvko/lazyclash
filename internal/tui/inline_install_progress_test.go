package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestInlineInstallGlobalStatusFollowsTheCommittedCore(t *testing.T) {
	for _, width := range []int{76, 160} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m := ready(&fakeBackend{})
			m.width, m.height = width, 40
			m.newJob("install")
			m.wizard.step = stepInstalling
			m.wizard.plan = app.InstallPlan{Operation: "install", Release: testRelease()}
			for _, tc := range []struct {
				progress           download.Progress
				badge, card, group string
			}{
				{download.Progress{Stage: "query"}, "◌ Installing", "· Connecting", "Ready 0/4"},
				{download.Progress{Stage: "download"}, "◌ Downloading", "· Downloading", "Ready 0/4"},
				{download.Progress{Stage: "extract"}, "◌ Installing", "· Extracting and checking archive", "Ready 0/4"},
				{download.Progress{Stage: "done"}, "◌ Installing", "· Installing", "Ready 0/4"},
				{download.Progress{Stage: "verify"}, "◌ Installing", "· Checking executable", "Ready 0/4"},
				{download.Progress{Stage: "deploy"}, "◌ Installing", "· Installing", "Ready 0/4"},
				{download.Progress{Stage: "geodata"}, "○ Stopped", "Installed", "Ready 0/4"},
				{download.Progress{Stage: "geodata", Detail: "GeoSite.dat", Downloaded: 30, Total: 100}, "○ Stopped", "Installed", "Downloading · Ready 0/4"},
				{download.Progress{Stage: "geodata", Detail: "GeoIP.dat", FileStatus: download.FileStaged}, "○ Stopped", "Installed", "Downloading · Ready 0/4"},
				{download.Progress{Stage: "geodata", Detail: "GeoIP.dat", FileStatus: download.FileComplete}, "○ Stopped", "Installed", "Downloading · Ready 1/4"},
				{download.Progress{Stage: "geodata", Detail: "ASN.mmdb", FileStatus: download.FileComplete}, "○ Stopped", "Installed", "Downloading · Ready 2/4"},
				{download.Progress{Stage: "geodata", Detail: "GeoSite.dat", Downloaded: 100, Total: 100}, "○ Stopped", "Installed", "Ready 2/4"},
				{download.Progress{Stage: "done"}, "○ Stopped", "Installed", "Ready 2/4"},
			} {
				p := tc.progress
				m, _ = update(m, nextProgressMsg{progressMsg: progressMsg{id: m.id, progress: p, transfers: m.wizard.transfers.observe(p, time.Now())}})
				screen := ansi.Strip(m.View().Content)
				if !strings.Contains(screen, tc.badge) || !strings.Contains(screen, "Core Status  "+tc.card) ||
					!strings.Contains(screen, "GeoData  "+tc.group) || strings.Contains(screen, "Not installed") {
					t.Fatalf("wrong sidebar or job status at %+v:\n%s", p, screen)
				}
			}
			m, _ = update(m, wizardMsg{id: m.id, kind: "install", result: app.InstallResult{InstalledVersion: "v1.19.33"},
				hasSnapshot: true, snapshot: onboardingDefaultSnapshot()})
			status, _, _ := headerCoreState(m.navigationOptions())
			if status != "○ Stopped" || !m.inlineInstallVisible() {
				t.Fatalf("completed job should show observed status beside its pending result, got %s", status)
			}
			body, _ := m.inlineInstallBody(width)
			title := m.tr("dashboard.overview.service") + "  " + status
			if !strings.Contains(ansi.Strip(body), title) {
				t.Fatalf("expected observed status beside the title:\n%s", ansi.Strip(body))
			}
			local := wizardState{step: stepInstalling, plan: app.InstallPlan{Local: "/tmp/mihomo"}, progress: download.Progress{Stage: "download"}}
			for _, tc := range []struct{ lang, downloading, copying string }{{"en", "Downloading", "Copying core"}, {"zh-Hans", "下载中", "正在复制内核"}} {
				m.locale = i18n.New(tc.lang)
				if got := m.inlineInstallPhase(local); got != tc.copying {
					t.Fatalf("local copy phase = %q, want %q", got, tc.copying)
				}
				remote := local
				remote.plan.Local = ""
				if got := m.inlineInstallPhase(remote); got != tc.downloading {
					t.Fatalf("download phase = %q, want %q", got, tc.downloading)
				}
				remote.cancelling = true
				if got := m.inlineInstallPhase(remote); got != m.tr("wizard.cancelling_progress") {
					t.Fatalf("cancelling download phase = %q", got)
				}
			}
		})
	}
}

func TestInlineInstallationRetainsOverlappingTransfersWhenUpdatesQueueFills(t *testing.T) {
	b := &fakeBackend{install: func(_ context.Context, _ app.InstallPlan, _ download.Config, report func(download.Progress)) (app.InstallResult, error) {
		report(download.Progress{Stage: "download", Downloaded: 120, Total: 120})
		report(download.Progress{Stage: "geodata"})
		report(download.Progress{Stage: "geodata", Detail: "GeoSite.dat", Downloaded: 66, BytesPerSecond: 11})
		for n := int64(1); n <= 80; n++ {
			report(download.Progress{Stage: "geodata", Detail: "geoip.metadb", Downloaded: n, Total: 100, BytesPerSecond: 17})
		}
		return app.InstallResult{InstalledVersion: testRelease().Version}, nil
	}}
	m := ready(b)
	b.snapshot = onboardingDefaultSnapshot()
	m.wizard.plan = app.InstallPlan{Release: testRelease()}
	cmds := commandBatch(t, m.runCoreInstall())
	result := cmds[0]() // Let the workers outrun rendering, then consume their reports.
	msg := cmds[1]()
	for msg != nil {
		v := msg.(nextProgressMsg)
		m, _ = update(m, v)
		msg = waitProgress(v.ctx, v.updates)()
	}
	body, _ := m.inlineInstallBody(160)
	wide := ansi.Strip(body)
	core, rest, foundCore := strings.Cut(wide, "geoip.metadb")
	known, rest, foundKnown := strings.Cut(rest, "GeoSite.dat")
	unknown, _, foundUnknown := strings.Cut(rest, "GeoIP.dat")
	if !foundCore || !foundKnown || !foundUnknown || !strings.Contains(core, "✓") ||
		!strings.Contains(known, "80 / 100 B") || !strings.Contains(known, "80%") || !strings.Contains(known, "17 B/s") ||
		!strings.Contains(unknown, "66 B") || !strings.Contains(unknown, "11 B/s") || strings.Contains(unknown, "%") {
		t.Fatalf("missing or mixed per-file progress: %s", wide)
	}
	narrow, _ := m.inlineInstallBody(40)
	for _, s := range []string{"Mihomo", "GeoSite.dat", "geoip.metadb", "80%", "66 B"} {
		if !strings.Contains(ansi.Strip(narrow), s) {
			t.Fatalf("narrow progress panel lost %q: %s", s, ansi.Strip(narrow))
		}
	}
	m, _ = update(m, result)
	m, _ = update(m, nextProgressMsg{progressMsg: progressMsg{id: m.id, progress: download.Progress{Stage: "download"}}})
	if len(m.wizard.transfers.files) != 3 || m.wizard.step != stepResult {
		t.Fatal("late progress changed the completed install")
	}
	m.runCoreInstall()
	if len(m.wizard.transfers.files) != 0 || m.wizard.transfers.geoStarted {
		t.Fatal("new installation inherited the previous file progress")
	}
}

func TestInlineInstallSlowTransferLosesETAWhileStalledAndResamples(t *testing.T) {
	m := ready(&fakeBackend{})
	m.wizard.step = stepInstalling
	t0 := time.Now()
	file := download.Progress{Stage: "geodata", Detail: "GeoSite.dat", Downloaded: 100, Total: 1000, BytesPerSecond: 10}
	sample := func(at time.Duration, received int64) {
		file.Downloaded = received
		m.wizard.transfers = m.wizard.transfers.observe(file, t0.Add(at))
	}
	detail := func(at time.Duration) string {
		row := m.installTransferRow(m.wizard, file.Detail, t0.Add(at))
		if row.detail != "" {
			return row.detail
		}
		return strings.TrimSpace(row.rate + " " + row.eta)
	}
	sample(0, 100)
	sample(time.Second, 110)
	if got := detail(time.Second); got != "10 B/s" {
		t.Fatalf("premature ETA %q", got)
	}
	sample(4*time.Second, 140)
	if got := detail(4 * time.Second); got != "10 B/s ~1 min left" {
		t.Fatalf("slow transfer %q", got)
	}
	// A repeated snapshot without new bytes must not clear the idle clock.
	sample(7*time.Second, 140)
	if got := detail(7 * time.Second); got != "10 B/s ~1 min left" {
		t.Fatalf("short gap hid the last sample: %q", got)
	}
	if got := detail(14 * time.Second); got != "No data for 10 s" {
		t.Fatalf("stalled transfer %q", got)
	}
	sample(15*time.Second, 150)
	if got := detail(15 * time.Second); got != "10 B/s" {
		t.Fatalf("stale estimate on recovery %q", got)
	}
	file.BytesPerSecond = 2 // The backend average still includes the stall.
	sample(19*time.Second, 190)
	if got := detail(19 * time.Second); got != "10 B/s ~1 min left" {
		t.Fatalf("recovery estimate used the stale rate: %s", got)
	}
	file.Total = 0
	sample(22*time.Second, 220)
	row := m.installTransferRow(m.wizard, file.Detail, t0.Add(22*time.Second))
	if row.state != "Receiving" || row.size != "220 B" || row.rate != "10 B/s" || row.eta != "" {
		t.Fatalf("unknown-length transfer %+v", row)
	}
}

func TestInstallFileETARemainsVisibleBelowTheSlowThreshold(t *testing.T) {
	m := ready(&fakeBackend{})
	m.wizard.step = stepInstalling
	t0 := time.Now()
	file := download.Progress{Stage: "download", Total: 500, BytesPerSecond: 10}
	for _, tc := range []struct {
		sec      int
		received int64
		wantETA  bool
	}{
		{0, 100, false},
		{3, 140, false}, // 27 seconds left: still a quick transfer.
		{4, 145, true},  // The continuous sample now predicts over 30 seconds.
		{5, 170, true},  // It falls below 30 seconds with the next burst.
		{7, 171, true},  // Above 30 again.
		{8, 490, true},  // Keep the estimate through the final bytes.
		{9, 500, false},
		{10, 120, false}, // Byte offset reset; begin sampling the new transfer.
	} {
		now := t0.Add(time.Duration(tc.sec) * time.Second)
		file.Downloaded = tc.received
		m.wizard.transfers = m.wizard.transfers.observe(file, now)
		row := m.installTransferRow(m.wizard, "Mihomo", now)
		if (row.eta != "") != tc.wantETA {
			t.Fatalf("at %ds (%d/500 bytes): unexpected ETA %q", tc.sec, tc.received, row.eta)
		}
	}
}

func TestInstallRetryElapsedMeasuresOnlyActiveAttempts(t *testing.T) {
	t0 := time.Now()
	plan := app.InstallPlan{Release: testRelease()}
	s := installTransfers{}.start(plan, t0)
	s = s.observe(download.Progress{Stage: "download", Downloaded: 300, Total: 1000}, t0)
	s.retryable, s.stopped = true, t0.Add(8*time.Second)
	retryAt := t0.Add(9 * time.Minute)
	if got := s.elapsed(retryAt); got != 8*time.Second {
		t.Fatalf("result time includes reading the result: %s", got)
	}
	for _, offset := range []int64{0, 300} {
		retry := s.start(plan, retryAt).observe(download.Progress{Stage: "download", Downloaded: offset, Total: 1000}, retryAt)
		if retry.elapsed(retryAt.Add(time.Second)) != 9*time.Second || retry.file("Mihomo").Downloaded != offset || retry.file("Mihomo").BytesPerSecond != 0 {
			t.Fatalf("retry timing or server offset changed: %+v", retry)
		}
	}
	plan.Release.Version = "different"
	if s.start(plan, retryAt).elapsed(retryAt) != 0 {
		t.Fatal("a different version inherited the previous install clock")
	}
}

type delayedInstallReadback struct {
	*fakeBackend
	release chan struct{}
}

func (b *delayedInstallReadback) Snapshot(ctx context.Context) (app.Snapshot, error) {
	select {
	case <-b.release:
		return onboardingDefaultSnapshot(), nil
	case <-ctx.Done():
		return app.Snapshot{}, ctx.Err()
	}
}

func TestCompletedInstallFreezesElapsedTimeBeforeStatusReadback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &fakeBackend{install: func(context.Context, app.InstallPlan, download.Config, func(download.Progress)) (app.InstallResult, error) {
			time.Sleep(2 * time.Second)
			return app.InstallResult{InstalledVersion: testRelease().Version}, nil
		}}
		m := ready(b)
		release := make(chan struct{})
		m.backend = &delayedInstallReadback{b, release}
		m.wizard.plan = app.InstallPlan{Operation: "install", Release: testRelease()}
		cmds := commandBatch(t, m.runCoreInstall())
		result := make(chan tea.Msg, 1)
		go func() { result <- cmds[0]() }()
		m.focus = "setup.cancel"
		m, _ = update(m, cmds[1]())
		time.Sleep(3 * time.Second)
		body, hits := m.inlineInstallBody(120)
		if !strings.Contains(ansi.Strip(body), m.tr("dashboard.setup.readingStatus")) || hasAction(hits, "setup.cancel") ||
			m.focus != "content" || m.wizard.transfers.elapsed(time.Now()) != 2*time.Second {
			t.Fatalf("incorrect status during readback:\n%s", ansi.Strip(body))
		}
		m, _ = update(m, special(tea.KeyEscape))
		m.cancelTask(false) // A late activation from the previous frame.
		if m.wizard.cancelling || m.opCtx.Err() != nil {
			t.Fatal("an already completed installation could still be cancelled")
		}
		close(release)
		m, _ = update(m, <-result)
		if m.completedInstall == nil || m.completedInstall.transfers.elapsed(time.Now()) != 2*time.Second {
			t.Fatal("the result lost the duration of the installation")
		}
	})
}

func TestInstallTotalTimeRemainsVisibleWhileScrolling(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &fakeBackend{}
		b.install = func(_ context.Context, plan app.InstallPlan, _ download.Config, report func(download.Progress)) (app.InstallResult, error) {
			b.snapshot = onboardingDefaultSnapshot()
			return app.InstallResult{InstalledVersion: plan.Release.Version, GeoData: &app.GeoPreparation{Prepared: app.DefaultGeoFiles()}}, nil
		}
		m := ready(b)
		m.locale = i18n.New("zh-Hans")
		m.width, m.height, m.focus = 60, 16, "setup.cancel"
		m.wizard.plan = app.InstallPlan{Operation: "install", Release: testRelease()}
		finish := actionCmd(t, m.runCoreInstall())
		time.Sleep(13 * time.Second)
		m.layout()

		checkClock := func(total string, atTop bool) {
			t.Helper()
			screen := ansi.Strip(m.View().Content)
			label := m.tr("dashboard.setup.elapsed", total)
			if strings.Count(screen, label) != 1 {
				t.Fatalf("expected one visible %q at scroll %d:\n%s", label, m.scroll, screen)
			}
			timer := strings.Index(screen, label)
			lines := strings.Split(screen, "\n")
			row := slices.IndexFunc(lines, func(line string) bool { return strings.Contains(line, label) })
			left, _, _ := strings.Cut(lines[row], label)
			g := dashboardGeometry(m.navigationOptions())
			if end := ansi.StringWidth(left) + ansi.StringWidth(label); end != g.x+g.width-2 {
				t.Fatalf("clock ends in column %d, want %d:\n%s", end, g.x+g.width-2, screen)
			}
			if atTop {
				if core := strings.Index(screen, "Mihomo"); m.scroll != 0 || core < 0 || timer >= core || !strings.Contains(left, "内核状态") {
					t.Fatalf("expected the clock at the right of the visible job heading:\n%s", screen)
				}
			} else if last := strings.Index(screen, "ASN.mmdb"); m.scroll == 0 || last < 0 || timer >= last || row != g.contentY-1 || strings.Contains(left, "内核状态") {
				t.Fatalf("only the clock should stay pinned above the scrolled files:\n%s", screen)
			}
		}
		m, _ = update(m, special(tea.KeyHome))
		checkClock("0:13", true)
		// A spinner tick refreshes elapsed time even with no new transfer events.
		time.Sleep(2 * time.Second)
		m, _ = update(m, m.spinner.Tick())
		checkClock("0:15", true)
		m, _ = update(m, special(tea.KeyEnd))
		checkClock("0:15", false)

		time.Sleep(4 * time.Second)
		m, _ = update(m, finish())
		if m.completedInstall == nil {
			t.Fatal("missing install result")
		}
		// Both renders occur after the completion timestamp; the result must stay frozen.
		time.Sleep(time.Minute)
		m, _ = update(m, special(tea.KeyHome))
		checkClock("0:19", true)
		m, _ = click(m, findTarget(t, m, "setup.geo-details"))
		m, _ = update(m, special(tea.KeyEnd))
		checkClock("0:19", false)
	})
}

func TestCompletedGeoDataDisclosureKeepsImportVisible(t *testing.T) {
	m := ready(&fakeBackend{})
	t.Cleanup(m.cancel)
	m.locale = i18n.New(i18n.Chinese)
	m.width, m.height = 42, 26
	m.wizard.step, m.focus = stepInstalling, "setup.cancel"
	snapshot := onboardingDefaultSnapshot()
	files := app.DefaultGeoFiles()
	m, _ = update(m, wizardMsg{id: m.id, kind: "install", hasSnapshot: true, snapshot: snapshot,
		result: app.InstallResult{InstalledVersion: snapshot.Version, GeoData: &app.GeoPreparation{Prepared: files}}})

	screen := ansi.Strip(m.View().Content)
	rows := strings.Split(screen, "\n")
	if m.focus != "setup.import" || !strings.Contains(rows[len(rows)-1], "Enter 导入订阅") ||
		!strings.Contains(screen, "▸ GeoData 已就绪 4/4") {
		t.Fatalf("completed install did not show its summary and focused import hint:\n%s", screen)
	}
	checkFiles := func(expanded bool) {
		t.Helper()
		screen := ansi.Strip(m.View().Content)
		for _, file := range files {
			if strings.Contains(screen, file) != expanded {
				t.Fatalf("expanded=%t: unexpected visibility for %s:\n%s", expanded, file, screen)
			}
		}
	}
	checkFiles(false)
	for _, id := range []string{"setup.start", "setup.done", "setup.geo-details"} {
		m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
		if m.focus != id {
			t.Fatalf("Shift+Tab focused %q, want %q", m.focus, id)
		}
	}
	m, _ = update(m, special(tea.KeyEnter))
	checkFiles(true)
	if m.focus != "setup.geo-details" || !strings.Contains(ansi.Strip(m.View().Content), "▾ GeoData 已就绪 4/4") {
		t.Fatalf("opening the disclosure did not reveal its files at the focus:\n%s", ansi.Strip(m.screen))
	}
	m, _ = click(m, findTarget(t, m, "setup.geo-details"))
	checkFiles(false)
	for _, id := range []string{"setup.done", "setup.start", "setup.import"} {
		m, _ = update(m, special(tea.KeyTab))
		if m.focus != id {
			t.Fatalf("Tab focused %q, want %q", m.focus, id)
		}
	}
	m.locale = i18n.New(i18n.English)
	m.layout()
	rows = strings.Split(ansi.Strip(m.View().Content), "\n")
	if footer := rows[len(rows)-1]; !strings.Contains(footer, "Enter Import subscription") {
		t.Fatalf("English import hint missing from narrow footer: %q", footer)
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.page != "profiles" || m.focus != "profiles.url" {
		t.Fatalf("import opened %s with focus %s", m.page, m.focus)
	}
}

func TestInstallClockFitsTheCardHeading(t *testing.T) {
	for _, tc := range []struct {
		lang       string
		width, row int
		inset      int
		clock      string
	}{
		{"zh-Hans", 128, 1, 2, "已用时 1:23:45"},
		{"en", 60, 2, 2, "Elapsed 1:23:45"},
		{"en", 40, 3, 2, "Elapsed 1:23:45"},
		{"en", 30, 0, 0, "Elapsed 1:23:45"},
		{"zh-Hans", 18, 1, 0, "已用时 1:23:45"},
		{"en", 10, 1, 0, "1:23:45"},
	} {
		t.Run(fmt.Sprintf("%s-%d", tc.lang, tc.width), func(t *testing.T) {
			m := ready(&fakeBackend{})
			m.locale = i18n.New(tc.lang)
			m.width, m.height = tc.width, 32
			m.wizard.step = stepInstalling
			m.wizard.progress = download.Progress{Stage: "download"}
			m.wizard.transfers.previous = time.Hour + 23*time.Minute + 45*time.Second
			card := m.inlineInstallCard(m.navigationOptions(), tc.width)
			line := ansi.Strip(card.Lines[tc.row])
			left, _, ok := strings.Cut(line, tc.clock)
			if !ok || ansi.StringWidth(left+tc.clock) != tc.width-tc.inset || card.clock.y != tc.row {
				t.Fatalf("expected %q in the upper right:\n%s", tc.clock, ansi.Strip(strings.Join(card.Lines, "\n")))
			}
			if !strings.Contains(ansi.Strip(strings.Join(card.Lines[:tc.row+1], "")), layout.Crop(m.tr("dashboard.overview.service"), tc.width)) {
				t.Fatalf("clock displaced the heading:\n%s", ansi.Strip(strings.Join(card.Lines, "\n")))
			}
		})
	}
}

func TestInlineTransferResultsKeepFileOutcomesAndFitAtEveryWidth(t *testing.T) {
	m := ready(&fakeBackend{})
	now := time.Now()
	w := wizardState{step: stepResult, plan: app.InstallPlan{Operation: "install", Release: testRelease()},
		result: app.InstallResult{GeoData: &app.GeoPreparation{Prepared: []string{"geoip.metadb"}, Failed: []string{"GeoSite.dat"}}}}
	w.transfers = w.transfers.observe(download.Progress{Stage: "geodata", Detail: "geoip.metadb", Downloaded: 120, Total: 120, FileStatus: download.FileComplete}, now)
	w.transfers = w.transfers.observe(download.Progress{Stage: "geodata", Detail: "GeoSite.dat", Downloaded: 40, Total: 80, FileStatus: download.FileTimedOut}, now)
	// The bytes arrived, but this file was not published in the final result.
	w.transfers = w.transfers.observe(download.Progress{Stage: "geodata", Detail: "GeoIP.dat", Downloaded: 50, Total: 50, FileStatus: download.FileStaged}, now)
	if row := m.installTransferRow(w, "GeoSite.dat", now); row.detail != m.tr("dashboard.setup.transferTimeout") {
		t.Fatalf("file-specific timeout was lost: %+v", row)
	}
	for _, width := range []int{22, 32, 40, 64, 92, 160} {
		d := inlineInstallDocument{model: &m, width: width}
		d.transferRows(w, now.Add(time.Hour))
		view := ansi.Strip(strings.Join(d.Lines, "\n"))
		for _, want := range append(app.DefaultGeoFiles(), "Mihomo", "40 / 80 B", "120 B", "Failed") {
			if !strings.Contains(view, want) {
				t.Fatalf("width %d lost %q:\n%s", width, want, view)
			}
		}
		flat := strings.Join(strings.Fields(view), " ")
		if !strings.Contains(flat, m.tr("dashboard.setup.geoReady", 1, 4)) || !strings.Contains(flat, m.tr("dashboard.setup.transferTimeout")) ||
			!strings.Contains(flat, m.tr("dashboard.setup.transferNotReady")) || strings.Count(view, "✓") != 2 || strings.Contains(view, "/s") || strings.Contains(view, "left") {
			t.Fatalf("result counts or transient metrics: %s", view)
		}
		for _, line := range d.Lines {
			if ansi.StringWidth(line) > width {
				t.Fatalf("width %d overflow: %q", width, line)
			}
		}
	}
	w.step, w.failedStage, w.err = stepResult, "download", "test-interruption"
	w.result = app.InstallResult{}
	w.transfers = installTransfers{}.observe(download.Progress{Stage: "download", Downloaded: 25, Total: 60}, now)
	for _, name := range append([]string{"Mihomo"}, app.DefaultGeoFiles()...) {
		want := "Not started"
		if name == "Mihomo" {
			want = "Interrupted"
		}
		if row := m.installTransferRow(w, name, now); row.state != want {
			t.Fatalf("%s result %+v", name, row)
		}
	}
	w.localMode, w.err = true, ""
	d := inlineInstallDocument{model: &m, width: 64}
	d.transferRows(w, now)
	local := ansi.Strip(strings.Join(d.Lines, "\n"))
	if strings.Contains(local, "GeoSite") || strings.Contains(local, " B") || !strings.Contains(local, "Verify Mihomo") || !strings.Contains(local, "✓") {
		t.Fatalf("local verification: %s", local)
	}
}

func TestInstallEscapeHintMatchesCurrentCancellationScope(t *testing.T) {
	for _, tc := range []struct{ lang, core, geo string }{
		{"en", "Cancel installation", "Cancel GeoData download"},
		{"zh-Hans", "取消安装", "取消 GeoData 下载"},
	} {
		m := ready(&fakeBackend{})
		m.locale = i18n.New(tc.lang)
		m.wizard.step = stepInstalling
		m.focus = "setup.cancel"
		for _, geo := range []bool{false, true} {
			m.wizard.transfers.geoStarted = geo
			scope := tc.core
			if geo {
				scope = tc.geo
			}
			hint := m.inlineInstallHint()
			body, _ := m.inlineInstallBody(120)
			if !strings.Contains(hint, "Esc "+scope) || !strings.Contains(ansi.Strip(body), scope) {
				t.Fatalf("%s, GEO %v: inconsistent cancellation scope in footer %q and card:\n%s", tc.lang, geo, hint, ansi.Strip(body))
			}
		}
	}
}

func TestInstallMetersFollowReferenceGrid(t *testing.T) {
	const mib = 1 << 20
	t0 := time.Unix(100, 0)
	now := t0.Add(8 * time.Second)
	w := wizardState{step: stepInstalling, plan: app.InstallPlan{Operation: "install"}}
	w.transfers = w.transfers.observe(download.Progress{Stage: "download", Downloaded: 8 * mib, Total: 8 * mib}, t0)
	file := download.Progress{Stage: "geodata", Detail: "geoip.metadb", Downloaded: mib, Total: 8 * mib}
	w.transfers = w.transfers.observe(file, t0)
	file.Downloaded, file.BytesPerSecond = 2*mib, mib/8
	w.transfers = w.transfers.observe(file, now)
	// Receiving the last byte is not confirmation that the file is usable.
	w.transfers = w.transfers.observe(download.Progress{Stage: "geodata", Detail: "GeoSite.dat", Downloaded: mib, Total: mib}, now)
	for _, width := range []int{128, 80, 40, 32} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m := ready(&fakeBackend{})
			m.locale = i18n.New("zh-Hans")
			m.noColor, m.colorProfile = false, colorprofile.TrueColor
			d := inlineInstallDocument{model: &m, width: width}
			d.transferRows(w, now)
			raw := strings.Join(d.Lines, "\n")
			lines := strings.Split(ansi.Strip(raw), "\n")
			findLine := func(text string) int {
				t.Helper()
				i := slices.IndexFunc(lines, func(line string) bool { return strings.Contains(line, text) })
				if i < 0 {
					t.Fatalf("missing %q:\n%s", text, ansi.Strip(raw))
				}
				return i
			}
			core, group := findLine("Mihomo"), findLine("GeoData")
			first, size, speed := findLine(file.Detail), findLine("2.0 / 8.0 MiB"), findLine("128.0 KiB/s")
			if core >= group || first != group+2 || strings.TrimSpace(lines[group+1]) != "" || strings.TrimRight(lines[group], " ") != "GeoData  下载中 · 已就绪 0/4" {
				t.Fatalf("expected the GeoData heading, ready count and one blank line before the files:\n%s", ansi.Strip(raw))
			}
			last := core - 1
			for _, name := range append([]string{"Mihomo"}, app.DefaultGeoFiles()...) {
				row := findLine(name)
				if row <= last || !strings.HasPrefix(lines[row], "  "+name) {
					t.Fatalf("indentation or order of %s:\n%s", name, ansi.Strip(raw))
				}
				last = row
			}
			eta := findLine("约剩 50 秒")
			if !strings.Contains(lines[first], "25%") || eta < speed {
				t.Fatalf("file status, size, rate and ETA:\n%s", ansi.Strip(raw))
			}
			meterRow := first
			if width >= 80 {
				coreBar, geoBar := strings.Index(lines[core], "▂"), strings.Index(lines[first], "▂")
				if geoBar < 0 || coreBar != geoBar || size != first || speed != first || (width == 128 && eta != first) || (width == 80 && eta != first+1) {
					t.Fatalf("expected aligned meters and inline transfer speed:\n%s", ansi.Strip(raw))
				}
			} else {
				meterRow++
				if size != meterRow+1 || speed != size+1 || eta != speed || !strings.HasPrefix(lines[size], "  2.0 / 8.0 MiB") || !strings.HasPrefix(lines[speed], "  128.0 KiB/s") ||
					strings.TrimSpace(lines[meterRow]) != strings.Repeat("▂", width-2) {
					t.Fatalf("stacked progress should use the indented file width:\n%s", ansi.Strip(raw))
				}
			}
			for _, color := range []string{theme.Info, theme.Divider} {
				cell := lipgloss.NewStyle().Foreground(lipgloss.Color(color)).Render("▂")
				open, _, _ := strings.Cut(cell, "▂")
				if open == "" || !strings.Contains(d.Lines[meterRow], open+"▂") {
					t.Fatalf("missing meter color %s: %q", color, d.Lines[meterRow])
				}
			}
			if width == 32 {
				m.noColor = true
				d = inlineInstallDocument{model: &m, width: width}
				d.transferRows(w, now.Add(stalledTransfer))
				meter := strings.TrimSpace(ansi.Strip(d.Lines[meterRow]))
				if strings.Count(meter, "━") != 8 || strings.Count(meter, "─") != 22 ||
					!strings.HasPrefix(ansi.Strip(d.Lines[speed]), "  已 10 秒未收到数据") {
					t.Fatalf("monochrome or stalled rendering:\n%s", ansi.Strip(strings.Join(d.Lines, "\n")))
				}
			}
		})
	}
}

func TestInstallMetersStayInPlaceAcrossStagesAndTransferUpdates(t *testing.T) {
	const mib = 1 << 20
	start := time.Unix(100, 0)
	files := app.DefaultGeoFiles()
	for _, lang := range []string{"en", "zh-Hans"} {
		for _, width := range []int{34, 40, 44, 52, 60, 72, 84, 128} {
			t.Run(fmt.Sprintf("%s/%d", lang, width), func(t *testing.T) {
				m := ready(&fakeBackend{})
				m.locale = i18n.New(lang)
				m.colorProfile, m.noColor = colorprofile.TrueColor, false
				m.wizard.step = stepInstalling
				m.wizard.plan = app.InstallPlan{Operation: "install", Release: testRelease()}
				m.wizard.transfers.started = start.Add(-9*time.Minute - 59*time.Second)
				type track struct{ x, y, width int }
				clockRow := -1
				measure := func(now time.Time) []track {
					t.Helper()
					options := m.navigationOptions()
					options.Now = now
					card := m.inlineInstallCard(options, width)
					if clockRow < 0 {
						clockRow = card.clock.y
					} else if card.clock.y != clockRow {
						t.Fatalf("at %s: clock moved from row %d to %d", m.wizard.progress.Stage, clockRow, card.clock.y)
					}
					var tracks []track
					for y, line := range card.Lines {
						line = ansi.Strip(line)
						if left, _, found := strings.Cut(line, "▂"); found {
							tracks = append(tracks, track{ansi.StringWidth(left), y, strings.Count(line, "▂")})
						}
					}
					if len(tracks) != 1+len(files) {
						t.Fatalf("expected a core track and %d GeoData tracks, got %v", len(files), tracks)
					}
					return tracks
				}
				waiting := measure(start)
				for _, stage := range []string{"query", "download", "extract", "done", "verify", "deploy", "geodata"} {
					m.wizard.progress = download.Progress{Stage: stage}
					m.wizard.transfers = m.wizard.transfers.observe(m.wizard.progress, start)
					if got := measure(start); !slices.Equal(got, waiting) {
						t.Fatalf("at %s: got tracks (x,y,width) %v, waiting %v", stage, got, waiting)
					}
					if stage == "download" {
						m.wizard.cancelling = true
						if got := measure(start); !slices.Equal(got, waiting) {
							t.Fatalf("while cancelling: got tracks (x,y,width) %v, waiting %v", got, waiting)
						}
						m.wizard.cancelling = false
					}
				}
				if got := measure(start.Add(time.Second)); !slices.Equal(got, waiting) {
					t.Fatalf("elapsed time changed from 9:59 to 10:00: got tracks (x,y,width) %v, waiting %v", got, waiting)
				}
				for _, frame := range []struct {
					seconds      int
					file         string
					bytes, total int64
					status       download.FileStatus
				}{
					{1, files[1], 1023 * 1024, 128 * mib, ""},
					{2, files[0], 650 * 1024, 0, ""},      // Unknown length.
					{6, files[1], 2 * mib, 128 * mib, ""}, // Speed and estimate.
					{7, files[2], mib, mib, download.FileStaged},
					{20, "", 0, 0, ""},                     // No bytes arrive while the clock ticks.
					{21, files[1], 3 * mib, 128 * mib, ""}, // Receiving again.
					{22, files[0], 650 * 1024, 0, download.FileTimedOut},
					{23, files[3], mib, mib, download.FileComplete},
					{24, files[1], 128 * mib, 128 * mib, download.FileComplete},
				} {
					now := start.Add(time.Duration(frame.seconds) * time.Second)
					if frame.file != "" {
						p := download.Progress{Stage: "geodata", Detail: frame.file, Downloaded: frame.bytes, Total: frame.total, FileStatus: frame.status}
						m.wizard.transfers = m.wizard.transfers.observe(p, now)
					}
					if got := measure(now); !slices.Equal(got, waiting) {
						t.Fatalf("at %ds (%s): got tracks (x,y,width) %v, waiting %v", frame.seconds, frame.file, got, waiting)
					}
				}
				m.wizard.step = stepResult
				m.wizard.result.GeoData = &app.GeoPreparation{Failed: files[:1], Prepared: files[1:]}
				if got := measure(start.Add(25 * time.Second)); !slices.Equal(got, waiting) {
					t.Fatalf("after completion: got tracks (x,y,width) %v, waiting %v", got, waiting)
				}
				m.wizard.err = "install failed"
				if got := measure(start.Add(25 * time.Second)); !slices.Equal(got, waiting) {
					t.Fatalf("after failure: got tracks (x,y,width) %v, waiting %v", got, waiting)
				}
			})
		}
	}
}
