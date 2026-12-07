package tui

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func TestProxiesWideGroupsExpandAndCollapseIndependently(t *testing.T) {
	m, _ := proxiesModel(t, 160, 70)
	m.proxyActivate("group.1")
	m.layout()
	if !m.proxyGroupExpanded("PROXY") || !m.proxyGroupExpanded("AUTO") || !hasAction(m.targets, "node.0.0") || !hasAction(m.targets, "node.1.0") {
		t.Fatalf("opening another group hid earlier members: expanded=%+v", m.proxies.expanded)
	}
	m.proxyActivate("group.0")
	m.layout()
	if m.proxyGroupExpanded("PROXY") || !m.proxyGroupExpanded("AUTO") || hasAction(m.targets, "node.0.0") || !hasAction(m.targets, "node.1.0") {
		t.Fatalf("collapsing one group changed another: expanded=%+v", m.proxies.expanded)
	}
	m, _ = click(m, findTarget(t, m, "proxies.collapse_all"))
	_, hits := m.proxiesBody(dashboardBodyWidth(m.dashboardOptions()))
	if m.hasExpandedProxyGroups() || m.proxies.activeGroup != "" {
		t.Fatalf("collapse all retained an open group: expanded=%+v active=%s", m.proxies.expanded, m.proxies.activeGroup)
	}
	for _, hit := range hits {
		if strings.HasPrefix(hit.ID, "node.") || strings.HasPrefix(hit.ID, "proxies.reference.") {
			t.Fatalf("collapse all retained a member action: %+v", hit)
		}
	}
}

func TestProxiesLocateUsesLatestCurrentMemberInSortedGroup(t *testing.T) {
	m, backend := proxiesModel(t, 160, 40)
	m.focus = "group.1"
	m.sortProxies("name")
	backend.snapshot.Groups[1].Now = "SG 01"
	backend.snapshot.Groups[1].All = []string{"SG 01", "HK 01", "HK 02", "JP 01"}
	m.rememberPageView()
	m, _ = update(m, m.snapshotCmd(m.id, t.Context(), false)())

	m, cmd := update(m, key("f"))
	if cmd != nil || m.focus != "node.1.0" || !m.proxyGroupExpanded("AUTO") || !m.proxyGroupExpanded("PROXY") ||
		m.proxySort("AUTO") != "name" || backend.selections != 0 {
		t.Fatalf("locating the updated automatic choice changed browsing or selected a node: focus=%s sort=%s selections=%d", m.focus, m.proxySort("AUTO"), backend.selections)
	}
	findTarget(t, m, "node.1.0")

	backend.snapshot.Groups[1].Now = "removed member"
	m, _ = update(m, m.snapshotCmd(m.id, t.Context(), false)())
	before := m.proxyLocation()
	m, cmd = update(m, key("f"))
	if cmd != nil || !reflect.DeepEqual(m.proxyLocation(), before) || hasAction(m.contentTargets(), "proxies.locate.1") {
		t.Fatal("locating a current choice absent from the group should keep the current location")
	}

	m.proxies.activeGroup = "PROXY"
	m.focus = "mode.rule"
	m.rememberPageView()
	m, cmd = update(m, key("f"))
	if cmd != nil || m.focus != "mode.rule" {
		t.Fatalf("locate shortcut left an unrelated control: focus=%s", m.focus)
	}
}

func TestProxiesWideGroupClickKeepsItsHeadingInPlace(t *testing.T) {
	for _, height := range []int{20, 40} {
		t.Run(fmt.Sprint(height), func(t *testing.T) {
			m, backend := proxiesModel(t, 160, height)
			setProxyTestGroup(&m, "")
			m.layout()
			group := findTarget(t, m, "group.1")
			preceding := findTarget(t, m, "group.0")
			following := findTarget(t, m, "group.2")

			nameClick := tea.MouseClickMsg{X: group.X + 2, Y: group.Y + m.proxyHeaderPadding(), Button: tea.MouseLeft}
			m, _ = update(m, nameClick)
			opened := findTarget(t, m, group.ID)
			firstNode := findTarget(t, m, "node.1.0")
			if opened.Y != group.Y || firstNode.Y != opened.Y+opened.H ||
				findTarget(t, m, preceding.ID).Y != preceding.Y || findTarget(t, m, following.ID).Y <= following.Y {
				t.Fatalf("expanded nodes did not push down only later groups: heading=%+v want row=%d node=%+v", opened, group.Y, firstNode)
			}
			if m.focus != group.ID || backend.selections != 0 {
				t.Fatalf("expansion lost heading focus or selected a node: focus=%s selections=%d", m.focus, backend.selections)
			}

			m, _ = update(m, nameClick)
			if m.proxyGroupExpanded("AUTO") || findTarget(t, m, group.ID).Y != group.Y ||
				findTarget(t, m, following.ID).Y != following.Y || hasAction(m.targets, firstNode.ID) {
				t.Fatal("clicking the same heading position did not restore the collapsed list")
			}
		})
	}
}

