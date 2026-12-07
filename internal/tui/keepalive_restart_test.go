package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

func (f *fakeBackend) SetKeepAliveSetting(ctx context.Context, key, value string) (*app.KeepAliveRestartConfirmation, error) {
	return nil, f.SetCoreSetting(ctx, key, value)
}

func (*fakeBackend) ConfirmKeepAliveSetting(context.Context, app.KeepAliveRestartConfirmation) error {
	return errors.New("unexpected keepalive restart")
}

type keepAliveReviewBackend struct {
	*fakeBackend
	restart  bool
	requests [][2]string
	commits  [][2]string
}

func (b *keepAliveReviewBackend) SetKeepAliveSetting(ctx context.Context, key, value string) (*app.KeepAliveRestartConfirmation, error) {
	b.requests = append(b.requests, [2]string{key, value})
	if b.restart {
		return &app.KeepAliveRestartConfirmation{}, nil
	}
	return nil, b.SetCoreSetting(ctx, key, value)
}

func (b *keepAliveReviewBackend) ConfirmKeepAliveSetting(ctx context.Context, _ app.KeepAliveRestartConfirmation) error {
	request := b.requests[len(b.requests)-1]
	return b.SetCoreSetting(ctx, request[0], request[1])
}

func keepAliveModel(t *testing.T, id string, active, restart bool) (Model, *keepAliveReviewBackend) {
	t.Helper()
	s := settingsTestSnapshot()
	s.Service.Active = active
	if active {
		s.Service.State, s.Service.PID = "active", 4242
	}
	b := &keepAliveReviewBackend{fakeBackend: &fakeBackend{snapshot: s}, restart: restart}
	b.setCoreSetting = func(_ context.Context, key, value string) error {
		next, err := b.snapshot.CoreSettings.With(key, value)
		if err == nil {
			b.commits = append(b.commits, [2]string{key, value})
			b.snapshot.CoreSettings = next
		}
		return err
	}
	m := ready(b.fakeBackend)
	m.backend = b
	m.page, m.settings.Tab, m.focus, m.width, m.height = "settings", settingspage.Network, id, 160, 45
	m.layout()
	return m, b
}

func TestKeepAliveRestartReviewFromSettings(t *testing.T) {
	for _, tc := range []struct {
		name, id, key, value, label, submit string
	}{
		{"idle Tab", "settings.keepAliveIdle", "keep-alive-idle", "53", "settings.seconds", "tab"},
		{"interval Enter", "settings.keepAliveInterval", "keep-alive-interval", "8", "settings.seconds", "enter"},
		{"idle click another tab", "settings.keepAliveIdle", "keep-alive-idle", "49", "settings.seconds", "click"},
		{"disable keepalive", "settings.tcpKeepAlive", "disable-keep-alive", "on", "dashboard.status.disabled", "switch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, b := keepAliveModel(t, tc.id, true, true)
			directionCleanup(t, &m)
			var cmd tea.Cmd
			openReview := func() {
				t.Helper()
				m, cmd = click(m, findTarget(t, m, tc.id))
				if tc.submit != "switch" {
					m, _ = update(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
					m, _ = update(m, tea.PasteMsg{Content: tc.value})
					switch tc.submit {
					case "click":
						m, cmd = click(m, findTarget(t, m, "settings.tab.resources"))
					case "tab":
						m, cmd = update(m, special(tea.KeyTab))
					case "enter":
						m, cmd = update(m, special(tea.KeyEnter))
					}
				}
				m = finishProfileJob(t, m, cmd)
				if m.busy || !m.ports.open || m.ports.kind != "keepalive" || m.ports.step != "review" || m.ports.focus != "ports.cancel" || len(b.commits) != 0 {
					t.Fatalf("expected review before writing, got dialog %v/%q, focus %q, writes %v", m.ports.open, m.ports.step, m.ports.focus, b.commits)
				}
				value := m.tr(tc.label)
				if tc.label == "settings.seconds" {
					value = m.tr(tc.label, tc.value)
				}
				screen := ansi.Strip(m.screen)
				for _, want := range []string{m.tr("settings.keepAliveRestartTitle"), m.tr(tc.id), value, m.tr("ports.restart_warning"), m.tr("ports.apply_restart")} {
					if !strings.Contains(screen, want) {
						t.Fatalf("review omitted %q:\n%s", want, screen)
					}
				}
			}
			request := [2]string{tc.key, tc.value}
			openReview()
			m, _ = update(m, special(tea.KeyEnter))
			if m.ports.open || m.busy || !slices.Equal(b.requests, [][2]string{request}) || len(b.commits) != 0 {
				t.Fatal("default Enter committed or repeated the proposed setting")
			}
			if tc.submit == "click" {
				if m.settings.Tab != settingspage.Resources || m.focus != "settings.tab.resources" {
					t.Fatalf("cancel lost the clicked tab: %v/%s", m.settings.Tab, m.focus)
				}
				m, _ = click(m, findTarget(t, m, "settings.tab.network"))
			}
			openReview()
			m, _ = update(m, special(tea.KeyTab))
			if m.ports.focus != "ports.apply" {
				t.Fatal("Tab did not reach Apply and restart")
			}
			m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
			if m.ports.focus != "ports.cancel" {
				t.Fatal("Shift+Tab did not return to Cancel")
			}
			m, cmd = click(m, findTarget(t, m, "ports.apply"))
			m = finishProfileJob(t, m, cmd)
			if m.ports.open || m.busy || m.failure != "" || !slices.Equal(b.commits, [][2]string{request}) || len(b.requests) != 2 {
				t.Fatalf("explicit confirmation did not apply only the prepared value: requests=%v commits=%v error=%q", b.requests, b.commits, m.failure)
			}
		})
	}
}

