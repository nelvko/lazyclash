package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

const customizationFixture = `proxies:
  - {name: first, type: socks5, server: 127.0.0.1, port: 1080}
  - {name: second, type: socks5, server: 127.0.0.1, port: 1081}
proxy-groups:
  - {name: choice, type: select, proxies: [first, second]}
rules: [MATCH, DIRECT]
`

type customizationFixtureBackend struct {
	*fakeBackend
	saved           app.ProfileCustomization
	lastReadID      string
	profileOverride []byte
	saveCount       int
}

func (b *customizationFixtureBackend) buildCustomizationFixture(draft app.ProfileCustomization) app.ProfileCustomization {
	source := strings.Replace(customizationFixture, "rules: [MATCH, DIRECT]", "rules: ['MATCH,DIRECT']", 1)
	draft.Source = []byte(source)
	draft.Effective, draft.View, draft.BuildError = mihomo.BuildWithReport(mihomo.BuildOptions{
		Base: draft.Source, Overrides: b.profileOverride, Edits: draft.Edits, Controller: "127.0.0.1:9091", MixedPort: 7901, Secret: "fixture",
	})
	return draft
}

func (b *customizationFixtureBackend) GetProfileCustomization(_ context.Context, id string) (app.ProfileCustomization, error) {
	b.lastReadID = id
	draft := b.saved
	draft.ProfileID, draft.ProfileName, draft.Token = id, "Office", "test-token"
	draft.Applied = id == b.snapshot.Applied
	return b.buildCustomizationFixture(draft), nil
}

func (b *customizationFixtureBackend) PreviewProfileCustomization(_ context.Context, draft app.ProfileCustomization) (app.ProfileCustomization, error) {
	return b.buildCustomizationFixture(draft), nil
}

func (b *customizationFixtureBackend) SaveProfileCustomization(_ context.Context, draft app.ProfileCustomization) (app.ProfileCustomization, error) {
	b.saveCount++
	b.saved = b.buildCustomizationFixture(draft)
	return b.saved, b.saved.BuildError
}

func (b *customizationFixtureBackend) SetProfileOverrideEnabled(_ context.Context, id string, enabled bool) error {
	if id == "" {
		b.saved.GlobalOverrideEnabled = enabled
	} else {
		b.saved.ProfileOverrideEnabled = enabled
	}
	return nil
}

func customizationFixtureModel(t *testing.T) (Model, *customizationFixtureBackend) {
	t.Helper()
	m, original := profileClickModel(t, true, true, true, false)
	b := &customizationFixtureBackend{fakeBackend: original.fakeBackend}
	m.backend = b
	m.layout()
	return m, b
}

func acceptCustomizationFixture(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	msg := profileJobMessage(t, cmd)
	result, ok := msg.(customizationResult)
	if !ok {
		t.Fatalf("expected customization result, got %T", msg)
	}
	m, _ = update(m, result)
	if result.err != nil {
		t.Fatal(result.err)
	}
	return m
}

func clickCustomizationRow(t *testing.T, m Model, action string) (Model, tea.Cmd) {
	t.Helper()
	for index, item := range m.customizationRows() {
		if item.action == action {
			return click(m, findTarget(t, m, customizationAction(index)))
		}
	}
	t.Fatalf("action %q missing on page %q", action, m.profileDialogs.customization.page.name)
	return m, nil
}

