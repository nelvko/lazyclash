package tui

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/buildinfo"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

func settingsTestSnapshot() app.Snapshot {
	return app.Snapshot{
		Installed: true, ConfigReady: true, HasRun: true,
		Version: "v1.19.33", RunningVersion: "v1.19.32", Controller: "127.0.0.1:9097",
		Service:         service.Status{State: "inactive", EnableState: "disabled", Linger: true, LingerKnown: true},
		Mode:            app.ModeStatus{Desired: "rule", Actual: "global"},
		CoreSettings:    mihomo.DefaultGeneralSettings(),
		RuntimeSettings: app.RuntimeSettings{MixedPort: 7897, ControllerPort: 9097},
		Capabilities:    app.Capabilities{Backend: service.SystemdBackend, Autostart: app.Capability{Supported: true}, Scope: "system", Runtime: app.Capability{Supported: true}, TUN: app.Capability{Supported: true}},
	}
}

func settingsPaintedTarget(t *testing.T, body string, hits []layout.Region, id string) string {
	t.Helper()
	for _, hit := range hits {
		if hit.ID == id {
			return ansi.Strip(ansi.Cut(strings.Split(body, "\n")[hit.Y], hit.X, hit.X+hit.W))
		}
	}
	t.Fatalf("setting %q has no target", id)
	return ""
}

func TestGeneralSettingsShowClientVersionIndependentlyOfCore(t *testing.T) {
	for _, o := range []dashboardOptions{
		{Snapshot: settingsTestSnapshot()},
		{Snapshot: app.Snapshot{}},
		{StateUnavailable: true},
	} {
		for _, lang := range []string{i18n.English, i18n.Chinese} {
			o.Locale = i18n.New(lang)
			for _, width := range []int{24, max(56, ansi.StringWidth(buildinfo.Version)+36)} {
				card := settingspage.Interface(o.settingsView(), width)
				button := settingspage.ClientUpdateID
				row := len(card.Lines) - 2 // Last row before the card's bottom padding.
				face := settingsPaintedTarget(t, strings.Join(card.Lines, "\n"), card.Targets, button)
				if !strings.Contains(face, o.Locale.T(button)) && !strings.Contains(face, o.Locale.T("settings.clientUpdateShort")) {
					t.Fatalf("%s width=%d: check button missing or clipped: %q", lang, width, face)
				}
				var x int
				for _, hit := range card.Targets {
					if hit.ID == button {
						x = hit.X
						if hit.Y != row || hit.H != 1 || hit.X <= 2 {
							t.Fatalf("%s: expected separate footer button, got %+v", lang, hit)
						}
					} else if hit.Y <= row && row < hit.Y+hit.H {
						t.Fatalf("%s: unexpected client version action: %+v", lang, hit)
					}
				}
				line := ansi.Strip(ansi.Cut(card.Lines[row], 0, x))
				if width >= 56 {
					if fields := strings.Fields(line); len(fields) != 2 || fields[0] != "lazyclash" || fields[1] != buildinfo.Version {
						t.Fatalf("%s: expected a passive version beside the button, got %q", lang, line)
					}
				} else {
					body := strings.Join(strings.Fields(ansi.Strip(strings.Join(card.Lines, "\n"))), "")
					if !strings.Contains(body, "lazyclash"+buildinfo.Version) {
						t.Fatalf("%s: client version did not reflow: %q", lang, body)
					}
				}
			}
		}
	}
}

func TestSettingsFillWindowWidthAcrossSidebarAndColumnBreakpoints(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, size := range []struct{ width, height, bodyWidth, columns int }{
			{240, 45, 215, 2}, {200, 40, 175, 2}, {160, 45, 135, 2}, {120, 32, 95, 2},
			{115, 32, 90, 2}, {114, 32, 110, 2}, {105, 32, 101, 2}, {104, 32, 100, 2}, {100, 28, 96, 2}, {99, 28, 95, 2},
			{84, 24, 80, 2}, {83, 24, 79, 1}, {80, 24, 76, 1}, {40, 16, 36, 1},
			{240, 19, 215, 2}, {120, 18, 95, 2}, {115, 9, 90, 2},
		} {
			t.Run(fmt.Sprintf("%s/%dx%d", language, size.width, size.height), func(t *testing.T) {
				o := dashboardOptions{Locale: i18n.New(language), Page: "settings", Width: size.width, Height: size.height, Snapshot: settingsTestSnapshot()}
				o.Header = (&Model{page: "settings", locale: o.Locale}).pageHeader()
				g := dashboardGeometry(o)
				if g.width != size.bodyWidth {
					t.Fatalf("settings body width=%d, want available width %d", g.width, size.bodyWidth)
				}
				screen, hits, _ := renderDashboard(o)
				assertCanvas(t, screen, size.width, size.height)
				assertRegions(t, hits, size.width, size.height)
				titles := ansi.Strip(strings.Split(screen, "\n")[g.y+1])
				if !strings.HasPrefix(ansi.Cut(titles, g.x, g.x+g.width), "  "+o.Locale.T("settings.interface")) || strings.Contains(titles, o.Locale.T("settings.mihomo")) != (size.columns == 2) {
					t.Fatalf("unexpected titles in %d-column settings: %q", size.columns, titles)
				}
			})
		}
	}
}

