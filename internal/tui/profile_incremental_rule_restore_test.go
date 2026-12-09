package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestIncrementalRuleRestoresAllMatchingTextWithoutClearingAnchoredEdits(t *testing.T) {
	const repeated = "DOMAIN,duplicate.example.invalid,DIRECT"
	const before = "DOMAIN,before.example.invalid,REJECT"
	const after = "DOMAIN,after.example.invalid,DIRECT"
	const source = "rules:\n  - " + repeated + "\n  - DOMAIN,other.example.invalid,DIRECT\n  - " + repeated + "\n  - " + repeated + "\n  - MATCH,DIRECT\n"
	first := mihomo.RuleKey{Text: repeated, Occurrence: 1}
	second := mihomo.RuleKey{Text: repeated, Occurrence: 2}
	m, backend := customizationFixtureModel(t)
	backend.profileOverride = []byte(source)
	backend.saved.Edits.Rules = mihomo.RuleEdits{
		Prepend: []string{"DOMAIN,added.example.invalid,DIRECT"},
		Changes: []mihomo.RuleChange{
			{Target: second, Before: []string{before}, After: []string{after}},
		},
	}
	m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
	m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(backend.snapshot.Applied, "", "rules"))
	const firstIndex, secondIndex, thirdIndex = 1, 4, 6
	assertRows := func(removed bool) {
		t.Helper()
		c := &m.profileDialogs.customization
		rows := c.rules()
		if len(rows) != 8 || rows[firstIndex].Target != first || rows[secondIndex].Target != second ||
			rows[firstIndex].Removed != removed || rows[secondIndex].Removed != removed || rows[thirdIndex].Removed != removed ||
			rows[secondIndex-1].Text != before || rows[secondIndex+1].Text != after {
			t.Fatalf("editor lost original placement, neighbors or occurrence: %+v", rows)
		}
		count := 3
		if removed {
			count = 0
		}
		got := 0
		for _, row := range c.draft.View.Rules {
			if row.Text == repeated {
				got++
			}
		}
		if got != count {
			t.Fatalf("effective rules contain %d duplicate occurrences, want %d", got, count)
		}
	}
	assertRows(false)
	m, cmd := click(m, findTarget(t, m, incrementalRuleActionID("remove", secondIndex)))
	m = acceptCustomizationFixture(t, m, cmd)
	assertRows(true)
	if got := m.profileDialogs.customization.draft.Edits.Rules.Remove; !slices.Equal(got, []string{repeated}) {
		t.Fatalf("clicking an occurrence should record one exact-text removal: %+v", got)
	}
	if m.profileDialogs.customization.page.selected != secondIndex {
		t.Fatal("deleting a source rule moved selection away from its editor row")
	}
	if hasAction(m.targets, incrementalRuleActionID("remove", secondIndex)) || hasAction(m.targets, incrementalRuleActionID("relocate", secondIndex)) {
		t.Fatal("a removed source rule should only offer restoration")
	}

	m.focusIncremental(incrementalFilter)
	m, _ = update(m, tea.PasteMsg{Content: "duplicate.example.invalid"})
	if got := m.filteredIncrementalRows(); !slices.Equal(got, []int{firstIndex, secondIndex, thirdIndex}) {
		t.Fatalf("filter lost removed rules or shifted their indices: %v", got)
	}
	m, _ = update(m, special(tea.KeyEnter)) // Filter -> list.
	m, _ = update(m, special(tea.KeyDown))  // Filter changes select the first match.
	m, _ = update(m, special(tea.KeyTab))   // List -> selected removed occurrence's restore action.
	if got := m.profileDialogs.customization.page.focus; got != incrementalRuleActionID("restore", secondIndex) {
		t.Fatalf("Tab should focus restore for occurrence two: %q", got)
	}
	m, cmd = update(m, special(tea.KeyEnter))
	m = acceptCustomizationFixture(t, m, cmd)
	assertRows(false)
	staged := m.profileDialogs.customization.draft.Edits.Rules
	changes := staged.Changes
	if len(staged.Remove) != 0 || len(changes) != 1 || changes[0].Target != second ||
		!slices.Equal(changes[0].Before, []string{before}) || !slices.Equal(changes[0].After, []string{after}) {
		t.Fatalf("restoring the text group disturbed its surrounding edits: %+v", staged)
	}
	if backend.saveCount != 0 || len(backend.saved.Edits.Rules.Remove) != 0 {
		t.Fatal("restoring a rule must remain a draft operation until explicit Save")
	}
}

