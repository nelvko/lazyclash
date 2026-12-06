package tui

import (
	"image"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestTooltipLabelUsesRenderedCells(t *testing.T) {
	tip := tooltipBinding{owner: "toggle", text: "Help"}
	for _, width := range []int{40, 8, 3} {
		for _, hover := range []string{"", tip.id()} {
			block := tip.label("\x1b[1m内核 e\u0301 👩‍💻\x1b[m", dashboardOptions{Hover: hover, tooltips: &tooltipState{}}, panel, width)
			icon := block.targets[0]
			line := block.lines[icon.Y]
			if icon.tip != tip || ansi.Strip(ansi.Cut(line, icon.X, icon.X+icon.W)) != tooltipIcon {
				t.Fatalf("width %d: icon cells %+v on %q", width, icon, line)
			}
			ink := muted
			if hover != "" {
				ink = accent
			}
			if !strings.Contains(line, themed(tooltipIcon, ink, panel, false)) {
				t.Fatalf("expected icon color %s for hover %q: %q", ink, hover, line)
			}
		}
	}
}

func TestTooltipHoverDelayAndKeyboardOwnership(t *testing.T) {
	first := tooltipBinding{owner: "first", text: "A"}
	second := tooltipBinding{owner: "second", text: "B"}
	tip := tooltipState{anchors: []hitRegion{
		{ID: first.id(), tip: first, W: 1, H: 1},
		{ID: second.id(), tip: second, X: 4, W: 1, H: 1},
	}}
	if tip.motion(first.id(), image.Pt(0, 0)) == nil || tip.open != "" {
		t.Fatal("entering the icon should arm one timer")
	}
	stale := tip.generation
	if tip.motion(first.id(), image.Pt(0, 0)) != nil || tip.generation != stale {
		t.Fatal("repeated motion over the icon rescheduled its timer")
	}
	tip.motion("", image.Pt(2, 0))
	tip.motion(first.id(), image.Pt(0, 0))
	if tip.showAfterDelay(stale) {
		t.Fatal("re-entering an icon accepted an older timer")
	}
	if !tip.showAfterDelay(tip.generation) || tip.open != first.id() {
		t.Fatal("dwelling on an icon did not open its tooltip")
	}
	tip.motion("", image.Pt(2, 0))
	if tip.open != "" {
		t.Fatal("leaving the icon kept a mouse tooltip open")
	}
	tip.key(special(tea.KeyF1), first.owner, false)
	tip.motion(second.id(), image.Pt(4, 0))
	stale = tip.generation
	tip.motion(first.id(), image.Pt(0, 0))
	tip.showAfterDelay(stale)
	tip.motion("", image.Pt(2, 0))
	if !tip.keyboard || tip.open != first.id() {
		t.Fatal("passing another icon stole the keyboard tooltip")
	}
	tip.motion(second.id(), image.Pt(4, 0))
	tip.showAfterDelay(tip.generation)
	if tip.keyboard || tip.open != second.id() {
		t.Fatal("dwelling on another icon did not switch to its explanation")
	}
	tip.key(special(tea.KeyF1), first.owner, false)
	if !tip.keyboard || tip.open != first.id() {
		t.Fatal("keyboard did not take ownership of the focused control's tooltip")
	}
}

func TestFocusedGroupTestTooltipDismissalAndActivation(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	const action = "proxies.test.0"
	for range len(m.focusTargets()) {
		m, _ = update(m, special(tea.KeyTab))
		if m.focus == action {
			break
		}
	}
	if m.focus != action || m.tooltip.open != action || m.tooltip.bounds.W == 0 {
		t.Fatalf("Tab did not open the focused group test tooltip: focus=%q tip=%q", m.focus, m.tooltip.open)
	}
	rows := strings.Split(ansi.Strip(m.screen), "\n")
	if footer := rows[len(rows)-1]; !strings.Contains(footer, m.tr("navigation.proxies.action.testGroup")) || !strings.Contains(footer, m.tr("tooltip.dismiss")) {
		t.Fatalf("expected activation and tooltip dismissal keys in footer: %q", footer)
	}
	m, _ = update(m, special(tea.KeyEscape))
	m.layout() // Repainting with the same focused action must keep the dismissal.
	if m.focus != action || m.tooltip.open != "" {
		t.Fatal("dismissing the group tooltip should keep focus on the action")
	}
	m, _ = update(m, special(tea.KeyF1))
	if m.tooltip.open != action {
		t.Fatal("the focused action's tooltip did not reopen on F1")
	}
	m, _ = update(m, special(tea.KeyEnter))
	defer m.stopProxyTests()
	if !m.proxyGroupTesting("PROXY") || m.tooltip.open != "" || m.tooltip.bounds.W != 0 {
		t.Fatal("Enter must start the group test and hide its tooltip")
	}
}
