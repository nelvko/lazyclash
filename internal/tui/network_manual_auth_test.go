package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/shellintegration"
)

const credentialHTTP = "terminal.copyCredentialHTTP"
const credentialSOCKS = "terminal.copyCredentialSOCKS"

func credentialDialog(t *testing.T, kind, shell string, width int, usernames []string) (*Model, *fakeBackend) {
	t.Helper()
	b := hostTUNBackend()
	b.snapshot.Service.Active = true
	b.snapshot.TerminalPort, b.snapshot.TerminalAuthRequired = 18081, true
	b.snapshot.TerminalProxy = shellintegration.Status{State: "unsupported", Shell: shell}
	b.getProxyAuth = func(context.Context) (app.ProxyAuthSettings, error) {
		return app.ProxyAuthSettings{Usernames: usernames}, nil
	}
	m := ready(b)
	m.width, m.height = width, 40
	if kind == "terminal" {
		m.page, m.focus = "settings", "network.terminalDetails"
		cmd := m.activate(m.focus)
		m, _ = update(m, actionCmd(t, cmd)())
		m.ports.mixed.SetValue("18082") // The clipboard always uses the observed port.
		m.ports.defaultEnabled = true
	} else {
		m.focus = "terminal.manual"
		m.openManualTerminal()
	}
	m.layout()
	t.Cleanup(m.stopRuntime)
	return &m, b
}

func TestManualProxyCredentialClipboardRequiresExplicitSelection(t *testing.T) {
	for _, tc := range []struct {
		dialog, shell, button string
		width                 int
		users                 []string
	}{
		{"manual", "dash", credentialHTTP, 120, []string{"desktop"}},
		{"manual", "dash", credentialSOCKS, 40, []string{"desktop"}},
		{"manual", "", credentialSOCKS, 40, []string{"desktop", "tablet"}},
		{"terminal", "nu", credentialHTTP, 40, []string{"desktop", "tablet"}},
	} {
		t.Run(tc.dialog+tc.shell+tc.button, func(t *testing.T) {
			m, b := credentialDialog(t, tc.dialog, tc.shell, tc.width, tc.users)
			const secret = "private-copy-fixture"
			chosen := tc.users[len(tc.users)-1]
			address := "http://" + chosen + ":" + secret + "@127.0.0.1:18081"
			reads := 0
			b.getTerminalAddress = func(_ context.Context, original app.ProxyAuthSettings, username string, port int) (string, error) {
				reads++
				if username != chosen || port != 18081 || !slices.Equal(original.Usernames, tc.users) {
					t.Fatal("wrong account or a draft port")
				}
				return address, nil
			}
			if !slices.Contains(m.ports.controls, tc.button) || slices.Contains(m.ports.controls, "terminal.copyHTTP") {
				t.Fatalf("credential choices: %v", m.ports.controls)
			}
			m.ports.focus = tc.button
			cmd := m.portsKey(special(tea.KeyEnter))
			if cmd == nil || reads != 0 {
				t.Fatal("rendering or focusing accessed the password")
			}
			write := m.acceptProxyCopy(cmd().(proxyCopyMsg))
			if len(tc.users) > 1 {
				m.layout()
				if reads != 0 || write != nil || m.ports.kind != "copyProxy" || !hasAction(m.targets, proxyCopyAccountID(1)) {
					t.Fatal("account picker accessed a secret before selection")
				}
				m.portsKey(special(tea.KeyEscape))
				if m.ports.kind != tc.dialog || m.ports.focus != tc.button {
					t.Fatal("cancelling the picker did not restore its source")
				}
				m.acceptProxyCopy(m.portsActivate(tc.button)().(proxyCopyMsg))
				m.layout()
				m.portsKey(special(tea.KeyTab))
				cmd = m.portsKey(special(tea.KeyEnter))
				write = m.acceptProxyCopy(cmd().(proxyCopyMsg))
			}
			want := address
			if tc.button == credentialSOCKS {
				want = strings.Replace(want, "http://", "socks5h://", 1)
			}
			if reads != 1 || write == nil || write() != tea.SetClipboard(want)() {
				t.Fatal("incorrect clipboard content")
			}
			m.layout()
			requireCopyNotification(t, *m, m.tr("notification.copyRequested"))
			if m.ports.kind != tc.dialog || m.ports.focus != tc.button || strings.Contains(m.screen+m.failure+m.message, secret) {
				t.Fatal("lost focus or revealed credentials")
			}
			if tc.dialog == "terminal" && (m.ports.mixed.Value() != "18082" || !m.ports.defaultEnabled) {
				t.Fatal("copying discarded unsaved terminal settings")
			}
		})
	}
}

func TestManualProxyCredentialClipboardDropsStaleAndCancelledReplies(t *testing.T) {
	for _, reason := range []string{"port", "auth", "generation", "cancel", "stale job", "error"} {
		t.Run(reason, func(t *testing.T) {
			m, b := credentialDialog(t, "manual", "dash", 80, []string{"desktop"})
			const secret = "private-error-fixture"
			b.getTerminalAddress = func(context.Context, app.ProxyAuthSettings, string, int) (string, error) {
				if reason == "error" {
					return "", errors.New(secret)
				}
				return "http://desktop:" + secret + "@127.0.0.1:18081", nil
			}
			reply := m.portsActivate(credentialHTTP)().(proxyCopyMsg)
			switch reason {
			case "port":
				m.snapshot.TerminalPort++
			case "auth":
				m.snapshot.TerminalAuthRequired = false
			case "generation":
				m.snapshot.Generation += "changed"
			case "cancel":
				m.portsKey(special(tea.KeyEscape))
			case "stale job":
				m.abortLookup()
			}
			if write := m.acceptProxyCopy(reply); write != nil || m.notification.copyNotificationIndex() >= 0 || m.ports.cancelling {
				t.Fatal("late or failed result changed the clipboard")
			}
			m.layout()
			if reason == "error" && (m.ports.err != m.tr("network.manualConfig.credentialFailed") || !strings.Contains(m.screen, strings.Fields(m.ports.err)[0]) || strings.Contains(m.screen+m.ports.err+reply.err.Error(), secret)) {
				t.Fatal("copy error was exposed or missing")
			}
		})
	}
}

func TestManualProxyCredentialChooserReturnsToSafeFocusWhenEndpointStops(t *testing.T) {
	m, _ := credentialDialog(t, "terminal", "dash", 80, []string{"desktop", "tablet"})
	m.acceptProxyCopy(m.portsActivate(credentialHTTP)().(proxyCopyMsg))
	m.snapshot.Service.Active = false
	m.layout()
	if m.ports.kind != "terminal" || m.ports.focus != "terminal.copyRestore" || m.ports.mixed.Value() != "18082" || !m.ports.defaultEnabled {
		t.Fatal("stale picker lost the unsaved editor or its remaining actions")
	}
}