func TestSettingsCardsStackAtTheirNaturalHeights(t *testing.T) {
	installed := settingsTestSnapshot()
	running := installed
	running.Service.Active, running.Service.State = true, "active"

	for _, tc := range []struct {
		name          string
		width, height int
		snapshot      app.Snapshot
	}{
		{"installed", 160, 45, installed},
		{"odd width with running service", 121, 18, running},
		{"two columns before installation", 80, 24, app.Snapshot{}},
		{"single column", 79, 24, installed},
		{"narrow", 40, 16, running},
		{"minimal", 3, 2, installed},
		{"one cell", 1, 1, installed},
	} {
		for _, language := range []string{i18n.English, i18n.Chinese} {
			t.Run(tc.name+"/"+language, func(t *testing.T) {
				o := dashboardOptions{Locale: i18n.New(language), Height: tc.height, Snapshot: tc.snapshot}
				body, hits := o.settingsView().Content(tc.width)
				rows := strings.Split(ansi.Strip(body), "\n")
				assertCanvas(t, body, tc.width, len(rows))
				assertRegions(t, hits, tc.width, len(rows))

				// Each column must reproduce its standalone cards, including their
				// padding and local hit rectangles, with one blank row between.
				checkColumn := func(x, width int, cards ...func(settingspage.Options, int) settingspage.Card) int {
					t.Helper()
					var want []string
					for _, render := range cards {
						card := render(o.settingsView(), width)
						if len(card.Lines) == 0 {
							continue
						}
						if len(want) > 0 {
							want = append(want, "")
						}
						for _, target := range card.Targets {
							target.X += x
							target.Y += len(want)
							if got := findTarget(t, Model{targets: hits}, target.ID); got != target {
								t.Fatalf("misplaced %s: got %+v, want %+v", target.ID, got, target)
							}
						}
						want = append(want, card.Lines...)
					}
					for y, row := range rows {
						expected := ""
						if y < len(want) {
							expected = ansi.Strip(want[y])
						}
						got := ansi.Cut(row, x, x+width)
						if strings.TrimRight(got, " ") != strings.TrimRight(expected, " ") {
							t.Fatalf("column at %d, row %d: got %q, want %q", x, y, got, expected)
						}
					}
					return len(want)
				}
				var height int
				if tc.width < 80 {
					height = checkColumn(0, tc.width, settingspage.Interface, settingspage.Mihomo, settingspage.Core, settingspage.NetworkCard)
				} else {
					left := (tc.width - 2) / 2
					leftHeight := checkColumn(0, left, settingspage.Interface, settingspage.Core, settingspage.NetworkCard)
					rightHeight := checkColumn(left+2, tc.width-left-2, settingspage.Mihomo)
					height = max(leftHeight, rightHeight)
				}
				if len(rows) != height {
					t.Fatalf("body height = %d, want %d", len(rows), height)
				}
			})
		}
	}
}

func TestCoreSettingsTabsHaveEqualHeightAndExposeOnlyTheirControls(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, size := range []struct{ cardWidth, terminalHeight int }{
			{23, 16}, {35, 24}, {40, 46}, {60, 24}, {60, 36}, {80, 46}, {120, 46},
		} {
			width := size.cardWidth
			o := dashboardOptions{Locale: i18n.New(language), Height: size.terminalHeight, Snapshot: settingsTestSnapshot()}
			want := [][]string{
				{"runtime-settings", "settings.allowLAN", "settings.accessRules", "settings.proxyAuth", "settings.copyProxyAddress", "settings.externalControl"},
				{"settings.ipv6", "settings.tcpConcurrent", "settings.tcpKeepAlive", "settings.keepAliveIdle", "settings.keepAliveInterval", "settings.unifiedDelay", "settings.logLevel", "settings.findProcessMode"},
				{"settings.geoAutoUpdate", "settings.geodataLoader", settingspage.GeoID, "settings.etagSupport", "settings.storeFakeIP"},
			}
			height := 0
			for tab, id := range settingspage.TabIDs() {
				o.settingsTab = settingspage.Tab(tab)
				card := settingspage.Mihomo(o.settingsView(), width)
				if tab > 0 && len(card.Lines) != height {
					t.Fatalf("%s/card=%d,terminalHeight=%d: tab %s changed height from %d to %d", language, width, size.terminalHeight, id, height, len(card.Lines))
				}
				height = len(card.Lines)
				if len(card.Targets) != len(settingspage.TabIDs())+len(want[tab]) {
					t.Fatalf("%s: unexpected controls %+v", id, card.Targets)
				}
				for i, name := range settingspage.TabIDs() {
					if card.Targets[i].ID != name {
						t.Fatalf("%s: clickable tab %d = %s, want %s", id, i, card.Targets[i].ID, name)
					}
				}
				for i, target := range card.Targets[len(settingspage.TabIDs()):] {
					if target.ID != want[tab][i] {
						t.Fatalf("%s: target %d = %s", id, i, target.ID)
					}
				}
				assertCanvas(t, strings.Join(card.Lines, "\n"), width, height)
				assertRegions(t, card.Targets, width, height)
				if tab == int(settingspage.Access) {
					for _, action := range []string{"runtime-settings", "settings.allowLAN", "settings.accessRules", "settings.proxyAuth", "settings.externalControl"} {
						target := findTarget(t, Model{targets: card.Targets}, action)
						if target.X != 0 || target.W != width {
							t.Fatalf("%s only clickable at %+v", action, target)
						}
					}
				}
			}
			o.settingsTab = settingspage.Network
			o.Snapshot.CoreSettings.DisableKeepAlive = "on"
			if hits := settingspage.Mihomo(o.settingsView(), width).Targets; hasAction(hits, "settings.keepAliveInterval") || hasAction(hits, "settings.keepAliveIdle") {
				t.Fatal("disabled keepalive exposed editable timers")
			}
			o.settingsTab = settingspage.Resources
			o.Snapshot.CoreSettings.GeoAutoUpdate = "on"
			if !hasAction(settingspage.Mihomo(o.settingsView(), width).Targets, "settings.geoUpdateInterval") {
				t.Fatal("enabled GEO schedule lacks editable interval")
			}
		}
	}
}

