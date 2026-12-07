package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/netprobe"
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/components"
	overview "github.com/nelvko/lazyclash/internal/tui/pages/overview"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestWebsiteCardScrollsFocusedTestIntoCompactViewport(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		m := themeSample("overview-running")
		m.locale, m.width, m.height, m.snapshot.MixedPort = i18n.New(lang), 40, 16, 7890
		for _, site := range preferences.DefaultWebsites() {
			setWebsiteResult(&m, site, netprobe.WebsiteResult{StatusCode: 403, Duration: 231 * time.Millisecond})
		}
		m.focus = "overview.card.dashboard.website.title"
		m.revealContentFocus()
		m.layout()
		for _, id := range []string{"website.viewAll", "website.add", "website.all", overview.WebsiteActionID(preferences.DefaultWebsites()[0]), overview.WebsiteActionID(preferences.DefaultWebsites()[1])} {
			k := special(tea.KeyTab)
			if id == "website.viewAll" {
				k = special(tea.KeyEnter)
			}
			m, _ = update(m, k)
			if m.focus != id || !hasAction(m.targets, id) {
				t.Fatalf("%s: expected visible focus on %s, got %s", lang, id, m.focus)
			}
		}
	}
}

func TestWebsiteNamesAndResultsShowTheirOwnFooterActions(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		m := themeSample("overview-running")
		m.locale, m.width, m.height, m.snapshot.MixedPort = i18n.New(lang), 160, 60, 7890
		site, neighbor := m.overview.Sites()[0], m.overview.Sites()[1]
		m.focus = overview.WebsiteActionID(site)
		m.layout()
		check := func(terms ...string) {
			t.Helper()
			footer := strings.Split(ansi.Strip(m.screen), "\n")[m.height-1]
			for _, s := range terms {
				if !strings.Contains(footer, s) {
					t.Fatalf("%s: missing %q in %q", lang, s, footer)
				}
			}
			if strings.Contains(footer, site.URL) {
				t.Fatal("footer printed the target address")
			}
		}
		check("Enter "+m.tr("dashboard.website.testSite", site.Name), m.tr("dashboard.website.menuKey"))
		name := findTarget(t, m, overview.WebsiteDragID(site))
		m, _ = update(m, tea.MouseMotionMsg{X: name.X, Y: name.Y})
		check(m.tr("dashboard.website.dragName"), m.tr("dashboard.website.contextMenu"))
		result := findTarget(t, m, overview.WebsiteActionID(site))
		m, _ = update(m, tea.MouseMotionMsg{X: result.X, Y: result.Y})
		check(m.tr("dashboard.website.clickTest", site.Name), m.tr("dashboard.website.menuKey"))
		m.snapshot.Service.Active = false
		m.layout()
		check("Enter " + m.tr("navigation.controls.menu"))
		if strings.Contains(m.contextHelp(), m.tr("dashboard.website.testSite", site.Name)) || m.activate(overview.WebsiteActionID(site)) != nil || !m.menu.IsOpen() {
			t.Fatal("inactive proxy offered a website test")
		}
		m.dismissWebsiteMenu()
		m.overview.DragMouse(tea.MouseClickMsg{Button: tea.MouseLeft}, overview.WebsiteDragID(site), 3, true)
		m.hover, m.focus = "website.viewAll", "website.viewAll"
		m.layout()
		check(strings.Split(m.tr("dashboard.website.dragging"), " · ")...)
		m.overview.DragMouse(tea.MouseMotionMsg{Button: tea.MouseLeft}, overview.WebsiteDragID(neighbor), 3, true)
		m.layout()
		check(strings.Split(m.tr("dashboard.website.dropAfter", neighbor.Name), " · ")...)
	}
}

func TestWebsiteUntestedLightningHighlightsOnlyUnderPointer(t *testing.T) {
	for _, surface := range []struct {
		name, background string
		openList         bool
	}{
		{"overview card", theme.Panel, false},
		{"all sites", modalBackground, true},
	} {
		t.Run(surface.name, func(t *testing.T) {
			m, _ := overviewWebsiteDragModel(t, 8)
			m.colorProfile, m.theme, m.noColor = colorprofile.TrueColor, preferences.ThemeDark, false
			if surface.openList {
				m.activate("website.viewAll")
				if m.form != "website-list" {
					t.Fatal("all sites did not open")
				}
			}
			m.layout()
			hit := findTarget(t, m, overview.WebsiteActionID(m.overview.Sites()[0]))
			check := func(want string) {
				t.Helper()
				screen := themeViewCells(m)
				cell := screen.CellAt(hit.X, hit.Y)
				if cell.Content != components.IconTest {
					t.Fatalf("result glyph = %q, want %q", cell.Content, components.IconTest)
				}
				expectThemeColor(t, "result foreground", cell.Style.Fg, want)
				expectThemeColor(t, "result background", cell.Style.Bg, surface.background)
			}
			check(theme.Muted)
			m, _ = update(m, tea.MouseMotionMsg{X: hit.X, Y: hit.Y})
			check(theme.Accent)
			m, _ = update(m, tea.MouseMotionMsg{X: hit.X + hit.W, Y: hit.Y})
			check(theme.Muted)
		})
	}
}
