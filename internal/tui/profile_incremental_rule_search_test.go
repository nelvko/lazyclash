package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func TestIncrementalRuleSearchControlsFilterAndKeepOriginalNumbers(t *testing.T) {
	m, backend := customizationFixtureModel(t)
	backend.saved.ProfileOverride = []byte(`rules:
  - DOMAIN,Cased.example.invalid,DIRECT
  - DOMAIN-SUFFIX,uncased.example.invalid,REJECT
  - PROCESS-NAME,Alpha,DIRECT
  - AND,((DOMAIN,compound.example.invalid),(NETWORK,tcp)),REJECT
  - MATCH,DIRECT
`)
	backend.saved.HasProfileOverride, backend.saved.ProfileOverrideEnabled = true, true
	m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
	m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(backend.snapshot.Applied, "", "rules"))
	check := func(want ...int) {
		t.Helper()
		if got := m.filteredIncrementalRows(); !slices.Equal(got, want) {
			t.Fatalf("search %q with %+v matched %v, want %v", m.profileDialogs.customization.incremental.filter.Value(), m.profileDialogs.customization.incremental.ruleSearch, got, want)
		}
	}
	clickControl := func(id string) {
		t.Helper()
		m, _ = click(m, findTarget(t, m, id))
	}
	replaceQuery := func(query string) {
		t.Helper()
		if m.profileDialogs.customization.incremental.filter.Value() != "" {
			clickControl(incrementalFilterClear)
		} else {
			clickControl(incrementalFilter)
		}
		m, _ = update(m, tea.PasteMsg{Content: query})
	}
	check(0, 1, 2, 3, 4)
	replaceQuery("cased")
	check(0, 1) // The default is a case-insensitive substring.
	for _, id := range []string{incrementalFilterClear, incrementalFilterCase} {
		m, _ = update(m, special(tea.KeyTab))
		if got := m.profileDialogs.customization.page.focus; got != id {
			t.Fatalf("Tab focused %q, want %q", got, id)
		}
	}
	m, _ = update(m, special(tea.KeyEnter))
	check(1)
	m, _ = update(m, special(tea.KeyTab))
	if got := m.profileDialogs.customization.page.focus; got != incrementalFilterWord {
		t.Fatalf("word matching should follow the case toggle, got %q", got)
	}
	m, _ = update(m, special(tea.KeySpace))
	check() // 'cased' is not a whole word within 'uncased'.
	clickControl(incrementalFilterCase)
	check(0)
	clickControl(incrementalFilterWord)
	check(0, 1)
	clickControl(incrementalFilterRegex)
	replaceQuery("[")
	check()
	if !strings.Contains(ansi.Strip(m.View().Content), m.tr("rules.invalid_regex")) {
		t.Fatal("bad regex should explain why the results are empty")
	}
	for _, tc := range []struct {
		query string
		want  []int
	}{
		{"^#2$", []int{1}},
		{"^index:0$", []int{0}},
		{"^DOMAIN$", []int{0}},
		{"^Alpha$", []int{2}},
		{"^REJECT$", []int{1, 3}},
		{`^\(\(DOMAIN,compound`, []int{3}},
		{"^DOMAIN,Cased", nil}, // Regex never spills from type to payload.
	} {
		replaceQuery(tc.query)
		check(tc.want...)
	}
	clickControl(incrementalFilterRegex)
	replaceQuery("domain,cased.example.invalid,direct")
	check() // Literal matching, like regex, does not join independent fields.

	clickControl(incrementalFilterRegex)
	replaceQuery("^#2$")
	m, _ = update(m, special(tea.KeyEnter))
	if c := &m.profileDialogs.customization; c.page.focus != customList || c.page.selected != 1 {
		t.Fatal("Enter should focus the matched rule without renumbering")
	}
	row := findTarget(t, m, customizationAction(1))
	screen := themeViewCells(m)
	if screen.CellAt(row.X+2, row.Y).Content != "2" || hasAction(m.targets, customizationAction(0)) {
		t.Fatal("search hid the original row number or rendered nonmatching rows")
	}
	count := findTarget(t, m, customList)
	line := strings.Split(ansi.Strip(m.View().Content), "\n")[count.Y]
	if got := layout.Slice(line, count.X, count.X+count.W); got != "› 1 / 5" {
		t.Fatalf("filtered count got %q", got)
	}
}

func TestIncrementalRuleSearchStacksControlsAndCountInNarrowPane(t *testing.T) {
	m, backend := customizationFixtureModel(t)
	m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(backend.snapshot.Applied, "", "rules"))
	const width = 24
	block, _, _ := m.incrementalListHeader(width)
	var field, count layout.Region
	var toggles []layout.Region
	for _, target := range block.Targets {
		switch target.ID {
		case incrementalFilter:
			field = target
		case customList:
			count = target
		case incrementalFilterCase, incrementalFilterWord, incrementalFilterRegex:
			toggles = append(toggles, target)
		}
	}
	if field.H != 3 || field.W != width || len(toggles) != 3 || count.Y != field.Y+field.H+1 || count.X != 0 {
		t.Fatalf("narrow layout should stack frame, toggles, then count: %+v", block.Targets)
	}
	for i, toggle := range toggles {
		line := layout.Slice(ansi.Strip(block.Lines[toggle.Y]), toggle.X, toggle.X+toggle.W)
		if toggle.Y != field.Y+field.H || toggle.X+toggle.W > width || strings.TrimSpace(line) != []string{"Aa", "ab", ".*"}[i] {
			t.Fatalf("matching control has a missing hit or glyph: %+v %q", toggle, line)
		}
	}
}
