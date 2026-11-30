package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/downloadnet"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

func startFailedInlineLookup(t *testing.T, b *fakeBackend, width int) Model {
	t.Helper()
	m := New(t.Context(), b, "zh-Hans")
	m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 32})
	m, query := update(m, m.snapshotCmd(m.id, m.opCtx, true)())
	m, _ = update(m, inlineOperationMsg(t, query))
	if m.wizard.failedKind != "install-check" || m.focus != "setup.resolve" {
		t.Fatalf("initial check did not reach focused Retry: error=%q focus=%q", m.wizard.err, m.focus)
	}
	return m
}

func TestInlineVersionFailureRecoveryActions(t *testing.T) {
	for _, tc := range []struct {
		name, detail string
		width        int
	}{
		{"offline", "fixture network unreachable", 160},
		{"restricted", "fixture proxy refused the connection", 42},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var routes []string
			b := &fakeBackend{checkUpdate: func(_ context.Context, _ mihomo.Channel, cfg downloadnet.Config) (app.CoreUpdateCheck, error) {
				routes = append(routes, cfg.Normalized().Method)
				return app.CoreUpdateCheck{}, errors.New(tc.detail)
			}}
			m := startFailedInlineLookup(t, b, tc.width)
			if tc.name == "offline" {
				m, _ = click(m, findTarget(t, m, "setup.change-route"))
				if m.focus != "setup.method" || m.menu.open {
					t.Fatal("Change download method did not focus its selector")
				}
				m, _ = update(m, special(tea.KeyEnter))
				m, _ = update(m, special(tea.KeyEnd))
				m, _ = update(m, special(tea.KeyEnter))
				m, _ = activateWizard(m, "method-proxy")
				m, _ = update(m, special(tea.KeyTab))
				m, _ = update(m, tea.PasteMsg{Content: "socks5://127.0.0.1:1080"})
				var cmd tea.Cmd
				m, cmd = activateWizard(m, "save-network")
				m, cmd = update(m, inlineOperationMsg(t, cmd))
				m, _ = update(m, inlineOperationMsg(t, cmd))
				if len(routes) != 2 || routes[1] != downloadnet.MethodProxy || m.focus != "setup.resolve" || m.inlineCanInstall() {
					t.Fatalf("failed recheck on new route: routes=%v, focus=%q", routes, m.focus)
				}
			}
			body, _ := m.inlineInstallBody(dashboardBodyWidth(m.dashboardOptions()))
			screen := ansi.Strip(body)
			if !strings.Contains(screen, "版本查询失败") || strings.Contains(screen, tc.detail) {
				t.Fatalf("unexpected lookup failure:\n%s", screen)
			}
			for _, label := range []string{"更改下载方式", "填写内核路径", "重试"} {
				if strings.Count(screen, label) != 1 {
					t.Fatalf("expected one %q recovery action:\n%s", label, screen)
				}
			}
			backTab := tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
			for _, id := range []string{"setup.choose-file", "setup.change-route"} {
				m, _ = update(m, backTab)
				if m.focus != id {
					t.Fatalf("Shift+Tab focused %q, want %q", m.focus, id)
				}
			}
			var previous hitRegion
			for _, id := range []string{"setup.change-route", "setup.choose-file", "setup.resolve"} {
				if previous.ID != "" {
					m, _ = update(m, special(tea.KeyTab))
				}
				target := findTarget(t, m, id)
				if m.focus != id || target.Y < previous.Y || target.Y == previous.Y && target.X < previous.X+previous.W {
					t.Fatalf("Tab focus %q or visual order differs: %+v then %+v", m.focus, previous, target)
				}
				previous = target
			}
			m, _ = click(m, findTarget(t, m, "setup.choose-file"))
			if !m.wizard.localMode || !m.wizard.local.Focused() || m.focus != "setup.local" || m.wizard.err != "" {
				t.Fatal("Enter core path did not open a clean, focused executable path field")
			}
			m, _ = update(m, tea.PasteMsg{Content: "/tmp/mihomo"})
			if m.busy || !m.inlineCanInstall() || hasAction(m.contentTargets(), "setup.resolve") {
				t.Fatal("local file could not be selected independently of the failed query")
			}
		})
	}
}

