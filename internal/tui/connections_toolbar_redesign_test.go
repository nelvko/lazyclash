package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/connections"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func connectionToolbarRedesignTarget(t *testing.T, bar layout.Block, id string) layout.Region {
	t.Helper()
	for _, target := range bar.Targets {
		if target.ID == id {
			return target
		}
	}
	t.Fatalf("toolbar target %q absent: %+v", id, bar.Targets)
	return layout.Region{}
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
					if pause.Y != bulk.Y || pause.H != 1 || bulk.H != 1 || pause.X+pause.W > bulk.X || pause.Y >= search.Y {
						t.Fatalf("Pause must precede %s above the input: pause=%+v action=%+v search=%+v", bulkID, pause, bulk, search)
					}
					m, _ = click(m, pause)
					if !m.connections.capture.Paused() || m.connections.closedView != closed {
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
					if m.connections.capture.Paused() {
						t.Fatal("Resume header click did not restore live display")
					}
					m, _ = update(m, key("p"))
					m, _ = update(m, key("p"))
					if m.connections.capture.Paused() || calls != 0 || m.busy {
						t.Fatal("pause/resume shortcut changed service or connection state")
					}
					assertCanvas(t, m.screen, size[0], size[1])
					assertRegions(t, m.targets, size[0], size[1])
				})
			}
		}
	}
}

func TestConnectionsHeaderButtonsStayOnOneRow(t *testing.T) {
	for _, palette := range []string{preferences.ThemeDark, preferences.ThemeLight} {
		t.Run(palette, func(t *testing.T) {
			m := connectionsModel(t, &fakeBackend{})
			m.width, m.height, m.theme, m.locale = 160, 32, palette, i18n.New(i18n.Chinese)
			m.colorProfile, m.noColor = colorprofile.TrueColor, false
			header := dashboardGeometry(m.dashboardOptions())
			m.layout()
			search := findTarget(t, m, "conn.search")
			screen := themeViewCells(m)
			for _, id := range []string{"conn.pause", "conn.close-all"} {
				hit := findTarget(t, m, id)
				if hit.Y != header.headerY || hit.H != 1 {
					t.Fatalf("%s must use the header's single action row: %+v", id, hit)
				}
				stops := 0
				for _, target := range m.focusTargets() {
					if target.ID == id {
						stops++
					}
				}
				if stops != 1 {
					t.Fatalf("%s has %d keyboard stops", id, stops)
				}
				x, y := hit.X+hit.W-1, hit.Y
				above, face, below := screen.CellAt(x, y-1), screen.CellAt(x, y), screen.CellAt(x, y+1)
				if above.Content != " " || below.Content != " " || above.Style.Bg != below.Style.Bg ||
					face.Style.Bg == nil || face.Style.Bg == above.Style.Bg {
					t.Fatalf("%s must paint only its shallow face: %+v %+v %+v", id, above, face, below)
				}
			}
			m.noColor = true
			m.layout()
			if got := findTarget(t, m, "conn.search"); got != search {
				t.Fatalf("color fallback displaced search: %+v → %+v", search, got)
			}
		})
	}
}

func TestConnectionsHeaderButtonsIgnoreClicksInAdjacentRows(t *testing.T) {
	calls := 0
	m := connectionsModel(t, &fakeBackend{closeAllConnections: func(context.Context) error { calls++; return nil }})
	m.width, m.height = 160, 32
	m.colorProfile, m.noColor = colorprofile.TrueColor, false
	m.layout()
	pause, closeAll := findTarget(t, m, "conn.pause"), findTarget(t, m, "conn.close-all")
	for _, hit := range []layout.Region{pause, closeAll} {
		for _, dy := range []int{-1, 1} {
			m, _ = update(m, tea.MouseClickMsg{X: hit.X + hit.W/2, Y: hit.Y + dy, Button: tea.MouseLeft})
		}
	}
	if m.connections.capture.Paused() || m.connections.confirming || calls != 0 {
		t.Fatal("click on the old edge rows activated a button")
	}
	m, _ = click(m, pause)
	if !m.connections.capture.Paused() {
		t.Fatal("the button row did not pause")
	}
	m, _ = click(m, closeAll)
	if !m.connections.confirming || m.focus != "conn.cancel" || calls != 0 {
		t.Fatal("close all skipped the safe confirmation")
	}
	m, _ = update(m, key("esc"))
	m.busy = true
	m.layout()
	if hasAction(m.targets, "conn.close-all") || hasAction(m.targets, "conn.pause") {
		t.Fatal("disabled actions remained clickable")
	}
}

