package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/components"
	proxies "github.com/nelvko/lazyclash/internal/tui/pages/proxies"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestProxyReferenceCardUsesAPITypeInBothLanguages(t *testing.T) {
	for _, tc := range []struct{ language, distributed string }{
		{"en", "No fixed single node"},
		{"zh-Hans", "无固定单一节点"},
	} {
		m, _ := proxiesModel(t, 160, 40)
		m.locale = i18n.New(tc.language)
		group := &m.snapshot.Groups[1]
		for _, kind := range []string{"Selector", "URLTest", "Fallback", "LoadBalance", "Relay", "FutureGroup"} {
			group.Type = kind
			summary := "HK 02"
			if kind == "LoadBalance" || kind == "Relay" {
				summary = tc.distributed
			}
			line := m.proxyFrame().Node(0, 0, 50).Lines[m.proxyFrame().CardPadding()+1]
			if !strings.Contains(ansi.Strip(line), kind+" · "+summary) {
				t.Fatalf("%s reference card missing %q or its summary: %q", tc.language, kind, ansi.Strip(line))
			}
			screen := uv.NewScreenBuffer(50, 1)
			uv.NewStyledString(line).Draw(screen, screen.Bounds())
			memberColor := theme.Foreground // The fixture selects this reference card in its parent.
			if summary == tc.distributed {
				memberColor = theme.ProxyNodeEmphasizedMeta
			}
			expectThemeColor(t, "group type", screen.CellAt(proxies.NodeInset, 0).Style.Fg, theme.ProxyNodeEmphasizedMeta)
			expectThemeColor(t, "group summary", screen.CellAt(proxies.NodeInset+ansi.StringWidth(kind+" · "), 0).Style.Fg, memberColor)
		}
	}
}

func TestProxyReferenceCardEmphasizesOnlyMemberNames(t *testing.T) {
	m, _ := proxiesModel(t, 80, 24)
	m.snapshot.Groups[0].Now = "HK 01"
	group := &m.snapshot.Groups[1]
	for _, tc := range []struct{ now, summary, color string }{
		{"HK 02", "HK 02", theme.ProxyCurrentMember},
		{"", "No current selection", theme.Muted},
		{"AUTO", "Reference cycle", theme.Muted},
	} {
		group.Now = tc.now
		line := m.proxyFrame().Node(0, 0, 42).Lines[m.proxyFrame().CardPadding()+1]
		x := proxyLabelColumn(t, ansi.Strip(line), tc.summary)
		screen := uv.NewScreenBuffer(42, 1)
		uv.NewStyledString(line).Draw(screen, screen.Bounds())
		expectThemeColor(t, tc.summary, screen.CellAt(x, 0).Style.Fg, tc.color)
		expectThemeColor(t, "separator", screen.CellAt(x-2, 0).Style.Fg, theme.Muted)
	}
}

func TestProxySearchByGroupType(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	m.locale = i18n.New("zh-Hans")
	auto := m.snapshot.Groups[1]
	parent := m.snapshot.Groups[0]
	for _, query := range []string{"自动选择", "URL-TEST", "URLTest"} {
		m.proxies.Search.SetValue(query)
		if got := m.proxyFrame().Members(auto); len(got) != len(auto.All) {
			t.Fatalf("%q matched %d of the group's %d members", query, len(got), len(auto.All))
		}
		got := m.proxyFrame().Members(parent)
		if len(got) != 1 || parent.All[got[0]] != auto.Name {
			t.Fatalf("%q should match only the reference in the parent group, got %v", query, got)
		}
	}
	m.proxies.Search.SetValue("HK 02")
	if m.proxyFrame().SearchMatchesNode(m.proxyFrame().Query(), parent.Name, auto.Name) {
		t.Fatal("searching for a selected node also matched its group reference")
	}
}

// Use the rendered cell position because the type is ordinary group-header text.
func proxyLabelColumn(t *testing.T, line, label string) int {
	t.Helper()
	before, _, found := strings.Cut(line, label)
	if !found {
		t.Fatalf("missing proxy label %q in %q", label, line)
	}
	return ansi.StringWidth(before)
}

