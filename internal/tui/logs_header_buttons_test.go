package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func TestLogsHeaderButtonsStayOnOneRow(t *testing.T) {
	m := redesignedLogsModel(120, 32, 8)
	defer m.stopRuntime()
	m.colorProfile, m.noColor = colorprofile.TrueColor, false
	m.layout()
	search := findTarget(t, m, "logs.search")
	for _, id := range []string{"logs.clear", "logs.follow"} {
		hit := findTarget(t, m, id)
		g := dashboardGeometry(m.dashboardOptions())
		if hit.Y != g.headerY || hit.H != 1 || hit.InputWidth != 0 {
			t.Fatalf("%s must be a button on one row: %+v", id, hit)
		}
		stops := 0
		for _, stop := range m.focusTargets() {
			if stop.ID == id {
				stops++
			}
		}
		if stops != 1 {
			t.Fatalf("%s has %d keyboard stops", id, stops)
		}
		screen := themeViewCells(m)
		x, y := hit.X+hit.W-1, hit.Y
		above, face, below := screen.CellAt(x, y-1), screen.CellAt(x, y), screen.CellAt(x, y+1)
		if above.Content != " " || below.Content != " " || above.Style.Bg != below.Style.Bg ||
			face.Style.Bg == nil || face.Style.Bg == above.Style.Bg {
			t.Fatalf("%s must paint only its shallow face: %+v %+v %+v", id, above, face, below)
		}
	}
	m.noColor = true
	m.layout()
	if got := findTarget(t, m, "logs.search"); got != search {
		t.Fatalf("color fallback displaced search: %+v → %+v", search, got)
	}
	for _, size := range [][2]int{{120, 24}, {60, 32}} {
		m.width, m.height = size[0], size[1]
		m.layout()
		for _, id := range []string{"logs.clear", "logs.follow"} {
			if hit := findTarget(t, m, id); hit.H != 1 {
				t.Fatalf("%dx%d must keep %s on one row: %+v", size[0], size[1], id, hit)
			}
		}
	}
}

func TestLogsHeaderButtonsOnlyActivateOnTheirRow(t *testing.T) {
	m := redesignedLogsModel(160, 32, 10)
	defer m.stopRuntime()
	m.colorProfile, m.noColor = colorprofile.TrueColor, false
	m.locale = i18n.New(i18n.English)
	m.layout()
	follow, clear := findTarget(t, m, "logs.follow"), findTarget(t, m, "logs.clear")
	generation, ctx := m.runtime.generation, m.runtime.ctx
	for _, hit := range []layout.Region{clear, follow} {
		for _, dy := range []int{-1, 1} {
			m, _ = update(m, tea.MouseClickMsg{X: hit.X + hit.W/2, Y: hit.Y + dy, Button: tea.MouseLeft})
		}
	}
	if m.logs.Paused() || m.logs.RetainedCount() != 10 {
		t.Fatal("click on the old edge rows activated a log button")
	}
	m, _ = click(m, follow)
	if !m.logs.Paused() {
		t.Fatal("the button row did not pause")
	}
	if resume, gotClear := findTarget(t, m, "logs.follow"), findTarget(t, m, "logs.clear"); resume != follow || gotClear != clear {
		t.Fatalf("switching Pause to Resume shifted the buttons: %+v %+v → %+v %+v", follow, clear, resume, gotClear)
	}
	m, _ = click(m, clear)
	if m.logs.FrozenCount() != 0 || m.logs.RetainedCount() != 0 || !m.logs.Paused() ||
		hasAction(m.targets, "logs.clear") || m.runtime.generation != generation || ctx.Err() != nil {
		t.Fatal("clear should remove only cached logs, preserve capture and pause, and then become disabled")
	}
	m, _ = click(m, findTarget(t, m, "logs.follow"))
	if m.logs.Paused() {
		t.Fatal("the button row did not resume display")
	}
}
