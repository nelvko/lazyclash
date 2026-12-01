package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestTextTabsDispatchesEnabledChoicesWithoutChangingSelection(t *testing.T) {
	var called string
	tabs := TextTabs{
		Items:    []TextTab{{ID: "active"}, {ID: "other"}, {ID: "disabled", Disabled: true}},
		Selected: "active", Focused: "other",
		OnSelect: func(id string) tea.Cmd {
			called = id
			return func() tea.Msg { return id }
		},
	}
	for _, id := range []string{"disabled", "unknown"} {
		if cmd := tabs.selectTab(id); cmd != nil || called != "" {
			t.Fatalf("dispatched unavailable tab %q", id)
		}
	}
	cmd := tabs.selectTab(tabs.Focused)
	if cmd == nil || cmd() != "other" || called != "other" || tabs.Selected != "active" {
		t.Fatalf("dispatch lost the callback or changed the page-owned selection: called=%q selected=%q", called, tabs.Selected)
	}
}

// An oversized inset can reach the component during a resize. Include CJK,
// a combining mark and a count to exercise cropping at cell boundaries.
func TestTextTabsNarrowLayoutsKeepIndicatorsAndHitsInsideWidth(t *testing.T) {
	tabs := TextTabs{
		Items:    []TextTab{{ID: "a", Label: "端口API", Count: "12", CountWidth: 4}, {ID: "b", Label: "Café"}, {ID: "c", Label: "直连", Disabled: true}},
		Selected: "a", Focused: "b", Variant: textTabsLine, Gap: 2,
	}
	for _, inset := range []int{-1, 0, 2, 8} {
		tabs.Inset = inset
		for width := 0; width <= 30; width++ {
			b := tabs.layout(width)
			if width == 0 {
				if len(b.lines) != 0 || len(b.targets) != 0 {
					t.Fatal("zero-width bar retained rows or hits")
				}
				continue
			}
			assertRegions(t, b.targets, width, len(b.lines))
			if len(b.targets) != 2 || hasAction(b.targets, "c") {
				t.Fatalf("width=%d inset=%d: incorrect enabled targets: %+v", width, inset, b.targets)
			}
			for _, line := range b.lines {
				if got := ansi.StringWidth(line); got != width {
					t.Fatalf("width=%d inset=%d: rendered %d cells in %q", width, inset, got, ansi.Strip(line))
				}
			}
			a := b.targets[0]
			rail := ansi.Strip(b.lines[a.Y+1])
			if !strings.Contains(ansi.Cut(rail, a.X, a.X+a.W), textTabUnderline) ||
				strings.Contains(ansi.Cut(rail, 0, a.X)+ansi.Cut(rail, a.X+a.W, width), textTabUnderline) {
				t.Fatalf("width=%d inset=%d: rail %q misaligned with %+v", width, inset, rail, a)
			}
		}
	}
}
