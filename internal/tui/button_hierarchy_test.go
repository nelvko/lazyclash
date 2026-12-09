package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func expectActionFill(t *testing.T, m Model, id, label, fill string) {
	t.Helper()
	r := findTarget(t, m, id)
	canvas := themeViewCells(m)
	expectThemeColor(t, id+" face", canvas.CellAt(r.X+r.W-1, r.Y).Style.Bg, fill)
	row := ansi.Cut(strings.Split(m.screen, "\n")[r.Y], r.X, r.X+r.W)
	if !strings.Contains(ansi.Strip(row), label) {
		t.Errorf("%s face omitted %q: %q", id, label, ansi.Strip(row))
	}
}

func TestOverviewInstallActionUsesPrimaryFill(t *testing.T) {
	m := ready(&fakeBackend{})
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	m.wizard.inline = false
	m.focus = "core.install"
	m.layout()
	expectActionFill(t, m, "core.install", m.tr("dashboard.action.install"), theme.PrimaryButtonBackground)

	m, cmd := update(m, special(tea.KeyEnter))
	defer m.cancel()
	if cmd == nil || !m.wizard.inline || m.page != "overview" || m.focus != "setup.install" {
		t.Fatal("Install no longer starts the inline setup")
	}
}

func TestOverviewVersionLookupRetryUsesPrimaryFill(t *testing.T) {
	checks := 0
	m := ready(&fakeBackend{
		checkUpdate: func(context.Context, mihomo.Channel, download.Config) (app.CoreUpdateCheck, error) {
			checks++
			return app.CoreUpdateCheck{}, errors.New("fixture lookup failure")
		},
	})
	defer m.cancel()
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	// A stopped check without a result or error offers Check again, not Retry.
	m.wizard.updateCheck = app.CoreUpdateCheck{}
	m.focus = "setup.resolve"
	m.layout()
	expectActionFill(t, m, "setup.resolve", m.tr("wizard.version.check_again"), theme.ButtonSecondaryBackground)

	m, cmd := update(m, special(tea.KeyEnter))
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if checks != 1 || m.focus != "setup.resolve" || m.wizard.failedKind != "install-check" {
		t.Fatal("Check again did not reach the version lookup failure")
	}
	expectActionFill(t, m, "setup.resolve", m.tr("wizard.retry"), theme.PrimaryButtonBackground)
	expectActionFill(t, m, "setup.change-route", m.tr("dashboard.setup.changeRoute"), theme.ButtonSecondaryBackground)
	expectActionFill(t, m, "setup.choose-file", m.tr("dashboard.setup.chooseFile"), theme.ButtonSecondaryBackground)

	m, cmd = update(m, special(tea.KeyEnter))
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if checks != 2 {
		t.Fatal("Enter on Retry did not retry the version lookup")
	}
}

func TestDeleteOverrideConfirmationUsesDangerFillWithSafeDefault(t *testing.T) {
	for _, scope := range []string{"global", "subscription"} {
		t.Run(scope, func(t *testing.T) {
			m, b := customizationFixtureModel(t)
			m.noColor, m.colorProfile = false, colorprofile.TrueColor
			saved := []byte("dns: {enable: false}\n")
			var cmd tea.Cmd
			if scope == "global" {
				b.saved.GlobalOverride, b.saved.HasGlobalOverride, b.saved.GlobalOverrideEnabled = saved, true, true
				m, cmd = click(m, findTarget(t, m, profileGlobalOverrideAction))
				m = acceptCustomizationFixture(t, m, cmd)
			} else {
				b.saved.ProfileOverride, b.saved.HasProfileOverride, b.saved.ProfileOverrideEnabled = saved, true, true
				b.getDocument = func(_ context.Context, id string, kind app.ProfileDocumentKind) (app.ProfileDocument, error) {
					return app.ProfileDocument{ID: id, Kind: kind, Bytes: b.saved.ProfileOverride, OverrideEnabled: b.saved.ProfileOverrideEnabled}, nil
				}
				b.saveDocument = func(_ context.Context, doc app.ProfileDocument, raw []byte) error {
					if doc.ID != "p-stable-profile-id" || doc.Kind != app.ProfileOverrides || len(raw) != 0 {
						t.Fatalf("unexpected delete target: %s / %s", doc.ID, doc.Kind)
					}
					b.overrideWrites++
					b.saved.ProfileOverride, b.saved.HasProfileOverride, b.saved.ProfileOverrideEnabled = nil, false, false
					return nil
				}
				m = profileMenuRightClick(t, m, "profile.0")
				m, cmd = chooseProfileMenuItem(t, m, "customize")
				m = acceptCustomizationFixture(t, m, cmd)
				m, _ = clickCustomizationRow(t, m, "profile")
			}

			m.hover = ""
			m.layout()
			expectActionFill(t, m, customOverrideDelete, m.tr("customization.workspace.delete"), theme.Panel)
			m.profileDialogs.customization.dirty = true
			m, cmd = click(m, findTarget(t, m, customOverrideDelete))
			if cmd != nil || m.profileDialogs.customization.page.name == "confirm" || b.overrideWrites != 0 || m.failure != m.tr("customization.finish_draft") {
				t.Fatal("opening confirmation bypassed the unsaved draft guard")
			}
			m.profileDialogs.customization.dirty = false

			m, _ = click(m, findTarget(t, m, customOverrideDelete))
			if c := m.profileDialogs.customization; c.page.name != "confirm" || c.page.focus != customBack {
				t.Fatal("Delete override did not default to Cancel")
			}
			m.hover = ""
			m.layout()
			expectActionFill(t, m, customBack, m.tr("customization.cancel"), theme.ModalButtonSecondaryBackground)
			expectActionFill(t, m, customSave, m.tr("customization.delete"), theme.Error)

			m, cmd = update(m, special(tea.KeyEnter))
			if cmd != nil || b.overrideWrites != 0 || m.profileDialogs.customization.page.name == "confirm" {
				t.Fatal("Enter on default Cancel deleted the override")
			}
			m, _ = click(m, findTarget(t, m, customOverrideDelete))
			m, _ = update(m, special(tea.KeyTab))
			m, cmd = update(m, special(tea.KeyEnter))
			m = acceptCustomizationFixture(t, m, cmd)
			if b.overrideWrites != 1 || hasAction(m.targets, customOverrideDelete) {
				t.Fatal("explicit confirmation did not delete just one override")
			}
		})
	}
}