func TestProxiesGroupIconsKeepTheirColumnsAcrossStates(t *testing.T) {
	for _, terminalWidth := range []int{32, 80, sidebarMinWidth, 160} {
		t.Run(fmt.Sprint(terminalWidth), func(t *testing.T) {
			m, _ := proxiesModel(t, terminalWidth, 40)
			setProxyTestGroup(&m, "")
			m.layout()
			width := dashboardBodyWidth(m.dashboardOptions())
			columns := m.proxyHeaderColumns()
			count := fmt.Sprint(len(m.snapshot.Groups[0].All))
			iconX, countX := width-2, width-4-len(count)
			if width < 32 {
				iconX, countX = width-1, width-2-len(count)
			}
			assertHeader := func(icon string) {
				t.Helper()
				header := m.proxyGroupHeader(0, width, columns)
				row := 0
				if !m.compactProxyCards() {
					row = 1
				}
				line := ansi.Strip(header.Lines[row])
				if ansi.StringWidth(line) != width || ansi.Cut(line, iconX, iconX+1) != icon ||
					ansi.Cut(line, countX, countX+len(count)) != count {
					t.Fatalf("group count and %s must stay at columns %d and %d: %q", icon, countX, iconX, line)
				}
			}
			assertHeader(iconCollapsed)
			m, _ = click(m, findTarget(t, m, "group.0"))
			assertHeader(iconExpanded)
			m, _ = click(m, findTarget(t, m, "group.0"))
			assertHeader(iconCollapsed)
		})
	}
}

func TestProxiesWideGroupClickAtViewportBottomKeepsHeadingVisible(t *testing.T) {
	for _, height := range []int{20, 40} {
		t.Run(fmt.Sprint(height), func(t *testing.T) {
			m, backend := proxiesModel(t, 160, height)
			setProxyTestGroup(&m, "")
			for i := range height {
				m.snapshot.Groups = append(m.snapshot.Groups, controller.Group{
					Name: fmt.Sprintf("Extra strategy %02d", i),
					Type: "Selector",
					All:  []string{"DIRECT"},
					Now:  "DIRECT",
				})
			}
			index := len(m.snapshot.Groups) - height/2
			id, name := fmt.Sprintf("group.%d", index), m.snapshot.Groups[index].Name
			g := dashboardGeometry(m.dashboardOptions())
			logical := listSearchTarget(t, m.contentTargets(), id)
			nameRow := logical.Y
			if height == 40 {
				nameRow++ // wide, padded group cards paint their name on the middle row
			}
			m.scroll = nameRow - g.height + 1
			m.layout()
			lastRow := g.y + g.height - 1
			if !strings.Contains(ansi.Strip(strings.Split(m.screen, "\n")[lastRow]), name) {
				t.Fatal("fixture did not put the group name on the final body row")
			}
			before := m.scroll
			heading := findTarget(t, m, id)
			m, _ = update(m, tea.MouseClickMsg{X: heading.X + 2, Y: lastRow, Button: tea.MouseLeft})
			nameStillVisible := strings.Contains(ansi.Strip(strings.Split(m.screen, "\n")[lastRow-1]), name)
			if m.focus != id || m.scroll != before+1 || backend.selections != 0 || !nameStillVisible {
				t.Fatalf("range footer hid the clicked group name or scrolled further than needed: focus=%s scroll=%d before=%d name visible=%t",
					m.focus, m.scroll, before, nameStillVisible)
			}
		})
	}
}

func TestProxiesSortButtonOnlyChangesItsOwnGroup(t *testing.T) {
	m, _ := proxiesModel(t, 160, 70)
	m.expandProxyGroup("AUTO")
	m.focus = "group.1"
	m.sortProxies("name")
	m.focus = "group.0"
	m.rememberPageView()
	m.layout()
	before := cloneProxyExpansion(m.proxies.expanded)
	m, _ = click(m, findTarget(t, m, "proxies.sort.1"))
	if m.menu.IsOpen() || m.proxySort("AUTO") != "delay" || m.proxySort("PROXY") != "default" || !reflect.DeepEqual(m.proxies.expanded, before) {
		t.Fatalf("sorting changed another group's order or expansion: sorts=%+v expanded=%+v", m.proxies.sorts, m.proxies.expanded)
	}
	if m.focus != "proxies.sort.1" || !hasAction(m.targets, m.focus) {
		t.Fatalf("sort result lost its owning group: focus=%s", m.focus)
	}
}

func TestProxiesGroupActionsFollowVisualOrder(t *testing.T) {
	for _, width := range []int{80, 160} {
		for _, expanded := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d/expanded=%t", width, expanded), func(t *testing.T) {
				m, _ := proxiesModel(t, width, 40)
				if !expanded {
					setProxyTestGroup(&m, "")
					m.layout()
				}
				actions := []struct{ id, icon string }{
					{"proxies.test.0", components.IconTest},
					{proxyLocatePrefix + "0", iconLocateProxy},
					{"proxies.sort.0", iconProxySortDefault},
				}
				var preceding layout.Region
				for _, action := range actions {
					hit := findTarget(t, m, action.id)
					row := strings.Split(m.screen, "\n")[hit.Y]
					face := ansi.Strip(ansi.Cut(row, hit.X, hit.X+hit.W))
					if !strings.Contains(face, action.icon) || preceding.W > 0 && (hit.Y != preceding.Y || hit.X < preceding.X+preceding.W) {
						t.Fatalf("%s is out of order or does not match its face: hit=%+v previous=%+v face=%q", action.id, hit, preceding, face)
					}
					preceding = hit
					m, _ = update(m, special(tea.KeyTab))
					if m.focus != action.id {
						t.Fatalf("Tab focused %s, want %s", m.focus, action.id)
					}
				}
				for _, id := range []string{actions[1].id, actions[0].id, "group.0"} {
					m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
					if m.focus != id {
						t.Fatalf("Shift+Tab focused %s, want %s", m.focus, id)
					}
				}
			})
		}
	}
}

