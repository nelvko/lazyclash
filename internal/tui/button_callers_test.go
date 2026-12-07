package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	profilepage "github.com/nelvko/lazyclash/internal/tui/pages/profiles"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestActionButtonGroupsKeepOneCellBeforeFocusAndNoneAfter(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, plain := range []bool{false, true} {
			for _, sample := range []struct {
				name, first, focused string
				render               func(*Model) (string, []layout.Region)
			}{
				{"header", "logs.clear", "logs.follow", func(m *Model) (string, []layout.Region) {
					m.page, m.focus = "logs", "logs.follow"
					m.snapshot.Installed, m.snapshot.Service.Active = true, true
					m.snapshot.Service.State = "active"
					m.syncRuntime()
					primeLogRuntime(m)
					m.acceptRuntimeEvent(logSessionEvent("fixture entry"))
					defer m.stopRuntime()
					m.layout()
					return m.screen, m.targets
				}},
				{"profile-toolbar", "profiles.add", "profiles.create", func(m *Model) (string, []layout.Region) {
					m.focus = "profiles.create"
					m.profilesUI.URL.SetValue("https://example.invalid/sub")
					b := m.profileView().Toolbar(120)
					return strings.Join(b.Lines, "\n"), b.Targets
				}},
				{"profile-actions", "profiles.rename.1", "profiles.delete.1", func(m *Model) (string, []layout.Region) {
					m.focus = "profiles.delete.1"
					b := m.profileView().Buttons([]profilepage.Button{
						{ID: "profiles.rename.1", Label: m.tr("profiles.rename")},
						{ID: "profiles.delete.1", Label: m.tr("profiles.delete")},
					}, 120, theme.Background)
					return strings.Join(b.Lines, "\n"), b.Targets
				}},
				{"profile-create", "profile-create.cancel", "profile-create.save", func(m *Model) (string, []layout.Region) {
					m.openProfileCreate()
					m.profileCreateSetField(profileCreateSave)
					return m.renderProfileFieldsForm("")
				}},
				{"profile-delete", "profile-delete.cancel", "profile-delete.confirm", func(m *Model) (string, []layout.Region) {
					m.openProfileDelete("work")
					m.profileDialogs.deleteFocus = "profile-delete.confirm"
					return m.renderProfileDeleteForm("")
				}},
				{"host-confirmation", "tun.cancel", "tun.confirm", func(m *Model) (string, []layout.Region) {
					m.tunFocus = "tun.confirm"
					return m.renderTUNConfirmation("")
				}},
				{"ports", "ports.back", "ports.apply", func(m *Model) (string, []layout.Region) {
					m.ports = newPortsState()
					m.ports.open, m.ports.step, m.ports.focus = true, "review", "ports.apply"
					return m.renderPorts("")
				}},
				{"wizard", "done", "retry", func(m *Model) (string, []layout.Region) {
					m.openManagementWizard(false)
					m.abortLookup()
					m.busy, m.job = false, ""
					m.wizard.step, m.wizard.focus, m.wizard.err = stepResult, "retry", "Archive unavailable"
					m.wizard.failedStage = "extract"
					return m.renderWizard("")
				}},
				{"inline-install", "setup.done", "setup.retry", func(m *Model) (string, []layout.Region) {
					m.focus = "setup.retry"
					d := inlineInstallDocument{model: m, width: 120}
					d.buttons(wizardButton{"done", m.tr("wizard.overview")}, wizardButton{"retry", m.tr("wizard.retry")})
					return strings.Join(d.Lines, "\n"), d.Targets
				}},
				{"notification", "notification.details.1", "notification.close.1", func(m *Model) (string, []layout.Region) {
					item := notificationItem{ID: 1, Kind: "done", Message: "Saved", Details: "Saved to the local profile library."}
					o := dashboardOptions{Locale: m.locale, PlainButtons: m.noColor, Focus: "notification.close.1"}
					card := notificationCard(item, o, 54, 1, true)
					return card.Content, card.Targets
				}},
				{"core-install", "setup.done", "setup.job-route", func(m *Model) (string, []layout.Region) {
					m.wizard.step, m.wizard.err, m.focus = stepResult, "Interrupted", "setup.job-route"
					return m.inlineInstallBody(120)
				}},
			} {
				t.Run(fmt.Sprintf("%s/%s/plain=%v", sample.name, language, plain), func(t *testing.T) {
					m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: sample.name != "core-install", Profiles: []string{"work"}, ProfileDetails: profileFixtures("default", "work")}})
					m.locale, m.noColor = i18n.New(language), plain
					m.width, m.height = 160, 45
					screen, hits := sample.render(&m)
					find := func(id string) layout.Region {
						t.Helper()
						for _, hit := range hits {
							if hit.ID == id {
								return hit
							}
						}
						t.Fatalf("missing action %q", id)
						return layout.Region{}
					}
					before, focused := find(sample.first), find(sample.focused)
					if before.Y != focused.Y || before.X+before.W != focused.X {
						t.Fatalf("adjacent buttons added another gap before the focus gutter: %+v %+v", before, focused)
					}
					row := strings.Split(screen, "\n")[focused.Y]
					if got := ansi.Strip(ansi.Cut(row, focused.X, focused.X+2)); got != " ›" {
						t.Fatalf("focus gutter must leave one cell before the arrow: %q", got)
					}
				})
			}
		}
	}
}

func TestBusyToolbarButtonsDoNotExposeMouseTargets(t *testing.T) {
	m := ready(&fakeBackend{})
	m.busy = true
	if hits := m.rulesView().FilterButtons().Targets; len(hits) != 0 {
		t.Fatalf("busy rule buttons retained mouse targets: %+v", hits)
	}
	if hits := m.logs.Toolbar(120, 5, m.logControls()).Targets; len(hits) != 0 {
		t.Fatalf("busy log buttons retained mouse targets: %+v", hits)
	}
}
