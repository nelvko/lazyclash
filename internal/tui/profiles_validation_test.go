package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	profilepage "github.com/nelvko/lazyclash/internal/tui/pages/profiles"
)

func TestImportRequiresNonblankSource(t *testing.T) {
	for _, width := range []int{60, 160} {
		m := profileInteractionsModel(&fakeBackend{snapshot: app.Snapshot{Installed: true}}, width, 32)
		m.noColor = true
		m.activate("profiles.url")
		m, _ = update(m, tea.PasteMsg{Content: "　 "})
		m, _ = update(m, special(tea.KeyEnter))
		if m.busy || m.profilesUI.URLError != "" || hasAction(m.targets, "profiles.add") ||
			strings.Contains(strings.ReplaceAll(ansi.Strip(m.screen), " ", ""), "[Import]") {
			t.Fatal("whitespace enabled submission or produced a validation error")
		}
		m.focus = "profiles.url.paste"
		m, _ = update(m, special(tea.KeyTab))
		if m.focus != "profiles.create" {
			t.Fatalf("Tab did not skip disabled Import at %d columns: %s", width, m.focus)
		}

		m.activate("profiles.url")
		m, _ = update(m, tea.PasteMsg{Content: "/tmp/profile.yaml"})
		if !hasAction(m.targets, "profiles.add") || !strings.Contains(strings.ReplaceAll(ansi.Strip(m.screen), " ", ""), "[Import]") {
			t.Fatal("entering a path did not enable Import")
		}
		m, _ = click(m, findTarget(t, m, "profiles.url.clear"))
		if hasAction(m.targets, "profiles.add") || !hasAction(m.targets, "profiles.create") {
			t.Fatal("clearing the field did not leave only New available")
		}
	}
}

func TestImportToolbarKeepsItsPositionsAndCancels(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{24, 28, 48, 80, 100, 160} {
			t.Run(fmt.Sprintf("%s/%d", language, width), func(t *testing.T) {
				m := profileInteractionsModel(&fakeBackend{snapshot: app.Snapshot{Installed: true}}, width, 32)
				m.locale = i18n.New(language)
				const source = "/tmp/office.yaml"
				m.profilesUI.URL.SetValue(source)
				m.layout()
				add := findTarget(t, m, "profiles.add")
				newButton := findTarget(t, m, "profiles.create")
				paste := findTarget(t, m, "profiles.url.paste")
				cancelSlot := paste
				cancelSlot.ID, cancelSlot.Tooltip = profilepage.CancelImportID, layout.Tooltip{} // Cancel has a text label.
				m, cmd := click(m, add)
				textAt := func(hit layout.Region) string {
					line := strings.Split(m.screen, "\n")[hit.Y]
					return ansi.Strip(ansi.Cut(line, hit.X, hit.X+hit.W))
				}
				if !strings.Contains(textAt(add), "⠋ "+m.tr("profiles.importing")) ||
					!strings.Contains(textAt(newButton), m.tr("profiles.create")) {
					t.Fatalf("busy labels moved: import %q, new %q", textAt(add), textAt(newButton))
				}
				cancel := findTarget(t, m, profilepage.CancelImportID)
				if cancel != cancelSlot || !strings.Contains(textAt(cancel), m.tr("profiles.create_cancel")) {
					t.Fatalf("cancel did not replace paste in place: %+v, want %+v", cancel, cancelSlot)
				}
				for _, id := range []string{"profiles.add", "profiles.create", "profiles.url.paste", "profiles.url.clear"} {
					if hasAction(m.targets, id) {
						t.Fatalf("busy control %s is actionable", id)
					}
				}
				job := m.id
				m, _ = click(m, add)
				m, _ = click(m, newButton)
				m, _ = update(m, m.spinner.Tick())
				if !strings.Contains(textAt(add), "⠙ "+m.tr("profiles.importing")) || m.id != job || m.opCtx.Err() != nil || m.form != "" {
					t.Fatal("repeated clicks or the next spinner frame changed the running import")
				}
				if language == i18n.Chinese {
					m, _ = click(m, cancel)
				} else {
					m, _ = update(m, special(tea.KeyEscape))
				}
				if m.opCtx.Err() != context.Canceled {
					t.Fatal("import did not receive cancellation")
				}
				m = finishProfileJob(t, m, cmd)
				if m.busy || m.profilesUI.URL.Value() != source || findTarget(t, m, "profiles.url.paste") != paste ||
					findTarget(t, m, "profiles.add") != add || findTarget(t, m, "profiles.create") != newButton {
					t.Fatal("cancellation did not restore the draft and original toolbar")
				}
			})
		}
	}
}

