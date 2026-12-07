package tui

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/netprobe"
	"github.com/nelvko/lazyclash/internal/preferences"
)

func overviewWebsiteDragModel(t *testing.T, count int) (Model, *fakeBackend) {
	t.Helper()
	sites := preferences.DefaultWebsites()
	if count < len(sites) {
		sites = sites[:count]
	}
	for i := len(sites); i < count; i++ {
		sites = append(sites, preferences.Website{Name: fmt.Sprintf("Site %d", i), URL: fmt.Sprintf("https://%d.example/", i)})
	}
	b := &fakeBackend{prefs: preferences.Values{Websites: sites}, snapshot: newOverviewPTYBackend("running").snapshot}
	m := New(t.Context(), b, "en")
	m.busy = false
	m.adoptSnapshot(b.snapshot)
	m.width, m.height, m.focus = 160, 48, "website.all"
	m.layout()
	return m, b
}

func TestOverviewWebsiteSingleNameFocusesStoppedSite(t *testing.T) {
	m, _ := overviewWebsiteDragModel(t, 1)
	m.snapshot.Service.Active, m.snapshot.Service.State = false, "inactive"
	m.layout()
	site := m.overview.websites[0]
	name := websitePointer(t, m, overviewWebsiteDragID(site))
	m, _ = update(m, tea.MouseClickMsg(name))
	m, _ = update(m, tea.MouseReleaseMsg(name))
	if m.focus != websiteActionID(site) || m.overview.websiteDrag.active() || m.busy || len(m.overview.websiteTests.running) != 0 {
		t.Fatal("a single stopped website should receive management focus without starting a drag or probe")
	}
}

func websitePointer(t *testing.T, m Model, id string) tea.Mouse {
	t.Helper()
	hit := findTarget(t, m, id)
	return tea.Mouse{X: hit.X + hit.W/2, Y: hit.Y, Button: tea.MouseLeft}
}

func websiteArrowPointer(t *testing.T, m Model, site preferences.Website, arrow string) tea.Mouse {
	t.Helper()
	hit := findTarget(t, m, overviewWebsiteDropPrefix+site.URL)
	lines := strings.Split(m.screen, "\n")
	for y := hit.Y; y < hit.Y+hit.H; y++ {
		face := ansi.Strip(ansi.Cut(lines[y], hit.X, hit.X+hit.W))
		if prefix, _, ok := strings.Cut(face, arrow); ok {
			return tea.Mouse{X: hit.X + ansi.StringWidth(prefix), Y: y, Button: tea.MouseLeft}
		}
	}
	t.Fatalf("%s is missing from the drop target for %s", arrow, site.Name)
	return tea.Mouse{}
}

