package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

func connectionToolbarRedesignTarget(t *testing.T, bar dashboardBlock, id string) hitRegion {
	t.Helper()
	for _, target := range bar.targets {
		if target.ID == id {
			return target
		}
	}
	t.Fatalf("toolbar target %q absent: %+v", id, bar.targets)
	return hitRegion{}
}

func TestConnectionsToolbarRedesignHeaderPauseRemainsReachableInBothViews(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, closed := range []bool{false, true} {
			for _, size := range [][2]int{{160, 45}, {60, 20}, {40, 16}} {
				t.Run(fmt.Sprintf("%s/closed=%t/%dx%d", language, closed, size[0], size[1]), func(t *testing.T) {
					calls := 0
					m, _ := archiveFixture(t, &fakeBackend{
						control:             func(context.Context, string) error { calls++; return nil },
						closeAllConnections: func(context.Context) error { calls++; return nil },
					})
					m.locale = i18n.New(language)
					if closed {
						m.connectionActivate("conn.closed")
					}
					m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
					if !m.pageHeader().enabled("conn.pause") {
						t.Fatal("Pause must be an enabled page-header action in either view")
					}
					bulkID := "conn.close-all"
					if closed {
						bulkID = "conn.clear-history"
					}
					pause, bulk := findTarget(t, m, "conn.pause"), findTarget(t, m, bulkID)
					search := findTarget(t, m, "conn.search")
					if pause.Y != bulk.Y || pause.X+pause.W > bulk.X || pause.Y >= search.Y {
						t.Fatalf("Pause must precede %s above the input: pause=%+v action=%+v search=%+v", bulkID, pause, bulk, search)
					}
					m, _ = click(m, pause)
					if !m.connections.paused || m.connections.closedView != closed {
						t.Fatal("header click did not freeze the current view")
					}
					resumeLabel := false
					for _, action := range m.pageHeader().actions {
						resumeLabel = resumeLabel || action.id == "conn.pause" && action.label == m.tr("connections.resume")
					}
					if !resumeLabel {
						t.Fatal("paused header did not offer Resume")
					}
					m, _ = click(m, findTarget(t, m, "conn.pause"))
					if m.connections.paused {
						t.Fatal("Resume header click did not restore live display")
					}
					m, _ = update(m, key("p"))
					m, _ = update(m, key("p"))
					if m.connections.paused || calls != 0 || m.busy {
						t.Fatal("pause/resume shortcut changed service or connection state")
					}
					assertCanvas(t, m.screen, size[0], size[1])
					assertRegions(t, m.targets, size[0], size[1])
				})
			}
		}
	}
}

func TestConnectionsToolbarWideQueryCountFollowsStableSearch(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		t.Run(language, func(t *testing.T) {
			m := connectionsModel(t, &fakeBackend{})
			m.locale = i18n.New(language)
			baseline := connectionToolbarRedesignTarget(t, m.connectionFilterBar(160), "conn.search")
			for _, query := range []struct{ value, count string }{{"", "2"}, {"one", "1 / 2"}, {"example", "2 / 2"}, {"no-match", "0 / 2"}, {"  ", "2"}} {
				m.connections.search.SetValue(query.value)
				bar := m.connectionFilterBar(160)
				search := connectionToolbarRedesignTarget(t, bar, "conn.search")
				closed := connectionToolbarRedesignTarget(t, bar, "conn.closed")
				if search != baseline || search.InputWidth != 42 || closed.Y != search.Y+1 || closed.X+closed.W > search.X {
					t.Fatalf("query %q displaced tabs or search: closed=%+v search=%+v baseline=%+v", query.value, closed, search, baseline)
				}
				plain := ansi.Strip(bar.lines[search.Y+1])
				count := strings.TrimSpace(ansi.Cut(plain, search.X+search.W, ansi.StringWidth(plain)))
				if count != query.count {
					t.Fatalf("query %q count beside search = %q, want %q", query.value, count, query.count)
				}
				if hasAction(bar.targets, "conn.pause") || hasAction(bar.targets, "conn.sort") {
					t.Fatal("wide filter bar duplicated a page or table header action")
				}
			}
		})
	}
}