func TestInlineFailedLookupRechecksOnlyAfterSavingChangedRoute(t *testing.T) {
	var routes []string
	b := &fakeBackend{
		prefs: app.Preferences{Network: downloadnet.Config{Method: downloadnet.MethodDirect}},
		checkUpdate: func(_ context.Context, channel mihomo.Channel, cfg downloadnet.Config) (app.CoreUpdateCheck, error) {
			routes = append(routes, cfg.Method)
			if cfg.Method == downloadnet.MethodDirect {
				return app.CoreUpdateCheck{}, errors.New("direct connection unavailable")
			}
			return app.CoreUpdateCheck{LatestVersion: "v1.19.33", Channel: channel}, nil
		},
	}
	m := startFailedInlineLookup(t, b, 120)
	openRoute := func() {
		t.Helper()
		if !m.wizard.more {
			m, _ = click(m, findTarget(t, m, "setup.change-route"))
		}
		m, _ = click(m, findTarget(t, m, "setup.method"))
		if !m.menu.dropdownOpen("setup.method") {
			t.Fatal("Change download method did not focus its selector")
		}
		m, _ = update(m, special(tea.KeyEnd))
		m, _ = update(m, special(tea.KeyEnter))
		if !m.wizard.networkOpen {
			t.Fatal("Change download method did not open download settings")
		}
	}
	openRoute()
	m, _ = activateWizard(m, "method-proxy")
	m, _ = update(m, special(tea.KeyEscape))
	if m.busy || m.wizard.networkOpen || m.wizard.failedKind != "install-check" {
		t.Fatal("cancelling discarded the lookup failure or started another check")
	}
	openRoute()
	m, cmd := activateWizard(m, "save-network")
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if m.busy || m.wizard.networkOpen || m.wizard.failedKind != "install-check" {
		t.Fatal("saving the original route should return to the failed check")
	}
	openRoute()
	m, _ = activateWizard(m, "method-proxy")
	m, _ = update(m, special(tea.KeyTab))
	m, _ = update(m, tea.PasteMsg{Content: "socks5://127.0.0.1:1080"})
	m, cmd = activateWizard(m, "save-network")
	m, cmd = update(m, inlineOperationMsg(t, cmd))
	if m.job != "check-update" || m.wizard.networkOpen || m.wizard.installRequested {
		t.Fatal("saving the new route did not start a read-only check")
	}
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if len(routes) != 2 || routes[0] != downloadnet.MethodDirect || routes[1] != downloadnet.MethodProxy || !m.inlineCanInstall() || m.busy {
		t.Fatalf("unexpected query routes %v or install readiness after recovery", routes)
	}
}

func TestInlineSuccessfulVersionRetryKeepsFocusOnAvailableControl(t *testing.T) {
	for _, focus := range []string{"setup.resolve", "setup.more"} {
		t.Run(focus, func(t *testing.T) {
			checks := 0
			b := &fakeBackend{checkUpdate: func(context.Context, mihomo.Channel, downloadnet.Config) (app.CoreUpdateCheck, error) {
				checks++
				if checks == 1 {
					return app.CoreUpdateCheck{}, errors.New("version unavailable")
				}
				return app.CoreUpdateCheck{LatestVersion: "v1.19.33"}, nil
			}}
			m := startFailedInlineLookup(t, b, 120)
			m, retry := update(m, special(tea.KeyEnter))
			if m.job != "check-update" || m.focus != "setup.install" || m.inlineCanInstall() || hasAction(m.contentTargets(), "setup.resolve") {
				t.Fatal("retry did not return to the pending check with its recovery controls hidden")
			}
			want := "setup.install"
			if focus == "setup.more" {
				m, _ = click(m, findTarget(t, m, focus))
				want = "setup.version"
			}
			m, _ = update(m, inlineOperationMsg(t, retry))
			if checks != 2 || m.focus != want || !m.inlineCanInstall() || hasAction(m.contentTargets(), "setup.resolve") {
				t.Fatalf("successful retry: checks=%d, focus=%q, want=%q", checks, m.focus, want)
			}
		})
	}
}