func TestSettingsProxyAuthSummary(t *testing.T) {
	for _, tc := range []struct {
		language string
		values   []string
	}{
		{i18n.Chinese, []string{"未配置 ❯", "1 个用户 ❯", "2 个用户 ❯"}},
		{i18n.English, []string{"Not configured ❯", "1 user ❯", "2 users ❯"}},
	} {
		o := dashboardOptions{Locale: i18n.New(tc.language), Snapshot: settingsTestSnapshot()}
		for count, value := range tc.values {
			o.Snapshot.RuntimeSettings.ProxyUserCount = count
			body, hits := o.settingsView().Content(160)
			row := settingsPaintedTarget(t, body, hits, "settings.proxyAuth")
			want := o.Locale.T("settings.proxyAuth") + " " + value
			if got := strings.Join(strings.Fields(row), " "); got != want {
				t.Errorf("%s, %d users: got %q, want %q", tc.language, count, got, want)
			}
		}
	}
}

func TestSettingsEditorRowShowsSavedCommandAndOpensFullValue(t *testing.T) {
	const width = 40
	for _, tc := range []struct {
		command, suffix string
	}{
		{"", "❯"},
		{"nvim -f", "nvim -f ❯"},
		{"nvim --cmd 'echo " + strings.Repeat("编辑", 15) + "'", "… ❯"},
	} {
		m := ready(&fakeBackend{prefs: preferences.Values{Editor: tc.command}})
		m.page, m.focus, m.width, m.height = "settings", "settings.language", width, 24
		m.locale = i18n.New(i18n.Chinese)
		m.layout()
		row := findTarget(t, m, "editor.configure")
		if row.W != dashboardBodyWidth(m.navigationOptions()) || row.H != 1 {
			t.Fatalf("command %q should have one full-width row: %+v", tc.command, row)
		}
		line := strings.TrimSpace(settingsPaintedTarget(t, m.screen, m.targets, row.ID))
		label := m.tr("settings.editor")
		if !strings.HasPrefix(line, label) || !strings.HasSuffix(line, tc.suffix) {
			t.Fatalf("command %q rendered as %q", tc.command, line)
		}
		if tc.command == "" && strings.TrimSpace(strings.TrimPrefix(line, label)) != "❯" {
			t.Fatalf("automatic editor should show just an arrow: %q", line)
		}
		m, _ = click(m, row)
		if m.form != "editor-preference" || m.input.Value() != tc.command {
			t.Fatalf("editor row did not open complete command %q", tc.command)
		}
	}
}

func TestCoreSettingsTabKeyboardAndMouseNavigation(t *testing.T) {
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	directionCleanup(t, &m)
	m.page, m.focus, m.width, m.height = "settings", settingspage.Tab(0).ID(), 160, 45
	m.layout()
	m, _ = update(m, special(tea.KeyRight))
	if m.settings.Tab != settingspage.Network || m.focus != settingspage.Network.ID() {
		t.Fatal("right arrow did not select the next tab")
	}
	m, _ = update(m, special(tea.KeyTab))
	if m.focus != "settings.ipv6" {
		t.Fatalf("Tab selected %s outside the current pane", m.focus)
	}
	target := findTarget(t, m, settingspage.Resources.ID())
	m, _ = update(m, tea.MouseClickMsg{X: target.X + target.W - 1, Y: target.Y, Button: tea.MouseLeft})
	if m.settings.Tab != settingspage.Resources || m.focus != target.ID || hasAction(m.targets, "settings.ipv6") {
		t.Fatal("clicking the tab padding should select and focus the resources pane")
	}
	m, _ = update(m, special(tea.KeyRight))
	if m.settings.Tab != settingspage.Access || m.hover != "" {
		t.Fatal("keyboard navigation should switch tabs and clear mouse hover")
	}
}

