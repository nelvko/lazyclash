package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/nelvko/lazyclash/internal/app"
)

func openControlCopyTest(t *testing.T, b *fakeBackend) Model {
	t.Helper()
	m := focusedPortsEntry(b, 120, 45)
	m, cmd := click(m, findTarget(t, m, "settings.externalControl"))
	m, _ = update(m, actionCmd(t, cmd)())
	return m
}

func TestExternalControlCopiesOnlyTheRequestedSavedValue(t *testing.T) {
	saved := app.RuntimeSettings{ControllerPort: 9097}
	saved.HTTPSAddress = "[::1]:9443"
	const secret = "private-copy-test-value"
	var reads []string
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true},
		getSettings: func(context.Context) (app.RuntimeSettings, error) { return saved, nil },
		getControlAddress: func(_ context.Context, original app.RuntimeSettings, https bool) (string, error) {
			if original != saved {
				t.Fatal("address lookup used an edited draft")
			}
			if https {
				reads = append(reads, "https")
				return "https://[::1]:9443", nil
			}
			reads = append(reads, "http")
			return "http://127.0.0.1:9097", nil
		},
		getControlSecret: func(_ context.Context, original app.RuntimeSettings) (string, error) {
			if original != saved {
				t.Fatal("secret lookup used an edited draft")
			}
			reads = append(reads, "secret")
			return secret, nil
		},
	}
	m := openControlCopyTest(t, b)
	m.portsActivate("ports.tlsSection")
	// Keep an unrelated, unsubmitted edit throughout all three copy operations.
	m.ports.field("ports.cert").SetValue("draft.crt")
	for _, tc := range []struct{ action, read, value string }{
		{"ports.copyHTTPControl", "http", "http://127.0.0.1:9097"},
		{"ports.copyControlSecret", "secret", secret},
		{"ports.copyHTTPSControl", "https", "https://[::1]:9443"},
	} {
		m.ports.focus = tc.action
		m.layout()
		if len(reads) != 0 {
			t.Fatal("focusing a copy button read a saved value")
		}
		cmd := m.portsKey(special(tea.KeyEnter))
		if cmd == nil {
			t.Fatal("no clipboard request")
		}
		reply := cmd().(controlCopyMsg)
		m, cmd = update(m, reply)
		if cmd == nil || cmd() != tea.SetClipboard(tc.value)() || len(reads) != 1 || reads[0] != tc.read {
			t.Fatalf("%s did not copy the requested value", tc.action)
		}
		if m.ports.access.copiedControl != tc.action || m.ports.field("ports.cert").Value() != "draft.crt" ||
			strings.Contains(m.screen+m.message+m.failure+m.ports.err, secret) {
			t.Fatal("copy feedback exposed a credential or discarded the draft")
		}
		reads = nil
	}
}

func TestExternalControlDropsFailedCancelledAndStaleCopies(t *testing.T) {
	const secret = "private-failure-fixture"
	for _, reason := range []string{"read error", "cancel", "generation", "new request", "closed"} {
		t.Run(reason, func(t *testing.T) {
			b := &fakeBackend{snapshot: app.Snapshot{Installed: true}, getControlSecret: func(context.Context, app.RuntimeSettings) (string, error) {
				if reason == "read error" {
					return secret, errors.New(secret)
				}
				return secret, nil
			}}
			m := openControlCopyTest(t, b)
			request := m.portsActivate("ports.copyControlSecret")
			reply := request().(controlCopyMsg)
			switch reason {
			case "cancel":
				m.portsKey(special(tea.KeyEscape))
			case "generation":
				m.snapshot.Generation += "-new"
			case "new request":
				m.newJob("ports-load")
			case "closed":
				m.ports.open = false
			}
			if cmd := m.acceptControlCopy(reply); cmd != nil || m.ports.access.copiedControl != "" {
				t.Fatal("invalid clipboard write or receipt")
			}
			m.layout()
			if strings.Contains(m.screen+m.ports.err+m.message+m.failure, secret) {
				t.Fatal("credential escaped through error feedback")
			}
			if reason == "read error" && m.ports.err != m.tr("access.controlCopyFailed") {
				t.Fatal("missing copy failure feedback")
			}
		})
	}
}
