package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/downloadnet"
)

func openDownloadProxyEditor(t *testing.T, saved downloadnet.Config) (Model, *[]downloadnet.Config) {
	t.Helper()
	var writes []downloadnet.Config
	b := &fakeBackend{snapshot: settingsTestSnapshot(), prefs: app.Preferences{Network: saved}}
	b.save = func(_ context.Context, cfg downloadnet.Config) error {
		writes = append(writes, cfg)
		return nil
	}
	m := ready(b)
	m, _ = update(m, tea.WindowSizeMsg{Width: 160, Height: 45})
	m, _ = click(m, findTarget(t, m, "nav.settings"))
	m, _ = click(m, findTarget(t, m, "network"))
	m, _ = click(m, findTarget(t, m, "method-proxy"))
	m, _ = click(m, findTarget(t, m, "proxy-url"))
	if !m.wizard.networkOpen || m.wizard.focus != "proxy-url" {
		t.Fatal("Settings did not open the download proxy URL editor")
	}
	return m, &writes
}

func visibleDownloadProxyInput(t *testing.T, m Model) string {
	t.Helper()
	hit := findTarget(t, m, "proxy-url")
	row := strings.Split(m.screen, "\n")[hit.Y+1]
	return ansi.Strip(ansi.Cut(row, hit.X, hit.X+hit.W))
}

func checkDownloadProxyFrame(t *testing.T, m Model, want string) {
	t.Helper()
	if !strings.Contains(visibleDownloadProxyInput(t, m), want) {
		t.Fatal("download proxy input did not display the entered value")
	}
}

func TestDownloadProxyDisplaysCompleteURLWhileTyping(t *testing.T) {
	m, writes := openDownloadProxyEditor(t, downloadnet.Config{})
	const address = "socks5://user:7QZ@host.test:1080"
	for i, char := range address {
		m, _ = update(m, key(string(char)))
		checkDownloadProxyFrame(t, m, address[:i+1])
	}
	m, _ = click(m, findTarget(t, m, "save-network"))
	if m.busy || !m.wizard.networkOpen || m.wizard.proxy.Err == nil || len(*writes) != 0 {
		t.Fatal("submitting a proxy with credentials should retain the unsaved draft")
	}
	checkDownloadProxyFrame(t, m, address)
	if strings.Count(ansi.Strip(m.screen), "7QZ") != 1 {
		t.Fatal("validation repeated the test password outside the field")
	}
}

func TestDownloadProxyCanEditSavedAddressAndReplaceCredentialDraft(t *testing.T) {
	const before = "http://proxy.invalid:4555"
	m, writes := openDownloadProxyEditor(t, downloadnet.Config{Method: downloadnet.MethodProxy, ProxyURL: before})
	if !strings.Contains(visibleDownloadProxyInput(t, m), before) {
		t.Fatal("the saved ordinary address was unreadable before the first edit")
	}
	m, _ = update(m, special(tea.KeyHome))
	for range len("http://") {
		m, _ = update(m, special(tea.KeyRight))
	}
	m, _ = update(m, tea.PasteMsg{Content: "fixture-user:"})
	if !strings.Contains(visibleDownloadProxyInput(t, m), "proxy.invalid") {
		t.Fatal("inserting user information hid the existing hostname")
	}
	for i, r := range "7QZ" {
		m, _ = update(m, key(string(r)))
		checkDownloadProxyFrame(t, m, "7QZ"[:i+1])
	}
	m, _ = update(m, key("@"))
	if m.wizard.proxy.Value() != "http://fixture-user:7QZ@proxy.invalid:4555" {
		t.Fatal("inserting temporary credentials damaged the existing endpoint")
	}
	checkDownloadProxyFrame(t, m, "7QZ")
	m, _ = click(m, findTarget(t, m, "save-network"))
	if m.busy || m.wizard.proxy.Err == nil || len(*writes) != 0 || m.wizard.cfg.ProxyURL != before {
		t.Fatal("temporary credentials replaced the saved proxy")
	}
	m, _ = click(m, findTarget(t, m, "proxy-url.clear"))
	if m.wizard.proxy.Value() != "" {
		t.Fatal("clear did not erase the credential draft")
	}
	const replacement = "socks5://localhost:1088"
	m, _ = update(m, tea.PasteMsg{Content: replacement})
	m, cmd := click(m, findTarget(t, m, "save-network"))
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if len(*writes) != 1 || (*writes)[0].ProxyURL != replacement || m.wizard.cfg.ProxyURL != replacement || m.wizard.networkOpen {
		t.Fatal("an ordinary replacement address could not be saved")
	}
	m, _ = click(m, findTarget(t, m, "network"))
	if !strings.Contains(visibleDownloadProxyInput(t, m), replacement) {
		t.Fatal("the newly saved address was not readable on reopening download settings")
	}
}

func TestDownloadProxyClearAndCancelRestoreReadableSavedValue(t *testing.T) {
	const saved = "http://localhost:4555"
	m, writes := openDownloadProxyEditor(t, downloadnet.Config{Method: downloadnet.MethodProxy, ProxyURL: saved})
	m, _ = click(m, findTarget(t, m, "proxy-url.clear"))
	m, _ = update(m, tea.PasteMsg{Content: "socks5://fixture-user:QZ789@proxy.invalid:4555"})
	checkDownloadProxyFrame(t, m, "QZ789")
	m, _ = click(m, findTarget(t, m, "proxy-url.clear"))
	if m.wizard.proxy.Value() != "" || m.wizard.draft.ProxyURL != "" {
		t.Fatal("clearing the input retained the credential draft")
	}
	m, _ = update(m, tea.PasteMsg{Content: "http://fixture-user:QZ789"})
	checkDownloadProxyFrame(t, m, "QZ789")
	m, _ = update(m, special(tea.KeyEscape))
	if m.wizard.networkOpen || len(*writes) != 0 || m.wizard.cfg.ProxyURL != saved {
		t.Fatal("cancelling changed the saved proxy")
	}
	m, _ = click(m, findTarget(t, m, "network"))
	if !strings.Contains(visibleDownloadProxyInput(t, m), saved) || m.wizard.proxy.Value() != saved || strings.Contains(ansi.Strip(m.screen), "QZ789") {
		t.Fatal("reopening restored draft credentials or concealed the saved address")
	}
}