func TestSettingsSwitchesAndSelectsAlignAtCardEdges(t *testing.T) {
	const inset = 2
	controls := []struct {
		id, label string
		card      func(settingspage.Options, int) settingspage.Card
	}{
		{"settings.language", "dashboard.language.title", settingspage.Interface},
		{"settings.theme", "settings.theme", settingspage.Interface},
		{"key-hints.toggle", "dashboard.interface.keyHints", settingspage.Interface},
		{settingspage.AutostartID, "settings.autostart", settingspage.Core},
		{"settings.ipv6", "settings.ipv6", settingspage.Mihomo},
		{"settings.unifiedDelay", "settings.unifiedDelay", settingspage.Mihomo},
		{"settings.logLevel", "settings.logLevel", settingspage.Mihomo},
		{"settings.tcpConcurrent", "settings.tcpConcurrent", settingspage.Mihomo},
		{"settings.tcpKeepAlive", "settings.tcpKeepAlive", settingspage.Mihomo},
		{"settings.findProcessMode", "settings.findProcessMode", settingspage.Mihomo},
		{"settings.etagSupport", "settings.etagSupport", settingspage.Mihomo},
	}
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, c := range controls {
			o := dashboardOptions{Locale: i18n.New(language), Snapshot: settingsTestSnapshot(), Focus: c.id, PlainButtons: true, Monochrome: true}
			o.settingsTab = settingspage.Network
			if c.id == "settings.etagSupport" {
				o.settingsTab = settingspage.Resources
			}
			label := o.Locale.T(c.label)
			if c.id == "key-hints.toggle" || c.id == "settings.unifiedDelay" || c.id == "settings.tcpConcurrent" {
				label += " ⓘ"
			}
			render := func(width int) (layout.Block, layout.Region) {
				block := c.card(o.settingsView(), width)
				return block.Block, findTarget(t, Model{targets: block.Targets}, c.id)
			}
			_, wide := render(120)
			exactFit := 2*inset + ansi.StringWidth(label) + 2 + wide.W
			for _, width := range []int{exactFit - 1, exactFit, 120} {
				block, hit := render(width)
				labelY, wantX := hit.Y, width-inset-wide.W
				if width < exactFit {
					labelY = hit.Y - 1
					if c.id == "settings.language" || c.id == "settings.theme" || c.id == "key-hints.toggle" || c.id == settingspage.AutostartID {
						wantX = inset
					}
				}
				if labelY < 0 || !strings.HasPrefix(ansi.Strip(block.Lines[labelY]), "› "+label) || hit.X != wantX || hit.W != wide.W {
					t.Fatalf("%s/%s at %d: label and control misplaced, hit %+v, want X=%d\n%s", language, c.id, width, hit, wantX, ansi.Strip(strings.Join(block.Lines, "\n")))
				}
				face := ansi.Strip(ansi.Cut(block.Lines[hit.Y], hit.X, hit.X+hit.W))
				focusedSwitch := face == "  ░░░░██" || face == "  ██░░░░"
				focusedSelect := strings.HasPrefix(face, "  [") && strings.HasSuffix(face, "]")
				if !focusedSwitch && !focusedSelect {
					t.Fatalf("%s/%s at %d: hit misses focused control: %q", language, c.id, width, face)
				}
			}
		}
	}
}

func TestSettingsMihomoSwitchWaitsForSavedValueAndAllowsRetry(t *testing.T) {
	b := &fakeBackend{snapshot: settingsTestSnapshot()}
	b.snapshot.CoreSettings.IPv6, b.snapshot.CoreSettings.UnifiedDelay, b.snapshot.CoreSettings.LogLevel = "off", "on", "warning"
	calls := 0
	b.setCoreSetting = func(_ context.Context, key, value string) error {
		calls++
		if key != "ipv6" || value != "on" {
			t.Fatalf("toggle sent key=%q value=%q", key, value)
		}
		if calls == 1 {
			return errors.New("reload failed")
		}
		b.snapshot.CoreSettings.IPv6 = value
		return nil
	}
	m := ready(b)
	directionCleanup(t, &m)
	m.settings.Tab = settingspage.Network
	m.page, m.focus, m.width, m.height = "settings", "settings.ipv6", 160, 45
	m.layout()
	for attempt := 1; attempt <= 2; attempt++ {
		var cmd tea.Cmd
		if attempt == 1 {
			m, cmd = update(m, special(tea.KeyEnter))
		} else {
			hit := findTarget(t, m, "settings.ipv6")
			m, cmd = update(m, tea.MouseClickMsg{X: hit.X + hit.W - 1, Y: hit.Y, Button: tea.MouseLeft})
		}
		if m.menu.IsOpen() || !m.busy || m.snapshot.CoreSettings.IPv6 != "off" {
			t.Fatal("activating the switch should save immediately and display the last confirmed setting")
		}
		m = finishProfileJob(t, m, cmd)
		if attempt == 1 && (m.snapshot.CoreSettings.IPv6 != "off" || !strings.Contains(m.failure, "reload failed")) {
			t.Fatal("failed switch changed the current value or hid the error")
		}
	}
	if calls != 2 || m.snapshot.CoreSettings.IPv6 != "on" || m.snapshot.CoreSettings.UnifiedDelay != "on" || m.snapshot.CoreSettings.LogLevel != "warning" {
		t.Fatalf("unexpected saved Mihomo settings after toggle: %+v", m.snapshot.CoreSettings)
	}
	if !strings.Contains(settingsPaintedTarget(t, m.screen, m.targets, m.focus), "░░░░██") {
		t.Fatal("the IPv6 switch did not display the confirmed value")
	}
}