func TestProxyTypeHoverHighlightsItsGroupWithoutShowingText(t *testing.T) {
	for _, test := range []struct {
		name, label, groupID string
		width                int
	}{
		{"wide", "Relay", "group.0", 160},
		{"narrow", "URLTest", "group.1", 80},
	} {
		t.Run(test.name, func(t *testing.T) {
			m, backend := proxiesModel(t, test.width, 40)
			m.locale = i18n.New("zh-Hans")
			m.snapshot.Groups[0].Type = "Relay"
			if m.proxyFrame().Narrow() {
				setProxyTestGroup(&m, "")
			} else {
				m.focus = "group.1"
			}
			m.layout()
			group := findTarget(t, m, test.groupID)
			y := group.Y + m.proxyFrame().HeaderPadding()
			if m.proxyFrame().Narrow() {
				y++
			}
			plain := ansi.Strip(m.screen)
			x := proxyLabelColumn(t, strings.Split(plain, "\n")[y], test.label)
			focus := m.focus
			before := themeViewCells(m)
			m, _ = update(m, tea.MouseMotionMsg{X: x, Y: y})
			if m.hover != group.ID || m.focus != focus || ansi.Strip(m.screen) != plain {
				t.Fatalf("hovering %s changed the text or keyboard focus, or missed its group: hover=%s focus=%s", test.label, m.hover, m.focus)
			}
			after := themeViewCells(m)
			right := group.X + dashboardBodyWidth(m.dashboardOptions()) - 1
			for row := group.Y; row < group.Y+group.H; row++ {
				for _, col := range []int{group.X, x, right} {
					if after.CellAt(col, row).Style.Bg == before.CellAt(col, row).Style.Bg {
						t.Fatalf("group hover did not highlight cell (%d, %d)", col, row)
					}
				}
			}
			m, _ = update(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
			if m.proxyFrame().Narrow() {
				if m.proxies.ActiveGroup != "AUTO" || !hasAction(m.targets, "node.1.0") {
					t.Fatal("clicking the type on the second line did not open the group's members")
				}
			} else if m.proxyFrame().ExpandedGroup("PROXY") || m.focus != group.ID {
				t.Fatal("clicking the type in an open header did not fold and focus its group")
			}
			if backend.selections != 0 {
				t.Fatal("clicking the group type selected a node")
			}
		})
	}
}

func TestNarrowGroupHeaderKeepsNodeAndTypeAligned(t *testing.T) {
	for _, width := range []int{32, 48, 51, 52, 80, sidebarMinWidth - 1} {
		m, _ := proxiesModel(t, width, 40)
		node := "HK 02"
		if width >= 51 {
			node = "东京转发节点 03"
			g := &m.snapshot.Groups[0]
			g.Now = node
			g.All = append(g.All, node)
		}
		m.locale = i18n.New("zh-Hans")
		setProxyTestGroup(&m, "")
		var foldedNodeX int
		for _, expanded := range []bool{false, true} {
			if expanded {
				setProxyTestGroup(&m, "PROXY")
			}
			m.focus = "group.0"
			m.layout()
			group := findTarget(t, m, "group.0")
			rows := strings.Split(ansi.Strip(m.screen), "\n")
			y := group.Y + m.proxyFrame().HeaderPadding()
			nameX := proxyLabelColumn(t, rows[y], "PROXY")
			nodeX := proxyLabelColumn(t, rows[y], node)
			if expanded && nodeX != foldedNodeX {
				t.Fatalf("width %d: expanding moved node from %d to %d", width, foldedNodeX, nodeX)
			}
			foldedNodeX = nodeX
			typeX := proxyLabelColumn(t, rows[y+1], "Selector")
			if typeX != nameX || nodeX <= nameX || strings.Contains(rows[y], "Selector") {
				t.Fatalf("width %d, expanded %t: incorrect group header: %q", width, expanded, rows[y:y+2])
			}
			expectThemeColor(t, "folded type", themeViewCells(m).CellAt(typeX, y+1).Style.Fg, theme.Muted)
			for _, action := range []struct{ id, icon string }{
				{"proxies.test.0", components.IconTest},
				{proxies.LocatePrefix + "0", proxies.IconLocate},
				{"proxies.sort.0", proxies.IconSortDefault},
			} {
				target := findTarget(t, m, action.id)
				face := ansi.Cut(rows[target.Y], target.X, target.X+target.W)
				if target.Y != y+1 || !strings.Contains(face, action.icon) {
					t.Fatalf("width %d: %s misses second-row icon: %q at row %d", width, action.id, face, target.Y)
				}
			}
		}
	}
}