func TestKeepAliveInlineSaveWithoutRestart(t *testing.T) {
	for _, active := range []bool{true, false} {
		m, b := keepAliveModel(t, "settings.keepAliveInterval", active, false)
		directionCleanup(t, &m)
		m, _ = update(m, special(tea.KeyEnter))
		m, _ = update(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
		m, _ = update(m, tea.PasteMsg{Content: "011"})
		m, cmd := update(m, special(tea.KeyTab))
		m = finishProfileJob(t, m, cmd)
		want := [][2]string{{"keep-alive-interval", "11"}}
		if m.busy || m.ports.open || !slices.Equal(b.requests, want) || !slices.Equal(b.commits, want) || m.snapshot.CoreSettings.KeepAliveInterval != "11" {
			t.Fatalf("active=%t: expected a single inline commit, requests=%v commits=%v", active, b.requests, b.commits)
		}
	}
}

func TestKeepAliveUnchangedAndInvalidDraftsNeverRequestRestart(t *testing.T) {
	for _, tc := range []struct {
		name, draft string
		invalid     bool
	}{
		{"empty", "", false}, {"same value", "0057", false}, {"invalid", "wrong", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const id = "settings.keepAliveIdle"
			m, b := keepAliveModel(t, id, true, true)
			directionCleanup(t, &m)
			b.snapshot.CoreSettings.KeepAliveIdle = "57"
			m.snapshot.CoreSettings = b.snapshot.CoreSettings
			m.layout()
			m, _ = update(m, special(tea.KeyEnter))
			m, _ = update(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
			if tc.draft != "" {
				m, _ = update(m, tea.PasteMsg{Content: tc.draft})
			}
			m, _ = click(m, findTarget(t, m, "settings.tab.resources"))
			if m.busy || m.ports.open || len(b.requests) != 0 || len(b.commits) != 0 {
				t.Fatal("leaving the field initiated a write or a review")
			}
			if tc.invalid {
				if !m.settings.Number.Invalid || m.settings.Number.ID != id || m.settings.Tab != settingspage.Network {
					t.Fatal("invalid blur lost the draft or switched tabs")
				}
			} else if m.settings.Number.ID != "" || m.settings.Tab != settingspage.Resources {
				t.Fatal("unchanged blur blocked navigation")
			}
		})
	}
}