func TestProfileCustomizationStagesRulesAndRepairsGroupReferenceBeforeSave(t *testing.T) {
	m, b := customizationFixtureModel(t)
	m = profileMenuRightClick(t, m, "profile.0")
	m, cmd := chooseProfileMenuItem(t, m, "customize")
	m = acceptCustomizationFixture(t, m, cmd)
	if b.lastReadID != "p-stable-profile-id" || m.profileDialogs.customization.draft.BuildError != nil {
		t.Fatalf("did not load the selected recipe: %s", m.customizationDiagnostics())
	}
	m, _ = clickCustomizationRow(t, m, "rules")
	m, _ = update(m, key("a"))
	m, _ = clickCustomizationRow(t, m, "prepend")
	m, _ = update(m, tea.PasteMsg{Content: "DOMAIN,a.example,DIRECT\nDOMAIN,b.example,DIRECT"})
	m, cmd = update(m, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	m = acceptCustomizationFixture(t, m, cmd)
	if b.saveCount != 0 || len(m.profileDialogs.customization.rules()) != 3 {
		t.Fatal("the rule batch persisted before Save or did not preview")
	}
	m, cmd = click(m, findTarget(t, m, incrementalRuleActionID("relocate", 0)))
	m = acceptCustomizationFixture(t, m, cmd)
	if got := m.profileDialogs.customization.rules()[0].Text; got != "DOMAIN,b.example,DIRECT" {
		t.Fatalf("move did not change effective rule order: %s", got)
	}
	m, _ = update(m, special(tea.KeyEscape))
	m, _ = clickCustomizationRow(t, m, "proxies")
	m, cmd = click(m, findTarget(t, m, incrementalOutboundActionID("remove", 0)))
	m = acceptCustomizationFixture(t, m, cmd)
	if m.profileDialogs.customization.draft.BuildError == nil ||
		hasAction(m.targets, customSave) {
		t.Fatal("removing a still-referenced node should produce a draft error")
	}
	m, _ = update(m, special(tea.KeyEscape))
	m, _ = clickCustomizationRow(t, m, "groups")
	m, _ = click(m, findTarget(t, m, incrementalOutboundActionID("manage", 0)))
	m, _ = clickCustomizationRow(t, m, "members")
	m, _ = clickCustomizationRow(t, m, "member-row")
	m, cmd = clickCustomizationRow(t, m, "remove")
	m = acceptCustomizationFixture(t, m, cmd)
	if m.profileDialogs.customization.draft.BuildError != nil {
		t.Fatalf("group edit did not repair the draft: %v", m.profileDialogs.customization.draft.BuildError)
	}
	m, cmd = click(m, findTarget(t, m, customSave))
	m = acceptCustomizationFixture(t, m, cmd)
	if b.saveCount != 1 || m.profileDialogs.customization.dirty ||
		len(b.saved.Edits.Proxies) != 1 || len(b.saved.Edits.Groups) != 1 || len(b.saved.Edits.Rules.Prepend) != 1 || len(b.saved.Edits.Rules.Append) != 1 {
		t.Fatalf("Save did not commit all three editing categories: %+v", b.saved.Edits)
	}
}

func TestProfileCustomizationRuleEditorOmitsHistory(t *testing.T) {
	m, backend := customizationFixtureModel(t)
	backend.saved.Edits.Rules.Remove = []string{"MATCH,DIRECT"}
	m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
	m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(backend.snapshot.Applied, "", "rules"))
	findTarget(t, m, incrementalMode)
	findTarget(t, m, incrementalRuleActionID("restore", 0))
	if hasAction(m.targets, customMore) || slices.Contains(m.incrementalFocusOrder(), customMore) {
		t.Fatal("restorable rules must not add a history button or focus stop")
	}
}

func TestProfileCustomizationRuleEditorOpensFromProfileMenu(t *testing.T) {
	m, backend := customizationFixtureModel(t)
	m = profileMenuRightClick(t, m, "profile.0")
	m, cmd := chooseProfileMenuItem(t, m, "edit-rules")
	m = acceptCustomizationFixture(t, m, cmd)
	c := &m.profileDialogs.customization
	if c.page.name != "rules" || !c.direct || backend.lastReadID != "p-stable-profile-id" {
		t.Fatalf("the profile menu did not open its rule editor: %q direct=%v", c.page.name, c.direct)
	}
	findTarget(t, m, incrementalRuleType)
	m, _ = click(m, findTarget(t, m, incrementalMode))
	findTarget(t, m, incrementalYAMLText)
}

func TestProfileCustomizationDirectSaveReportsWhenChangesApply(t *testing.T) {
	for _, tc := range []struct {
		name, state, message string
		applied, active      bool
	}{
		{"running", "active", "Saved and applied to the running configuration", true, true},
		{"stopped", "inactive", "Saved. Changes take effect when Mihomo starts.", true, false},
		{"unused", "active", "Saved. Select this subscription to use its changes.", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, backend := customizationFixtureModel(t)
			if !tc.applied {
				backend.snapshot.Applied = "default"
			}
			backend.snapshot.Service.Active, backend.snapshot.Service.State = tc.active, tc.state
			m.adoptSnapshot(backend.snapshot)
			cmd := m.openProfileCustomizationPage("p-stable-profile-id", "profile-card", "rules")
			m = acceptCustomizationFixture(t, m, cmd)
			if hasAction(m.targets, customSave) {
				t.Fatal("fresh editor has an actionable Save button")
			}

			m.profileDialogs.customization.incremental.rule.SetValue("save.example")
			m, cmd = click(m, findTarget(t, m, incrementalPrepend))
			m = acceptCustomizationFixture(t, m, cmd)
			if backend.saveCount != 0 {
				t.Fatal("adding a rule persisted the draft")
			}

			for _, size := range []tea.WindowSizeMsg{{Width: 120, Height: 32}, {Width: 80, Height: 24}} {
				m, _ = update(m, size)
				back, save := findTarget(t, m, customBack), findTarget(t, m, customSave)
				buttons := m.incrementalFooterButtons()
				if len(buttons) != 2 || buttons[1].Label != "Save" || back.Y != save.Y || back.X >= save.X {
					t.Fatalf("width %d: unexpected action order: %v, %v", size.Width, back, save)
				}
				m.focusIncremental(customBack)
				m, _ = update(m, special(tea.KeyTab))
				if focus := m.profileDialogs.customization.page.focus; focus != customSave {
					t.Fatalf("width %d: Tab focused %q, want Save", size.Width, focus)
				}
			}
			m, cmd = update(m, special(tea.KeyEnter))
			m = acceptCustomizationFixture(t, m, cmd)
			c := &m.profileDialogs.customization
			if c.dirty || c.page.focus != customBack || m.message != tc.message {
				t.Fatalf("save left dirty=%v, focus=%q, status=%q", c.dirty, c.page.focus, m.message)
			}
			rules := backend.saved.Edits.Rules.Prepend
			if backend.saveCount != 1 || len(rules) != 1 || rules[0] != "DOMAIN,save.example,DIRECT" {
				t.Fatalf("save did not persist the staged rule exactly once: %v", rules)
			}
		})
	}
}