func TestIncrementalRuleRemovalKeepsItsRedUnderSelectionAndFocus(t *testing.T) {
	for _, palette := range []struct{ name, red, selected, ink, restoreHover string }{
		{preferences.ThemeDark, "#53393f", theme.SelectionBackground, theme.Foreground, theme.Accent},
		{preferences.ThemeLight, "#f6dadd", theme.MistSelection, theme.MistBody, theme.MistBlue},
	} {
		t.Run(palette.name, func(t *testing.T) {
			m, backend := customizationFixtureModel(t)
			m.theme, m.colorProfile, m.noColor = palette.name, colorprofile.TrueColor, false
			backend.saved.Edits.Rules.Prepend = []string{"DOMAIN,added.example.invalid,DIRECT"}
			m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
			m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(backend.snapshot.Applied, "", "rules"))
			const index = 1 // The original MATCH rule follows the added domain.
			checkRow := func(step, background, marker string) {
				t.Helper()
				row := findTarget(t, m, customizationAction(index))
				screen := themeViewCells(m)
				for y := range 2 {
					for _, x := range []int{0, 2, 5, row.W - 2} {
						expectThemeColor(t, step+" background", screen.CellAt(row.X+x, row.Y+y).Style.Bg, background)
					}
				}
				expectThemeColor(t, step+" rule type", screen.CellAt(row.X+5, row.Y+1).Style.Fg, palette.ink)
				if strings.TrimSpace(screen.CellAt(row.X, row.Y).Content) != marker {
					t.Fatalf("%s: wrong row selection marker", step)
				}
			}
			row := findTarget(t, m, customizationAction(index))
			m, _ = click(m, row)
			checkRow("before delete", palette.selected, "›")
			m, cmd := click(m, findTarget(t, m, incrementalRuleActionID("remove", index)))
			m = acceptCustomizationFixture(t, m, cmd)
			checkRow("clicked delete", palette.red, "›")

			row = findTarget(t, m, customizationAction(index))
			m, _ = update(m, tea.MouseWheelMsg{X: row.X + 2, Y: row.Y, Button: tea.MouseWheelUp})
			if m.profileDialogs.customization.page.selected != 0 {
				t.Fatal("wheel should select the previous rule")
			}
			row = findTarget(t, m, customizationAction(index))
			m, _ = update(m, tea.MouseWheelMsg{X: row.X + 2, Y: row.Y, Button: tea.MouseWheelDown})
			checkRow("reselected by wheel", palette.red, "›")
			row = findTarget(t, m, customizationAction(index))
			restore := findTarget(t, m, incrementalRuleActionID("restore", index))
			m.noColor = true
			if plain := themeViewCells(m); plain.CellAt(row.X, row.Y).Content != "›" || plain.CellAt(restore.X+1, restore.Y).Content != "↶" {
				t.Fatal("uncolored selection lost the row marker or restore glyph")
			}
			m.noColor = false
			m, _ = update(m, special(tea.KeyTab))
			checkRow("focused restore", palette.red, "")
			if focused := themeViewCells(m); focused.CellAt(restore.X, restore.Y).Content != "›" || focused.CellAt(restore.X+1, restore.Y).Content != "↶" {
				t.Fatal("Tab should focus the restore glyph without hiding it")
			}
			m, _ = update(m, tea.MouseMotionMsg{X: restore.X + 1, Y: restore.Y})
			checkRow("focused and hovered restore", palette.red, "")
			expectThemeColor(t, "restore hover ink", themeViewCells(m).CellAt(restore.X+1, restore.Y).Style.Fg, palette.restoreHover)
			m, cmd = update(m, special(tea.KeyEnter))
			m = acceptCustomizationFixture(t, m, cmd)
			checkRow("restored", palette.selected, "›")
		})
	}
}

