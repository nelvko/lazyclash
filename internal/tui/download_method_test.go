package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/preferences"
)

func clearDownloadProxyEnvironment(t *testing.T) {
	t.Helper()
	for _, name := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY"} {
		t.Setenv(name, "")
		t.Setenv(strings.ToLower(name), "")
	}
}

func TestDownloadTabsFollowDraftAndKeyboardOrder(t *testing.T) {
	clearDownloadProxyEnvironment(t)
	for _, size := range [][2]int{{160, 45}, {80, 24}, {60, 20}, {40, 16}} {
		m := ready(&fakeBackend{})
		m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		m.openNetwork()
		m.layout()
		for _, method := range []string{"direct", "accelerated", "proxy"} {
			if m.wizard.draft.Method != method || m.wizard.focus != "method-"+method {
				t.Fatalf("size %v: selected %q, focus %q, want %q", size, m.wizard.draft.Method, m.wizard.focus, method)
			}
			doc, _, _ := m.wizardDocument(80)
			if hasAction(doc.targets, "method-environment") || hasAction(doc.targets, "prefix") != (method == "accelerated") || hasAction(doc.targets, "proxy-url") != (method == "proxy") {
				t.Fatalf("unexpected controls for %s: %+v", method, doc.targets)
			}
			plain := ansi.Strip(strings.Join(doc.lines, "\n"))
			if strings.Contains(plain, "(*)") || strings.Contains(plain, "Remember") || strings.Contains(plain, "Not tested") {
				t.Fatalf("unexpected initial dialog content: %s", plain)
			}
			m, _ = update(m, special(tea.KeyRight))
		}
		m, _ = update(m, special(tea.KeyEnd))
		if m.wizard.draft.Method != "proxy" {
			t.Fatal("End did not reach the last tab")
		}
		m, _ = update(m, special(tea.KeyHome))
		for _, want := range []string{"back", "test", "save-network", "method-direct"} {
			m, _ = update(m, special(tea.KeyTab))
			if m.wizard.focus != want {
				t.Fatalf("size %v: Tab focused %s, want %s", size, m.wizard.focus, want)
			}
		}
		m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
		if m.wizard.focus != "save-network" {
			t.Fatalf("Shift+Tab focused %s", m.wizard.focus)
		}
		left, test, save := findTarget(t, m, "back"), findTarget(t, m, "test"), findTarget(t, m, "save-network")
		if left.Y == save.Y {
			if left.Y != test.Y || left.X+left.W != test.X || test.X+test.W != save.X {
				t.Fatalf("size %v: separated footer buttons: %v %v %v", size, left, test, save)
			}
		} else if test.Y != left.Y+1 || save.Y != test.Y+1 || left.X != test.X || test.X != save.X || left.W != test.W || test.W != save.W {
			t.Fatalf("size %v: expected one equal-width column: %v %v %v", size, left, test, save)
		}
	}
}

func TestSavedEnvironmentTabRemainsReachableWithoutProxy(t *testing.T) {
	clearDownloadProxyEnvironment(t)
	m := ready(&fakeBackend{prefs: preferences.Values{Network: download.Config{Method: download.MethodEnvironment}}})
	m.openNetwork()
	doc, _, _ := m.wizardDocument(100)
	if !hasAction(doc.targets, "method-environment") || m.wizard.focus != "method-environment" {
		t.Fatal("saved environment tab is unavailable")
	}
}

func TestOverviewSelectsPresetOrSavedAccelerator(t *testing.T) {
	for _, tc := range []struct{ saved, want string }{
		{"", "https://gh-proxy.org/"},
		{"https://custom.example/", "https://custom.example/"},
	} {
		m := ready(&fakeBackend{prefs: preferences.Values{Network: download.Config{Method: download.MethodDirect, Prefix: tc.saved}}})
		cmd := m.applyInstallChoice("setup.method", download.MethodAccelerated)
		if m.job != "save-network" || m.wizard.prefix.Value() != tc.want {
			t.Fatalf("saved prefix %q: job=%q, editor=%q", tc.saved, m.job, m.wizard.prefix.Value())
		}
		m, _ = update(m, inlineOperationMsg(t, cmd))
		want := download.Config{Method: download.MethodAccelerated, Prefix: tc.want}
		if m.wizard.networkOpen || m.wizard.cfg != want {
			t.Fatalf("saved prefix %q: overview route=%+v", tc.saved, m.wizard.cfg)
		}
	}
}