func TestProxiesGroupActionsUseEquallySpacedCenteredFaces(t *testing.T) {
	for _, width := range []int{80, 160} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m, _ := proxiesModel(t, width, 40)
			bodyWidth := dashboardBodyWidth(m.dashboardOptions())
			columns := m.proxyHeaderColumns()
			for _, sort := range []struct{ order, face string }{
				{"default", "  " + iconProxySortDefault + "  "},
				{"name", " " + iconProxySortName + " "},
				{"delay", "  " + iconProxySortDelay + " "},
			} {
				m.sortProxies(sort.order)
				header := m.proxyGroupHeader(0, bodyWidth, columns)
				var previous layout.Region
				for _, action := range []struct{ id, face string }{
					{"proxies.test.0", "  " + components.IconTest + " "},
					{proxyLocatePrefix + "0", "  " + iconLocateProxy + "  "},
					{"proxies.sort.0", sort.face},
				} {
					hit := listSearchTarget(t, header.Targets, action.id)
					face := ansi.Strip(ansi.Cut(header.Lines[hit.Y], hit.X, hit.X+hit.W))
					if hit.W != 5 || hit.H != 1 || face != action.face ||
						previous.W > 0 && (hit.X != previous.X+previous.W || hit.Y != previous.Y) {
						t.Fatalf("%s sort: %s at %+v showed %q, want %q in the next five-cell slot after %+v", sort.order, action.id, hit, face, action.face, previous)
					}
					previous = hit
				}
			}

			idle := m.proxyGroupHeader(0, bodyWidth, columns)
			setProxyTestProgress(&m, "PROXY", 123, 964, true, false)
			running := m.proxyGroupHeader(0, bodyWidth, columns)
			for _, id := range []string{proxyLocatePrefix + "0", "proxies.sort.0"} {
				want := listSearchTarget(t, idle.Targets, id)
				if hit := listSearchTarget(t, running.Targets, id); hit != want {
					t.Fatalf("progress moved %s: got %+v, want %+v", id, hit, want)
				}
			}
			idleTest := listSearchTarget(t, idle.Targets, "proxies.test.0")
			test := listSearchTarget(t, running.Targets, idleTest.ID)
			progress := ansi.Strip(ansi.Cut(running.Lines[test.Y], test.X, test.X+test.W))
			if test.X >= idleTest.X || test.X+test.W != idleTest.X+idleTest.W || test.Y != idleTest.Y || !strings.Contains(progress, "123/964") {
				t.Fatalf("progress did not grow left from the idle control: idle=%+v running=%+v label=%q", idleTest, test, progress)
			}
		})
	}
}

func TestProxiesFoldedSortButtonCyclesInPlace(t *testing.T) {
	for _, width := range []int{80, 160} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m, _ := proxiesModel(t, width, 40)
			setProxyTestGroup(&m, "")
			m.focus = "group.0"
			m.layout()
			const id = "proxies.sort.0"
			before := findTarget(t, m, id)
			m, _ = click(m, before)
			for _, state := range []struct{ order, icon string }{
				{"name", iconProxySortName},
				{"delay", iconProxySortDelay},
				{"default", iconProxySortDefault},
			} {
				hit := findTarget(t, m, id)
				row := strings.Split(m.screen, "\n")[hit.Y]
				if m.menu.IsOpen() || m.proxySort("PROXY") != state.order || m.proxyGroupExpanded("PROXY") || m.focus != id ||
					hit.X != before.X || hit.Y != before.Y || hit.W != before.W ||
					!strings.Contains(ansi.Strip(ansi.Cut(row, hit.X, hit.X+hit.W)), state.icon) {
					t.Fatalf("folded group did not apply %s in its sort slot: sort=%s focus=%s hit=%+v row=%q", state.order, m.proxySort("PROXY"), m.focus, hit, ansi.Strip(row))
				}
				if state.order != "default" {
					m, _ = update(m, special(tea.KeyEnter))
				}
			}
			m.expandProxyGroup("PROXY")
			m.layout()
			if hit := findTarget(t, m, id); hit.X != before.X || hit.W != before.W {
				t.Fatalf("expanding the group shifted its sorting button: before=%+v after=%+v", before, hit)
			}
		})
	}
}