func TestSettingsMihomoLogMenuOffersOnlyFixedLevels(t *testing.T) {
	b := &fakeBackend{snapshot: settingsTestSnapshot()}
	b.setCoreSetting = func(_ context.Context, key, value string) error {
		if key != "log-level" || value != "silent" {
			t.Fatalf("log menu sent key=%q value=%q", key, value)
		}
		b.snapshot.CoreSettings.LogLevel = value
		return nil
	}
	m := ready(b)
	directionCleanup(t, &m)
	m.settings.Tab = settingspage.Network
	m.page, m.focus, m.width, m.height = "settings", "settings.logLevel", 160, 45
	m.layout()
	m, _ = update(m, special(tea.KeyEnter))
	want := []string{"debug", "info", "warning", "error", "silent"}
	if !m.menu.IsOpen() || len(m.menu.Items()) != len(want) || m.menu.SelectedIndex() != 1 {
		t.Fatalf("unexpected log-level menu: %+v", m.menu)
	}
	for i, level := range want {
		if item := m.menu.Items()[i]; item.ID != level || item.Label != level || item.Checked != (level == "info") {
			t.Fatalf("unexpected log level at %d: %+v", i, item)
		}
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.menu.IsOpen() || m.busy {
		t.Fatal("selecting the current log level started a save")
	}
	m, _ = click(m, findTarget(t, m, m.focus))
	bounds := m.menu.Bounds()
	last := tea.Mouse{X: bounds.X + 2, Y: bounds.Y + bounds.H - 2, Button: tea.MouseLeft}
	before := strings.Split(m.screen, "\n")[last.Y]
	m, _ = update(m, tea.MouseMotionMsg{X: last.X, Y: last.Y})
	if m.menu.SelectedIndex() != 1 || strings.Split(m.screen, "\n")[last.Y] != before {
		t.Fatal("moving over silent changed the dropdown highlight or keyboard choice")
	}
	var cmd tea.Cmd
	m, cmd = update(m, tea.MouseClickMsg(last))
	m = finishProfileJob(t, m, cmd)
	if !strings.Contains(strings.Join(strings.Fields(settingsPaintedTarget(t, m.screen, m.targets, m.focus)), " "), "silent ▾") {
		t.Fatal("the dropdown did not display the saved log level")
	}
}

func TestSettingsCoreSwitchesSaveMihomoValues(t *testing.T) {
	for _, tc := range []struct {
		id, key, first, second string
		startsOn               bool
	}{
		{"settings.ipv6", "ipv6", "off", "on", true},
		{"settings.tcpConcurrent", "tcp-concurrent", "on", "off", false},
		{"settings.tcpKeepAlive", "disable-keep-alive", "on", "off", true},
		{"settings.unifiedDelay", "unified-delay", "on", "off", false},
		{"settings.etagSupport", "etag-support", "off", "on", true},
		{"settings.geoAutoUpdate", "geo-auto-update", "on", "off", false},
		{"settings.storeFakeIP", "profile.store-fake-ip", "on", "off", false},
	} {
		t.Run(tc.id, func(t *testing.T) {
			b := &fakeBackend{snapshot: settingsTestSnapshot()}
			var written string
			b.setCoreSetting = func(_ context.Context, key, value string) error {
				if key != tc.key {
					t.Fatalf("sent key %q, want %q", key, tc.key)
				}
				saved, err := b.snapshot.CoreSettings.With(key, value)
				if err == nil {
					b.snapshot.CoreSettings = saved
					written = value
				}
				return err
			}
			m := ready(b)
			directionCleanup(t, &m)
			m.settings.Tab = settingspage.Network
			if tc.id == "settings.etagSupport" || tc.id == "settings.geoAutoUpdate" || tc.id == "settings.storeFakeIP" {
				m.settings.Tab = settingspage.Resources
			}
			m.page, m.focus, m.width, m.height = "settings", tc.id, 160, 45
			m.layout()
			on := tc.startsOn
			for _, want := range []string{tc.first, tc.second} {
				var cmd tea.Cmd
				m, cmd = update(m, special(tea.KeyEnter))
				m = finishProfileJob(t, m, cmd)
				if written != want {
					t.Fatalf("saved %s=%s, want %s", tc.key, written, want)
				}
				on = !on
				track := "██░░░░"
				if on {
					track = "░░░░██"
				}
				if got := settingsPaintedTarget(t, m.screen, m.targets, tc.id); !strings.HasSuffix(got, track) {
					t.Fatalf("after saving %s=%s, switch = %q, want %q", tc.key, want, got, track)
				}
			}
		})
	}
}

func TestSettingsProcessMenuUsesLocalizedLabelsAndNativeValues(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		t.Run(lang, func(t *testing.T) {
			b := &fakeBackend{snapshot: settingsTestSnapshot()}
			b.setCoreSetting = func(_ context.Context, key, value string) error {
				if key != "find-process-mode" || value != "always" {
					t.Fatalf("selection saved %s=%s", key, value)
				}
				b.snapshot.CoreSettings.FindProcessMode = value
				return nil
			}
			m := ready(b)
			directionCleanup(t, &m)
			m.locale = i18n.New(lang)
			m.settings.Tab = settingspage.Network
			m.page, m.focus, m.width, m.height = "settings", "settings.findProcessMode", 160, 45
			m.layout()
			m, _ = click(m, findTarget(t, m, m.focus))
			want := []components.MenuItem{
				{ID: "strict", Label: m.tr("settings.processAsNeeded"), Checked: true},
				{ID: "always", Label: m.tr("settings.processAlways")},
				{ID: "off", Label: m.tr("settings.processOff")},
			}
			if !m.menu.IsOpen() || len(m.menu.Items()) != len(want) || m.menu.SelectedIndex() != 0 {
				t.Fatalf("unexpected process menu: %+v", m.menu)
			}
			for i, item := range want {
				if m.menu.Items()[i] != item {
					t.Fatalf("process menu item %d = %+v, want %+v", i, m.menu.Items()[i], item)
				}
			}
			m, _ = update(m, special(tea.KeyDown))
			var cmd tea.Cmd
			m, cmd = update(m, special(tea.KeyEnter))
			m = finishProfileJob(t, m, cmd)
			face := settingsPaintedTarget(t, m.screen, m.targets, m.focus)
			if !strings.Contains(face, m.tr("settings.processAlways")) {
				t.Fatalf("saved process mode missing from trigger %q", face)
			}
		})
	}
}

