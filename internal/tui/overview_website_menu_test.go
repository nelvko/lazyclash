package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/preferences"
	overview "github.com/nelvko/lazyclash/internal/tui/pages/overview"
)

func TestWebsiteListOfflineManagementWithoutTestResults(t *testing.T) {
	for _, state := range []struct {
		name, message string
		stopped       bool
	}{{"stopped", "dashboard.website.afterStart", true}, {"no proxy listener", "dashboard.ip.unavailable", false}} {
		t.Run(state.name, func(t *testing.T) {
			m, _ := overviewWebsiteDragModel(t, 22)
			m.width, m.height = 40, 16
			if state.stopped {
				m.snapshot.Service.Active, m.snapshot.Service.State = false, "inactive"
			} else {
				m.snapshot.MixedPort, m.snapshot.RuntimeSettings.HTTPPort, m.snapshot.RuntimeSettings.SOCKSPort = 0, 0, 0
			}
			m.openWebsiteList()
			m.layout()
			if m.form != "website-list" || !strings.Contains(ansi.Strip(m.screen), m.tr(state.message)) || hasAction(m.targets, "website.all") {
				t.Fatalf("missing initial offline state in the all-sites viewport:\n%s", ansi.Strip(m.screen))
			}
			m, _ = update(m, special(tea.KeyEnd))
			m, _ = update(m, special(tea.KeyEnter))
			if !m.menu.IsOpen() || m.websiteMenu != m.overview.Sites()[len(m.overview.Sites())-1] || m.overview.WebsiteTestsPending() {
				t.Fatal("keyboard management failed after scrolling to the last offline website")
			}
		})
	}
}

func TestOverviewWebsiteMenuUsesNameAndWorksWithStoppedCore(t *testing.T) {
	m, _ := overviewWebsiteDragModel(t, 3)
	site := m.overview.Sites()[1]
	right := websitePointer(t, m, overview.WebsiteActionID(site))
	right.Button = tea.MouseRight
	m, _ = update(m, tea.MouseClickMsg(right))
	if m.menu.IsOpen() {
		t.Fatal("a right-click on the result opened the name menu")
	}
	m.snapshot.Service.Active, m.snapshot.Service.State = false, "inactive"
	m.layout()
	right = websitePointer(t, m, overview.WebsiteDragID(site))
	right.Button = tea.MouseRight
	m, _ = update(m, tea.MouseClickMsg(right))
	if !m.menu.IsOpen() || m.websiteMenu != site || m.focus != overview.WebsiteActionID(site) {
		t.Fatal("right-clicking the name should focus the site and open its menu")
	}
	if !m.menu.IsAnchored() || m.menu.HasSelect() || m.menu.Anchor().ID != overview.WebsiteDragID(site) ||
		!strings.Contains(ansi.Strip(m.screen), "› "+m.tr("dashboard.website.edit")) {
		t.Fatal("site management did not keep its action menu anchored to the site name")
	}
	var actions []string
	for _, item := range m.menu.Items() {
		if item.Checked {
			t.Fatal("site actions are not selected values")
		}
		actions = append(actions, item.ID)
	}
	if !slices.Equal(actions, []string{"edit", "remove"}) {
		t.Fatalf("website actions = %v, want edit and remove", actions)
	}
	m, _ = update(m, special(tea.KeyEscape))
	m, _ = update(m, key("m"))
	m, _ = update(m, special(tea.KeyEnter))
	if m.form != "website-editor" || m.websiteEditor.original != site || m.overview.WebsiteTestsPending() {
		t.Fatal("the keyboard menu should edit the focused, stopped site")
	}
}

func TestOverviewWebsiteMenuDismissesOnStaleSelection(t *testing.T) {
	m, _ := overviewWebsiteDragModel(t, 3)
	site := m.overview.Sites()[1]
	m.focus = overview.WebsiteActionID(site)
	m, _ = update(m, key("m"))
	m, _ = update(m, special(tea.KeyDown))
	if !m.menu.IsOpen() || m.menu.Items()[m.menu.SelectedIndex()].ID != "remove" {
		t.Fatal("Remove should follow Edit in the site menu")
	}
	sites := slices.Clone(m.overview.Sites())
	sites[0], sites[1] = sites[1], sites[0]
	m.overview.SetSites(sites)
	m.reconcileMenu()
	if !m.menu.IsOpen() || m.websiteMenu != site || m.menu.Items()[m.menu.SelectedIndex()].ID != "remove" {
		t.Fatal("reordering sites should preserve the selected menu action for the same site")
	}
	sites = slices.Clone(sites)
	sites[0].Name = "New name"
	m.overview.SetSites(sites)
	m.reconcileMenu()
	if m.menu.IsOpen() || m.websiteMenu.URL != "" || m.form != "" {
		t.Fatal("an externally replaced site should not keep an actionable menu")
	}
}

func TestOverviewWebsiteMenuRemovesSelectedSiteImmediately(t *testing.T) {
	sites := preferences.DefaultWebsites()
	renamed := preferences.Website{Name: "Work", URL: sites[1].URL}
	stale := diagnostic.New("diagnostic.website.missing", "stale website")
	for _, tc := range []struct {
		name           string
		initial, saved []preferences.Website
		selected       preferences.Website
		err            error
		focus          string
	}{
		{"middle", sites, []preferences.Website{sites[0], sites[2]}, sites[1], nil, overview.WebsiteActionID(sites[2])},
		{"last remaining", sites[:1], []preferences.Website{}, sites[0], nil, "website.add"},
		{"write failed", sites, nil, sites[1], errors.New("write failed"), overview.WebsiteActionID(sites[1])},
		{"already removed", sites, sites[1:], sites[0], stale, overview.WebsiteActionID(sites[1])},
		{"renamed and moved", sites, []preferences.Website{sites[0], sites[2], renamed}, sites[1], stale, overview.WebsiteActionID(renamed)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, b := overviewWebsiteDragModel(t, len(tc.initial))
			calls := 0
			b.removeWebsite = func(_ context.Context, site preferences.Website) ([]preferences.Website, error) {
				calls++
				if site != tc.selected {
					t.Fatalf("removed %+v, want %+v", site, tc.selected)
				}
				return tc.saved, tc.err
			}
			m.focus = overview.WebsiteActionID(tc.selected)
			m, _ = update(m, key("m"))
			m, _ = update(m, special(tea.KeyDown))
			m, cmd := update(m, special(tea.KeyEnter))
			if m.form != "" || m.menu.IsOpen() || !m.busy || !slices.Equal(m.overview.Sites(), tc.initial) {
				t.Fatal("choosing Remove should close the menu and submit the selected site without a dialog")
			}
			m = finishWebsiteAction(t, m, cmd)
			want := tc.saved
			if want == nil {
				want = tc.initial
			}
			if calls != 1 || m.busy || m.form != "" || m.focus != tc.focus || !slices.Equal(m.overview.Sites(), want) || m.overview.Sites() == nil {
				t.Fatalf("after removal got calls %d, sites %v, focus %q", calls, m.overview.Sites(), m.focus)
			}
			if tc.err != nil && !slices.ContainsFunc(m.notification.items, func(item Notification) bool {
				return item.Kind == "warning" && item.Message == m.localizeError(tc.err)
			}) {
				t.Fatalf("missing removal error in %+v", m.notification.items)
			}
		})
	}
}