func TestDiscardCustomizationConfirmationKeepsQuietDangerStyle(t *testing.T) {
	m, _ := customizationFixtureModel(t)
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	m = profileMenuRightClick(t, m, "profile.0")
	m, cmd := chooseProfileMenuItem(t, m, "customize")
	m = acceptCustomizationFixture(t, m, cmd)
	m.profileDialogs.customization.dirty = true
	m, _ = update(m, special(tea.KeyEscape))
	if c := m.profileDialogs.customization; c.page.name != "confirm" || c.page.focus != customBack {
		t.Fatal("dirty edit did not open the confirmation focused on Cancel")
	}
	expectActionFill(t, m, customSave, m.tr("customization.discard"), theme.Panel)
}

func TestPageReadRecoveryActionsUsePrimaryFill(t *testing.T) {
	for _, page := range []string{"proxies", "rules", "connections", "logs"} {
		t.Run(page+"/snapshot", func(t *testing.T) {
			m := ready(&fakeBackend{snapshotErr: errors.New("fixture initial read failure")})
			m.page, m.width, m.height = page, 120, 32
			m.notification.items = nil
			m.noColor, m.colorProfile, m.theme = false, colorprofile.TrueColor, preferences.ThemeDark
			m.layout()
			expectActionFill(t, m, "snapshot.retry", m.tr("empty.retry"), theme.PrimaryButtonBackground)
		})
	}
	for _, tc := range []struct {
		page, action, label string
		fail                func(*Model)
	}{
		{"proxies", "proxies.retry", "empty.retry", func(m *Model) { m.snapshot.APIError = "fixture proxy read failure" }},
		{"rules", "rules.retry", "rules.retry_label", func(m *Model) {
			m.rules.Snapshot = app.RuleSnapshot{State: "unavailable", Error: "fixture rule read failure"}
		}},
		{"connections", "conn.retry", "empty.retry", func(m *Model) {
			m.runtime.snapshot.Connections, m.runtime.snapshot.ConnectionsError = nil, "fixture connection read failure"
		}},
	} {
		t.Run(tc.page+"/page-source", func(t *testing.T) {
			m := headerModel(tc.page, 120, 32)
			if tc.page == "connections" {
				m = emptyStreamModel(t, i18n.English, tc.page)
				m.width, m.height = 120, 32
			}
			tc.fail(&m)
			m.noColor, m.colorProfile, m.theme = false, colorprofile.TrueColor, preferences.ThemeDark
			m.layout()
			expectActionFill(t, m, tc.action, m.tr(tc.label), theme.PrimaryButtonBackground)
		})
	}
	m := headerModel("logs", 120, 32)
	m.noColor, m.colorProfile, m.theme = false, colorprofile.TrueColor, preferences.ThemeDark
	m.logs.Append(controller.LogEntry{Level: "info", Message: "Sample retained entry"})
	setLogQuery(&m, "does-not-match")
	m.layout()
	expectActionFill(t, m, "logs.reset-filters", m.tr("empty.clear_filters"), theme.ButtonSecondaryBackground)
}

func TestLogsHeaderRecoveryUsesPrimaryFillAndExistingActions(t *testing.T) {
	for _, tc := range []struct {
		name, state, action, label string
		installed, active          bool
	}{
		{"uninstalled", "inactive", "card.install", "dashboard.action.install", false, false},
		{"stopped", "inactive", "core.start", "dashboard.action.start", true, false},
		{"failed", "failed", "core.start", "dashboard.action.start", true, false},
		{"running", "active", "", "", true, true},
		{"starting", "activating", "", "", true, false},
		{"unsupported", "unsupported", "", "", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := headerModel("logs", 120, 32)
			m.snapshot.Installed, m.snapshot.Service.State, m.snapshot.Service.Active = tc.installed, tc.state, tc.active
			m.noColor, m.colorProfile, m.theme = false, colorprofile.TrueColor, preferences.ThemeDark
			m.layout()
			if tc.action == "" {
				if hasAction(m.targets, "core.start") || hasAction(m.targets, "card.install") {
					t.Fatal("log header offered an inapplicable recovery action")
				}
				return
			}
			expectActionFill(t, m, tc.action, m.tr(tc.label), theme.PrimaryButtonBackground)
			expectActionFill(t, m, "logs.clear", m.tr("logs.clear"), theme.ButtonSecondaryBackground)
			hit := findTarget(t, m, tc.action)
			m, cmd := click(m, hit)
			defer m.cancel()
			if tc.installed {
				if cmd == nil || !m.busy || m.page != "logs" {
					t.Fatal("Start did not invoke the existing service action")
				}
			} else if !m.wizard.inline || m.page != "overview" || m.focus != "setup.install" {
				t.Fatal("Install did not open the existing guided setup")
			}
		})
	}
}