func TestSettingsUninstalledActionsAndHeaderOwnership(t *testing.T) {
	o := dashboardOptions{Locale: i18n.New(i18n.English), Width: 160, Height: 45}
	body, hits := o.settingsView().Content(120)
	actions := []string{"install", "network", "settings.language", "settings.startPage", "key-hints.toggle", "settings.theme", "editor.configure", settingspage.ClientUpdateID, settingspage.AppGeneral.ID(), settingspage.AppSubscriptions.ID(), settingspage.AppSpeedTest.ID()}
	for _, id := range actions {
		if !hasAction(hits, id) {
			t.Fatalf("uninstalled settings lost %s", id)
		}
	}
	if len(hits) != len(actions) || !strings.Contains(ansi.Strip(body), o.Locale.T("settings.afterInstall")) {
		t.Fatal("uninstalled settings expose installed-core actions or omit their availability")
	}
	stacked, _ := o.settingsView().Content(36)
	stacked = ansi.Strip(stacked)
	interfaceAt := strings.Index(stacked, o.Locale.T("settings.interface"))
	coreAt := strings.Index(stacked, o.Locale.T("settings.core"))
	paramsAt := strings.Index(stacked, o.Locale.T("settings.mihomo"))
	if !(0 <= interfaceAt && interfaceAt < coreAt && coreAt < paramsAt) || strings.Contains(stacked, o.Locale.T("settings.tab.access")) {
		t.Fatalf("uninstalled narrow settings put hidden parameters before installation:\n%s", stacked)
	}
	o.Page = "settings"
	o.Header = (&Model{page: "settings", locale: o.Locale}).pageHeader()
	if o.Header.owns("network") {
		t.Fatal("download settings still has a header action")
	}
	_, hits, _ = renderDashboard(o)
	networks := 0
	for _, hit := range hits {
		if hit.ID == "network" {
			networks++
		}
	}
	if networks != 1 {
		t.Fatalf("expected one download settings row, got %d", networks)
	}
}

func TestSettingsThemeMenuTracksTriggerAndKeepsChoicePending(t *testing.T) {
	const id = "settings.theme"
	for _, tc := range []struct{ language, light, dark, auto string }{
		{i18n.English, "Light", "Dark", "Auto"},
		{i18n.Chinese, "浅色", "深色", "自动"},
	} {
		t.Run(tc.language, func(t *testing.T) {
			m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
			directionCleanup(t, &m)
			m.locale, m.page, m.focus = i18n.New(tc.language), "settings", id
			m, _ = update(m, tea.WindowSizeMsg{Width: 160, Height: 45})
			checkTrigger := func(arrow string) {
				t.Helper()
				face := settingsPaintedTarget(t, m.screen, m.targets, id)
				if !strings.Contains(face, tc.dark) || !strings.Contains(face, arrow) {
					t.Fatalf("theme trigger %q should show %q and %s", face, tc.dark, arrow)
				}
			}
			checkTrigger("▾")
			m, _ = update(m, special(tea.KeyEnter))
			checkTrigger("▴")
			options := []components.MenuItem{
				{ID: preferences.ThemeAuto, Label: tc.auto},
				{ID: preferences.ThemeLight, Label: tc.light},
				{ID: preferences.ThemeDark, Label: tc.dark, Checked: true},
			}
			if !m.menu.IsOpen() || len(m.menu.Items()) != len(options) {
				t.Fatalf("expected three theme options, got %+v", m.menu)
			}
			for i, want := range options {
				if got := m.menu.Items()[i]; got != want {
					t.Fatalf("theme option %d = %+v, want %+v", i, got, want)
				}
			}
			m, _ = update(m, special(tea.KeyUp))
			m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
			trigger := findTarget(t, m, id)
			if !m.menu.IsOpen() || m.menu.Anchor() != trigger || m.menu.SelectedIndex() != 1 || !m.menu.Items()[2].Checked {
				t.Fatal("resizing lost the trigger, pending light choice, or saved dark check")
			}
			m, _ = update(m, special(tea.KeyEscape))
			if m.menu.IsOpen() || m.busy || m.theme != preferences.ThemeDark || m.focus != id {
				t.Fatalf("cancelling changed the theme or focus: %s, %s", m.theme, m.focus)
			}
			checkTrigger("▾")
		})
	}
}

func TestSettingsThemeExplainsAutoChoiceWithoutMovingControls(t *testing.T) {
	for _, tc := range []struct{ language, theme, light, dark, auto, autoDark, autoLight string }{
		{i18n.English, "Theme", "Light", "Dark", "Auto", "Current: Dark", "Current: Light"},
		{i18n.Chinese, "主题", "浅色", "深色", "自动", "当前深色", "当前浅色"},
	} {
		for _, width := range []int{120, 24} {
			var baseline map[string]layout.Region
			for _, want := range []struct{ theme, effective, label, note string }{
				{preferences.ThemeDark, preferences.ThemeDark, tc.dark, ""},
				{preferences.ThemeLight, preferences.ThemeLight, tc.light, ""},
				{preferences.ThemeAuto, preferences.ThemeDark, tc.auto, tc.autoDark},
				{preferences.ThemeAuto, preferences.ThemeLight, tc.auto, tc.autoLight},
			} {
				o := dashboardOptions{Locale: i18n.New(tc.language), Theme: want.theme, EffectiveTheme: want.effective}.settingsView()
				o.Tooltips = true
				card := settingspage.Interface(o, width)
				content := strings.Join(card.Lines, "\n")
				face := settingsPaintedTarget(t, content, card.Targets, "settings.theme")
				coords := make(map[string]layout.Region)
				var trigger layout.Region
				for _, hit := range card.Targets {
					coords[hit.ID] = layout.Region{X: hit.X, Y: hit.Y, W: hit.W, H: hit.H}
					if hit.ID == "settings.theme" {
						trigger = hit
					}
				}
				if baseline == nil {
					baseline = coords
				}
				for _, id := range []string{"settings.theme", "key-hints.toggle", "editor.configure"} {
					if coords[id].W == 0 || coords[id] != baseline[id] {
						t.Fatalf("%s/%d/%s: %s moved from %+v to %+v", tc.language, width, want.theme, id, baseline[id], coords[id])
					}
				}
				if !strings.Contains(face, want.label) || !strings.Contains(face, "▾") ||
					strings.Contains(face, tc.autoDark) || strings.Contains(face, tc.autoLight) {
					t.Fatalf("theme trigger should only describe saved preference: %q", face)
				}
				plain := ansi.Strip(content)
				themeLine := ansi.Strip(card.Lines[trigger.Y])
				both := strings.Contains(plain, tc.autoDark) || strings.Contains(plain, tc.autoLight)
				switch {
				case want.note == "":
					if both || trigger.Tooltip.Text != "" {
						t.Fatal("explicit colors should not display the automatic status")
					}
				case width == 120:
					if !strings.Contains(themeLine, tc.theme+" · "+want.note) || trigger.Tooltip.Text != "" {
						t.Fatalf("expected a status inline with the title, not duplicated as a tooltip: %s", themeLine)
					}
				default:
					if !strings.Contains(themeLine, tc.theme) || both || trigger.Tooltip.Text != want.note || !trigger.Tooltip.OnFocus {
						t.Fatalf("short row should keep only the label with a focus tooltip: %s, %+v", themeLine, trigger.Tooltip)
					}
				}
			}
		}
	}
}

