package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestWorkspaceCountsAuthoredOperationsBeforeMatching(t *testing.T) {
	const base = "rules: ['DOMAIN,repeated.invalid,DIRECT', 'DOMAIN,repeated.invalid,DIRECT', 'DOMAIN,repeated.invalid,DIRECT', 'MATCH,DIRECT']\n"
	docs := profile.Customization{
		Rules:   "# note\nappend: ['DOMAIN,append.invalid,DIRECT']\nprepend: ['DOMAIN,prepend.invalid,DIRECT']\nremove: ['DOMAIN,repeated.invalid,DIRECT','DOMAIN,missing.invalid,DIRECT']\n",
		Proxies: "prepend: [{name: A, type: direct}]\nremove: [absent]\n",
		Groups:  "append: [{name: G, type: select, proxies: [A, DIRECT]}]\n",
	}
	want := [3]workspaceOperationCount{{added: 2, removed: 2}, {added: 1, removed: 1}, {added: 1}}
	if got := savedWorkspaceOperationCounts(docs); got != want {
		t.Fatalf("counts = %+v, want %+v", got, want)
	}
	// The authored removed count is still two, independent of three matches
	// in the source and the unmatched removal of missing.invalid.
	rules, err := mihomo.DecodeRuleEditorYAML([]byte(docs.Rules))
	if err != nil {
		t.Fatal(err)
	}
	_, view, err := mihomo.BuildWithReport(mihomo.BuildOptions{Base: []byte(base), Edits: mihomo.ConfigEdits{Rules: rules}, Secret: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	matches := 0
	for _, row := range view.RuleEditorRows {
		if row.Removed {
			matches++
		}
	}
	if matches != 3 || want[0].removed == matches {
		t.Fatalf("fixture must separate saved declarations from matched removals, got %d matches", matches)
	}

	unreadable := savedWorkspaceOperationCounts(profile.Customization{
		Rules: "remove: [unterminated", Proxies: "# comment only\n", Groups: "remove: [12]\n",
	})
	if !unreadable[0].unavailable || unreadable[1] != (workspaceOperationCount{}) || !unreadable[2].unavailable {
		t.Fatalf("malformed files and genuine zero counts were confused: %+v", unreadable)
	}
}

func TestWorkspaceBadgeDoesNotTruncateLabelOrPartialCounts(t *testing.T) {
	m, _ := customizationFixtureModel(t)
	m.locale = i18n.New(i18n.Chinese)
	const label = "代理组" // Six display cells.
	both := workspaceOperationCount{added: 10, removed: 2}
	for _, tc := range []struct {
		name  string
		count workspaceOperationCount
		width int
		want  string
	}{
		{"fits", both, 13, "+10 −2"},
		{"one short", both, 12, ""},
		{"addition", workspaceOperationCount{added: 10}, 10, "+10"},
		{"removal", workspaceOperationCount{removed: 2}, 9, "−2"},
		{"zero", workspaceOperationCount{}, 20, ""},
		{"error", workspaceOperationCount{unavailable: true}, 20, "计数不可用"},
		{"compact error", workspaceOperationCount{unavailable: true}, 8, "!"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ansi.Strip(m.workspaceOperationNote(tc.count, label, theme.GridCardBackground, tc.width)); got != tc.want {
				t.Fatalf("badge=%q, want %q", got, tc.want)
			}
		})
	}
}

func TestWorkspaceOperationRailSplitsScopesAndKeepsFocusAndInk(t *testing.T) {
	for _, tc := range []struct {
		name, palette string
		width, height int
		add, remove   string
		plain         bool
	}{
		{"split-dark", preferences.ThemeDark, 132, 38, theme.Success, theme.Error, false},
		{"compact-light", preferences.ThemeLight, 80, 24, theme.MistGreen, theme.MistRed, false},
		{"no-color", preferences.ThemeDark, 80, 24, "", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, b := customizationFixtureModel(t)
			m.locale = i18n.New(i18n.Chinese)
			m.theme, m.colorProfile, m.noColor = tc.palette, colorprofile.TrueColor, tc.plain
			b.saved.Documents.Rules = "append: ['DOMAIN,plus.invalid,DIRECT']\nremove: ['DOMAIN,a.invalid,DIRECT','DOMAIN,b.invalid,DIRECT']\n"
			b.saved.Documents.Proxies = "remove: [absent]"
			b.saved.Documents.Groups = "remove: [12]"
			m, _ = update(m, tea.WindowSizeMsg{Width: tc.width, Height: tc.height})
			m = acceptCustomizationFixture(t, m, m.openProfileCustomization(b.snapshot.Applied, "profile.0"))
			rules := findTarget(t, m, customizationAction(2))
			local := findTarget(t, m, customizationAction(workspaceProfileItem))
			global := findTarget(t, m, customizationAction(workspaceGlobalItem))
			screen := ansi.Strip(m.View().Content)
			lines := strings.Split(screen, "\n")
			if strings.Contains(screen, "增量编辑") || !strings.Contains(lines[local.Y-1], "此订阅") ||
				rules.X != local.X || rules.Y != local.Y+1 || global.Y != rules.Y+4 ||
				!strings.Contains(lines[global.Y-1], "────────") {
				t.Fatalf("subscription rows were not grouped before the inherited section:\n%s", screen)
			}
			check := func(rule layout.Region) {
				t.Helper()
				face := ansi.Cut(strings.Split(ansi.Strip(m.View().Content), "\n")[rule.Y], rule.X, rule.X+rule.W)
				if !strings.Contains(face, "规则") || !strings.HasSuffix(face, "+1 −2 ") {
					t.Fatalf("missing right-aligned badges: %q", face)
				}
				if !tc.plain {
					canvas := themeViewCells(m)
					for i, ink := range []string{tc.add, tc.add, tc.remove, tc.remove} {
						if i >= 2 {
							i++ // Skip the one-cell separator between signed values.
						}
						cell := canvas.CellAt(rule.X+rule.W-6+i, rule.Y)
						expectThemeColor(t, "entire signed badge", cell.Style.Fg, ink)
						label := canvas.CellAt(rule.X+3, rule.Y)
						if cell.Style.Bg != label.Style.Bg {
							t.Fatal("badge introduced its own background")
						}
					}
				}
			}
			check(rules)
			if !strings.Contains(lines[findTarget(t, m, customizationAction(3)).Y], "−1") ||
				!strings.Contains(lines[findTarget(t, m, customizationAction(4)).Y], "计数不可用") {
				t.Fatal("removal-only and unavailable states were not rendered separately")
			}
			for range 2 {
				m, _ = update(m, special(tea.KeyDown))
			}
			if tc.width >= customizationWideWidth {
				rules = findTarget(t, m, customizationRailAction(false, 2))
				if m.profileDialogs.customization.page.name != "delta-rules" {
					t.Fatal("wide keyboard navigation did not select Rules")
				}
			} else {
				rules = findTarget(t, m, customizationAction(2))
				if m.profileDialogs.customization.page.name != "hub" {
					t.Fatal("compact keyboard navigation opened without Enter")
				}
			}
			check(rules)
			if marker := themeViewCells(m).CellAt(rules.X+1, rules.Y); marker.Content != "›" {
				t.Fatal("signed badges obscured the focused-row marker")
			}
		})
	}
}

