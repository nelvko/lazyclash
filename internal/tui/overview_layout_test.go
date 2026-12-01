package tui

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/configuration"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/service"
)

func TestOverviewPairedLayoutAlignsBothEdgesAndKeepsActionOwnership(t *testing.T) {
	snapshot := app.Snapshot{
		Installed: true, ConfigReady: true, HasRun: true, MixedPort: 7890,
		Version: "v1.19.33", RunningVersion: "v1.19.33",
		Service:      service.Status{Active: true, State: "active", PID: 456},
		Mode:         app.ModeStatus{Desired: "rule", Actual: "rule", Running: true},
		Groups:       []mihomo.Group{{Name: "PROXY", Type: "Selector", Now: "DIRECT"}},
		Capabilities: app.Capabilities{Scope: "system", Runtime: app.Capability{Supported: true}, TUN: app.Capability{Supported: true}},
	}
	commonOwners := map[string]string{
		"core.manage": "dashboard.control.core", "core.toggle": "dashboard.control.core",
		"mode.rule": "dashboard.control.routingMode", "mode.global": "dashboard.control.routingMode", "mode.direct": "dashboard.control.routingMode", "card.proxies": "dashboard.control.routingMode",
		"card.profiles": "dashboard.profile.title", "tun.toggle": "dashboard.overview.network", "network.configure": "dashboard.overview.network",
		"ip.refresh":  "dashboard.overview.ipInfo",
		"website.all": "dashboard.website.title", "website.add": "dashboard.website.title",
	}
	renders := map[string]func(dashboardOptions, int) dashboardBlock{
		"dashboard.control.core": overviewCoreCard, "dashboard.traffic.title": overviewTrafficCard,
		"dashboard.control.routingMode": overviewModeCard, "dashboard.profile.title": overviewProfileCard,
		"dashboard.overview.network": overviewNetworkCard, "dashboard.website.title": overviewWebsiteCard,
		"dashboard.overview.ipInfo": overviewIPCard,
	}
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{16, 40, 72, 89, 90, 91, 112, 180} {
			for _, height := range []int{19, 20, 45} {
				t.Run(fmt.Sprintf("%s/%dx%d", language, width, height), func(t *testing.T) {
					o := dashboardOptions{websites: app.DefaultWebsites(), Locale: i18n.New(language), Snapshot: snapshot, Runtime: liveRuntime(), RuntimeReceived: true, Height: height}
					body := overviewLayout(o, width)
					assertCanvas(t, strings.Join(body.lines, "\n"), width, len(body.lines))
					assertRegions(t, body.targets, width, len(body.lines))
					assertRegions(t, body.cards, width, len(body.lines))
					cards := make(map[string]hitRegion)
					for index, card := range body.cards {
						if _, found := cards[card.ID]; found {
							t.Fatalf("duplicate card %s", card.ID)
						}
						cards[card.ID] = card
						render := renders[strings.TrimPrefix(card.ID, "overview.card.")]
						fixedHeight := width >= 90 && index >= 2 && index <= 5
						if render == nil || !fixedHeight && card.H < len(render(o, card.W).lines) {
							t.Fatalf("card %s clipped its required contents", card.ID)
						}
						for _, other := range body.cards[index+1:] {
							if regionsOverlap(card, other) {
								t.Fatalf("card frames overlap: %+v / %+v", card, other)
							}
						}
						for row := 0; row < card.H; row++ {
							cells := ansi.Strip(ansi.Cut(body.lines[card.Y+row], card.X, card.X+card.W))
							if !strings.HasPrefix(cells, " ") || !strings.HasSuffix(cells, " ") || (row == 0 || row == card.H-1) && strings.TrimSpace(cells) != "" {
								t.Fatalf("normal card perimeter is not blank: %+v row %d / %q", card, row, cells)
							}
						}
					}
					if len(cards) != 7 {
						t.Fatalf("got %d cards, want seven", len(cards))
					}
					if width >= 90 {
						y := 0
						for first := 0; first < 6; first += 2 {
							left, right := body.cards[first], body.cards[first+1]
							options := o
							if first == 2 || first == 4 {
								options.overviewCardHeight = overviewSummaryHeight
							}
							wantHeight := max(len(renders[strings.TrimPrefix(left.ID, "overview.card.")](options, left.W).lines),
								len(renders[strings.TrimPrefix(right.ID, "overview.card.")](options, right.W).lines))
							if left.X != 0 || right.X != left.W+2 || width-left.W-right.W-2 != width%2 || left.W != right.W || left.H != right.H || left.H != wantHeight || left.Y != y || right.Y != y {
								t.Fatalf("paired cards lost equal dimensions or aligned edges: %+v / %+v at y=%d", left, right, y)
							}
							if y > 0 && body.lines[y-1] != "" {
								t.Fatal("paired cards lost their full-width page gutter")
							}
							y += max(left.H, right.H) + 1
						}
						traffic := cards["overview.card.dashboard.traffic.title"]
						if traffic.X != 0 || traffic.W != width || traffic.Y != y || traffic.Y+traffic.H != len(body.lines) {
							t.Fatalf("full-width traffic card lost its row: %+v at y=%d", traffic, y)
						}
					} else {
						y := 0
						for _, card := range body.cards {
							if card.X != 0 || card.W != width || card.Y != y {
								t.Fatalf("compact layout lost content order or natural spacing: %+v at y=%d", card, y)
							}
							if y > 0 && body.lines[y-1] != "" {
								t.Fatal("stacked cards lost their page gutter")
							}
							y += card.H + 1
						}
					}
					owners := maps.Clone(commonOwners)
					capacity := websiteCapacity(overviewInnerWidth(cards["overview.card.dashboard.website.title"].W))
					for _, site := range o.websites[:min(capacity, len(o.websites))] {
						owners[overviewWebsiteDragID(site)] = "dashboard.website.title"
						owners[websiteActionID(site)] = "dashboard.website.title"
					}
					if capacity < len(o.websites) {
						owners["website.viewAll"] = "dashboard.website.title"
					}
					for id, owner := range owners {
						found := false
						for _, target := range body.targets {
							if target.ID != id {
								continue
							}
							found = true
							card := cards["overview.card."+owner]
							if clipped, ok := clipRegion(target, card.X, card.Y, card.W, card.H); !ok || clipped != target {
								t.Fatalf("action %s left its semantic card: %+v / %+v", id, target, card)
							}
							if strings.TrimSpace(ansi.Strip(ansi.Cut(body.lines[target.Y], target.X, target.X+target.W))) == "" {
								t.Fatalf("action %s has no rendered label", id)
							}
						}
						if !found {
							t.Fatalf("missing action %s", id)
						}
					}
				})
			}
		}
	}
}