func TestConnectionsToolbarKeepsClosedTabAndSearchInPlaceWhenActiveCountGainsADigit(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{160, 96} {
			t.Run(fmt.Sprint(language, "/", width), func(t *testing.T) {
				m, _ := archiveFixture(t, &fakeBackend{})
				m.locale = i18n.New(language)
				m.noColor, m.colorProfile = false, colorprofile.TrueColor
				m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 45})

				rows := append([]mihomo.Connection(nil), m.runtime.snapshot.Connections.Connections...)
				for len(rows) < 10 {
					id := fmt.Sprintf("count-%d", len(rows))
					rows = append(rows, fixtureConnection(id, id+".example.invalid", 0))
				}
				at := m.runtime.snapshot.ObservedAt.Add(time.Second)
				archiveObserve(&m, rows[:9], at)
				closed := findTarget(t, m, "conn.closed")
				search := findTarget(t, m, "conn.search")
				active := findTarget(t, m, "conn.active")
				archiveObserve(&m, rows, at.Add(time.Second))
				if got := findTarget(t, m, "conn.closed"); got != closed {
					t.Fatalf("a new digit moved the closed tab: %+v -> %+v", closed, got)
				}
				if got := findTarget(t, m, "conn.search"); got.X != search.X || got.Y != search.Y {
					t.Fatalf("a new digit moved the search start: %+v -> %+v", search, got)
				}
				if got := findTarget(t, m, "conn.active"); got.W != active.W+1 {
					t.Fatalf("live hit width did not track the visible digits: %+v -> %+v", active, got)
				}
				if !strings.Contains(ansi.Strip(m.screen), m.tr("connections.tab_active")+" 10") {
					t.Fatal("updated connection count was not painted")
				}

				// These labels occupy 21 cells with the gap. The reserved
				// widths exceed 22, so both tabs should stay on one row only
				// by releasing their unused digit space.
				compact := m.connectionTabs(22)
				active = connectionToolbarRedesignTarget(t, compact, "conn.active")
				narrowClosed := connectionToolbarRedesignTarget(t, compact, "conn.closed")
				if active.Y != narrowClosed.Y || narrowClosed.X != active.X+active.W+textTabGap {
					t.Fatalf("narrow tabs kept their empty digit spaces: %+v %+v", active, narrowClosed)
				}
			})
		}
	}
}

func TestConnectionsToolbarStylesOnlyTheSelectedTextTab(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		t.Run(language, func(t *testing.T) {
			m, _ := archiveFixture(t, &fakeBackend{})
			m.locale = i18n.New(language)
			m.noColor, m.colorProfile = false, colorprofile.TrueColor
			for _, selected := range []string{"conn.active", "conn.closed"} {
				m.connectionActivate(selected)
				bar := m.connectionFilterBar(160)
				active := connectionToolbarRedesignTarget(t, bar, "conn.active")
				closed := connectionToolbarRedesignTarget(t, bar, "conn.closed")
				if active.Y != closed.Y || active.H != 2 || closed.H != 2 || closed.X != active.X+active.W+textTabGap+3 {
					t.Fatalf("tabs must share a row with a gap: active=%+v closed=%+v", active, closed)
				}
				screen := uv.NewScreenBuffer(160, len(bar.lines))
				uv.NewStyledString(strings.Join(bar.lines, "\n")).Draw(screen, screen.Bounds())
				for _, tab := range []struct {
					hit   hitRegion
					title string
				}{{active, m.tr("connections.tab_active")}, {closed, m.tr("connections.tab_closed")}} {
					label := tab.title + " 1"
					start, end := tab.hit.X+1, tab.hit.X+tab.hit.W
					titleEnd := start + ansi.StringWidth(tab.title)
					if got := ansi.Cut(ansi.Strip(bar.lines[tab.hit.Y]), start, end); got != label {
						t.Fatalf("%s rendered %q, want %q", tab.hit.ID, got, label)
					}
					chosen := tab.hit.ID == selected
					ink := muted
					if chosen {
						ink = accent
					}
					for x := start; x < end; {
						cell := screen.CellAt(x, tab.hit.Y)
						if cell.Style.Underline != uv.UnderlineStyleNone || (cell.Style.Attrs&uv.AttrBold != 0) != (chosen && x < titleEnd) {
							t.Fatalf("%s at column %d has incorrect text style: %+v", tab.hit.ID, x, cell.Style)
						}
						wantInk := ink
						if x >= titleEnd {
							wantInk = muted
						}
						expectThemeColor(t, tab.hit.ID+" ink", cell.Style.Fg, wantInk)
						expectThemeColor(t, tab.hit.ID+" surface", cell.Style.Bg, bg)
						x += max(1, cell.Width)
					}
					for x := start - 1; x < end; x++ {
						cell := screen.CellAt(x, tab.hit.Y+1)
						wantLine := chosen && x >= start && x < titleEnd
						if (cell.Content == textTabUnderline) != wantLine {
							t.Fatalf("%s indicator at column %d: %q", tab.hit.ID, x, cell.Content)
						}
						if wantLine {
							expectThemeColor(t, tab.hit.ID+" indicator", cell.Style.Fg, ink)
						}
					}
				}
			}
		})
	}
}