func TestPendingInstallLookupShowsStatusAndKeepsLocalOptionAvailable(t *testing.T) {
	m := New(t.Context(), &fakeBackend{}, "zh-Hans")
	m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 32})
	m, _ = update(m, m.snapshotCmd(m.id, m.opCtx, true)())
	id, ctx := m.id, m.opCtx
	if m.job != "check-update" {
		t.Fatal("expected a pending version query")
	}
	for _, expanded := range []bool{false, true} {
		if expanded {
			m, _ = click(m, findTarget(t, m, "setup.more"))
		}
		body, targets := m.inlineInstallBody(dashboardBodyWidth(m.dashboardOptions()))
		screen := ansi.Strip(body)
		if !strings.Contains(screen, "正在查询 Mihomo 版本…") {
			t.Fatalf("missing query status:\n%s", screen)
		}
		for _, label := range []string{"更改下载方式", "填写内核路径", "重试"} {
			if strings.Contains(screen, label) {
				t.Fatalf("pending query showed recovery action %q:\n%s", label, screen)
			}
		}
		for _, hidden := range []string{"setup.change-route", "setup.choose-file", "setup.resolve"} {
			if hasAction(targets, hidden) || hasAction(m.focusTargets(), hidden) {
				t.Fatalf("pending query left a mouse or keyboard target for %s", hidden)
			}
		}
	}
	m, _ = click(m, findTarget(t, m, "setup.version"))
	m, _ = update(m, special(tea.KeyEnd))
	m, _ = update(m, special(tea.KeyEnter))
	m, _ = update(m, wizardMsg{id: id, kind: "install-check", updateCheck: app.CoreUpdateCheck{LatestVersion: "late"}})
	if m.busy || ctx.Err() == nil || m.wizard.updateCheck.LatestVersion != "" || !m.wizard.localMode || m.focus != "setup.local" {
		t.Fatal("selecting a local executable during lookup did not isolate and focus the path editor")
	}
	body, _ := m.inlineInstallBody(dashboardBodyWidth(m.dashboardOptions()))
	lines := strings.Split(ansi.Strip(body), "\n")
	var sourceRow, pathRow bool
	for _, line := range lines {
		if strings.Contains(line, "安装版本") && strings.Contains(line, "本地 Mihomo 可执行文件") {
			sourceRow = true
		}
		if strings.Contains(line, "绝对路径") && strings.Contains(line, "/usr/local/bin/mihomo") {
			pathRow = true
		}
	}
	if !sourceRow || !pathRow {
		t.Fatalf("expected a local executable selector and a labeled path input:\n%s", ansi.Strip(body))
	}
}

func TestSpecificInstallVersionRespectsPendingOrFailedLookup(t *testing.T) {
	m := startFailedInlineLookup(t, &fakeBackend{checkUpdate: func(context.Context, mihomo.Channel, downloadnet.Config) (app.CoreUpdateCheck, error) {
		return app.CoreUpdateCheck{}, errors.New("unreachable")
	}}, 120)
	m, _ = click(m, findTarget(t, m, "setup.more"))
	m, _ = update(m, special(tea.KeyEnter))
	m, _ = update(m, special(tea.KeyDown))
	m, check := update(m, special(tea.KeyEnter))
	if !m.wizard.specific || m.focus != "setup.version-input" || m.job != "check-update" {
		t.Fatal("expected the version editor with a fresh check in progress")
	}
	m, _ = update(m, tea.PasteMsg{Content: "v1.19.33"})
	if !m.busy || m.inlineCanInstall() {
		t.Fatal("typing a tag cancelled the lookup or enabled installation")
	}
	m, _ = update(m, inlineOperationMsg(t, check))
	m, _ = update(m, key("4"))
	if m.inlineCanInstall() || m.wizard.err == "" || !hasAction(m.contentTargets(), "setup.resolve") {
		t.Fatal("editing the version number cleared its lookup failure")
	}
	m, _ = click(m, findTarget(t, m, "setup.resolve"))
	if m.job != "check-update" || m.wizard.installRequested {
		t.Fatal("Retry began a specific-version installation instead of checking availability")
	}
	m.abortLookup()
}