func TestOverviewMiddleRowsMatchTheirTallerCard(t *testing.T) {
	base := dashboardOptions{Locale: i18n.New(i18n.Chinese), websites: app.DefaultWebsites(), Snapshot: app.Snapshot{
		Installed: true, MixedPort: 7890, Service: service.Status{Active: true, State: "active"},
		Mode: app.ModeStatus{Desired: "rule", Actual: "rule"},
	}}
	base.Snapshot.TerminalProxy.State = "on"
	shortIP := app.IPInfo{IP: "192.0.2.1", Country: "Japan", City: "Tokyo", ISP: "Example", ASN: "AS64500"}
	checkRows := func(t *testing.T, o dashboardOptions, width int) dashboardBlock {
		t.Helper()
		layout := overviewLayout(o, width)
		if len(layout.cards) != 7 {
			t.Fatalf("got %d overview cards", len(layout.cards))
		}
		for _, i := range []int{2, 4} {
			left, right := layout.cards[i], layout.cards[i+1]
			if left.H != right.H || left.Y != right.Y || left.H > overviewSummaryHeight {
				t.Errorf("width %d: uneven or oversized row: %+v, %+v", width, left, right)
			}
		}
		return layout
	}
	for _, width := range []int{90, 135, 180} {
		o := base
		checkRows(t, o, width)
		o.ipInfo.info = shortIP
		layout := checkRows(t, o, width)
		if hasAction(layout.targets, "route.page") || hasAction(layout.targets, "ip.page") {
			t.Fatal("short routing and IP details should fit on one page")
		}
	}
	t.Run("network activation below stacked switches", func(t *testing.T) {
		o := base
		o.Snapshot.Capabilities.TUN.Supported = true
		o.Snapshot.Capabilities.SystemProxy.Supported = true
		o.Snapshot.TerminalProxy.State = "pending"
		o.Snapshot.TerminalProxy.Pending = true
		o.Snapshot.TerminalProxy.ActivationCommand = "source shell-hook"
		layout := checkRows(t, o, 90)
		card := layout.cards[2]
		activation := findTarget(t, Model{targets: layout.targets}, "terminal.activation")
		label := o.Locale.T("dashboard.network.activationCommand")
		if activation.Y <= card.Y || activation.Y >= card.Y+card.H-1 ||
			!strings.Contains(ansi.Strip(ansi.Cut(layout.lines[activation.Y], activation.X, activation.X+activation.W)), label) {
			t.Fatalf("activation command left its visible target: %+v", activation)
		}
	})
	t.Run("long route and IP details keep endpoints in the grid", func(t *testing.T) {
		for _, lang := range []string{i18n.Chinese, i18n.English} {
			o := base
			o.Locale = i18n.New(lang)
			for i := range 8 {
				o.Snapshot.Groups = append(o.Snapshot.Groups, mihomo.Group{
					Name: fmt.Sprintf("Selected group %02d", i), Now: fmt.Sprintf("Selected group %02d", i+1), Type: "Selector",
				})
			}
			o.Snapshot.Mode.Desired = "direct"
			o.ipInfo.info = app.IPInfo{IP: "2001:db8:1020:3040:5060:7080:90ab:cdef",
				Country: "United Kingdom", Region: "Northern Ireland", City: "Belfast",
				ISP: strings.Repeat("Example Network ", 5), ASN: "AS64500"}
			layout := checkRows(t, o, 90)
			if !hasAction(layout.targets, overviewRouteGroupTarget) {
				t.Fatal("long content hid the route group selector")
			}
			for _, action := range layout.targets {
				if strings.HasSuffix(action.ID, ".page") {
					t.Fatalf("unexpected paging control %q", action.ID)
				}
			}
			single := overviewLayout(o, 89)
			if single.cards[3].H <= 9 || single.cards[5].H <= 9 {
				t.Fatal("single-column route and IP details should retain their natural height")
			}
		}
	})
	t.Run("single column uses content height", func(t *testing.T) {
		o := base
		layout := overviewLayout(o, 89)
		if network, sites, ip := layout.cards[2].H, layout.cards[4].H, layout.cards[5].H; network != 5 || sites != 6 || ip != 5 {
			t.Fatalf("single-column heights: network %d, websites %d, waiting IP %d", network, sites, ip)
		}
		for len(o.websites) <= websiteCapacity(overviewInnerWidth(89)) {
			i := len(o.websites)
			o.websites = append(o.websites, app.Website{Name: fmt.Sprintf("Site %d", i), URL: fmt.Sprintf("https://example.test/%d", i)})
		}
		layout = overviewLayout(o, 89)
		if layout.cards[4].H != 9 || !hasAction(layout.targets, "website.viewAll") || hasAction(layout.targets, websiteActionID(o.websites[len(o.websites)-1])) {
			t.Fatal("single-column overflow failed to show a two-row preview with View all")
		}
	})
}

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
		for _, card := range overviewCardRegionsFromModel(m) {
			if card.ID == "overview.card.dashboard.overview.ipInfo" {
				y := g.y + card.Y - m.scroll - 1
				for x := g.x; x < g.x+g.width; x++ {
					expectThemeColor(t, "route/IP row gap", screen.CellAt(x, y).Style.Bg, bg)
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
			baseline := overviewLayout(o, dashboardBodyWidth(o))
			assertOverviewCardPerimeters(t, m, "")
			if size.scroll > 0 && m.scroll != size.scroll {
				t.Fatal("fixture did not leave the core card partially scrolled")
			}
			assertGeometry := func() {
				t.Helper()
				o := m.navigationOptions()
				current := overviewLayout(o, dashboardBodyWidth(o))
				if !slices.Equal(baseline.cards, current.cards) || !slices.Equal(baseline.targets, current.targets) {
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
	for _, card := range overviewCardRegionsFromModel(m) {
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

func TestOverviewAlignedVersionsAndModesCollapseOnlyConfirmedState(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		t.Run(language, func(t *testing.T) {
			locale := i18n.New(language)
			o := dashboardOptions{Locale: locale, Snapshot: app.Snapshot{
				Installed: true, Version: "v1.19.33", RunningVersion: "v1.19.33",
				Service: service.Status{Active: true, State: "active", PID: 456},
				Desired: app.DesiredState{Known: true, Running: true},
				Mode:    app.ModeStatus{Desired: "rule", Actual: "rule", Running: true},
			}}
			core := func() string { return ansi.Strip(strings.Join(overviewCoreCard(o, 100).lines, "\n")) }
			if value := core(); strings.Contains(value, "v1.19.33") || strings.Contains(value, "456") || strings.Contains(value, locale.T("dashboard.kernel.desired", locale.T("dashboard.status.running"))) {
				t.Fatalf("normal core card retained diagnostic fields: %s", value)
			}
			o.Snapshot.Version = "v1.20.0"
			if value := core(); !strings.Contains(value, locale.T("dashboard.kernel.installed", "v1.20.0")) || !strings.Contains(value, locale.T("dashboard.kernel.running", "v1.19.33")) || !strings.Contains(value, locale.T("dashboard.core.restartVersion")) {
				t.Fatalf("version mismatch lost explicit installed/running distinction: %s", value)
			}
			mode := func() string { return ansi.Strip(strings.Join(overviewModeCard(o, 100).lines, "\n")) }
			rule := locale.T("dashboard.mode.rule")
			if value := mode(); !strings.Contains(value, rule) || strings.Contains(value, locale.T("dashboard.control.savedMode", rule)) || strings.Contains(value, locale.T("dashboard.control.runningMode", rule)) {
				t.Fatalf("confirmed aligned mode retained duplicate state lines: %s", value)
			}
			o.Snapshot.Mode.Actual = "global"
			if value := mode(); !strings.Contains(value, locale.T("dashboard.control.savedMode", rule)) || !strings.Contains(value, locale.T("dashboard.control.runningMode", locale.T("dashboard.mode.global"))) || !strings.Contains(value, locale.T("diagnostic.snapshot.modeDrift")) {
				t.Fatalf("mode mismatch lost explicit saved/running distinction: %s", value)
			}
			o.Snapshot.Mode.Actual = ""
			if value := mode(); !strings.Contains(value, locale.T("dashboard.control.runningMode", locale.T("dashboard.status.unknown"))) {
				t.Fatalf("unobserved mode appeared aligned: %s", value)
			}
			for _, unknown := range []string{"", "unrecognized"} {
				o.Snapshot.Mode.Desired, o.Snapshot.Mode.Actual = unknown, unknown
				if value := mode(); !strings.Contains(value, locale.T("dashboard.control.runningMode", locale.T("dashboard.status.unknown"))) {
					t.Fatalf("matching unknown modes appeared confirmed: %s", value)
				}
			}
		})
	}
}

func TestOverviewSubscriptionShowsAppliedCardMetadata(t *testing.T) {
	for _, lang := range []struct{ id, title string }{{i18n.English, "Current Subscription"}, {i18n.Chinese, "当前订阅"}} {
		t.Run(lang.id, func(t *testing.T) {
			m := profilesPreview(false)
			m.locale = i18n.New(lang.id)
			m.snapshot.Applied, m.snapshot.ProfilePending = "Travel", false
			info := &m.snapshot.ProfileDetails[3]
			info.Kind, info.Origin, info.Description = "remote", "travel.example", "Business trips"
			now := time.Now()
			info.UpdatedAt = now.Add(-40 * 24 * time.Hour)
			expiry := now.AddDate(0, 1, 0)
			info.Quota = &configuration.SubscriptionQuota{TotalBytes: 100, UsedBytes: 25, ExpiresAt: expiry.Unix()}
			for _, width := range []int{25, 56} {
				block := overviewProfileCard(m.navigationOptions(), width)
				card := ansi.Strip(strings.Join(block.lines, "\n"))
				profile := ansi.Strip(strings.Join(m.profileCard(2, width).lines, "\n"))
				want := []string{info.Name, m.tr("profiles.updated_days", 40), "75 B / 100 B", "━", "─"}
				if width == 56 && (!strings.Contains(profile, info.Description) || !strings.Contains(profile, expiry.Format(time.DateOnly))) {
					t.Errorf("subscription detail card missing source or expiry:\n%s", profile)
				}
				if strings.Contains(card, info.Description) || strings.Contains(card, expiry.Format(time.DateOnly)) {
					t.Errorf("overview unexpectedly displayed source description or future expiry:\n%s", card)
				}
				if width == 56 {
					nameRow := ""
					for _, row := range block.lines {
						if strings.Contains(ansi.Strip(row), info.Name) {
							nameRow = ansi.Strip(row)
							break
						}
					}
					if !strings.Contains(nameRow, m.tr("dashboard.profile.updatedAgo", m.tr("profiles.updated_days", 40))) ||
						!strings.Contains(card, m.tr("dashboard.profile.remaining", "75 B / 100 B")) {
						t.Errorf("missing summary labels or misplaced update age:\n%s", card)
					}
				}
				for _, field := range want {
					if !strings.Contains(card, field) || !strings.Contains(profile, field) {
						t.Errorf("width %d: missing shared field %q:\noverview:\n%s\nprofiles:\n%s", width, field, card, profile)
					}
				}
				if !strings.Contains(card, lang.title) || len(block.targets) != 1 || block.targets[0].ID != "card.profiles" {
					t.Errorf("width %d: incorrect overview heading or navigation: %s\n%+v", width, card, block.targets)
				}
				for _, hidden := range []string{info.Origin, "Everyday", "⋯", "↻", "▌"} {
					if strings.Contains(card, hidden) {
						t.Errorf("width %d: overview unexpectedly shows %q:\n%s", width, hidden, card)
					}
				}
				for _, row := range block.lines {
					if ansi.StringWidth(row) != width {
						t.Errorf("row does not fit width %d: %q", width, row)
					}
				}
			}

			card := func() string {
				return ansi.Strip(strings.Join(overviewProfileCard(m.navigationOptions(), 56).lines, "\n"))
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
			if view := card(); !strings.Contains(view, m.tr("profiles.none_selected")) || strings.Contains(view, info.Name) {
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
				view := ansi.Strip(strings.Join(overviewProfileCard(m.navigationOptions(), 56).lines, "\n"))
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

func TestOverviewNetworkMovesAddressesToDetailsAndKeepsControllerMetadataSafe(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		t.Run(language, func(t *testing.T) {
			locale := i18n.New(language)
			o := dashboardOptions{Locale: locale, Snapshot: app.Snapshot{
				Installed: true, MixedPort: 17890, Controller: "http://private-user:private-password@127.0.0.1:19090/private-path?token=private-token#private-fragment",
			}}
			card := func() string { return ansi.Strip(strings.Join(overviewNetworkCard(o, 100).lines, "\n")) }
			o.Snapshot.TerminalProxy.State = "off"
			if value := card(); strings.Contains(value, "127.0.0.1:") || !hasAction(overviewNetworkCard(o, 100).targets, "network.configure") {
				t.Fatalf("network overview retained detail addresses or lost its settings entry: %s", value)
			}
			for _, secret := range []string{"private-user", "private-password", "private-path", "private-token", "private-fragment"} {
				if strings.Contains(card(), secret) {
					t.Fatalf("controller metadata leaked %s", secret)
				}
			}
			for _, invalid := range []int{0, -1, 65536} {
				o.Snapshot.MixedPort = invalid
				if value := card(); strings.Contains(value, "127.0.0.1:") {
					t.Fatalf("network summary exposed a default, stale or detail-only address: %s", value)
				}
			}
			o.Snapshot.Installed, o.Snapshot.MixedPort = false, 17890
			if value := card(); strings.Contains(value, "127.0.0.1:") || len(overviewNetworkCard(o, 100).targets) != 0 {
				t.Fatal("uninstalled network card exposed stale addresses or actions")
			}
		})
	}
	for _, sample := range []struct{ input, want string }{
		{"127.0.0.1:19090", "127.0.0.1:19090"},
		{"http://user:password@[::1]:19090/path?token=secret", "[::1]:19090"},
		{"127.0.0.1:not-a-port", "--"}, {"127.0.0.1:0", "--"}, {"127.0.0.1:65536", "--"}, {"", "--"},
	} {
		if got := overviewControllerAddress(sample.input); got != sample.want {
			t.Fatalf("controller display %q: got %q, want %q", sample.input, got, sample.want)
		}
	}
}

func TestOverviewNetworkSummarizesHostTUNWithOneStatus(t *testing.T) {
	on, off := true, false
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, tc := range []struct {
			name, service, label, indicator string
			policy                          bool
			actual                          *bool
			apiError, serviceError, pending bool
		}{
			{name: "confirmed on", service: "active", label: "dashboard.network.on", indicator: "●", policy: true, actual: &on},
			{name: "confirmed off", service: "active", label: "dashboard.network.off", indicator: "○", actual: &off},
			{name: "enable not applied", service: "active", label: "tun.notApplied", indicator: "●", policy: true, actual: &off},
			{name: "disable not applied", service: "active", label: "tun.notApplied", indicator: "○", actual: &on},
			{name: "no observation", service: "active", label: "dashboard.status.unknown", policy: true},
			{name: "API error", service: "active", label: "dashboard.status.unknown", policy: true, actual: &on, apiError: true},
			{name: "service error", service: "active", label: "dashboard.status.unknown", policy: true, actual: &on, serviceError: true},
			{name: "start will enable", service: "inactive", label: "tun.onNextStart", indicator: "●", policy: true},
			{name: "stopped and off", service: "inactive", label: "dashboard.network.off", indicator: "○"},
			{name: "applying with drift", service: "active", label: "tun.applying", indicator: "◌", policy: true, actual: &off, pending: true},
			{name: "applying without observation", service: "active", label: "tun.applying", indicator: "◌", policy: true, pending: true},
		} {
			t.Run(language+"/"+tc.name, func(t *testing.T) {
				o := dashboardOptions{Locale: i18n.New(language), Snapshot: hostTUNBackend().snapshot}
				o.Snapshot.Service = service.Status{Active: tc.service == "active", State: tc.service}
				o.Snapshot.TUN, o.Snapshot.TUNActual = tc.policy, tc.actual
				if tc.apiError {
					o.Snapshot.APIError = "Controller unavailable"
				}
				if tc.serviceError {
					o.Snapshot.ServiceError = "Manager unavailable"
				}
				if tc.pending {
					o.PendingOperation = "tun"
				}

				card := overviewNetworkCard(o, 100)
				var rows []string
				for _, line := range card.lines {
					if text := strings.TrimSpace(ansi.Strip(line)); text != "" {
						rows = append(rows, text)
					}
				}
				label := o.Locale.T(tc.label)
				if len(rows) != 2 || !strings.HasPrefix(rows[1], o.Locale.T("dashboard.network.tun")) ||
					!strings.HasSuffix(rows[1], label) || tc.indicator != "" && !strings.HasSuffix(rows[1], tc.indicator+" "+label) {
					t.Fatalf("want one TUN status %q and indicator %q, got %q", label, tc.indicator, rows)
				}

				// A mismatch can occur in either direction. Toggling reverses the saved
				// host policy, including when runtime and saved values disagree.
				if tc.indicator == "○" || tc.indicator == "●" {
					control, _ := o.overviewSwitch("tun.toggle")
					intent, ok := control.Intent()
					if !ok || intent == tc.policy || !hasAction(card.targets, "tun.toggle") {
						t.Fatalf("cannot reverse saved TUN policy %t through its switch", tc.policy)
					}
				}
			})
		}
	}
}

func TestOverviewModeUsesActualModeAndDoesNotExposeStaleNodeSelection(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, state := range []struct {
			name, desired, actual, serviceError, apiError, modeError, want string
			missingGlobal, unsupported, stopped, unreadable                bool
		}{
			{name: "rule", desired: "rule", actual: "rule", want: "proxy-node"},
			{name: "global ignores stale group selection", desired: "global", actual: "global", want: "global-node"},
			{name: "saved direct does not hide actual rule", desired: "direct", actual: "rule", want: "proxy-node"},
			{name: "actual direct hides old node", desired: "rule", actual: "direct"},
			{name: "missing global does not use rule proxy", desired: "global", actual: "global", missingGlobal: true},
			{name: "unknown mode", desired: "rule"},
			{name: "service unavailable", desired: "rule", actual: "rule", serviceError: "fixture service unavailable"},
			{name: "API unavailable", desired: "rule", actual: "rule", apiError: "fixture API unavailable"},
			{name: "mode unavailable", desired: "rule", actual: "rule", modeError: "fixture mode unavailable"},
			{name: "stopped service with stale groups", desired: "rule", actual: "rule", stopped: true},
			{name: "unreadable snapshot with stale groups", desired: "rule", actual: "rule", unreadable: true},
			{name: "readable mode with unavailable runtime controls", desired: "rule", actual: "rule", unsupported: true, want: "proxy-node"},
		} {
			t.Run(language+"/"+state.name, func(t *testing.T) {
				o := dashboardOptions{Locale: i18n.New(language), SelectedGroup: "PROXY", StateUnavailable: state.unreadable, Snapshot: app.Snapshot{
					Installed: true, Service: service.Status{Active: !state.stopped},
					Mode:         app.ModeStatus{Desired: state.desired, Actual: state.actual, Running: true, Error: state.modeError},
					ServiceError: state.serviceError, APIError: state.apiError,
					Groups:       []mihomo.Group{{Name: "PROXY", Type: "Selector", Now: "proxy-node"}, {Name: "GLOBAL", Type: "Selector", Now: "global-node"}},
					Capabilities: app.Capabilities{Scope: "user", Runtime: app.Capability{Supported: !state.unsupported}},
				}}
				if state.missingGlobal {
					o.Snapshot.Groups = o.Snapshot.Groups[:1]
				}
				block := overviewModeCard(o, 72)
				plain := ansi.Strip(strings.Join(block.lines, "\n"))
				for _, node := range []string{"proxy-node", "global-node"} {
					if strings.Contains(plain, node) != (node == state.want) {
						t.Fatalf("mode card exposed or hid an unrelated node %q:\n%s", node, plain)
					}
				}
				if state.actual == "direct" && (!strings.Contains(plain, o.Locale.T("dashboard.overview.modeDirect")) || hasAction(block.targets, overviewRouteGroupTarget)) {
					t.Fatal("confirmed Direct should explain that traffic connects directly and hide group selection")
				}
				if (state.missingGlobal || state.unreadable) && !strings.Contains(plain, o.Locale.T("dashboard.overview.selectionUnavailable")) {
					t.Fatal("missing group selection should be reported as unavailable")
				}
				if state.unsupported && hasAction(block.targets, "mode.global") {
					t.Fatal("control availability was confused with a valid observed mode")
				}
			})
		}
	}
}
