package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestOverviewRouteAndIPFocusIndependently(t *testing.T) {
	m := themeSample("overview-running")
	m.width, m.height, m.snapshot.MixedPort = 160, 45, 7890
	for _, tc := range []struct{ card, action string }{
		{"overview.card.dashboard.control.routingMode", "card.proxies"},
		{"overview.card.dashboard.overview.ipInfo", "ip.refresh"},
	} {
		m.focus = tc.card
		m.revealContentFocus()
		m.layout()
		assertOverviewCardPerimeters(t, m, tc.card)
		g := dashboardGeometry(m.navigationOptions())
		screen := themeViewCells(m)
		for _, card := range m.overviewCards() {
			if card.ID == "overview.card.dashboard.overview.ipInfo" {
				y := g.y + card.Y - m.scroll - 1
				for x := g.x; x < g.x+g.width; x++ {
					expectThemeColor(t, "route/IP row gap", screen.CellAt(x, y).Style.Bg, theme.Background)
				}
			}
		}
		if !m.contentNavigationKey(special(tea.KeyEnter)) || m.focus != tc.action {
			t.Fatalf("entering %s focused %s, want %s", tc.card, m.focus, tc.action)
		}
	}
}

func TestOverviewOutlineFollowsCardFocusWithoutMovingContents(t *testing.T) {
	for _, size := range []struct{ width, height, scroll int }{{160, 45, 0}, {80, 24, 0}, {40, 16, 0}, {80, 12, 1}} {
		t.Run(fmt.Sprintf("%dx%d/scroll%d", size.width, size.height, size.scroll), func(t *testing.T) {
			m := themeSample("overview-running")
			m.width, m.height, m.scroll = size.width, size.height, size.scroll
			m.focus = "nav.overview"
			m.layout()
			o := m.navigationOptions()
			baseline := overviewFrame(o).Page(dashboardBodyWidth(o))
			assertOverviewCardPerimeters(t, m, "")
			if size.scroll > 0 && m.scroll != size.scroll {
				t.Fatal("fixture did not leave the core card partially scrolled")
			}
			assertGeometry := func() {
				t.Helper()
				o := m.navigationOptions()
				current := overviewFrame(o).Page(dashboardBodyWidth(o))
				if !slices.Equal(baseline.Cards, current.Cards) || !slices.Equal(baseline.Targets, current.Targets) {
					t.Fatal("card focus changed semantic card or action geometry")
				}
			}
			m.focus = "overview.card.dashboard.control.core"
			m.layout()
			assertOverviewCardPerimeters(t, m, m.focus)
			assertGeometry()
			m, _ = update(m, special(tea.KeyEnter))
			if m.focus != "core.manage" || m.wizard.open || m.busy {
				t.Fatal("entering the core controls did not safely focus Manage")
			}
			assertOverviewCardPerimeters(t, m, "")
			assertGeometry()
			m.returnToNavigation()
			m.layout()
			assertOverviewCardPerimeters(t, m, "")
			assertGeometry()
		})
	}
}

func assertOverviewCardPerimeters(t *testing.T, m Model, focused string) {
	t.Helper()
	g := dashboardGeometry(m.navigationOptions())
	rows := strings.Split(m.screen, "\n")
	checked := 0
	for _, card := range m.overviewCards() {
		for row := 0; row < card.H; row++ {
			y := g.y + card.Y + row - m.scroll
			if y < g.y || y >= g.y+g.height {
				continue
			}
			x := g.x + card.X
			check := func(x, width int, expected string) {
				t.Helper()
				actual := ansi.Strip(ansi.Cut(rows[y], x, x+width))
				if actual != expected {
					t.Fatalf("card %s perimeter (%d,%d): got %q, want %q", card.ID, x, y, actual, expected)
				}
				checked++
			}
			if row == 0 || row == card.H-1 {
				border := strings.Repeat(" ", card.W)
				if card.ID == focused {
					left, right := "┌", "┐"
					if row == card.H-1 {
						left, right = "└", "┘"
					}
					border = left + strings.Repeat("─", card.W-2) + right
				}
				check(x, card.W, border)
			} else {
				border := " "
				if card.ID == focused {
					border = "│"
				}
				check(x, 1, border)
				check(x+card.W-1, 1, border)
			}
		}
	}
	if checked == 0 {
		t.Fatal("fixture did not expose any card perimeter")
	}
}