func TestSettingsAutoThemeStatusFollowsTerminalBackground(t *testing.T) {
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	directionCleanup(t, &m)
	m.page, m.focus = "settings", "settings.theme"
	m.locale, m.theme = i18n.New(i18n.Chinese), preferences.ThemeAuto
	m, _ = update(m, tea.WindowSizeMsg{Width: 118, Height: 35})
	dark := findTarget(t, m, "settings.theme")
	below := findTarget(t, m, "editor.configure")
	if !strings.Contains(ansi.Strip(m.screen), "主题 · 当前深色") {
		t.Fatal("auto initially should show the current dark rendering")
	}
	m, _ = update(m, tea.BackgroundColorMsg{Color: color.White})
	if m.theme != preferences.ThemeAuto || !strings.Contains(ansi.Strip(m.screen), "主题 · 当前浅色") ||
		dark != findTarget(t, m, "settings.theme") || below != findTarget(t, m, "editor.configure") {
		t.Fatal("terminal color reports should update only the inline status, not the preference or control layout")
	}
}

func TestSettingsAutostartAndCoreRestartGuards(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		o := dashboardOptions{Locale: i18n.New(language), Snapshot: settingsTestSnapshot()}
		block := settingspage.Mihomo(o.settingsView(), 200)
		core := settingspage.Core(o.settingsView(), 200)
		if !hasAction(core.Targets, "restart") || hasAction(block.Targets, "restart") || !hasAction(block.Targets, "runtime-settings") || hasAction(core.Targets, "runtime-settings") {
			t.Fatal("core restart or service port editor lost its owning group")
		}
		o.Snapshot.Service.EnableState = "unknown"
		block = settingspage.Core(o.settingsView(), 200)
		body := ansi.Strip(strings.Join(block.Lines, "\n"))
		if !strings.Contains(body, o.Locale.T("dashboard.status.unknown")) || hasAction(block.Targets, settingspage.AutostartID) {
			t.Fatalf("%s: unknown autostart was presented as an actionable observation", language)
		}
		for _, state := range []string{"activating", "deactivating", "reloading"} {
			o.Snapshot.Service.State = state
			if hasAction(settingspage.Core(o.settingsView(), 200).Targets, "restart") {
				t.Fatalf("restart remains available during %s", state)
			}
		}
		o.Snapshot.Service.State, o.Snapshot.ServiceError = "inactive", "service fixture diagnostic"
		if hasAction(settingspage.Core(o.settingsView(), 200).Targets, "restart") {
			t.Fatal("restart remains available with an unresolved service diagnostic")
		}
		o.Snapshot.ServiceError = ""
		o.Snapshot.Capabilities.Scope = "user"
		o.Snapshot.Service.Linger, o.Snapshot.Service.LingerKnown = false, false
		body = ansi.Strip(strings.Join(settingspage.Core(o.settingsView(), 200).Lines, "\n"))
		if !strings.Contains(body, o.Locale.T("dashboard.settings.lingerUnknown")) {
			t.Fatal("user service lost its unknown linger explanation")
		}
	}
}

func TestSettingsDoesNotRepeatRuntimeAndProfileActions(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		o := dashboardOptions{Locale: i18n.New(language), Snapshot: settingsTestSnapshot()}
		o.Snapshot.Mode.Error, o.Snapshot.TUNError = "mode fixture diagnostic", "TUN fixture diagnostic"
		body, hits := o.settingsView().Content(160)
		for _, hit := range hits {
			if strings.HasPrefix(hit.ID, "mode.") || strings.HasPrefix(hit.ID, "tun.") || hit.ID == "start" || hit.ID == "stop" || hit.ID == "import" {
				t.Fatalf("settings repeated the page-owned action %s", hit.ID)
			}
		}
		plain := ansi.Strip(body)
		if !strings.Contains(settingsPaintedTarget(t, body, hits, "network.tunDetails"), o.Locale.T("tun.host_scope")) {
			t.Fatal("the TUN details link must identify the affected host")
		}
		for _, removed := range []string{o.Snapshot.Mode.Error, o.Snapshot.TUNError, o.Locale.T("dashboard.control.routingMode"), o.Snapshot.RunningVersion} {
			if strings.Contains(plain, removed) {
				t.Fatalf("settings retained the duplicated runtime display %q", removed)
			}
		}
		core := ansi.Strip(strings.Join(settingspage.Core(o.settingsView(), 200).Lines, "\n"))
		if !strings.Contains(core, o.Snapshot.Version) || strings.Contains(core, o.Snapshot.RunningVersion) {
			t.Fatal("core management does not show the installed version independently of the running version")
		}
	}
}

