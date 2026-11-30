package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/downloadnet"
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
		if left.Y > test.Y || test.Y > save.Y || left.Y == test.Y && left.X+left.W >= test.X || test.Y == save.Y && test.X+test.W > save.X {
			t.Fatalf("size %v: footer order %v %v %v", size, left, test, save)
		}
		if size[0] >= 80 && (left.Y != save.Y || test.X-left.X-left.W <= save.X-test.X-test.W) {
			t.Fatalf("wide footer must group Test and Save on the right: %v %v %v", left, test, save)
		}
	}
}

func TestSavedEnvironmentTabRemainsReachableWithoutProxy(t *testing.T) {
	clearDownloadProxyEnvironment(t)
	m := ready(&fakeBackend{})
	m.wizard.cfg.Method = downloadnet.MethodEnvironment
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
		m := ready(&fakeBackend{})
		m.wizard.cfg.Prefix = tc.saved
		m.wizard.more = true
		cmd := m.applyInstallChoice("setup.method", downloadnet.MethodAccelerated)
		if m.job != "save-network" || m.wizard.prefix.Value() != tc.want {
			t.Fatalf("saved prefix %q: job=%q, editor=%q", tc.saved, m.job, m.wizard.prefix.Value())
		}
		m, _ = update(m, inlineOperationMsg(t, cmd))
		want := downloadnet.Config{Method: downloadnet.MethodAccelerated, Prefix: tc.want}
		if m.wizard.networkOpen || m.wizard.cfg != want {
			t.Fatalf("saved prefix %q: overview route=%+v", tc.saved, m.wizard.cfg)
		}
	}
}

func TestAccelerationPreviewExpandsTheActualFullURL(t *testing.T) {
	m := ready(&fakeBackend{})
	m.openNetwork()
	m.wizard.draft = downloadnet.Config{Method: "accelerated", Prefix: "https://accelerator.example.invalid/"}
	m.wizard.release = testRelease()
	setProxyTestGroup(&m, "PROXY")
	doc, _, _ := m.wizardDocument(300)
	if strings.Contains(ansi.Strip(strings.Join(doc.lines, "\n")), testRelease().URL) {
		t.Fatal("full URL preview should be collapsed initially")
	}
	m.wizardActivate("url-preview")
	if m.proxies.activeGroup != "PROXY" {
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
