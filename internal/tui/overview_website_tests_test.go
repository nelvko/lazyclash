package tui

import (
	"context"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/netprobe"
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	overview "github.com/nelvko/lazyclash/internal/tui/pages/overview"
)

func TestOverviewWebsiteSpinnerPausesOffPageAndStopsAtResult(t *testing.T) {
	fixture := newOverviewPTYBackend("running")
	backend := &fakeBackend{snapshot: fixture.snapshot, testWebsite: func(context.Context, preferences.Website) (netprobe.WebsiteResult, error) {
		return netprobe.WebsiteResult{StatusCode: 200, Duration: 73 * time.Millisecond}, nil
	}}
	m := newTestModel(t.Context(), backend, "en")
	m.busy = false
	m.adoptSnapshot(fixture.snapshot)
	m.width, m.height = 160, 48
	site := m.overview.Sites()[0]
	m.focus = overview.WebsiteActionID(site)
	m.layout()

	initialID := m.latencySpinner.ID()
	m, cmd := update(m, special(tea.KeyEnter))
	defer func() { m.overview.Stop() }()
	if cmd == nil || !m.latencyTestsVisible() || m.latencySpinner.ID() == initialID {
		t.Fatal("starting a website request did not start the visible spinner")
	}
	resultMsg := cmd()
	for {
		batch, ok := resultMsg.(tea.BatchMsg)
		if !ok {
			break
		}
		resultMsg = batch[0]()
	}
	probe, ok := resultMsg.(overview.WebsiteTestResult)
	if !ok {
		t.Fatalf("website test issued %T", resultMsg)
	}
	hit := findTarget(t, m, overview.WebsiteActionID(site))
	initialFrame := visibleLatencyLabel(t, m, hit.ID)
	m, cmd = update(m, m.latencySpinner.Tick())
	if cmd == nil || visibleLatencyLabel(t, m, hit.ID) == initialFrame || findTarget(t, m, hit.ID) != hit {
		t.Fatal("website spinner did not advance in its original cell")
	}

	pausedID := m.latencySpinner.ID()
	staleTick := m.latencySpinner.Tick()
	m, _ = update(m, key("2"))
	m, cmd = update(m, staleTick)
	if cmd != nil || m.latencyTestsVisible() || !m.overview.WebsiteTestsPending() {
		t.Fatal("leaving the overview should stop rendering ticks while the request continues")
	}
	m, _ = update(m, key("1"))
	if !m.latencyTestsVisible() || m.latencySpinner.ID() == pausedID {
		t.Fatal("returning to a pending website should resume the visible spinner")
	}
	frame := m.latencySpinner.View()
	m, _ = update(m, staleTick)
	if m.latencySpinner.View() != frame {
		t.Fatal("an old tick advanced the restarted website spinner")
	}

	m, _ = update(m, probe)
	result := findTarget(t, m, hit.ID)
	centerShift := (2*result.X + result.W) - (2*hit.X + hit.W)
	if m.latencyTestsVisible() || visibleLatencyLabel(t, m, hit.ID) != "73" || result.Y != hit.Y ||
		centerShift < -1 || centerShift > 1 {
		t.Fatal("website result did not replace the spinner at the site center")
	}
	m, cmd = update(m, m.latencySpinner.Tick())
	if cmd != nil || visibleLatencyLabel(t, m, hit.ID) != "73" {
		t.Fatal("spinner kept scheduling frames after the final result")
	}
}

func TestOverviewWebsiteBatchRevealsResults(t *testing.T) {
	for _, tc := range []struct {
		name          string
		width, height int
	}{{"header at bottom", 80, 24}, {"shorter than card", 40, 10}, {"already visible", 160, 48}} {
		t.Run(tc.name, func(t *testing.T) {
			backend := newOverviewPTYBackend("running")
			m := newTestModel(t.Context(), backend, "zh-Hans")
			m.busy = false
			m.adoptSnapshot(backend.snapshot)
			m.width, m.height, m.focus = tc.width, tc.height, "website.all"
			m.layout()
			var card layout.Region
			for _, region := range m.overviewCards() {
				if region.ID == "overview.card.dashboard.website.title" {
					card = region
				}
			}
			if card.H == 0 {
				t.Fatal("missing website card")
			}
			height := dashboardGeometry(m.dashboardOptions()).height
			// Put only the header's button at the bottom of the viewport.
			if tc.width < 160 {
				for _, target := range m.contentTargets() {
					if target.ID == "website.all" {
						m.scroll = target.Y - height + 1
					}
				}
			}
			before := m.scroll
			m, cmd := update(m, special(tea.KeyEnter))
			defer m.overview.Stop()
			if cmd == nil || !m.overview.WebsiteTestsPending() || m.focus != "website.all" {
				t.Fatalf("batch did not start with stable focus: %q", m.focus)
			}
			if m.tooltip.focused("website.all").ID != "" || m.tooltip.open != "" {
				t.Fatal("the running test-all action still offers its startup tooltip")
			}
			if m.scroll > card.Y || m.scroll+height < card.Y+min(card.H, height) {
				t.Fatalf("scroll %d, viewport height %d, card at %d with height %d", m.scroll, height, card.Y, card.H)
			}
			if tc.width == 160 && before != m.scroll {
				t.Fatalf("visible card moved scroll from %d to %d", before, m.scroll)
			}
		})
	}
}

func TestWebsiteListKeepsFocusedResultVisibleAcrossResize(t *testing.T) {
	m, _ := overviewWebsiteDragModel(t, 8)
	m.activate("website.viewAll")
	m.focusWebsiteAt(7)
	for _, size := range [][2]int{{40, 16}, {120, 32}, {160, 45}} {
		m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		if m.form != "website-list" || m.focus != overview.WebsiteActionID(m.overview.Sites()[7]) || !hasAction(m.targets, m.focus) {
			t.Fatalf("resize to %v lost visible result %q", size, m.focus)
		}
	}
	m.overview.SetSites(m.overview.Sites()[:2])
	m.websiteListAction("website.back")
	m.layout()
	if m.form != "" || m.focus != "website.add" || hasAction(m.contentTargets(), "website.viewAll") {
		t.Fatal("return left an unreachable overflow action")
	}
}