func TestWorkspaceBadgesOnlyRefreshAfterSaving(t *testing.T) {
	m, b := customizationFixtureModel(t)
	b.saved.Documents.Rules = "append: ['DOMAIN,old.invalid,DIRECT']\n"
	m = openWorkspaceEditorFromCard(t, m, "rules")
	m, _ = click(m, findTarget(t, m, incrementalYAMLTab))
	m, _ = update(m, tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
	const edited = "prepend: ['DOMAIN,new1.invalid,DIRECT']\nappend: ['DOMAIN,new2.invalid,DIRECT']\nremove: ['DOMAIN,old.invalid,DIRECT']\n"
	m, _ = update(m, tea.PasteMsg{Content: edited})
	m, cmd := click(m, findTarget(t, m, incrementalFormTab))
	m = acceptCustomizationFixture(t, m, cmd)
	c := &m.profileDialogs.customization
	if !c.dirty || c.savedCounts[0] != (workspaceOperationCount{added: 1}) {
		t.Fatal("previewing a draft updated the saved-count cache")
	}
	m, cmd = click(m, findTarget(t, m, customSave))
	m = acceptCustomizationFixture(t, m, cmd)
	c = &m.profileDialogs.customization
	if c.page.name != "delta-rules" || c.savedCounts[0] != (workspaceOperationCount{added: 2, removed: 1}) ||
		!strings.Contains(ansi.Strip(m.View().Content), "+2 −1") {
		t.Fatal("saving did not refresh the declaration count in the same detail")
	}
}