func TestOverviewSubscriptionShowsAppliedCardMetadata(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		t.Run(language, func(t *testing.T) {
			m := profilesPreview(false)
			m.locale = i18n.New(language)
			m.snapshot.Applied, m.snapshot.ProfilePending = "Travel", false
			info := &m.snapshot.ProfileDetails[3]
			info.Kind, info.Origin, info.Description = "remote", "travel.example", "Business trips"
			now := time.Now()
			info.UpdatedAt = now.Add(-40 * 24 * time.Hour)
			expiry := now.AddDate(0, 1, 0)
			info.Quota = &profile.Quota{TotalBytes: 100, UsedBytes: 25, ExpiresAt: expiry.Unix()}
			for _, width := range []int{25, 56} {
				block := overviewFrame(m.navigationOptions()).Card("overview.card.dashboard.profile.title", width)
				card := ansi.Strip(strings.Join(block.Lines, "\n"))
				profile := ansi.Strip(strings.Join(m.profileView().Card(2, width).Lines, "\n"))
				want := []string{info.Name, m.tr("profiles.updated_days", 40), "25 B / 100 B", "━", "─"}
				if width == 56 {
					want = append(want, info.Description, expiry.Format(time.DateOnly))
				} else if strings.Contains(card, expiry.Format(time.DateOnly)) {
					t.Errorf("width %d: date displaced the usage and quota:\n%s", width, card)
				}
				for _, field := range want {
					if !strings.Contains(card, field) || !strings.Contains(profile, field) {
						t.Errorf("width %d: missing shared field %q:\noverview:\n%s\nprofiles:\n%s", width, field, card, profile)
					}
				}
				if !strings.HasPrefix(ansi.Strip(block.Lines[1]), "  "+info.Name) || strings.Count(card, info.Name) != 1 || len(block.Targets) != 1 || block.Targets[0].ID != "card.profiles" {
					t.Errorf("width %d: incorrect overview heading or navigation: %s\n%+v", width, card, block.Targets)
				}
				for _, hidden := range []string{info.Origin, "Everyday", "⋯", "↻", "▌"} {
					if strings.Contains(card, hidden) {
						t.Errorf("width %d: overview unexpectedly shows %q:\n%s", width, hidden, card)
					}
				}
				for _, row := range block.Lines {
					if ansi.StringWidth(row) != width {
						t.Errorf("row does not fit width %d: %q", width, row)
					}
				}
			}

			card := func() string {
				return ansi.Strip(strings.Join(overviewFrame(m.navigationOptions()).Card("overview.card.dashboard.profile.title", 56).Lines, "\n"))
			}
			info.Quota.ExpiresAt = now.Add(-time.Hour).Unix()
			if view := card(); !strings.Contains(view, m.tr("profiles.expired")) {
				t.Errorf("past expiry missing: %s", view)
			}
			info.Quota, info.Description = nil, ""
			for _, source := range []struct{ kind, origin, want string }{
				{"remote", "travel.example", "travel.example"},
				{"local", "/private/profile-source.yaml", m.tr("profiles.create_local")},
			} {
				info.Kind, info.Origin = source.kind, source.origin
				view := card()
				if !strings.Contains(view, source.want) || strings.Contains(view, "/private/") || strings.Contains(view, "━") || strings.Contains(view, " B / ") {
					t.Errorf("%s has incorrect source or allowance: %s", source.kind, view)
				}
			}
			m.snapshot.Applied = ""
			if view := card(); !strings.Contains(view, m.tr("dashboard.profile.unselected")) || !strings.Contains(view, m.tr("dashboard.profile.choose")) || strings.Contains(view, info.Name) {
				t.Errorf("empty selection displayed a saved subscription: %s", view)
			}
		})
	}
}

func TestOverviewSubscriptionShowsApplicationState(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		t.Run(language, func(t *testing.T) {
			m := profilesPreview(false)
			m.locale = i18n.New(language)
			info := &m.snapshot.ProfileDetails[1]
			check := func(key string) {
				t.Helper()
				view := ansi.Strip(strings.Join(overviewFrame(m.navigationOptions()).Card("overview.card.dashboard.profile.title", 56).Lines, "\n"))
				if !strings.Contains(view, m.tr(key)) {
					t.Errorf("missing status %q: %s", m.tr(key), view)
				}
			}
			for _, fromSnapshot := range []bool{true, false} {
				m.snapshot.ProfilePending, info.Pending = fromSnapshot, !fromSnapshot
				check("profiles.refresh_failed")
			}
			m.snapshot.ProfilePending, info.Pending, info.Validated = false, false, false
			check("profiles.validation_pending")
			info.Validated, m.snapshot.ServiceError = true, "unavailable"
			check("profiles.selected_unavailable")
			m.snapshot.ServiceError, m.snapshot.ConfigReady = "", false
			check("dashboard.profile.notApplied")
		})
	}
}