func TestConnectionsToolbarRedesignClearKeepsInputAndControlsFixed(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, size := range [][2]int{{160, 45}, {60, 20}, {40, 16}} {
			t.Run(fmt.Sprint(language, "/", size), func(t *testing.T) {
				m := connectionsModel(t, &fakeBackend{})
				m.locale = i18n.New(language)
				m.notification.items = nil
				m.connections.search.SetValue("one")
				m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				var before []hitRegion
				ids := []string{"conn.search", "conn.case", "conn.word", "conn.regex"}
				if size[0] == 160 {
					ids = append(ids, "conn.sort.destination")
				} else {
					ids = append(ids, "conn.sort")
				}
				for _, id := range ids {
					before = append(before, findTarget(t, m, id))
				}
				m, _ = click(m, findTarget(t, m, "conn.clear"))
				if !m.connections.editing || m.connections.search.Value() != "" || m.connectionCount() != "2" {
					t.Fatal("Clear must return to an empty editor and restore the total count")
				}
				for i, id := range ids {
					if after := findTarget(t, m, id); after != before[i] {
						t.Fatalf("clearing search moved/resized %s: %+v -> %+v", id, before[i], after)
					}
				}
			})
		}
	}
}

func TestConnectionsToolbarRedesignNarrowControlsPrecedeInput(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{connectionTableMinWidth - 1, 60, 40} {
			t.Run(fmt.Sprintf("%s/%d", language, width), func(t *testing.T) {
				m := connectionsModel(t, &fakeBackend{})
				m.locale = i18n.New(language)
				m.connections.search.SetValue("one")
				bar := m.connectionFilterBar(width)
				search := connectionToolbarRedesignTarget(t, bar, "conn.search")
				for _, id := range []string{"conn.active", "conn.closed", "conn.sort"} {
					control := connectionToolbarRedesignTarget(t, bar, id)
					if control.Y+control.H > search.Y {
						t.Fatalf("%s must precede the narrow editor: control=%+v search=%+v", id, control, search)
					}
				}
				clear := connectionToolbarRedesignTarget(t, bar, "conn.clear")
				if clear.Y != search.Y+1 || clear.X < search.X || clear.X+clear.W > search.X+search.W {
					t.Fatal("Clear must remain inside the editor frame")
				}
				for _, line := range bar.lines {
					if ansi.StringWidth(line) > width {
						t.Fatalf("narrow toolbar exceeded %d cells", width)
					}
				}
			})
		}
	}
}

