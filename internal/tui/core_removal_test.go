package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/service"
)

func (*fakeBackend) RemoveInstalledCore(context.Context, app.RuntimeSettings) error {
	return errors.New("unexpected core removal")
}

type coreRemovalBackend struct {
	*fakeBackend
	observed []app.RuntimeSettings
	err      error
}

func (b *coreRemovalBackend) RemoveInstalledCore(_ context.Context, observed app.RuntimeSettings) error {
	b.observed = append(b.observed, observed)
	if b.err == nil {
		b.snapshot.Installed = false
	}
	return b.err
}

func coreRemovalDetails(t *testing.T, language string, scope service.Scope) (Model, *coreRemovalBackend) {
	t.Helper()
	s := settingsTestSnapshot()
	s.ServiceName = "lazyclash-lab"
	s.Service.Scope, s.Capabilities.Scope = scope, string(scope)
	b := &coreRemovalBackend{fakeBackend: &fakeBackend{snapshot: s}}
	m := ready(b.fakeBackend)
	m.backend, m.locale = b, i18n.New(language)
	m.width, m.height, m.page, m.focus = 120, 36, "settings", "install"
	m.revealContentFocus()
	m.layout()
	m, _ = click(m, findTarget(t, m, "install"))
	if !m.wizard.open || m.wizard.step != stepCore {
		t.Fatal("the installed version did not open core details")
	}
	m, _ = click(m, findTarget(t, m, "core-more"))
	return m, b
}

func TestCoreRemovalConfirmationNamesInstanceAndDefaultsToCancel(t *testing.T) {
	for _, tc := range []struct {
		language string
		scope    service.Scope
		scopeKey string
		effects  []string
	}{
		{i18n.English, service.User, "settings.userService", []string{"Mihomo", "service registration", "core settings", "profiles", "preferences"}},
		{i18n.Chinese, service.System, "settings.systemService", []string{"Mihomo", "服务注册", "内核运行设置", "订阅", "偏好"}},
	} {
		t.Run(tc.language, func(t *testing.T) {
			m, b := coreRemovalDetails(t, tc.language, tc.scope)
			directionCleanup(t, &m)
			details, _, _ := m.wizardDocument(90)
			if strings.Contains(ansi.Strip(strings.Join(details.lines, "\n")), "lazyclash uninstall") {
				t.Fatal("core details point to an unscoped shell command")
			}
			for _, size := range [][2]int{{120, 36}, {40, 16}} {
				m, _ = click(m, findTarget(t, m, "remove-core"))
				m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				if m.wizard.step != stepRemoveCore || m.wizard.focus != "cancel" || m.busy {
					t.Fatalf("%v: expected an idle confirmation focused on Cancel", size)
				}
				assertCanvas(t, m.screen, size[0], size[1])
				assertRegions(t, m.targets, size[0], size[1])
				cancel, confirm := findTarget(t, m, "cancel"), findTarget(t, m, "confirm-removal")
				if cancel.Y > confirm.Y || cancel.Y == confirm.Y && cancel.X+cancel.W > confirm.X {
					t.Fatalf("%v: Cancel must precede removal visually", size)
				}
				document, _, _ := m.wizardDocument(90)
				body := strings.ToLower(ansi.Strip(strings.Join(document.lines, " ")))
				for _, want := range append([]string{m.snapshot.ServiceName, m.tr(tc.scopeKey)}, tc.effects...) {
					if !strings.Contains(body, strings.ToLower(want)) {
						t.Fatalf("missing %q in confirmation:\n%s", want, body)
					}
				}
				m, _ = update(m, special(tea.KeyTab))
				if m.wizard.focus != "confirm-removal" {
					t.Fatalf("%v: Tab did not reach confirmation", size)
				}
				m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
				if m.wizard.focus != "cancel" {
					t.Fatalf("%v: Shift+Tab did not return to Cancel", size)
				}
				m, _ = update(m, special(tea.KeyEnter))
				if !m.wizard.open || m.wizard.step != stepCore || m.wizard.focus != "remove-core" || m.busy || len(b.observed) != 0 {
					t.Fatalf("%v: default Enter did not return safely to the removal entry", size)
				}
			}
			m, _ = update(m, special(tea.KeyEnter))
			m, _ = update(m, special(tea.KeyTab))
			m, _ = update(m, tea.WindowSizeMsg{Width: 24, Height: 8})
			m, _ = update(m, special(tea.KeyEnter))
			if m.wizard.step != stepRemoveCore || m.busy || len(b.observed) != 0 {
				t.Fatal("resizing below the minimum allowed an invisible confirmation")
			}
			m, _ = update(m, special(tea.KeyEscape))
			if !m.wizard.open || m.wizard.step != stepCore || m.wizard.focus != "remove-core" || m.busy {
				t.Fatal("Escape did not return to the removal entry")
			}
		})
	}
}