func TestProfileCustomizationVisualPreviewShowsMostRecentRuleAfterAdvanced(t *testing.T) {
	for _, tc := range []struct {
		name, placement string
		width, height   int
	}{
		{"wide prepend", incrementalPrepend, 120, 32},
		{"narrow append", incrementalAppend, 80, 24},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, backend := customizationFixtureModel(t)
			m, _ = update(m, tea.WindowSizeMsg{Width: tc.width, Height: tc.height})
			cmd := m.openProfileCustomizationPage("p-stable-profile-id", "profile-card", "rules")
			m = acceptCustomizationFixture(t, m, cmd)
			m.profileDialogs.customization.incremental.rule.SetValue("preview-new.example")
			m, cmd = click(m, findTarget(t, m, tc.placement))
			m = acceptCustomizationFixture(t, m, cmd)
			m, _ = click(m, findTarget(t, m, incrementalMode))
			findTarget(t, m, incrementalYAMLText)
			c := &m.profileDialogs.customization
			if !strings.Contains(c.incremental.yaml.Value(), "DOMAIN,preview-new.example,DIRECT") {
				t.Fatal("switching to Advanced omitted the new rule from the editable YAML")
			}
			if hasAction(m.targets, customizationAction(c.page.selected)) || hasAction(m.targets, incrementalFilter) {
				t.Fatal("the advanced editor should not contain a second list or filter")
			}
			m, _ = click(m, findTarget(t, m, incrementalMode))
			selected := m.profileDialogs.customization.page.selected
			findTarget(t, m, customizationAction(selected))
			if got := m.profileDialogs.customization.rules()[selected].Text; got != "DOMAIN,preview-new.example,DIRECT" {
				t.Fatalf("returning to Visual should reveal the most recent edit, got %q", got)
			}
			m, _ = click(m, findTarget(t, m, incrementalMode))
			m, _ = click(m, findTarget(t, m, customBack))
			if backend.saveCount != 0 || m.form != "" {
				t.Fatal("canceling from Advanced did not discard changes and close the editor")
			}
		})
	}
}

func TestProfileCustomizationAdvancedYAMLFillsTheBodyWithoutACaption(t *testing.T) {
	for _, tc := range []struct {
		page, firstKey string
		width, height  int
	}{
		{"rules", "prepend", 128, 36}, {"rules", "prepend", 80, 24},
		{"proxies", "proxies", 128, 36}, {"groups", "groups", 128, 36},
	} {
		t.Run(tc.page, func(t *testing.T) {
			m, backend := customizationFixtureModel(t)
			m.locale = i18n.New(i18n.Chinese)
			m, _ = update(m, tea.WindowSizeMsg{Width: tc.width, Height: tc.height})
			m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(backend.snapshot.Applied, "", tc.page))
			m, _ = click(m, findTarget(t, m, incrementalMode))
			area := findTarget(t, m, incrementalYAMLText)
			mode := findTarget(t, m, incrementalMode)
			back := findTarget(t, m, customBack)
			screen := ansi.Strip(m.View().Content)
			line := layout.Slice(strings.Split(screen, "\n")[area.Y], area.X, area.X+area.W)
			if area.Y != mode.Y+2 || area.X+area.W != mode.X+mode.W || area.Y+area.H != back.Y ||
				!strings.HasPrefix(strings.TrimSpace(line), "1 "+tc.firstKey+":") || strings.Contains(screen, "增量配置 / YAML") {
				t.Fatalf("expected full-width numbered YAML starting on the first row with no caption: %q, YAML %+v, mode %+v", line, area, mode)
			}
			if ids := m.incrementalFocusOrder(); !slices.Equal(ids, []string{incrementalMode, incrementalYAMLText, customBack}) ||
				hasAction(m.targets, "customization.editor.import") || hasAction(m.targets, incrementalFilter) || hasAction(m.targets, customList) {
				t.Fatalf("advanced mode left a hidden import button, list or filter in its navigation: %v", ids)
			}
			m, _ = update(m, special(tea.KeyTab))
			m, _ = update(m, key("/"))
			if got := m.profileDialogs.customization.page.focus; got != customBack {
				t.Fatalf("Tab should move directly to the footer; slash must not focus a hidden filter, got %q", got)
			}
			m, _ = update(m, tea.MouseClickMsg{X: area.X + 8, Y: area.Y, Button: tea.MouseLeft})
			m, _ = update(m, tea.MouseReleaseMsg{X: area.X + 8, Y: area.Y, Button: tea.MouseLeft})
			if c := &m.profileDialogs.customization; c.page.focus != incrementalYAMLText || !c.incremental.yaml.Focused() || c.incremental.yaml.Line() != 0 {
				t.Fatal("clicking the first line should focus its YAML editor and place the caret on that line")
			}
		})
	}
}