func TestConnectionsToolbarRedesignFallbackGeometryStaysStableWhileSorting(t *testing.T) {
	for _, fixture := range []struct {
		language string
		width    int
	}{{i18n.English, 50}, {i18n.Chinese, 44}} {
		t.Run(fixture.language, func(t *testing.T) {
			m := connectionsModel(t, &fakeBackend{})
			m.locale = i18n.New(fixture.language)
			baseline := connectionToolbarRedesignTarget(t, m.connectionFilterBar(fixture.width), "conn.search")
			rows := m.connectionToolbarRows(fixture.width)
			for order := connectionSortNewest; order < connectionSortCount; order++ {
				m.connections.sort = order
				for _, query := range []string{"", "one"} {
					m.connections.search.SetValue(query)
					search := connectionToolbarRedesignTarget(t, m.connectionFilterBar(fixture.width), "conn.search")
					if search.X != baseline.X || search.Y != baseline.Y || search.W != baseline.W || search.InputWidth != baseline.InputWidth || m.connectionToolbarRows(fixture.width) != rows {
						t.Fatalf("sort=%s query=%q moved/resized the fallback editor or toolbar: baseline=%+v/%d rows got=%+v/%d rows", order.key(), query, baseline, rows, search, m.connectionToolbarRows(fixture.width))
					}
				}
			}
		})
	}
}

func TestConnectionsToolbarRedesignSearchTabFollowsVisibleOrder(t *testing.T) {
	for _, size := range [][2]int{{160, 45}, {60, 20}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			m := connectionsModel(t, &fakeBackend{})
			m.notification.items = nil
			m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			m, _ = update(m, key("/"))
			m, _ = update(m, tea.PasteMsg{Content: "one"})
			m, _ = update(m, special(tea.KeyTab))
			if m.connections.editing || m.focus != "conn.clear" {
				t.Fatalf("Tab must leave editing at its adjacent Clear control, got %q", m.focus)
			}
			sortID := "conn.sort"
			if size[0] == 160 {
				sortID = "conn.sort.destination"
				for _, id := range []string{"conn.case", "conn.word", "conn.regex", sortID} {
					m, _ = update(m, special(tea.KeyTab))
					if m.focus != id {
						t.Fatalf("Tab should reach %s in visual order, got %q", id, m.focus)
					}
				}
			} else {
				m, _ = update(m, key("/"))
				m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
			}
			if m.focus != sortID || m.connections.search.Value() != "one" || len(m.filteredConnections()) != 1 {
				t.Fatalf("sort did not follow visual reading order without discarding search: focus=%q query=%q", m.focus, m.connections.search.Value())
			}
		})
	}
}

func TestConnectionsToolbarRedesignOnlyMeaningfulStatusHintsRemain(t *testing.T) {
	for _, state := range []string{"ready", "paused", "closed", "closed-paused", "unavailable"} {
		t.Run(state, func(t *testing.T) {
			m, _ := archiveFixture(t, &fakeBackend{})
			if strings.HasPrefix(state, "closed") {
				m.connectionActivate("conn.closed")
			}
			if strings.Contains(state, "paused") {
				m.connectionActivate("conn.pause")
			}
			if state == "unavailable" {
				m.runtime.snapshot.State, m.runtime.snapshot.Connections = "unavailable", nil
			}
			bar := m.connectionsToolbar(160, m.connectionToolbarRows(160))
			plain := ansi.Strip(strings.Join(bar.lines, "\n"))
			if state == "ready" && strings.Contains(plain, m.tr("runtime.status.live")) {
				t.Fatal("ordinary ready connection list retained the redundant Live status row")
			}
			if strings.Contains(state, "paused") && !strings.Contains(plain, m.tr("connections.paused")) {
				t.Fatal("paused snapshot lost its explanatory status")
			}
			if state == "closed" && len(bar.lines) != len(m.connectionFilterBar(160).lines)+1 {
				t.Fatal("ordinary history view added a status line between search and column headers")
			}
			if state == "unavailable" {
				body, hits := m.connectionsBody(160)
				view := strings.Join(strings.Fields(ansi.Strip(body)), " ")
				if strings.Contains(plain, m.tr("runtime.status.api_unavailable")) || !strings.Contains(view, m.tr("connections.unavailable_hint")) || !hasAction(hits, "conn.retry") {
					t.Fatalf("unavailable connections should show their diagnostic and retry in the empty viewport: pending=%v body=%q hits=%+v", m.runtime.pending, view, hits)
				}
			}
		})
	}
}