func TestConnectionsPauseKeepsStableWidthWithStandardPadding(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		t.Run(lang, func(t *testing.T) {
			m := connectionsModel(t, &fakeBackend{})
			m.width, m.height, m.locale = 160, 32, i18n.New(lang)
			m.colorProfile, m.noColor = colorprofile.TrueColor, false
			o := m.dashboardOptions()
			o.Header = m.pageHeader()
			g := dashboardGeometry(o)
			pause, resume := m.tr("connections.pause"), m.tr("connections.resume")
			pauseWidth := max(ansi.StringWidth(pause), ansi.StringWidth(resume)) + 4 // gutter and base padding
			closeWidth := ansi.StringWidth(m.tr("connections.close_all")) + 4
			base := pauseWidth + closeWidth
			o.Header.summary, o.Header.compactSummary = "Traffic", "T"
			for _, tc := range []struct {
				name   string
				room   int
				wanted int
				labels bool
			}{
				{"two spare cells", base + 9 + 2, pauseWidth, true},
				{"one spare cell", base + 9 + 1, pauseWidth, true},
				{"only compact summary fits", base + 3, pauseWidth, true},
				{"only icons fit", base, 5, false},
			} {
				t.Run(tc.name, func(t *testing.T) {
					var previous []layout.Region
					for _, label := range []string{pause, resume} {
						o.Header.actions[0].label = label
						line, headerX, y, targets := renderPageHeader(o, g, g.headerX, g.headerWidth-2-tc.room)
						if len(targets) != 2 || targets[0].W != tc.wanted {
							t.Fatalf("unexpected pause width or lost action: %+v", targets)
						}
						hit, close := targets[0], targets[1]
						if hit.Y != y || close.Y != y || hit.H != 1 || close.H != 1 || close.X+close.W != g.headerX+g.headerWidth {
							t.Fatalf("buttons left the original header row or right edge: %+v", targets)
						}
						if tc.labels {
							labelWidth := ansi.StringWidth(label)
							extra := hit.W - 4 - labelWidth
							left, right := 1+extra/2, 1+extra-extra/2
							x := hit.X - headerX + 2
							face := ansi.Strip(ansi.Cut(line, x, x+hit.W-2))
							if want := strings.Repeat(" ", left) + label + strings.Repeat(" ", right); face != want || close.W != closeWidth {
								t.Fatalf("unexpected face %q (want %q) or geometry %+v", face, want, targets)
							}
						}
						if previous != nil && (hit.X != previous[0].X || hit.W != previous[0].W || close != previous[1]) {
							t.Fatalf("changing pause state shifted controls: before %+v, after %+v", previous, targets)
						}
						previous = targets
					}
				})
			}
		})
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
				plain := ansi.Strip(bar.Lines[search.Y+1])
				count := strings.TrimSpace(ansi.Cut(plain, search.X+search.W, ansi.StringWidth(plain)))
				if count != query.count {
					t.Fatalf("query %q count beside search = %q, want %q", query.value, count, query.count)
				}
				if hasAction(bar.Targets, "conn.pause") || hasAction(bar.Targets, "conn.sort") {
					t.Fatal("wide filter bar duplicated a page or table header action")
				}
			}
		})
	}
}

func TestConnectionsToolbarKeepsSearchFixedAcrossTabs(t *testing.T) {
	for _, tc := range []struct {
		name           string
		live           bool
		active, closed int
	}{
		{"no sample or history", false, 0, 0},
		{"offline history", false, 0, 10},
		{"more active", true, 100, 2},
		{"more closed", true, 2, 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := connectionsModel(t, &fakeBackend{})
			m.snapshot.Installed = tc.live
			m.runtime.snapshot.Connections.Connections = make([]controller.Connection, tc.active)
			live := make([]controller.Connection, tc.closed)
			at := time.Now()
			for i := range live {
				live[i] = fixtureConnection(strconv.Itoa(i), "history.example", i)
			}
			m.connections.capture.Observe(connectionRateSnapshot(at.Add(-time.Second), live...), at, "fixture")
			m.connections.capture.Observe(connectionRateSnapshot(at), at, "fixture")
			for _, query := range []string{"", "unmatched"} {
				m.connections.search.SetValue(query)
				for _, width := range []int{22, 36, 56, 96} {
					m.selectConnectionView("conn.active")
					active := m.connectionFilterBar(width)
					activeCount := m.connectionCount()
					m.selectConnectionView("conn.closed")
					closed := m.connectionFilterBar(width)
					if len(active.Lines) != len(closed.Lines) {
						t.Fatalf("width=%d query=%q: filter rows changed from %d to %d", width, query, len(active.Lines), len(closed.Lines))
					}
					for _, id := range []string{"conn.search", "conn.case", "conn.word", "conn.regex"} {
						before := connectionToolbarRedesignTarget(t, active, id)
						after := connectionToolbarRedesignTarget(t, closed, id)
						if after != before {
							t.Fatalf("width=%d query=%q: %s moved from %+v to %+v", width, query, id, before, after)
						}
					}
					wantActive, wantClosed := fmt.Sprint(tc.active), fmt.Sprint(tc.closed)
					if query != "" {
						wantActive, wantClosed = "0 / "+wantActive, "0 / "+wantClosed
					}
					if !tc.live {
						wantActive = ""
					}
					if activeCount != wantActive || m.connectionCount() != wantClosed {
						t.Fatalf("width=%d query=%q: counts %q, %q, want %q, %q", width, query, activeCount, m.connectionCount(), wantActive, wantClosed)
					}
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

				rows := append([]controller.Connection(nil), m.runtime.snapshot.Connections.Connections...)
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
				if got := findTarget(t, m, "conn.active"); got != active {
					t.Fatalf("a new digit moved the active segment: %+v -> %+v", active, got)
				}
				if !strings.Contains(ansi.Strip(m.screen), m.tr("connections.tab_active")+" 10") {
					t.Fatal("updated connection count was not painted")
				}

				// The focus gutter, count and padding wrap as a single target.
				compact := m.connectionViewControl().Layout(20)
				active = connectionToolbarRedesignTarget(t, compact, "conn.active")
				narrowClosed := connectionToolbarRedesignTarget(t, compact, "conn.closed")
				if narrowClosed.Y != active.Y+1 || active.W != narrowClosed.W || active.X != narrowClosed.X {
					t.Fatalf("narrow segments did not wrap in order: %+v %+v", active, narrowClosed)
				}
			})
		}
	}
}

