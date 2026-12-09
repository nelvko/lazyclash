package tui

import (
	"fmt"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func TestIncrementalRuleScrollbarOnlyOccupiesOverflowGutter(t *testing.T) {
	m, b := customizationFixtureModel(t)
	for i := 1; i <= 16; i++ {
		b.saved.Edits.Rules.Prepend = append(b.saved.Edits.Rules.Prepend, fmt.Sprintf("DOMAIN,rule-%02d.example.invalid,DIRECT", i))
	}
	m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage("p-stable-profile-id", "profile-card", "rules"))
	m.focusIncremental(customList)
	const width, height = 60, 14
	block := m.incrementalListBlock(width, height, true)
	rows := incrementalListTestRows(block)
	if len(rows) < 2 || rows[0].W != width-1 {
		t.Fatalf("expected one unclickable overflow cell at the edge: %+v", rows)
	}
	cell := func(block layout.Block, y int) string {
		return layout.Slice(ansi.Strip(block.Lines[y]), width-1, width)
	}
	lastRow := rows[len(rows)-1]
	if first, last := cell(block, rows[0].Y), cell(block, lastRow.Y+1); first != "┃" || last != "│" {
		t.Fatalf("top position should start with the thumb: %q / %q", first, last)
	}
	for _, target := range block.Targets {
		if target.Y >= rows[0].Y && target.X+target.W >= width {
			t.Fatalf("scrollbar must not own mouse input or replace an action: %+v", target)
		}
	}
	c := &m.profileDialogs.customization
	c.page.selected = len(c.rules()) - 1
	block = m.incrementalListBlock(width, height, true)
	rows = incrementalListTestRows(block)
	lastRow = rows[len(rows)-1]
	if first, last := cell(block, rows[0].Y), cell(block, lastRow.Y+1); first != "│" || last != "┃" {
		t.Fatalf("bottom position should end with the thumb: %q / %q", first, last)
	}
	c.incremental.filter.SetValue("rule-01.example.invalid")
	block = m.incrementalListBlock(width, height, true)
	rows = incrementalListTestRows(block)
	if len(rows) != 1 || rows[0].W != width || cell(block, rows[0].Y) != " " {
		t.Fatalf("no scrollbar or reserved cell should remain when the result fits: %+v", rows)
	}
}