func TestProfileCustomizationEditsAndSavesUnderlyingYAML(t *testing.T) {
	m, backend := customizationFixtureModel(t)
	cmd := m.openProfileCustomizationPage("p-stable-profile-id", "profile-card", "rules")
	m = acceptCustomizationFixture(t, m, cmd)
	openYAML := func() {
		t.Helper()
		m, _ = click(m, findTarget(t, m, incrementalMode))
		findTarget(t, m, incrementalYAMLText)
	}
	replaceYAML := func(value string) {
		t.Helper()
		m, _ = update(m, tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
		m, _ = update(m, tea.PasteMsg{Content: value})
		if got := m.profileDialogs.customization.incremental.yaml.Value(); got != value {
			t.Fatalf("YAML textarea did not accept the replacement: %q", got)
		}
	}
	openYAML()
	if got := m.profileDialogs.customization.incremental.yaml.Value(); got != "prepend: []\nappend: []\n" {
		t.Fatalf("empty advanced rule editor should start with the flat template: %q", got)
	}
	const unsupported = "rules:\n  prepend:\n    - DOMAIN,unsupported.example,DIRECT\n"
	replaceYAML(unsupported)
	m, _ = click(m, findTarget(t, m, customSave))
	c := &m.profileDialogs.customization
	if m.busy || backend.saveCount != 0 || m.failure == "" || c.page.focus != incrementalYAMLText || c.incremental.yaml.Value() != unsupported {
		t.Fatal("invalid YAML was saved, lost, or failed to report an error")
	}

	replaceYAML("prepend:\n    - DOMAIN,updated.example,DIRECT\n")
	m, cmd = click(m, findTarget(t, m, incrementalMode))
	m = acceptCustomizationFixture(t, m, cmd)
	c = &m.profileDialogs.customization
	if c.incremental.mode != incrementalFormMode || c.rules()[0].Text != "DOMAIN,updated.example,DIRECT" || backend.saveCount != 0 {
		t.Fatal("switching back did not update the visual draft without saving")
	}

	openYAML()
	if got := m.profileDialogs.customization.incremental.yaml.Value(); !strings.HasPrefix(got, "prepend:\n") || strings.Contains(got, "rules:") {
		t.Fatalf("reopening a draft should show canonical flat YAML: %q", got)
	}
	replaceYAML("prepend: ['DOMAIN,updated.example,FlatGroup']\n" +
		"proxies: [{name: FlatNode, action: add, fields: {type: direct}}]\n" +
		"groups: [{name: FlatGroup, action: add, fields: {type: select, proxies: [FlatNode]}}]\n")
	m, cmd = click(m, findTarget(t, m, customSave))
	m = acceptCustomizationFixture(t, m, cmd)
	saved := backend.saved.Edits
	rules := saved.Rules.Prepend
	if backend.saveCount != 1 || len(rules) != 1 || rules[0] != "DOMAIN,updated.example,FlatGroup" ||
		len(saved.Proxies) != 1 || saved.Proxies[0].Name != "FlatNode" || len(saved.Groups) != 1 || saved.Groups[0].Name != "FlatGroup" ||
		m.profileDialogs.customization.hasUnstagedYAML() || hasAction(m.targets, customSave) {
		t.Fatalf("Save did not persist the unified YAML or clear its dirty state: %+v", saved)
	}
}

func TestProfileCustomizationYAMLClickAndDrag(t *testing.T) {
	for _, size := range []struct {
		name          string
		width, height int
	}{
		{"wide", 120, 32},
		{"narrow", 80, 24},
	} {
		t.Run(size.name, func(t *testing.T) {
			m, _ := customizationFixtureModel(t)
			m, _ = update(m, tea.WindowSizeMsg{Width: size.width, Height: size.height})
			cmd := m.openProfileCustomizationPage("p-stable-profile-id", "profile-card", "rules")
			m = acceptCustomizationFixture(t, m, cmd)
			m, _ = click(m, findTarget(t, m, incrementalMode))

			value := strings.Repeat("# note\n", 100) + "prepend:\n        # wrapped item\n        - DOMAIN," + strings.Repeat("a", 70) + "亚太.example,DIRECT\n"
			m, _ = update(m, tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
			m, _ = update(m, tea.PasteMsg{Content: value})
			locate := func(text string) (int, int) {
				t.Helper()
				area := findTarget(t, m, incrementalYAMLText)
				lines := strings.Split(ansi.Strip(m.screen), "\n")
				for y := area.Y; y < area.Y+area.H; y++ {
					line := ansi.Cut(lines[y], area.X, area.X+area.W)
					if before, _, found := strings.Cut(line, text); found {
						return area.X + ansi.StringWidth(before), y
					}
				}
				t.Fatalf("could not find %q in YAML editor:\n%s", text, strings.Join(lines[area.Y:area.Y+area.H], "\n"))
				return 0, 0
			}

			// A narrow terminal wraps the rule. Check the mapping's line
			// number before scrolling back to the wrapped text.
			area := findTarget(t, m, incrementalYAMLText)
			wheel := tea.MouseWheelMsg{X: area.X + 4, Y: area.Y, Button: tea.MouseWheelUp}
			if size.width < 100 {
				m, _ = update(m, wheel)
			}
			x, y := locate("101 prepend:")
			area = findTarget(t, m, incrementalYAMLText)
			line := strings.Split(ansi.Strip(m.screen), "\n")[y]
			if prefix := strings.TrimSpace(ansi.Cut(line, area.X, x)); prefix != "" {
				t.Fatalf("unexpected prefix before YAML line number: %q", prefix)
			}
			if size.width < 100 {
				wheel.Button = tea.MouseWheelDown
				m, _ = update(m, wheel)
			}
			locate("103 ")
			x, y = locate("亚太")
			m, _ = update(m, tea.MouseClickMsg{X: x + 1, Y: y, Button: tea.MouseLeft})
			m, _ = update(m, tea.MouseReleaseMsg{X: x + 1, Y: y, Button: tea.MouseLeft})
			m, _ = update(m, key("X"))
			if got, want := m.profileDialogs.customization.incremental.yaml.Value(), strings.Replace(value, "亚太", "X亚太", 1); got != want {
				t.Fatalf("click in the second cell of a wide character inserted at the wrong position: %q", got)
			}

			x, y = locate("X亚太")
			end := x + ansi.StringWidth("X亚太")
			m, _ = update(m, tea.MouseClickMsg{X: end, Y: y, Button: tea.MouseLeft})
			m, _ = update(m, tea.MouseMotionMsg{X: x, Y: y, Button: tea.MouseLeft})
			m, _ = update(m, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
			m, _ = update(m, tea.MouseMotionMsg{X: end + 5, Y: y})
			if got := m.profileDialogs.customization.incremental.yaml.SelectedText(); got != "X亚太" {
				t.Fatalf("released drag selected %q, want X亚太", got)
			}
			m, _ = update(m, tea.PasteMsg{Content: "office"})
			if got, want := m.profileDialogs.customization.incremental.yaml.Value(), strings.Replace(value, "亚太", "office", 1); got != want {
				t.Fatalf("paste did not replace exactly the selected text: %q", got)
			}
		})
	}
}

func TestProfileCustomizationYAMLWheelScrollsWithoutMovingCaretOrSelection(t *testing.T) {
	for _, width := range []int{120, 80} {
		m, _ := customizationFixtureModel(t)
		height := 24
		if width == 120 {
			height = 32
		}
		m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: height})
		m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage("p-stable-profile-id", "profile-card", "rules"))
		m, _ = click(m, findTarget(t, m, incrementalMode))
		editor := &m.profileDialogs.customization.incremental.yaml
		source := "prepend:\n    # rule list\n" + strings.Repeat("    - DOMAIN,test.example,DIRECT\n", 64)
		editor.SetValue(source)
		editor.MoveToBegin()
		editor.SelectAll()
		m.layout()
		area := findTarget(t, m, incrementalYAMLText)
		wheel := tea.MouseWheelMsg{X: area.X + 4, Y: area.Y, Button: tea.MouseWheelDown}
		m, _ = update(m, wheel)
		editor = &m.profileDialogs.customization.incremental.yaml
		if editor.ScrollYOffset() != 3 || editor.Line() != 0 || editor.Column() != 0 || editor.SelectedText() != source {
			t.Fatalf("%dx%d wheel: scroll=%d, caret=%d:%d, selection=%t", width, height,
				editor.ScrollYOffset(), editor.Line(), editor.Column(), editor.HasSelection())
		}
		first := ansi.Cut(strings.Split(ansi.Strip(m.screen), "\n")[area.Y], area.X, area.X+area.W)
		if !strings.HasPrefix(strings.TrimSpace(first), "4 ") {
			t.Fatalf("%dx%d first visible line after scroll: %q", width, height, first)
		}
		point := strings.Index(first, "test.example")
		if point == -1 {
			t.Fatalf("%dx%d missing rule on scrolled line: %q", width, height, first)
		}
		m, _ = update(m, tea.MouseClickMsg{X: area.X + point, Y: area.Y, Button: tea.MouseLeft})
		m, _ = update(m, tea.MouseReleaseMsg{X: area.X + point, Y: area.Y, Button: tea.MouseLeft})
		if m.profileDialogs.customization.incremental.yaml.Line() != 3 {
			t.Fatalf("%dx%d click did not position the caret on the visible line", width, height)
		}
		wheel.Button = tea.MouseWheelUp
		m, _ = update(m, wheel)
		if editor := &m.profileDialogs.customization.incremental.yaml; editor.ScrollYOffset() != 0 || editor.Line() != 3 {
			t.Fatalf("%dx%d scroll up moved caret or did not return to start: row=%d scroll=%d", width, height,
				editor.Line(), editor.ScrollYOffset())
		}
		wheel.Button = tea.MouseWheelDown
		for range 6 {
			m, _ = update(m, wheel)
		}
		rows := m.profileDialogs.customization.incremental.yaml.Height()
		m, _ = update(m, tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
		m, _ = update(m, tea.PasteMsg{Content: strings.Repeat("# draft\n", rows+4)})
		editor = &m.profileDialogs.customization.incremental.yaml
		if want := editor.LineCount() - editor.Height(); editor.ScrollYOffset() != want {
			t.Fatalf("%dx%d shorter draft shows empty rows at the end: scroll=%d want=%d", width, height,
				editor.ScrollYOffset(), want)
		}
	}
}

func TestProfileCustomizationIncrementalDialogCentersOnResize(t *testing.T) {
	m, _ := customizationFixtureModel(t)
	m, _ = update(m, tea.ColorProfileMsg{Profile: colorprofile.ASCII})
	cmd := m.openProfileCustomizationPage("p-stable-profile-id", "profile-card", "rules")
	m = acceptCustomizationFixture(t, m, cmd)

	for _, width := range []int{120, 210, 211} {
		m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 46})
		found := false
		for _, row := range strings.Split(ansi.Strip(m.View().Content), "\n") {
			left, border, ok := strings.Cut(row, "┌")
			if !ok {
				continue
			}
			_, right, ok := strings.Cut(border, "┐")
			if !ok {
				continue
			}
			found = true
			l, r := ansi.StringWidth(left), ansi.StringWidth(right)
			if l == 0 || r < l || r-l > 1 {
				t.Fatalf("%d columns: dialog margins %d and %d are not centered", width, l, r)
			}
			break
		}
		if !found {
			t.Fatalf("%d columns: missing floating dialog border", width)
		}
	}
}