func TestConnectionsToolbarFillsTheEntireSelectedSegment(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		t.Run(language, func(t *testing.T) {
			m, _ := archiveFixture(t, &fakeBackend{})
			m.locale, m.colorProfile, m.noColor = i18n.New(language), colorprofile.TrueColor, false
			for _, selected := range []string{"conn.active", "conn.closed"} {
				m.connectionActivate(selected)
				bar := m.connectionFilterBar(160)
				active := connectionToolbarRedesignTarget(t, bar, "conn.active")
				closed := connectionToolbarRedesignTarget(t, bar, "conn.closed")
				search := connectionToolbarRedesignTarget(t, bar, "conn.search")
				if active.Y != closed.Y || active.H != 1 || closed.H != 1 || closed.X != active.X+active.W || search.X != closed.X+closed.W+2 {
					t.Fatalf("incorrect segment layout: active=%+v closed=%+v search=%+v", active, closed, search)
				}
				screen := uv.NewScreenBuffer(160, len(bar.Lines))
				uv.NewStyledString(strings.Join(bar.Lines, "\n")).Draw(screen, screen.Bounds())
				strip := ansi.Strip(ansi.Cut(bar.Lines[active.Y], active.X, closed.X+closed.W))
				if strings.ContainsAny(strip, "│|") {
					t.Fatalf("unexpected vertical divider in %q", strip)
				}
				for _, hit := range []layout.Region{active, closed} {
					chosen := hit.ID == selected
					surface := theme.Raised
					if chosen {
						surface = theme.ButtonSelectedBackground
					}
					label := m.tr("connections.tab_" + strings.TrimPrefix(hit.ID, "conn."))
					face := ansi.Strip(ansi.Cut(bar.Lines[hit.Y], hit.X, hit.X+hit.W))
					before, _, ok := strings.Cut(face, label+" 1")
					if !ok {
						t.Fatalf("missing title and count in %q", face)
					}
					start := hit.X + ansi.StringWidth(before)
					for x := hit.X; x < hit.X+hit.W; {
						cell := screen.CellAt(x, hit.Y)
						expectThemeColor(t, hit.ID+" surface", cell.Style.Bg, surface)
						wantBold := chosen && x >= start && x < start+ansi.StringWidth(label)
						if (cell.Style.Attrs&uv.AttrBold != 0) != wantBold {
							t.Fatalf("incorrect text weight at %d in %q", x, face)
						}
						x += max(1, cell.Width)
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
				var before []layout.Region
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
		for _, width := range []int{connections.TableMinWidth - 1, 60, 40} {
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
				for _, line := range bar.Lines {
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
			for order := connections.ByNewest; order <= connections.ByRule; order++ {
				m.connections.sort = order
				for _, query := range []string{"", "one"} {
					m.connections.search.SetValue(query)
					search := connectionToolbarRedesignTarget(t, m.connectionFilterBar(fixture.width), "conn.search")
					if search.X != baseline.X || search.Y != baseline.Y || search.W != baseline.W || search.InputWidth != baseline.InputWidth || m.connectionToolbarRows(fixture.width) != rows {
						t.Fatalf("sort=%s query=%q moved/resized the fallback editor or toolbar: baseline=%+v/%d rows got=%+v/%d rows", order.Label(false, i18n.Localizer{}), query, baseline, rows, search, m.connectionToolbarRows(fixture.width))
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
			plain := ansi.Strip(strings.Join(bar.Lines, "\n"))
			if state == "ready" && strings.Contains(plain, m.tr("runtime.status.live")) {
				t.Fatal("ordinary ready connection list retained the redundant Live status row")
			}
			if strings.Contains(state, "paused") && !strings.Contains(plain, m.tr("connections.paused")) {
				t.Fatal("paused snapshot lost its explanatory status")
			}
			if state == "closed" && len(bar.Lines) != len(m.connectionFilterBar(160).Lines)+1 {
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