func TestOverviewWebsiteHoverGripAcceptsImmediateDrag(t *testing.T) {
	m, _ := overviewWebsiteDragModel(t, 3)
	site := m.overview.websites[0]
	nameID := overviewWebsiteDragID(site)
	name := findTarget(t, m, nameID)
	text := tea.Mouse{X: name.X, Y: name.Y, Button: tea.MouseLeft}
	grip := tea.Mouse{X: name.X - 2, Y: name.Y, Button: tea.MouseLeft}
	hover := func(p tea.Mouse) {
		m, _ = update(m, tea.MouseMotionMsg{X: p.X, Y: p.Y})
	}
	hasGrip := func() bool { return strings.Contains(ansi.Strip(m.screen), "⠿") }

	hover(text)
	if m.hover != nameID || !hasGrip() {
		t.Fatal("hovering the name should immediately reveal its grip")
	}
	for _, start := range []tea.Mouse{text, grip} {
		hover(start)
		if m.hover != nameID || !hasGrip() {
			t.Fatal("moving between the name and its grip cleared the hover")
		}
		var cmd tea.Cmd
		m, cmd = update(m, tea.MouseClickMsg(start))
		if cmd != nil || m.overview.websiteDrag.source != site || !hasGrip() {
			t.Fatal("pressing the name or grip should immediately begin the same drag")
		}
		m, _ = update(m, tea.MouseReleaseMsg(start))
		if m.overview.websiteDrag.active() || m.busy || m.hover != nameID || !hasGrip() || len(m.overview.websiteTests.running) > 0 {
			t.Fatal("a stationary release must preserve hover without sorting or testing")
		}
	}
	result := websitePointer(t, m, websiteActionID(site))
	hover(result)
	if m.hover != websiteActionID(site) || hasGrip() {
		t.Fatal("hovering the result should hide the grip")
	}
	hover(text)
	m, _ = update(m, tea.MouseClickMsg(grip))
	m, _ = update(m, tea.MouseReleaseMsg(result))
	if m.hover != websiteActionID(site) || hasGrip() || len(m.overview.websiteTests.running) > 0 {
		t.Fatal("releasing on the same site's result should hover it without testing")
	}
	hover(text)
	m, _ = update(m, tea.MouseClickMsg(grip))
	m, _ = update(m, tea.MouseMotionMsg(websitePointer(t, m, overviewWebsiteDragID(m.overview.websites[1]))))
	if m.overview.websiteDrag.source != site || m.overview.websiteDrag.direction != "→" || len(m.overview.websiteTests.running) > 0 {
		t.Fatal("the grip failed to drag immediately onto a neighboring site")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.overview.websiteDrag.active() || hasGrip() {
		t.Fatal("cancelling over another site left the source grip visible")
	}
	hover(text)
	m, _ = update(m, tea.MouseClickMsg(grip))
	hover(tea.Mouse{})
	if m.overview.websiteDrag.active() || hasGrip() {
		t.Fatal("a missing mouse release left a grip painted after moving away")
	}
	for _, msg := range []tea.Msg{tea.BlurMsg{}, tea.WindowSizeMsg{Width: m.width - 1, Height: m.height}} {
		hover(websitePointer(t, m, nameID))
		m, _ = update(m, msg)
		if hasGrip() || m.hover == nameID {
			t.Fatal("an invalidated screen kept the hovered source grip")
		}
	}
}

func TestOverviewWebsiteDragDropsOnNameOrResultWithoutTesting(t *testing.T) {
	for _, tc := range []struct {
		name     string
		from, to int
		targetID func(preferences.Website) string
		arrow    string
	}{
		{"right onto name", 0, 2, overviewWebsiteDragID, "→"},
		{"left onto name", 2, 1, overviewWebsiteDragID, "←"},
		{"up onto result", 3, 0, websiteActionID, "↑"},
		{"down onto result", 2, 5, websiteActionID, "↓"},
		{"up-left onto name", 4, 0, overviewWebsiteDragID, "↖"},
		{"up-right onto result", 3, 1, websiteActionID, "↗"},
		{"down-right onto name", 0, 4, overviewWebsiteDragID, "↘"},
		{"Cloudflare down-left onto Google", 2, 4, websiteActionID, "↙"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, b := overviewWebsiteDragModel(t, 6)
			original := slices.Clone(m.overview.websites)
			// Place Google diagonally below and to the left of Cloudflare.
			original[1], original[4] = original[4], original[1]
			m.setWebsites(original)
			source, target := original[tc.from], original[tc.to]
			before := netprobe.WebsiteResult{StatusCode: 200, Duration: 37 * time.Millisecond}
			m.overview.websiteTests.rows = map[string]websiteTestRow{source.URL: {result: before}}
			m.layout()
			saves := 0
			want := slices.Clone(original)
			want = slices.Insert(slices.Delete(want, tc.from, tc.from+1), tc.to, source)
			b.relocateWebsite = func(_ context.Context, site, neighbor preferences.Website, after bool) ([]preferences.Website, error) {
				saves++
				if site != source || neighbor != target || after != (tc.to > tc.from) {
					t.Fatalf("unexpected move: %v to %v, after=%v", site, neighbor, after)
				}
				return want, nil
			}
			m, _ = update(m, tea.MouseClickMsg(websitePointer(t, m, overviewWebsiteDragID(source))))
			if m.focus != websiteActionID(source) || m.overview.websiteDrag.source != source {
				t.Fatalf("name press must focus the result and begin sorting: focus=%q, drag=%+v", m.focus, m.overview.websiteDrag)
			}
			p := websitePointer(t, m, tc.targetID(target))
			m, _ = update(m, tea.MouseMotionMsg(p))
			if m.overview.websiteDrag.neighbor != target || m.overview.websiteDrag.after != (tc.to > tc.from) ||
				m.overview.websiteDrag.direction != tc.arrow || m.busy || !slices.Equal(m.overview.websites, original) {
				t.Fatal("moving the pointer should only preview the new position")
			}
			// Walk one terminal cell at a time from the name to the arrow.
			// Losing the preview in a gap would make the arrow unreachable.
			arrow := websiteArrowPointer(t, m, target, tc.arrow)
			name := findTarget(t, m, overviewWebsiteDragID(target))
			p.X, p.Y = max(name.X, min(arrow.X, name.X+name.W-1)), name.Y
			for {
				m, _ = update(m, tea.MouseMotionMsg(p))
				if m.overview.websiteDrag.direction != tc.arrow {
					t.Fatalf("the arrow disappeared approaching it at %d,%d", p.X, p.Y)
				}
				if p.X == arrow.X && p.Y == arrow.Y {
					break
				}
				p.X += cmp.Compare(arrow.X, p.X)
				p.Y += cmp.Compare(arrow.Y, p.Y)
			}
			m, cmd := update(m, tea.MouseReleaseMsg(p))
			if cmd == nil || !m.busy || m.overview.websiteDrag.active() {
				t.Fatal("drop did not finish the gesture and start saving")
			}
			m, _ = update(m, cmd())
			if strings.Contains(ansi.Strip(m.screen), "⠿") {
				t.Fatal("saving a reordered grid left the old source grip visible")
			}
			m, _ = update(m, tea.MouseReleaseMsg(p))
			if saves != 1 || m.form != "" || !slices.Equal(m.overview.websites, want) || m.focus != websiteActionID(source) ||
				m.overview.websiteTests.rows[source.URL].result != before || len(m.overview.websiteTests.running) != 0 {
				t.Fatal("drop lost order, overview focus or measurement, or started an extra operation")
			}
		})
	}
}