func TestCoreRemovalUnavailableWithoutConfirmedStoppedService(t *testing.T) {
	for _, tc := range []struct {
		name, reason string
		change       func(*app.Snapshot)
	}{
		{"running", "settings.removeStop", func(s *app.Snapshot) { s.Service.State, s.Service.Active = "active", true }},
		{"starting", "settings.removeStop", func(s *app.Snapshot) { s.Service.State = "activating" }},
		{"remaining PID", "settings.removeStop", func(s *app.Snapshot) { s.Service.PID = 13 }},
		{"autostart", "settings.removeDisable", func(s *app.Snapshot) { s.Service.Enabled, s.Service.EnableState = true, "enabled" }},
		{"enabled at runtime", "settings.removeDisable", func(s *app.Snapshot) { s.Service.EnableState = "enabled-runtime" }},
		{"inspect error", "settings.removeUnknown", func(s *app.Snapshot) { s.ServiceError = "service unreachable" }},
		{"unknown state", "settings.removeUnknown", func(s *app.Snapshot) { s.Service.State = "unknown" }},
		{"unknown autostart", "settings.removeUnknown", func(s *app.Snapshot) { s.Service.EnableState = "" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, b := coreRemovalDetails(t, i18n.English, service.User)
			directionCleanup(t, &m)
			tc.change(&m.snapshot)
			m.layout()
			document, _, _ := m.wizardDocument(90)
			if !strings.Contains(ansi.Strip(strings.Join(document.lines, " ")), m.tr(tc.reason)) {
				t.Fatal("missing explanation for the unavailable removal action")
			}
			if hasAction(m.targets, "remove-core") {
				t.Fatal("unsafe removal has a pointer target")
			}
			m, _ = activateWizard(m, "remove-core")
			if m.wizard.step != stepCore || m.busy || len(b.observed) != 0 {
				t.Fatal("keyboard activation bypassed the unavailable entry")
			}
		})
	}
}

func TestCoreRemovalSubmitsReviewedSettingsAndRefreshes(t *testing.T) {
	for _, tc := range []struct {
		name, removalErr, readErr string
	}{
		{name: "success"},
		{name: "backend rejects changed installation", removalErr: "installation changed during confirmation"},
		{name: "refresh failed after removal", readErr: "state reread failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, b := coreRemovalDetails(t, i18n.English, service.System)
			directionCleanup(t, &m)
			reviewed := m.snapshot.RuntimeSettings
			m, _ = click(m, findTarget(t, m, "remove-core"))
			b.snapshot.RuntimeSettings.MixedPort++
			m, _ = update(m, coreStatusMsg{generation: m.statusGeneration, snapshot: b.snapshot})
			if tc.removalErr != "" {
				b.err = errors.New(tc.removalErr)
			}
			if tc.readErr != "" {
				b.snapshotErr = errors.New(tc.readErr)
			}
			var cmd tea.Cmd
			if tc.removalErr == "" && tc.readErr == "" {
				m, _ = update(m, special(tea.KeyTab))
				m, cmd = update(m, special(tea.KeyEnter))
			} else {
				m, cmd = click(m, findTarget(t, m, "confirm-removal"))
			}
			if m.wizard.open || !m.busy || m.page != "settings" {
				t.Fatal("confirmation did not return to Settings while submitting")
			}
			m, _ = update(m, actionCmd(t, cmd)())
			if len(b.observed) != 1 || b.observed[0] != reviewed {
				t.Fatal("backend did not receive the exact reviewed settings once")
			}
			if m.wizard.open || m.busy || m.page != "settings" {
				t.Fatal("removal did not finish in Settings")
			}
			if tc.removalErr == "" && tc.readErr == "" {
				if m.snapshot.Installed || m.failure != "" || m.message == "" {
					t.Fatalf("removal did not refresh installation and report success: %q, %q", m.message, m.failure)
				}
			} else if want := tc.removalErr + tc.readErr; !strings.Contains(m.failure, want) {
				t.Fatalf("missing backend error %q in %q", want, m.failure)
			}
		})
	}
}

func TestCoreRemovalRechecksServiceAndRetainsReviewedTarget(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*app.Snapshot)
	}{
		{"service started", func(s *app.Snapshot) { s.Service.Active, s.Service.State = true, "active" }},
		{"instance changed", func(s *app.Snapshot) { s.ServiceName = "lazyclash-new" }},
		{"scope changed", func(s *app.Snapshot) { s.Service.Scope, s.Capabilities.Scope = service.System, "system" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, b := coreRemovalDetails(t, i18n.English, service.User)
			directionCleanup(t, &m)
			name := m.snapshot.ServiceName
			m, _ = click(m, findTarget(t, m, "remove-core"))
			m, _ = update(m, special(tea.KeyTab))
			tc.change(&b.snapshot)
			m, _ = update(m, coreStatusMsg{generation: m.statusGeneration, snapshot: b.snapshot})
			if hasAction(m.targets, "confirm-removal") || m.wizard.focus != "cancel" {
				t.Fatal("a stale confirmation remained actionable")
			}
			document, _, _ := m.wizardDocument(90)
			confirmation := ansi.Strip(strings.Join(document.lines, " "))
			if !strings.Contains(confirmation, m.tr("settings.userService")) || !strings.Contains(confirmation, name) {
				t.Fatal("the confirmation silently switched to the newly observed target")
			}
			m, _ = activateWizard(m, "confirm-removal")
			if m.busy || len(b.observed) != 0 {
				t.Fatal("stale confirmation submitted core removal")
			}
			m, _ = update(m, special(tea.KeyEscape))
			if m.wizard.step != stepCore || !m.wizard.coreMore || !hasAction(m.targets, m.wizard.focus) {
				t.Fatal("leaving a stale confirmation did not restore a visible control in More actions")
			}
		})
	}
}