func TestSettingsRepeatedResizePreservesFocusAndTabRevealsEveryAction(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
		directionCleanup(t, &m)
		m.locale, m.page, m.focus = i18n.New(language), "settings", "runtime-settings"
		for _, size := range [][2]int{{240, 45}, {200, 40}, {160, 45}, {120, 32}, {105, 32}, {104, 32}, {100, 28}, {99, 28}, {84, 24}, {83, 24}, {80, 24}, {60, 20}, {40, 16}, {5, 2}, {120, 18}, {240, 45}} {
			m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			assertCanvas(t, m.screen, size[0], size[1])
			assertRegions(t, m.targets, size[0], size[1])
			if m.focus != "runtime-settings" || m.ports.open || m.busy {
				t.Fatalf("resize changed focused setting or activated it: focus=%s busy=%t", m.focus, m.busy)
			}
			if size[0] >= 40 && !hasAction(m.targets, m.focus) {
				t.Fatalf("%s/%v: resized focused setting is not revealed", language, size)
			}
		}
		m, _ = update(m, tea.WindowSizeMsg{Width: 60, Height: 20})
		wanted := map[string]bool{}
		for _, hit := range m.contentTargets() {
			wanted[hit.ID] = true
		}
		seen := map[string]bool{}
		var trace []string
		for range 2*len(m.focusTargets()) + 2 {
			m, _ = update(m, special(tea.KeyTab))
			trace = append(trace, m.focus)
			if wanted[m.focus] {
				seen[m.focus] = true
				if !hasAction(m.targets, m.focus) {
					t.Fatalf("%s: Tab focused offscreen setting %s without revealing it", language, m.focus)
				}
			}
		}
		if len(seen) != len(wanted) || m.busy || m.ports.open || m.wizard.open {
			t.Fatalf("Tab lost or activated a setting: seen=%v wanted=%v trace=%v", seen, wanted, trace)
		}
	}
}

func TestSettingsPointerMotionPreservesAppearanceAndFocus(t *testing.T) {
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	directionCleanup(t, &m)
	m.width, m.height, m.page, m.focus = 160, 45, "settings", "settings.language"
	m.layout()
	before := strings.Split(m.screen, "\n")
	checkMotion := func(name string, x, y int) {
		t.Helper()
		m, _ = update(m, tea.MouseMotionMsg{X: x, Y: y})
		if strings.Split(m.screen, "\n")[y] != before[y] || m.focus != "settings.language" || m.settings.Tab != settingspage.Access {
			t.Errorf("pointer over %s changed the row appearance, keyboard focus or active tab", name)
		}
	}
	for _, id := range []string{
		settingspage.Access.ID(), settingspage.Resources.ID(), "settings.allowLAN",
		"runtime-settings", "settings.language", "settings.theme", "editor.configure", "install", "network",
	} {
		hit := findTarget(t, m, id)
		checkMotion(id, hit.X+hit.W/2, hit.Y)
	}
	switchHit := findTarget(t, m, "key-hints.toggle")
	checkMotion("space beside switch", switchHit.X-2, switchHit.Y)
	m, _ = update(m, tea.MouseClickMsg{X: switchHit.X - 2, Y: switchHit.Y, Button: tea.MouseLeft})
	if m.focus != "settings.language" || m.busy || m.ports.open {
		t.Fatal("clicking beside the switch activated it or moved keyboard focus")
	}
	m, _ = update(m, special(tea.KeyTab))
	focused := findTarget(t, m, m.focus)
	if m.focus == "settings.language" || strings.Split(m.screen, "\n")[focused.Y] == before[focused.Y] {
		t.Fatalf("Tab should visibly focus the next control, got %s", m.focus)
	}
}

func TestAccessSettingsKeepLongIPv6AddressVisibleWithAndWithoutAccounts(t *testing.T) {
	const host = "[2001:db8:1234:5678:90ab:cdef:1234:5678]"
	for _, width := range []int{26, 40, 80} {
		for _, accounts := range []int{0, 2} {
			o := dashboardOptions{Locale: i18n.New(i18n.Chinese), Height: 24, Snapshot: settingsTestSnapshot()}
			runtime := &o.Snapshot.RuntimeSettings
			runtime.AllowLAN, runtime.BindAddress, runtime.ProxyUserCount = true, host, accounts
			b := settingspage.Mihomo(o.settingsView(), width)
			var joined string
			for _, line := range b.Lines {
				joined += strings.TrimSpace(ansi.Strip(line))
			}
			// Both the editable binding and the derived connection URI should
			// survive wrapping in the single-column settings card.
			userInfo := ""
			if accounts > 0 {
				userInfo = o.Locale.T("settings.proxyUserinfo")
			}
			if strings.Count(joined, host) != 2 || !strings.Contains(joined, runtime.ProxyAddress(userInfo)) {
				t.Fatalf("address truncated at %d columns with %d accounts: %s", width, accounts, joined)
			}
			if !hasAction(b.Targets, "settings.copyProxyAddress") {
				t.Fatal("displayed address has no copy control")
			}
		}
	}
}