func TestProfileCustomizationDropdownCommitsOnlyOnSelection(t *testing.T) {
	for _, tc := range []struct {
		page, field, initial, next string
		tabs                       int
	}{
		{"rules", incrementalRuleType, "DOMAIN", "DOMAIN-SUFFIX", 0},
		{"rules", incrementalPolicy, "DIRECT", "PASS", 2},
	} {
		t.Run(tc.field, func(t *testing.T) {
			m, _ := customizationFixtureModel(t)
			m, _ = update(m, tea.WindowSizeMsg{Width: 210, Height: 46})
			m = profileMenuRightClick(t, m, "profile.0")
			m, cmd := chooseProfileMenuItem(t, m, "edit-"+tc.page)
			m = acceptCustomizationFixture(t, m, cmd)
			for range tc.tabs {
				m, _ = update(m, special(tea.KeyTab))
			}
			check := func(value string, open bool) {
				t.Helper()
				c := &m.profileDialogs.customization
				actual, _ := c.incrementalChoice(tc.field)
				if actual == nil || *actual != value || c.page.focus != tc.field || m.menu.IsOpen() != open {
					t.Fatalf("want %s focused with value %q and open=%v; got %q, %+v", tc.field, value, open, c.page.focus, m.menu.Items())
				}
				if open {
					anchor := findTarget(t, m, tc.field)
					popup, footer := m.menu.Bounds(), findTarget(t, m, customBack)
					if m.menu.Anchor() != anchor || popup.X != anchor.X || popup.W != anchor.W || popup.Y+popup.H > footer.Y {
						t.Fatalf("popup %+v should align with %+v above footer %+v", popup, anchor, footer)
					}
				}
			}

			m, _ = update(m, special(tea.KeyEnter))
			check(tc.initial, true)
			if got := m.menu.SelectedItem().ID; got != tc.initial {
				t.Fatalf("opened on %q, want %q", got, tc.initial)
			}
			m, _ = update(m, special(tea.KeyDown))
			check(tc.initial, true)
			m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
			check(tc.initial, true)
			if got := m.menu.SelectedItem().ID; got != tc.next {
				t.Fatalf("resize lost pending choice %q, got %q", tc.next, got)
			}
			m, _ = update(m, special(tea.KeyEscape))
			check(tc.initial, false)

			m, _ = click(m, findTarget(t, m, tc.field))
			check(tc.initial, true)
			m, _ = update(m, special(tea.KeyDown))
			opt := m.menu.OptionRegion(m.menu.SelectedIndex())
			if opt.H == 0 {
				t.Fatalf("pending option %q is outside the popup", tc.next)
			}
			m, _ = click(m, opt)
			check(tc.next, false)

			m, _ = update(m, special(tea.KeyEnter))
			m, _ = update(m, special(tea.KeyUp))
			m, _ = update(m, special(tea.KeyEnter))
			check(tc.initial, false)
		})
	}
}