func TestIncrementalRuleRemovedStatusUsesYAMLInAdvancedAndRemainsRestorableInVisual(t *testing.T) {
	for _, palette := range []struct{ name, surface, restoreHover string }{
		{preferences.ThemeDark, "#53393f", theme.Accent}, {preferences.ThemeLight, "#f6dadd", theme.MistBlue},
	} {
		t.Run(palette.name, func(t *testing.T) {
			m, backend := customizationFixtureModel(t)
			m.theme, m.colorProfile, m.noColor = palette.name, colorprofile.TrueColor, false
			backend.saved.Edits.Rules.Prepend = []string{"DOMAIN,added.example.invalid,DIRECT"}
			backend.saved.Edits.Rules.Remove = []string{"MATCH,DIRECT"}
			m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
			m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(backend.snapshot.Applied, "", "rules"))
			row := findTarget(t, m, customizationAction(1))
			restore := findTarget(t, m, incrementalRuleActionID("restore", 1))
			visual := themeViewCells(m)
			for y := range 2 {
				expectThemeColor(t, "removed rule background", visual.CellAt(row.X+2, row.Y+y).Style.Bg, palette.surface)
			}
			if visual.CellAt(restore.X+1, restore.Y).Content != "↶" {
				t.Fatal("removed row lacks the restore glyph")
			}
			for _, pos := range [][2]int{{row.X + 2, row.Y + 1}, {restore.X + 1, restore.Y}} {
				m, _ = update(m, tea.MouseMotionMsg{X: pos[0], Y: pos[1]})
				hovered := themeViewCells(m)
				for y := range 2 {
					expectThemeColor(t, "removed rule background stays red on hover", hovered.CellAt(row.X+2, row.Y+y).Style.Bg, palette.surface)
				}
			}
			expectThemeColor(t, "restore icon hover still changes ink", themeViewCells(m).CellAt(restore.X+1, restore.Y).Style.Fg, palette.restoreHover)
			m.noColor = true
			if themeViewCells(m).CellAt(restore.X+1, restore.Y).Content != "↶" {
				t.Fatal("removed row is not identifiable without color")
			}
			m.noColor = false
			m, _ = click(m, findTarget(t, m, incrementalMode))
			yaml := m.profileDialogs.customization.incremental.yaml.Value()
			decoded, err := mihomo.DecodeConfigEdits([]byte(yaml))
			if err != nil || !strings.Contains(yaml, "\nremove:\n") || !slices.Equal(decoded.Rules.Remove, []string{"MATCH,DIRECT"}) || strings.Contains(yaml, "occurrence:") {
				t.Fatalf("advanced editor should expose the root removal entry: %q", yaml)
			}
			if hasAction(m.targets, customizationAction(1)) || hasAction(m.targets, restore.ID) {
				t.Fatal("advanced mode should show only the YAML, not removal rows or actions")
			}
			m, _ = click(m, findTarget(t, m, incrementalMode))
			preview := themeViewCells(m)
			row = findTarget(t, m, customizationAction(1))
			restore = findTarget(t, m, restore.ID)
			if preview.CellAt(restore.X+1, restore.Y).Content != "↶" {
				t.Fatal("returning to the visual editor should restore its rule actions")
			}
			expectThemeColor(t, "visual removed rule background", preview.CellAt(row.X+2, row.Y).Style.Bg, palette.surface)
		})
	}
}
