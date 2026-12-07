package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/components"
)

func assertAuxiliaryCentered(t *testing.T, lines []string, label string, width int) int {
	t.Helper()
	for row, line := range lines {
		plain := ansi.Strip(line)
		if !strings.Contains(plain, label) {
			continue
		}
		left := ansi.StringWidth(plain[:strings.Index(plain, label)])
		if want := (width - ansi.StringWidth(label)) / 2; left != want {
			t.Fatalf("%q starts at %d, want centered at %d", label, left, want)
		}
		return row
	}
	t.Fatalf("missing empty-state title %q:\n%s", label, ansi.Strip(strings.Join(lines, "\n")))
	return -1
}

func TestAuxiliaryProviderEmptyStatesUseTheirContentViewport(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, kind := range []string{"empty", "empty-with-query", "filtered", "stopped", "failed", "loading"} {
			m, _ := ruleProvidersModel(t, 1)
			m.locale = i18n.New(language)
			m.providers.bodyBounds.H = 12
			if kind != "filtered" {
				m.providers.snapshot.Providers = nil
			}
			want, action := "providers.none.rules", ""
			switch kind {
			case "empty-with-query":
				m.providers.search.SetValue("missing")
			case "filtered":
				m.providers.search.SetValue("missing")
				want = "providers.no_matches.rules"
			case "stopped":
				m.providers.snapshot.State = "stopped"
				m.providers.search.SetValue("missing")
				want = "providers.core_idle.rules"
			case "failed":
				m.providers.err = errors.New("fixture provider read failed")
				m.providers.search.SetValue("missing")
				want, action = "empty.providers.read_failed", "providers.reload"
			case "loading":
				m.providers.received = false
				want = "providers.loading"
			}
			doc := m.providersBodyWindow(74, 0, -1)
			if len(doc.Lines) != 12 {
				t.Fatalf("%s/%s used %d rows outside the provider viewport", language, kind, len(doc.Lines))
			}
			label := m.tr(want)
			if action != "" {
				label += " " + ansi.Strip(components.Button(m.tr("providers.retry"), dashboardButtonOptions(action, m.navigationOptions(), false, modalBackground)))
			}
			if row := assertAuxiliaryCentered(t, doc.Lines, label, 74); row <= 0 || row >= 10 {
				t.Fatalf("%s/%s placed its title at row %d", language, kind, row)
			}
			if action == "" && len(doc.Targets) != 0 || action != "" && (len(doc.Targets) != 1 || doc.Targets[0].ID != action) {
				t.Fatalf("%s/%s showed the wrong body actions: %+v", language, kind, doc.Targets)
			}
			if kind == "filtered" && strings.TrimSpace(ansi.Strip(strings.Join(doc.Lines, "\n"))) != m.tr(want) {
				t.Fatal("filtered providers should only show the centered message in the body")
			}
			if kind == "failed" && !strings.Contains(ansi.Strip(strings.Join(doc.Lines, "\n")), "fixture provider read failed") {
				t.Fatal("provider failure lost its diagnostic")
			}
		}
	}
}

func TestEmptyProfilesKeepImportControlsAboveCenteredHint(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true}})
		m.page, m.width, m.height, m.locale = "profiles", 80, 24, i18n.New(language)
		width := dashboardGeometry(m.dashboardOptions()).width
		body, targets := m.profileView().Body(width)
		lines := strings.Split(body, "\n")
		row := assertAuxiliaryCentered(t, lines, m.tr("empty.profiles.none"), width)
		if hasAction(targets, "profile.0") || !hasAction(targets, "profiles.url") || !hasAction(targets, "profiles.create") || row <= findAuxiliaryLine(lines, m.tr("profiles.create")) {
			t.Fatal("empty library should show import controls and a centered hint")
		}
		m.snapshotReady = false
		body, targets = m.profileView().Body(width)
		lines = strings.Split(body, "\n")
		if row := assertAuxiliaryCentered(t, lines, m.tr("profiles.unavailable"), width); row <= 0 || !hasAction(targets, "page.refresh") {
			t.Fatal("profile read failure lost centered explanation or retry")
		}
		if strings.Contains(ansi.Strip(body), m.tr("empty.profiles.none")) {
			t.Fatal("profile read failure was presented as an empty library")
		}
	}
}

func findAuxiliaryLine(lines []string, label string) int {
	for row, line := range lines {
		if strings.Contains(ansi.Strip(line), label) {
			return row
		}
	}
	return -1
}

func TestEmptyProviderPanelDiscardsOldListScroll(t *testing.T) {
	m, _ := ruleProvidersModel(t, 40)
	m.renderProviders("")
	m.providers.viewport.SetYOffset(80)
	m.providers.snapshot.Providers = nil
	view, _ := m.renderProviders("")
	if m.providers.viewport.YOffset() != 0 || !strings.Contains(ansi.Strip(view), m.tr("providers.none.rules")) {
		t.Fatal("empty provider panel retained its old list scroll")
	}
}