func TestOverviewWebsiteDragCancellationKeepsMeasurementIdle(t *testing.T) {
	for _, reason := range []string{"name click", "outside", "unmarked gutter", "escape", "resize", "blur", "open menu", "lost button", "new name press", "new arrow press"} {
		t.Run(reason, func(t *testing.T) {
			m, _ := overviewWebsiteDragModel(t, 3)
			original := slices.Clone(m.overview.websites)
			name := websitePointer(t, m, overviewWebsiteDragID(original[0]))
			drop := websitePointer(t, m, websiteActionID(original[1]))
			m, _ = update(m, tea.MouseClickMsg(name))
			switch reason {
			case "name click":
				drop = name
			case "outside":
				drop.X, drop.Y = 0, 0
			case "unmarked gutter":
				name := findTarget(t, m, overviewWebsiteDragID(original[1]))
				drop.X, drop.Y = name.X-2, name.Y
			case "escape":
				m, _ = update(m, special(tea.KeyEscape))
			case "resize":
				m, _ = update(m, tea.WindowSizeMsg{Width: m.width - 1, Height: m.height})
			case "blur":
				m, _ = update(m, tea.BlurMsg{})
			case "open menu":
				name.Button = tea.MouseRight
				m, _ = update(m, tea.MouseClickMsg(name))
				if !m.menu.IsOpen() {
					t.Fatal("right clicking a site should open its menu")
				}
				m, _ = update(m, special(tea.KeyEscape))
			case "lost button":
				m, _ = update(m, tea.MouseMotionMsg{X: drop.X, Y: drop.Y})
			case "new name press":
				drop = websitePointer(t, m, overviewWebsiteDragID(original[1]))
				m, _ = update(m, tea.MouseClickMsg(drop))
			case "new arrow press":
				m, _ = update(m, tea.MouseMotionMsg(drop))
				drop = websitePointer(t, m, overviewWebsiteDropPrefix+original[1].URL)
				m, _ = update(m, tea.MouseClickMsg(drop))
				if m.overview.websiteDrag.active() || m.focus != websiteActionID(original[0]) {
					t.Fatal("pressing a transient arrow should cancel the drag and keep focus on its source")
				}
			}
			m, _ = update(m, tea.MouseReleaseMsg(drop))
			if m.overview.websiteDrag.active() || m.overview.websiteDrag.direction != "" || m.busy ||
				!slices.Equal(m.overview.websites, original) || len(m.overview.websiteTests.running) != 0 {
				t.Fatal("cancelling or clicking a name issued a probe or move")
			}
			if reason == "name click" && m.focus != websiteActionID(original[0]) {
				t.Fatal("a stationary name click did not focus its result")
			}
			m, _ = update(m, tea.MouseClickMsg(websitePointer(t, m, websiteActionID(original[1]))))
			if !m.overview.websiteTests.rows[original[1].URL].pending() || len(m.overview.websiteTests.running) != 1 {
				t.Fatal("an independent result click should issue exactly one test")
			}
			m.overview.websiteTests.clear()
		})
	}
}

func TestWebsiteListDragAcrossScrolledRows(t *testing.T) {
	m, b := overviewWebsiteDragModel(t, 15)
	m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 15})
	m.activate("website.viewAll")
	m.layout()
	sites := slices.Clone(m.overview.websites)
	source, target := sites[0], sites[14]
	b.relocateWebsite = func(_ context.Context, s, neighbor preferences.Website, after bool) ([]preferences.Website, error) {
		if s != source || neighbor != target || !after {
			t.Fatal("wrong move across rows")
		}
		return append(slices.Clone(sites[1:]), source), nil
	}
	m, _ = update(m, tea.MouseClickMsg(websitePointer(t, m, overviewWebsiteDragID(source))))
	box := m.overview.websiteList.gridBounds
	for range 4 {
		m, _ = update(m, tea.MouseWheelMsg{X: box.X, Y: box.Y, Button: tea.MouseWheelDown})
	}
	if !m.overview.websiteDrag.active() || m.overview.websiteList.viewport.YOffset() == 0 {
		t.Fatal("wheel lost the drag")
	}
	drop := websitePointer(t, m, overviewWebsiteDragID(target))
	m, _ = update(m, tea.MouseMotionMsg(drop))
	if m.overview.websiteDrag.direction != "↘" {
		t.Fatalf("wrong drag direction %q", m.overview.websiteDrag.direction)
	}
	m, cmd := update(m, tea.MouseReleaseMsg(drop))
	if cmd == nil {
		t.Fatal("drop did not save")
	}
	m, _ = update(m, cmd())
	if m.form != "website-list" || m.overview.websites[14] != source || !hasAction(m.targets, websiteActionID(source)) || len(m.overview.websiteTests.running) != 0 {
		t.Fatal("drop lost the list, focus, or issued a measurement")
	}
	m.websiteListAction("website.back")
	m.layout()
	if m.form != "" || m.focus != "website.viewAll" || hasAction(m.contentTargets(), websiteActionID(source)) {
		t.Fatal("overview did not reflect saved order")
	}
}