func TestProfileAddressValidationStaysWithEditableInput(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, source := range []string{"1243", "ftp://example.com/sub", "https://", "https://example.com/%zz"} {
			t.Run(language+"/"+source, func(t *testing.T) {
				calls := 0
				m := profileInteractionsModel(&fakeBackend{snapshot: app.Snapshot{Installed: true}, add: func(context.Context, string, string) error {
					calls++
					return nil
				}}, 120, 32)
				m.locale = i18n.New(language)
				m.profilesUI.URL.SetValue(source)
				m.focus = "profiles.add"
				m, _ = update(m, special(tea.KeyEnter))
				if calls != 0 || m.busy || m.failure != "" || m.profilesUI.URLError == "" || m.profilesUI.URL.Value() != source {
					t.Fatal("invalid address escaped local validation or discarded its input", m.failure, m.profilesUI.URLError)
				}
				if m.focus != "profiles.url" || !m.profilesUI.Editing {
					t.Fatal("invalid input is not ready for correction")
				}
				body, _ := m.profileView().Body(86)
				if !strings.Contains(strings.Join(strings.Fields(ansi.Strip(body)), " "), m.profilesUI.URLError) {
					t.Fatal("local validation was not rendered beside the URL")
				}
				m, _ = update(m, tea.PasteMsg{Content: "a"})
				if m.profilesUI.URLError != "" {
					t.Fatal("editing left the previous validation issue visible")
				}
			})
		}
	}
}

func TestProfileAddressValidationLeavesToolbarTargetsAccurate(t *testing.T) {
	for _, width := range []int{18, 25, 40, 69, 70, 86, 112} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m := profileInteractionsModel(&fakeBackend{snapshot: app.Snapshot{Installed: true}}, max(40, width), 24)
			m.profilesUI.URL.SetValue("1243")
			m.beginProfileURLImport()
			block := m.profileView().Toolbar(width)
			for _, line := range block.Lines {
				if ansi.StringWidth(line) > width {
					t.Fatalf("validation overflowed toolbar: %q", ansi.Strip(line))
				}
			}
			for _, hit := range block.Targets {
				if hit.X < 0 || hit.Y < 0 || hit.X+hit.W > width || hit.Y+hit.H > len(block.Lines) {
					t.Fatalf("validation invalidated toolbar hit region: %+v", hit)
				}
				if hit.ID == "profiles.add" && !strings.Contains(ansi.Strip(ansi.Cut(block.Lines[hit.Y], hit.X, hit.X+hit.W)), m.tr("profiles.add")) {
					t.Fatal("Import hit region no longer matches its rendered row")
				}
			}
		})
	}
}

func TestProfileAddressValidationClearsWhenLeavingPage(t *testing.T) {
	m := profileInteractionsModel(&fakeBackend{snapshot: app.Snapshot{Installed: true}}, 120, 32)
	m.profilesUI.URL.SetValue("1243")
	m.beginProfileURLImport()
	m.navigate("settings")
	m.reconcileProfiles()
	if m.profilesUI.URLError != "" || m.profilesUI.URL.Value() != "1243" {
		t.Fatal("navigation carried local validation to another page or discarded the draft")
	}
}

func TestProfileAddressValidationAcceptsSourcesWithoutStartingNetwork(t *testing.T) {
	for _, source := range []string{"https://example.com/sub?token=private", "http://localhost:8080/sub", "/tmp/config.yaml"} {
		if err := validateProfileSource(source); err != nil {
			t.Errorf("valid source %q rejected: %v", source, err)
		}
	}
}