func TestProxiesStartingGroupTestExpandsUntilManuallyCollapsed(t *testing.T) {
	for _, width := range []int{160, 80} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m, backend := proxiesModel(t, width, 40)
			setProxyTestGroup(&m, "")
			m.layout()
			heading := findTarget(t, m, "group.1")
			test := findTarget(t, m, "proxies.test.1")
			if test.Tooltip.Text != m.tr("proxies.test.tooltip") || test.Tooltip.Owner != test.ID || !test.Tooltip.OnFocus {
				t.Fatalf("collapsed test button lost its tooltip: %+v", test)
			}
			row := strings.Split(m.screen, "\n")[test.Y]
			if face := strings.TrimSpace(ansi.Strip(ansi.Cut(row, test.X, test.X+test.W))); face != components.IconTest {
				t.Fatalf("collapsed test action displays %q, want %q", face, components.IconTest)
			}
			m, cmd := click(m, test)
			defer m.stopProxyTests()
			if cmd == nil || !m.proxyGroupTesting("AUTO") ||
				!m.proxyGroupExpanded("AUTO") || !hasAction(m.targets, "node.1.0") || backend.selections != 0 {
				t.Fatalf("starting the test did not open the owning group: focus=%s", m.focus)
			}
			if m.proxiesNarrow() {
				if m.focus != "node.1.1" || hasAction(m.targets, "group.0") || !hasAction(m.targets, "proxies.directory") {
					t.Fatalf("narrow test did not enter the member page at its current node: focus=%s", m.focus)
				}
			} else if findTarget(t, m, heading.ID).Y != heading.Y || m.focus != heading.ID {
				t.Fatalf("wide test moved the heading or focus: focus=%s", m.focus)
			}

			m, _ = click(m, findTarget(t, m, heading.ID))
			group := m.proxies.latency.groups["AUTO"]
			result := proxyTestResult(t, &m, "AUTO", "HK 01", group.id, 44)
			result.Total, result.Completed = 4, 1
			m.applyProxyDelayUpdates([]app.ProxyDelayRunUpdate{result})
			m.layout()
			if !m.proxyGroupTesting("AUTO") || m.hasExpandedProxyGroups() || hasAction(m.targets, "node.1.0") {
				t.Fatal("a result interrupted testing or reopened the manually collapsed group")
			}
			cancel := findTarget(t, m, test.ID)
			row = strings.Split(m.screen, "\n")[cancel.Y]
			if !strings.Contains(ansi.Strip(ansi.Cut(row, cancel.X, cancel.X+cancel.W)), "1/4") {
				t.Fatal("collapsed test button did not show the updated progress")
			}
			m, _ = click(m, cancel)
			if m.proxyGroupTesting("AUTO") || !m.proxies.latency.groups["AUTO"].canceled || m.hasExpandedProxyGroups() {
				t.Fatal("clicking cancel did not stop the test in the collapsed directory")
			}
		})
	}
}