func TestGlobalOverrideAvailableWithoutSubscription(t *testing.T) {
	m, b := customizationFixtureModel(t)
	b.snapshot.Profiles, b.snapshot.ProfileDetails = nil, nil
	b.snapshot.Applied = "default"
	m.snapshot = b.snapshot
	raw := []byte("rules: ['MATCH,DIRECT']\n")
	b.saved.GlobalOverrideEnabled = true
	b.fakeBackend.getDocument = func(_ context.Context, id string, kind app.ProfileDocumentKind) (app.ProfileDocument, error) {
		if id != "" || kind != app.ProfileOverrides {
			t.Fatalf("global header loaded %q %q", id, kind)
		}
		return app.ProfileDocument{ID: id, Kind: kind, Bytes: raw, OverrideEnabled: len(raw) > 0 && b.saved.GlobalOverrideEnabled}, nil
	}
	b.fakeBackend.saveDocument = func(_ context.Context, doc app.ProfileDocument, edited []byte) error {
		if doc.ID != "" || doc.Kind != app.ProfileOverrides {
			t.Fatal("global header edited a subscription document")
		}
		raw = edited
		return nil
	}
	m.layout()
	if hasAction(m.targets, "profiles.customize") {
		t.Fatal("the removed default customization action is still visible")
	}
	m, cmd := click(m, findTarget(t, m, profileGlobalOverrideAction))
	m = acceptCustomizationFixture(t, m, cmd)
	c := &m.profileDialogs.customization
	if c.page.name != "global" || !c.draft.HasGlobalOverride || !c.draft.GlobalOverrideEnabled || b.lastReadID != "" {
		t.Fatal("no-subscription access must read only the standalone global override")
	}
	m, cmd = clickCustomizationRow(t, m, "disable-override")
	m = acceptCustomizationFixture(t, m, cmd)
	if m.profileDialogs.customization.draft.GlobalOverrideEnabled || len(raw) == 0 {
		t.Fatal("toggle lost the saved global document")
	}
	m, cmd = clickCustomizationRow(t, m, "enable-override")
	m = acceptCustomizationFixture(t, m, cmd)
	if !m.profileDialogs.customization.draft.GlobalOverrideEnabled {
		t.Fatal("global document did not re-enable")
	}
	m, _ = clickCustomizationRow(t, m, "delete-override")
	m, cmd = click(m, findTarget(t, m, customSave))
	m = acceptCustomizationFixture(t, m, cmd)
	if m.profileDialogs.customization.draft.HasGlobalOverride || len(raw) != 0 || b.saveCount != 0 {
		t.Fatal("global delete modified a subscription draft or did not clear the global override")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.form != "" || m.focus != profileGlobalOverrideAction {
		t.Fatal("closing the global-only page did not restore header focus")
	}
}

func TestProfileCustomizationPreviewAndNarrowDiscard(t *testing.T) {
	m, b := customizationFixtureModel(t)
	m = profileMenuRightClick(t, m, "profile.0")
	m, cmd := chooseProfileMenuItem(t, m, "customize")
	m = acceptCustomizationFixture(t, m, cmd)
	if b.lastReadID != "p-stable-profile-id" {
		t.Fatalf("subscription configuration entry loaded %q", b.lastReadID)
	}
	m, cmd = clickCustomizationRow(t, m, "source")
	m, _ = update(m, profileJobMessage(t, cmd))
	if m.form != "runtime-config" || !strings.Contains(ansi.Strip(m.View().Content), "Original configuration") {
		t.Fatal("selected source preview did not use the shared viewer")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.form != customizationForm || m.profileDialogs.customization.page.name != "hub" {
		t.Fatal("closing preview should return to the customization hub")
	}

	m.width, m.height = 24, 12
	m.profileDialogs.customization.dirty = true
	m.layout()
	m, _ = update(m, special(tea.KeyEscape))
	cancel, discard := findTarget(t, m, customBack), findTarget(t, m, customSave)
	if discard.Y <= cancel.Y || m.profileDialogs.customization.page.focus != customBack {
		t.Fatalf("narrow discard confirmation should stack in reading order with Cancel focused: cancel=%+v discard=%+v", cancel, discard)
	}
	assertCanvas(t, m.View().Content, 24, 12)
	m, _ = update(m, special(tea.KeyEnter))
	if !m.profileDialogs.customization.dirty || m.profileDialogs.customization.page.name != "hub" {
		t.Fatal("default confirmation discarded an unsaved draft")
	}
	m, _ = update(m, special(tea.KeyEscape))
	m, _ = update(m, special(tea.KeyTab))
	if m.profileDialogs.customization.page.focus != customSave {
		t.Fatal("Tab did not advance from Cancel to Discard")
	}
	m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	if m.profileDialogs.customization.page.focus != customBack {
		t.Fatal("Shift+Tab did not restore focus to Cancel")
	}
	m, _ = click(m, findTarget(t, m, customSave))
	if m.form != "" || m.focus != "profile.0" || b.saveCount != 0 {
		t.Fatal("confirmed discard did not restore focus to its entry")
	}
}

func TestCustomizationOutboundInputAndPreviewDiff(t *testing.T) {
	for _, tc := range []struct {
		name, value string
		want        int
	}{
		{"single", "{name: A, type: socks5}", 1},
		{"batch", "- {name: A, type: socks5}\n- {name: B, type: http}", 2},
		{"wrapped", "proxies: [{name: A, type: socks5}]", 1},
		{"duplicate key", "{name: A, name: B}", 0},
		{"multiple documents", "{name: A}\n---\n{name: B}", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows, err := parseOutboundInput(tc.value, "proxies", true)
			if tc.want == 0 && err == nil || tc.want != len(rows) {
				t.Fatalf("invalid YAML parse result: count=%d err=%v", len(rows), err)
			}
		})
	}
	diff := customizationDiff([]byte("rules: [A, B, C]\nmode: rule\n"), []byte("rules: [A, D, C]\nmode: rule\n"), "unchanged")
	if diff != "@@ rules @@\n-   - B\n+   - D\n" {
		t.Fatalf("diff did not isolate the changed rule: %q", diff)
	}
}

func TestProfileCustomizationVisualEditorsHaveNoHistoryControl(t *testing.T) {
	for _, page := range []string{"rules", "proxies", "groups"} {
		t.Run(page, func(t *testing.T) {
			m, backend := customizationFixtureModel(t)
			backend.saved.Edits.Rules.Remove = []string{"MATCH,DIRECT"}
			backend.saved.Edits.Proxies = []mihomo.OutboundEdit{{
				Name: "first", Action: mihomo.OutboundUpdate, Fields: map[string]any{"port": 1082},
			}}
			backend.saved.Edits.Groups = []mihomo.OutboundEdit{{
				Name: "choice", Action: mihomo.OutboundUpdate, Members: mihomo.ListEdits{Remove: []string{"first"}},
			}}
			m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
			m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(backend.snapshot.Applied, "", page))
			findTarget(t, m, incrementalMode)
			if hasAction(m.targets, customMore) || slices.Contains(m.incrementalFocusOrder(), customMore) {
				t.Fatal("saved edits must not add a history button or focus stop")
			}
			if cmd := m.customizationClick(customMore); cmd != nil || m.profileDialogs.customization.page.name != page {
				t.Fatal("the old editor action must not open another page")
			}
		})
	}
}

func TestProfileCustomizationGroupMembersCanStillBeReset(t *testing.T) {
	m, backend := customizationFixtureModel(t)
	backend.saved.Edits.Groups = []mihomo.OutboundEdit{{
		Name: "choice", Action: mihomo.OutboundUpdate, Members: mihomo.ListEdits{Remove: []string{"first"}},
	}}
	m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
	m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(backend.snapshot.Applied, "", "groups"))
	m, _ = click(m, findTarget(t, m, incrementalOutboundActionID("manage", 0)))
	m, _ = clickCustomizationRow(t, m, "members")
	if got := m.profileDialogs.customization.groupList(); !slices.Equal(got, []string{"second"}) {
		t.Fatalf("expected the edited members before reset, got %v", got)
	}
	m, _ = click(m, findTarget(t, m, customMore))
	m, cmd := click(m, findTarget(t, m, customSave))
	m = acceptCustomizationFixture(t, m, cmd)
	if got := m.profileDialogs.customization.groupList(); !slices.Equal(got, []string{"first", "second"}) || backend.saveCount != 0 {
		t.Fatalf("membership reset should restore the source members in the draft: %v", got)
	}
}