func TestInlineProxyAddressValidatesSavesAndRechecks(t *testing.T) {
	var writes, checks []download.Config
	b := &fakeBackend{
		save: func(_ context.Context, cfg download.Config) error {
			writes = append(writes, cfg)
			return nil
		},
		checkUpdate: func(_ context.Context, channel mihomo.Channel, cfg download.Config) (app.CoreUpdateCheck, error) {
			checks = append(checks, cfg)
			return app.CoreUpdateCheck{LatestVersion: "v1.19.34", Channel: channel}, nil
		},
	}
	m := newTestModel(t.Context(), b, "en")
	m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 32})
	m, _ = update(m, m.snapshotCmd(m.id, m.opCtx, true)())
	previous := m.inlineVersionCtx
	if previous == nil {
		t.Fatal("expected the initial direct version lookup")
	}
	m, _ = click(m, findTarget(t, m, "setup.method"))
	m, _ = update(m, special(tea.KeyDown)) // GitHub acceleration
	m, _ = update(m, special(tea.KeyDown)) // Custom proxy
	m, _ = update(m, special(tea.KeyEnter))
	if m.wizard.networkOpen || m.focus != "setup.proxy-url" || !m.wizard.proxy.Focused() {
		t.Fatalf("choosing a new proxy should focus its inline address, focus=%q", m.focus)
	}
	m, _ = update(m, tea.PasteMsg{Content: "invalid"})
	m, _ = update(m, special(tea.KeyEnter))
	if m.inlineCanInstall() || m.wizard.proxy.Err == nil || m.focus != "setup.proxy-url" || len(writes) != 0 || m.busy {
		t.Fatal("invalid proxy was accepted or its field lost focus")
	}
	m, _ = click(m, findTarget(t, m, "setup.proxy-url.clear"))
	const address = "socks5://127.0.0.1:1080"
	m, _ = update(m, tea.PasteMsg{Content: address})
	if !m.inlineCanInstall() || hasAction(m.targets, "setup.save-route") {
		t.Fatal("valid address must enable installation without a separate apply action")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.focus != "setup.install" || len(writes) != 0 {
		t.Fatal("finishing the address must only focus Install")
	}
	m, _ = update(m, inlineVersionMsg{ctx: previous, err: errors.New("the previous route timed out")})
	if !m.inlineCanInstall() || m.focus != "setup.install" || m.wizard.err != "" || previous.Err() == nil {
		t.Fatal("the old route lookup survived the address change or disturbed the new installation")
	}
	m, save := update(m, special(tea.KeyEnter))
	if m.job != "save-network" {
		t.Fatalf("submitting a proxy started %q", m.job)
	}
	m, check := update(m, inlineOperationMsg(t, save))
	m, _ = update(m, inlineOperationMsg(t, check))
	want := download.Config{Method: download.MethodProxy, ProxyURL: address}
	if len(writes) != 1 || writes[0] != want || len(checks) != 1 || checks[0] != want || m.wizard.cfg != want ||
		m.job != "resolve" || !m.wizard.installRequested || m.wizard.networkOpen {
		t.Fatalf("expected one save followed by installation through the selected proxy: writes=%+v checks=%+v", writes, checks)
	}
}

func TestInlineInstallRetainsProxyAfterSaveFailure(t *testing.T) {
	var writes int
	m := ready(&fakeBackend{save: func(context.Context, download.Config) error {
		writes++
		if writes == 1 {
			return errors.New("preferences are read-only")
		}
		return nil
	}})
	m.applyInstallChoice("setup.method", download.MethodProxy)
	const address = "http://127.0.0.1:7890"
	m, _ = update(m, tea.PasteMsg{Content: address})
	m, _ = update(m, special(tea.KeyEnter))
	m, save := update(m, special(tea.KeyEnter))
	m, _ = update(m, inlineOperationMsg(t, save))
	if m.wizard.proxy.Value() != address || !m.inlineCanInstall() || m.wizard.installRequested || m.busy || m.wizard.err == "" {
		t.Fatal("failed save should keep the draft and allow an explicit retry")
	}
	m, retry := click(m, findTarget(t, m, "setup.install"))
	m, _ = update(m, inlineOperationMsg(t, retry))
	if writes != 2 || m.wizard.cfg.ProxyURL != address || m.job != "check-update" || !m.wizard.installRequested {
		t.Fatal("retry should resume installation only after the proxy is saved")
	}
}

func TestDiscardingInvalidInlineRouteRestoresInstall(t *testing.T) {
	m := ready(&fakeBackend{})
	m.wizard.updateCheck.LatestVersion = "v1.19.34"
	m.applyInstallChoice("setup.method", download.MethodProxy)
	m, _ = update(m, tea.PasteMsg{Content: "invalid"})
	m, _ = update(m, special(tea.KeyEnter))
	if m.wizard.failedKind != "save-network" || m.inlineCanInstall() {
		t.Fatal("invalid address must be corrected before installation")
	}
	m.applyInstallChoice("setup.method", "configure")
	m, _ = update(m, special(tea.KeyEscape))
	if m.wizard.networkOpen || m.inlineRouteChanged() || m.wizard.err != "" || !m.inlineCanInstall() {
		t.Fatal("discarding the invalid address did not restore the saved route")
	}
}

func TestAccelerationPreviewExpandsTheActualFullURL(t *testing.T) {
	m := ready(&fakeBackend{})
	m.openNetwork()
	m.wizard.draft = download.Config{Method: "accelerated", Prefix: "https://accelerator.example.invalid/"}
	m.wizard.release = testRelease()
	setProxyTestGroup(&m, "PROXY")
	doc, _, _ := m.wizardDocument(300)
	if strings.Contains(ansi.Strip(strings.Join(doc.lines, "\n")), testRelease().URL) {
		t.Fatal("full URL preview should be collapsed initially")
	}
	m.wizardActivate("url-preview")
	if m.proxies.ActiveGroup != "PROXY" {
		t.Fatal("opening a download preview changed the selected proxy group")
	}
	doc, _, _ = m.wizardDocument(300)
	if !strings.Contains(ansi.Strip(strings.Join(doc.lines, "\n")), m.wizard.draft.Prefix+testRelease().URL) {
		t.Fatal("expanded preview differs from the requested acceleration URL")
	}
}

func TestEnvironmentProxyStatusNeverDisplaysCredentials(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://sensitive-user:secret-pass@proxy.example.invalid:7890")
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")
	m := ready(&fakeBackend{})
	m.openNetwork()
	m.wizard.draft.Method = "environment"
	doc, _, _ := m.wizardDocument(120)
	plain := ansi.Strip(strings.Join(doc.lines, "\n"))
	if !strings.Contains(plain, "Environment proxy detected") || strings.Contains(plain, "secret-pass") || strings.Contains(plain, "sensitive-user") {
		t.Fatalf("environment status is missing or exposes credentials: %s", plain)
	}
}