func TestProxiesTestShortcutOpensCollapsedSearchResult(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	m, _ = update(m, key("/"))
	m, _ = update(m, tea.PasteMsg{Content: "AUTO"})
	m, _ = update(m, special(tea.KeyEnter))
	heading := findTarget(t, m, "group.1")
	m, _ = click(m, heading)
	if m.proxyGroupExpanded("AUTO") {
		t.Fatal("fixture did not collapse the matching group")
	}
	m, _ = update(m, key("T"))
	defer m.stopProxyTests()
	if !m.proxyGroupTesting("AUTO") || !m.proxyGroupExpanded("AUTO") || !hasAction(m.targets, "node.1.0") {
		t.Fatal("test shortcut did not reveal the collapsed search result")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.proxySearchQuery() != "" || m.proxyGroupExpanded("AUTO") || !m.proxyGroupExpanded("PROXY") {
		t.Fatal("testing a search result changed the original directory's expansion")
	}
}

func TestProxiesTestButtonsBindTheOwnerAndKeepOtherGroupsRunning(t *testing.T) {
	m, _ := proxiesModel(t, 160, 70)
	m.expandProxyGroup("AUTO")
	m.focus = "group.0"
	m.layout()
	before := cloneProxyExpansion(m.proxies.expanded)
	m, cmd := click(m, findTarget(t, m, "proxies.test.1"))
	if cmd == nil || !m.proxyGroupTesting("AUTO") || m.proxyGroupTesting("PROXY") || !reflect.DeepEqual(m.proxies.expanded, before) {
		t.Fatal("test button used the previously active group")
	}
	defer m.stopProxyTests()
	oldID := m.proxies.latency.groups["AUTO"].id
	m, _ = click(m, findTarget(t, m, "proxies.test.0"))
	if !m.proxyGroupTesting("AUTO") || !m.proxyGroupTesting("PROXY") || !reflect.DeepEqual(m.proxies.expanded, before) {
		t.Fatal("starting another test replaced existing work or changed browsing")
	}
	for _, gi := range []int{0, 1} {
		header := ansi.Strip(strings.Join(m.proxyGroupHeader(gi, dashboardBodyWidth(m.dashboardOptions()), m.proxyHeaderColumns()).Lines, "\n"))
		if !strings.Contains(header, m.tr("proxies.cancel_test")) {
			t.Fatalf("group %d lost its cancellation action: %q", gi, header)
		}
	}
	m, _ = click(m, findTarget(t, m, "proxies.test.1"))
	if m.proxyGroupTesting("AUTO") || !m.proxyGroupTesting("PROXY") {
		t.Fatal("canceling one group affected another")
	}
	late := proxyTestResult(t, &m, "AUTO", "HK 01", oldID, 777)
	m.applyProxyDelayUpdates([]app.ProxyDelayRunUpdate{late})
	if len(m.proxies.latency.samples) != 0 {
		t.Fatal("a canceled group's late measurement reached the new run")
	}
}

func TestProxiesTestProgressUsesOnlyTheGroupHeader(t *testing.T) {
	for _, width := range []int{160, sidebarMinWidth, 80, 52, 40, 32} {
		for _, lang := range []string{i18n.Chinese, i18n.English} {
			t.Run(fmt.Sprint(width, "/", lang), func(t *testing.T) {
				m, _ := proxiesModel(t, width, 40)
				m.locale = i18n.New(lang)
				m.sortProxies("delay")
				bodyWidth := dashboardBodyWidth(m.dashboardOptions())
				initial, initialHits := m.proxiesBody(bodyWidth)
				rows := strings.Count(initial, "\n")
				first := listSearchTarget(t, initialHits, "node.0.0")
				var fixedActions []layout.Region
				for _, hit := range initialHits {
					if hit.ID == proxyLocatePrefix+"0" || hit.ID == "proxies.sort.0" {
						fixedActions = append(fixedActions, hit)
					}
				}
				for _, state := range []struct {
					status      string
					done, total int
				}{
					{"testing", 9, 47},
					{"testing", 10, 47},
					{"testing", 123, 964},
					{"canceled", 10, 47},
					{"canceled", 123, 964},
					{"done", 964, 964},
				} {
					setProxyTestProgress(&m, "PROXY", state.done, state.total, state.status == "testing", state.status == "canceled")
					body, hits := m.proxiesBody(bodyWidth)
					assertRegions(t, hits, bodyWidth, rows+1)
					firstNow := listSearchTarget(t, hits, first.ID)
					test := listSearchTarget(t, hits, "proxies.test.0")
					if firstNow != first || strings.Count(body, "\n") != rows || test.Y >= first.Y {
						t.Fatalf("%s %d/%d moved grid or progress outside header", state.status, state.done, state.total)
					}
					for _, want := range fixedActions {
						if got := listSearchTarget(t, hits, want.ID); got != want || test.X+test.W > got.X {
							t.Fatalf("%s %d/%d moved or covered %s: got %+v, want %+v; test=%+v", state.status, state.done, state.total, want.ID, got, want, test)
						}
					}
					count := fmt.Sprintf("%d/%d", state.done, state.total)
					line := strings.Split(body, "\n")[test.Y]
					action := ansi.Strip(ansi.Cut(line, test.X, test.X+test.W))
					if !m.proxiesNarrow() {
						idle := ansi.Strip(strings.Split(initial, "\n")[test.Y])
						x := proxyLabelColumn(t, ansi.Strip(line), "Selector")
						if x != proxyLabelColumn(t, idle, "Selector") || x+len("Selector") >= test.X {
							t.Fatalf("progress displaced or covered the type: %q", ansi.Strip(line))
						}
					}
					if state.status == "done" {
						if test.Tooltip.Text != m.tr("proxies.test.tooltip") || test.Tooltip.Owner != test.ID || !test.Tooltip.OnFocus {
							t.Fatalf("idle lightning button lost its tooltip: %+v", test)
						}
						if !strings.Contains(action, components.IconTest) || body != initial || !reflect.DeepEqual(hits, initialHits) {
							t.Fatalf("completed group did not restore idle controls: %s", ansi.Strip(line))
						}
						continue
					}
					if test.Tooltip.Text != "" {
						t.Fatalf("%s label offered the idle lightning tooltip", state.status)
					}
					if !strings.Contains(action, count) || strings.Count(ansi.Strip(body), count) != 1 {
						t.Fatalf("%s did not place %s once in its action: %s", state.status, count, ansi.Strip(line))
					}
				}
			})
		}
	}
}

func TestWideProxyHeaderFitsLocalizedProgressForLargeGroups(t *testing.T) {
	for _, width := range []int{sidebarMinWidth, 160} {
		for _, lang := range []string{i18n.Chinese, i18n.English} {
			t.Run(fmt.Sprintf("%d/%s", width, lang), func(t *testing.T) {
				m, _ := proxiesModel(t, width, 40)
				m.locale = i18n.New(lang)
				group := &m.snapshot.Groups[0]
				const total = 12345
				group.All = append(group.All, make([]string, total-len(group.All))...)
				bodyWidth := dashboardBodyWidth(m.dashboardOptions())
				headerLine := func() string {
					header := m.proxyGroupHeader(0, bodyWidth, m.proxyHeaderColumns())
					return ansi.Strip(header.Lines[m.proxyHeaderPadding()])
				}
				typeX := proxyLabelColumn(t, headerLine(), group.Type)
				for _, completed := range []int{99, 100, 10000} {
					for _, canceled := range []bool{false, true} {
						setProxyTestProgress(&m, group.Name, completed, total, !canceled, canceled)
						want := fmt.Sprintf("%s %d/%d", m.tr("proxies.cancel_test"), completed, total)
						if canceled {
							want = m.tr("proxies.test.canceled", completed, total)
						}
						line := headerLine()
						if !strings.Contains(line, want) || proxyLabelColumn(t, line, group.Type) != typeX {
							t.Fatalf("expected %q after the fixed type column %d: %q", want, typeX, line)
						}
					}
				}
			})
		}
	}
}

func TestProxiesGroupIssuesCountOnlyAcceptedResultsFromThisRun(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	m.testProxyGroup()
	defer m.stopProxyTests()
	group := m.proxies.latency.groups["PROXY"]
	stale := proxyTestResult(t, &m, "PROXY", "HK 01", group.id-1, 0)
	stale.Targets[0].State = app.ProxyDelayTimeout
	m.applyProxyDelayUpdates([]app.ProxyDelayRunUpdate{stale})
	nodes := m.proxies.latency.directory.Group("PROXY")
	for i, target := range nodes {
		result := proxyTestResult(t, &m, "PROXY", target.Name, group.id, 55)
		switch target.Name {
		case "HK 01":
			result.Targets[0].State = app.ProxyDelayTimeout
		case "HK 02":
			result.Targets[0].State = app.ProxyDelayFailed
		case "JP 01":
			result.Targets[0].State = app.ProxyDelayError
		case "SG 01":
			result.Targets[0].State = app.ProxyDelayCancelled
		}
		result.Total, result.Completed, result.Done = group.total, i+1, i == len(nodes)-1
		m.applyProxyDelayUpdates([]app.ProxyDelayRunUpdate{result})
	}
	group = m.proxies.latency.groups["PROXY"]
	if group.timeouts != 1 || group.failures != 1 || len(m.notification.items) != 0 {
		t.Fatalf("unexpected issue counts or mixed-result notification: %+v", m.notification.items)
	}
}

func TestProxyGroupToastRequiresAnIssueForEveryTestedNode(t *testing.T) {
	for _, tc := range []struct {
		nodes []string
		want  string
	}{
		{[]string{"timeout", "failed"}, "1 timed out · 1 failed"},
		{[]string{"timeout", "timeout"}, "2 timed out"},
		{[]string{"failed", "failed"}, "2 failed"},
		{[]string{"success", "failed"}, ""},
		{[]string{"success", "success"}, ""},
		{[]string{"canceled", "failed"}, ""},
	} {
		t.Run(strings.Join(tc.nodes, "-"), func(t *testing.T) {
			m, _ := proxiesModel(t, 160, 40)
			group := &m.snapshot.Groups[0]
			group.All = []string{"HK 01", "HK 02", "REJECT"}
			prepareProxyTestDirectory(&m)
			m.testProxyGroup()
			defer m.stopProxyTests()
			id := m.proxies.latency.groups[group.Name].id
			for i, state := range tc.nodes {
				event := proxyTestResult(t, &m, group.Name, group.All[i], id, 42)
				switch state {
				case "canceled":
					event.Targets[0].State = app.ProxyDelayCancelled
				default:
					event.Targets[0].State = app.ProxyDelayState(state)
				}
				event.Total, event.Completed, event.Done = len(tc.nodes), i+1, i == len(tc.nodes)-1
				m.applyProxyDelayUpdates([]app.ProxyDelayRunUpdate{event})
			}
			if tc.want == "" {
				if len(m.notification.items) != 0 {
					t.Fatalf("unwanted summary: %+v", m.notification.items)
				}
				return
			}
			want := m.tr("proxies.test.no_latency", group.Name) + "\n" + tc.want
			if len(m.notification.items) != 1 || m.notification.items[0].Message != want {
				t.Fatalf("want %q, got %+v", want, m.notification.items)
			}
			m.layout()
			m.syncNotificationTimers(time.Now())
			item := m.notification.items[0]
			m.expireNotification(notificationExpiredMsg{id: item.ID, generation: item.generation})
			if len(m.notification.items) != 0 {
				t.Fatal("expired group test persisted")
			}
		})
	}
}

func TestProxiesGroupHidesInapplicableTools(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	g := &m.snapshot.Groups[0]
	for _, members := range [][]string{nil, {"REJECT"}, {"DIRECT"}, {"DIRECT", "REJECT"}} {
		g.All = members
		prepareProxyTestDirectory(&m)
		header := m.proxyGroupHeader(0, 130, m.proxyHeaderColumns())
		if hasAction(header.Targets, "proxies.test.0") != (indexOf(members, "DIRECT") >= 0) || hasAction(header.Targets, "proxies.sort.0") != (len(members) > 1) {
			t.Fatalf("wrong group actions for %v: %+v", members, header.Targets)
		}
	}
	m.proxies.search.SetValue("DIRECT")
	header := m.proxyGroupHeader(0, 130, m.proxyHeaderColumns())
	if hasAction(header.Targets, "proxies.sort.0") || !strings.Contains(ansi.Strip(strings.Join(header.Lines, "\n")), iconProxySortDefault) {
		t.Fatal("a single search match did not keep the inactive sort symbol")
	}
	m, _ = update(m, key("s"))
	if m.menu.IsOpen() || m.proxySort("PROXY") != "default" {
		t.Fatal("keyboard shortcut applied sorting for a single match")
	}
}

func TestProxiesUntestableGroupShortcutPreservesRunningTest(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	m.focus = "node.0.1"
	shiftT := tea.KeyPressMsg{Code: 't', Mod: tea.ModShift}
	m, cmd := update(m, shiftT)
	if cmd == nil || !m.proxyGroupTesting("PROXY") {
		t.Fatal("T did not start a group test from its focused member")
	}
	defer m.stopProxyTests()
	id := m.proxies.latency.groups["PROXY"].id
	shiftT.Text, shiftT.IsRepeat = "T", true
	m, _ = update(m, shiftT)
	if !m.proxyGroupTesting("PROXY") {
		t.Fatal("repeating T canceled the just-started group test")
	}
	m.snapshot.Groups[1].All = []string{"REJECT"}
	prepareProxyTestDirectory(&m)
	m.focus = "group.1"
	m, _ = update(m, key("T"))
	if !m.proxyGroupTesting("PROXY") || m.proxies.latency.groups["PROXY"].id != id {
		t.Fatal("attempting to test an ineligible group canceled the active group")
	}
	if m.proxyGroupExpanded("AUTO") {
		t.Fatal("the shortcut opened an ineligible group")
	}
	m.focus = "group.0"
	m, _ = update(m, key("T"))
	if m.proxyGroupTesting("PROXY") {
		t.Fatal("the running group could not cancel its own test")
	}
}

func TestProxiesReferenceReturnRestoresAllOpenGroups(t *testing.T) {
	m, _ := proxiesModel(t, 160, 80)
	m.expandProxyGroup("ChatGPT")
	m.focus = "node.0.0"
	m.layout()
	before := cloneProxyExpansion(m.proxies.expanded)
	m.proxyActivate("proxies.reference.0.0")
	if !m.proxyGroupExpanded("AUTO") || !m.proxyGroupExpanded("PROXY") || !m.proxyGroupExpanded("ChatGPT") {
		t.Fatalf("following a reference collapsed another group: %+v", m.proxies.expanded)
	}
	m.expandProxyGroup("YouTube")
	if !m.proxyBack() || !reflect.DeepEqual(m.proxies.expanded, before) || m.proxies.activeGroup != "PROXY" {
		t.Fatalf("return lost the original expansion set: expanded=%+v want=%+v active=%s", m.proxies.expanded, before, m.proxies.activeGroup)
	}
	if m.focus != "node.0.0" {
		t.Fatalf("return lost its original control: focus=%s", m.focus)
	}
}

func TestProxiesNarrowDirectoryPreservesWideExpansion(t *testing.T) {
	m, _ := proxiesModel(t, 160, 70)
	m.expandProxyGroup("AUTO")
	m.focus = "group.1"
	m.layout()
	before := cloneProxyExpansion(m.proxies.expanded)
	m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	groups := m.visibleProxyGroups()
	if len(groups) != 1 || m.snapshot.Groups[groups[0]].Name != "AUTO" {
		t.Fatalf("narrow members mixed multiple groups: %v", groups)
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.proxies.activeGroup != "" || !reflect.DeepEqual(m.proxies.expanded, before) {
		t.Fatalf("narrow directory erased the wide expansion set: active=%s expanded=%+v", m.proxies.activeGroup, m.proxies.expanded)
	}
	m, _ = update(m, tea.WindowSizeMsg{Width: 160, Height: 70})
	if !m.proxyGroupExpanded("PROXY") || !m.proxyGroupExpanded("AUTO") || !hasAction(m.targets, "node.0.0") || !hasAction(m.targets, "node.1.0") {
		t.Fatalf("returning to wide mode lost open groups: %+v", m.proxies.expanded)
	}
}

func TestProxiesExpansionAndSortFollowGroupNamesUntilSourceChanges(t *testing.T) {
	for _, change := range []string{"source", "mode"} {
		t.Run(change, func(t *testing.T) {
			m, _ := proxiesModel(t, 160, 70)
			m.expandProxyGroup("AUTO")
			m.focus = "group.1"
			m.sortProxies("name")
			m.snapshot.Groups[0], m.snapshot.Groups[1] = m.snapshot.Groups[1], m.snapshot.Groups[0]
			m.syncProxies()
			if !m.proxyGroupExpanded("PROXY") || !m.proxyGroupExpanded("AUTO") || m.proxySort("AUTO") != "name" {
				t.Fatal("reordering changed the expansion or sort owner")
			}
			m.snapshot.Groups = append(m.snapshot.Groups[:1], m.snapshot.Groups[2:]...)
			m.syncProxies()
			if m.proxies.expanded["PROXY"] || !m.proxyGroupExpanded("AUTO") {
				t.Fatalf("removed group retained expansion or erased another: %+v", m.proxies.expanded)
			}
			if change == "source" {
				m.snapshot.Generation += "-new"
			} else {
				m.snapshot.Mode.Actual = "global"
			}
			m.syncProxies()
			if m.hasExpandedProxyGroups() || m.proxies.activeGroup != "" || m.proxySort("AUTO") != "default" {
				t.Fatalf("%s change retained the previous groups: expanded=%+v active=%s sorts=%+v", change, m.proxies.expanded, m.proxies.activeGroup, m.proxies.sorts)
			}
		})
	}
}

func TestProxiesExpandedHeaderEndsBeforeItsMembers(t *testing.T) {
	for _, edge := range []string{"top", "text", "bottom", "bottom without color", "plain gutter", "card edge"} {
		t.Run(edge, func(t *testing.T) {
			m, _ := proxiesModel(t, 160, 70)
			m.noColor = edge == "bottom without color" || edge == "plain gutter"
			m.expandProxyGroup("AUTO")
			m.focus = "group.0"
			m.layout()
			width := dashboardBodyWidth(m.dashboardOptions())
			header := m.proxyGroupHeader(0, width, m.proxyHeaderColumns())
			if len(header.Lines) != 3 || strings.TrimSpace(ansi.Strip(header.Lines[0])) != "" ||
				strings.TrimSpace(ansi.Strip(header.Lines[2])) != "" {
				t.Fatal("expanded header should have symmetric padding around the name")
			}
			content := ansi.Strip(header.Lines[1])
			arrow := strings.LastIndex(content, iconExpanded)
			if !strings.HasPrefix(content, components.IconFocus+" PROXY") || arrow < 0 || ansi.StringWidth(content[:arrow]) < width/2 {
				t.Fatalf("header kept a left disclosure arrow: %q", content)
			}
			assertRegions(t, header.Targets, width, len(header.Lines))
			for i, hit := range header.Targets {
				for _, other := range header.Targets[i+1:] {
					if layout.Overlap(hit, other) {
						t.Fatalf("header button overlaps its folding region: %+v / %+v", hit, other)
					}
				}
			}
			left, right, top, bottom := m.width, 0, m.height, 0
			for _, hit := range m.targets {
				if hit.ID == "group.0" {
					left, right = min(left, hit.X), max(right, hit.X+hit.W)
					top, bottom = min(top, hit.Y), max(bottom, hit.Y+hit.H)
				}
			}
			x, y := right-1, top
			switch edge {
			case "text":
				y = top + 1
			case "bottom", "bottom without color":
				y = bottom - 1
			case "plain gutter", "card edge":
				x = findTarget(t, m, "node.0.1").X
				y = bottom
			}
			m, _ = update(m, tea.MouseMotionMsg{X: x, Y: y})
			wantHover := "group.0"
			if edge == "plain gutter" {
				wantHover = ""
			} else if edge == "card edge" {
				wantHover = "node.0.1"
			}
			if m.hover != wantHover {
				t.Fatalf("%s hover = %q, want %q", edge, m.hover, wantHover)
			}
			m, _ = update(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
			if edge == "card edge" && m.proxies.pendingNode != "HK 01" || edge == "plain gutter" && m.busy {
				t.Fatalf("clicking %s misrouted the selection: pending=%s busy=%t", edge, m.proxies.pendingNode, m.busy)
			}
			if m.proxyGroupExpanded("PROXY") != (edge == "plain gutter" || edge == "card edge") || !m.proxyGroupExpanded("AUTO") {
				t.Fatalf("clicking %s changed the wrong group: expanded=%+v bounds=%v", edge, m.proxies.expanded, []int{left, right, top, bottom})
			}
		})
	}
	m, _ := proxiesModel(t, 160, 20)
	if rows := len(m.proxyGroupHeader(0, dashboardBodyWidth(m.dashboardOptions()), m.proxyHeaderColumns()).Lines); rows != 1 {
		t.Fatalf("short window retained padded group headings: rows=%d", rows)
	}
}

func TestProxiesEachOpenGroupKeepsItsOwnHeaderActions(t *testing.T) {
	m, _ := proxiesModel(t, 160, 70)
	for _, gi := range []int{0, 1} {
		m.expandProxyGroup(m.snapshot.Groups[gi].Name)
		m.focus = fmt.Sprintf("group.%d", gi)
		m.sortProxies("delay")
	}
	_, hits := m.proxiesBody(dashboardBodyWidth(m.dashboardOptions()))
	for _, gi := range []int{0, 1} {
		for _, kind := range []string{"test", "sort"} {
			id := fmt.Sprintf("proxies.%s.%d", kind, gi)
			if !hasAction(hits, id) {
				t.Fatalf("open group lost its independent action: %s", id)
			}
		}
	}
}

func TestProxiesGroupActionFocusSurvivesLiveReordering(t *testing.T) {
	for _, kind := range []string{"sort", "test"} {
		t.Run(kind, func(t *testing.T) {
			m, _ := proxiesModel(t, 160, 70)
			m.expandProxyGroup("AUTO")
			m.focus = "group.1"
			if kind == "sort" {
				m.sortProxies("delay")
			}
			m.focus = fmt.Sprintf("proxies.%s.1", kind)
			m.layout()
			m.snapshot.Groups[1], m.snapshot.Groups[2] = m.snapshot.Groups[2], m.snapshot.Groups[1]
			m.layout()
			want := fmt.Sprintf("proxies.%s.2", kind)
			if m.focus != want || !hasAction(m.targets, want) || m.pageViews["proxies"].group != "AUTO" {
				t.Fatalf("group action followed a stale row index: focus=%s state=%+v", m.focus, m.pageViews["proxies"])
			}
		})
	}
}

func TestProxiesGlobalReferenceChainRestoresEachLevel(t *testing.T) {
	m, _ := proxiesModel(t, 160, 90)
	m.snapshot.Mode.Actual = "global"
	m.syncProxies()
	m.expandProxyGroup("GLOBAL")
	m.focus = "node.8.0"
	m.proxyActivate("proxies.reference.8.0")
	m.proxyActivate("proxies.reference.0.0")
	var visible []string
	for _, gi := range m.visibleProxyGroups() {
		visible = append(visible, m.snapshot.Groups[gi].Name)
	}
	if !reflect.DeepEqual(visible, []string{"AUTO"}) {
		t.Fatalf("following another global reference mixed in earlier groups: %v", visible)
	}
	if !m.proxyBack() || m.proxies.activeGroup != "PROXY" || !m.proxyGroupExpanded("GLOBAL") || !m.proxyGroupExpanded("PROXY") || m.proxyGroupExpanded("AUTO") {
		t.Fatalf("return did not restore the previous global reference level: active=%s expanded=%+v", m.proxies.activeGroup, m.proxies.expanded)
	}
	if !m.proxyBack() || m.proxies.activeGroup != "GLOBAL" || !m.proxyGroupExpanded("GLOBAL") || m.proxyGroupExpanded("PROXY") {
		t.Fatalf("second return did not restore the global origin: active=%s expanded=%+v", m.proxies.activeGroup, m.proxies.expanded)
	}
}
