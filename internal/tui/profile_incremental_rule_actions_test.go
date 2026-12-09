package tui

import (
	"fmt"
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

func TestIncrementalRuleRowActionsStayInDraft(t *testing.T) {
	const first = "DOMAIN,first.example.invalid,DIRECT"
	const other = "DOMAIN,other.example.invalid,DIRECT"
	const tail = "DOMAIN,tail.example.invalid,DIRECT"

	m, backend := customizationFixtureModel(t)
	backend.saved.Edits.Rules.Prepend = []string{first, other}
	backend.saved.Edits.Rules.Append = []string{tail}
	m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(backend.snapshot.Applied, "", "rules"))

	clickAction := func(action string, index int) {
		t.Helper()
		target := findTarget(t, m, incrementalRuleActionID(action, index))
		moved, cmd := click(m, target)
		m = acceptCustomizationFixture(t, moved, cmd)
	}
	checkSaved := func(prepend, appendRules []string, removed int) {
		t.Helper()
		got := backend.saved.Edits.Rules
		if !slices.Equal(got.Prepend, prepend) || !slices.Equal(got.Append, appendRules) ||
			len(got.Remove) != removed {
			t.Fatalf("unexpected persisted rules: %+v", got)
		}
	}
	checkDraft := func(prepend, appendRules []string, removed int) {
		t.Helper()
		c := &m.profileDialogs.customization
		got := c.draft.Edits.Rules
		if !slices.Equal(got.Prepend, prepend) || !slices.Equal(got.Append, appendRules) ||
			len(got.Remove) != removed || c.page.name != "rules" {
			t.Fatalf("unexpected rules draft: %+v (page %q)", got, c.page.name)
		}
		if backend.saveCount != 0 {
			t.Fatal("row operation saved without confirmation")
		}
		checkSaved([]string{first, other}, []string{tail}, 0)
	}

	clickAction("relocate", 0)
	checkDraft([]string{other}, []string{tail, first}, 0)
	c := &m.profileDialogs.customization
	if focused := c.rules()[c.page.selected]; focused.Text != first || focused.Position != mihomo.RuleAppend {
		t.Fatalf("selection did not follow moved rule: %+v", focused)
	}
	clickAction("relocate", c.page.selected)
	checkDraft([]string{first, other}, []string{tail}, 0)

	// Removing a source rule records a draft suppression, never edits the
	// underlying subscription document or adds a misplaced duplicate.
	const originalIndex = 2
	if hasAction(m.targets, incrementalRuleActionID("relocate", originalIndex)) {
		t.Fatal("source rows cannot swap prepend/append groups")
	}
	clickAction("remove", originalIndex)
	checkDraft([]string{first, other}, []string{tail}, 1)
	if removed := m.profileDialogs.customization.draft.Edits.Rules.Remove[0]; removed != "MATCH,DIRECT" {
		t.Fatalf("wrong source rule was suppressed: %q", removed)
	}

	clickAction("remove", 1)
	checkDraft([]string{first}, []string{tail}, 1)
	var cmd tea.Cmd
	m, cmd = click(m, findTarget(t, m, customSave))
	m = acceptCustomizationFixture(t, m, cmd)
	checkSaved([]string{first}, []string{tail}, 1)
	if backend.saveCount != 1 {
		t.Fatalf("want one explicit Save, got %d", backend.saveCount)
	}
}

func TestIncrementalRuleActionsHaveKeyboardFocusOnFilteredRow(t *testing.T) {
	m, backend := customizationFixtureModel(t)
	backend.saved.Edits.Rules.Prepend = []string{"DOMAIN,alpha.example.invalid,DIRECT", "DOMAIN,beta.example.invalid,DIRECT"}
	m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(backend.snapshot.Applied, "", "rules"))
	m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	m.focusIncremental(incrementalFilter)
	m, _ = update(m, tea.PasteMsg{Content: "beta"})
	m, _ = update(m, special(tea.KeyEnter)) // Filter -> list.
	if m.profileDialogs.customization.page.focus != customList {
		t.Fatal("filter must lead to the visible rule list")
	}
	m, _ = update(m, special(tea.KeyTab)) // List -> current row's move button.
	move := incrementalRuleActionID("relocate", 1)
	if m.profileDialogs.customization.page.focus != move {
		t.Fatalf("expected keyboard focus on filtered rule's move button, got %q", m.profileDialogs.customization.page.focus)
	}
	m, _ = update(m, special(tea.KeyTab))
	if m.profileDialogs.customization.page.focus != incrementalRuleActionID("remove", 1) {
		t.Fatalf("expected delete after relocation, got %q", m.profileDialogs.customization.page.focus)
	}
	m, cmd := update(m, special(tea.KeyEnter))
	m = acceptCustomizationFixture(t, m, cmd)
	if got := m.profileDialogs.customization.draft.Edits.Rules.Prepend; !slices.Equal(got, []string{"DOMAIN,alpha.example.invalid,DIRECT"}) {
		t.Fatalf("filtered action targeted the wrong rule: %v", got)
	}
	if backend.saveCount != 0 {
		t.Fatal("keyboard delete applied outside the draft")
	}
}

func TestIncrementalRuleRowActionsKeepFilteredDuplicateIdentity(t *testing.T) {
	const moved = "DOMAIN,duplicate.example.invalid,REJECT"
	const untouched = "DOMAIN,duplicate.example.invalid,DIRECT"
	m, backend := customizationFixtureModel(t)
	m.locale, m.noColor = i18n.New(i18n.Chinese), true
	for i := range 13 {
		backend.saved.Edits.Rules.Prepend = append(backend.saved.Edits.Rules.Prepend, fmt.Sprintf("DOMAIN,filler-%d.example.invalid,DIRECT", i))
	}
	backend.saved.Edits.Rules.Prepend = append(backend.saved.Edits.Rules.Prepend, moved, untouched)
	original := slices.Clone(backend.saved.Edits.Rules.Prepend)
	m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(backend.snapshot.Applied, "", "rules"))
	m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	m.focusIncremental(incrementalFilter)
	m, _ = update(m, tea.PasteMsg{Content: "duplicate"})
	if got := m.filteredIncrementalRows(); !slices.Equal(got, []int{13, 14}) {
		t.Fatalf("want visible rule numbers 14 and 15, got indices %v", got)
	}
	m, cmd := click(m, findTarget(t, m, incrementalRuleActionID("relocate", 13)))
	m = acceptCustomizationFixture(t, m, cmd)
	c := &m.profileDialogs.customization
	if !slices.Equal(c.draft.Edits.Rules.Append, []string{moved}) || c.draft.Edits.Rules.Prepend[13] != untouched {
		t.Fatal("relocate changed the wrong duplicate")
	}
	m, cmd = click(m, findTarget(t, m, incrementalRuleActionID("remove", c.page.selected)))
	m = acceptCustomizationFixture(t, m, cmd)
	got := m.profileDialogs.customization.draft.Edits.Rules
	if len(got.Append) != 0 || len(got.Prepend) != 14 || got.Prepend[13] != untouched {
		t.Fatal("remove changed the wrong duplicate")
	}
	m, _ = click(m, findTarget(t, m, customBack))
	m, _ = click(m, findTarget(t, m, customSave)) // Confirm the discard.
	if m.form != "" || backend.saveCount != 0 || !slices.Equal(backend.saved.Edits.Rules.Prepend, original) {
		t.Fatal("cancel did not preserve saved rules")
	}
}
