package tui

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/components"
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
	saveCount       int
	saveReloaded    bool
	overrideWrites  int
	baselineReads   int
	localBaseline   func(app.ProfileCustomization) ([]byte, error)
	failProfileRead bool
}

func buildCustomizationFixture(draft app.ProfileCustomization) app.ProfileCustomization {
	source := strings.Replace(customizationFixture, "rules: [MATCH, DIRECT]", "rules: ['MATCH,DIRECT']", 1)
	draft.Source = []byte(source)
	opts := mihomo.BuildOptions{
		Base: draft.Source, Edits: draft.Edits, Controller: "127.0.0.1:9091", MixedPort: 7901, Secret: "fixture",
	}
	if draft.GlobalOverrideEnabled {
		opts.GlobalOverride = draft.GlobalOverride
	}
	if draft.ProfileOverrideEnabled {
		opts.Overrides = draft.ProfileOverride
	}
	draft.Effective, draft.View, draft.BuildError = mihomo.BuildWithReport(opts)
	return draft
}

func (b *customizationFixtureBackend) GetProfileCustomization(_ context.Context, id string) (app.ProfileCustomization, error) {
	b.lastReadID = id
	if b.failProfileRead {
		return app.ProfileCustomization{}, errors.New("profile unavailable")
	}
	draft := b.saved
	draft.ProfileID, draft.ProfileName, draft.Token = id, "Office", "test-token"
	draft.Applied = id == b.snapshot.Applied
	return buildCustomizationFixture(draft), nil
}

func stageCustomizationFixtureYAML(draft app.ProfileCustomization) app.ProfileCustomization {
	switch draft.YAMLKind {
	case "rules":
		draft.Documents.Rules = draft.YAMLText
	case "proxies":
		draft.Documents.Proxies = draft.YAMLText
	case "groups":
		draft.Documents.Groups = draft.YAMLText
	}
	draft.YAMLKind, draft.YAMLText = "", ""
	return draft
}

func (b *customizationFixtureBackend) PreviewProfileCustomization(_ context.Context, draft app.ProfileCustomization) (app.ProfileCustomization, error) {
	return buildCustomizationFixture(stageCustomizationFixtureYAML(draft)), nil
}

func (b *customizationFixtureBackend) SaveProfileCustomization(_ context.Context, draft app.ProfileCustomization) (app.ProfileCustomization, error) {
	b.saveCount++
	b.saved = buildCustomizationFixture(stageCustomizationFixtureYAML(draft))
	saved := b.saved
	saved.Reloaded = b.saveReloaded
	return saved, saved.BuildError
}

func (b *customizationFixtureBackend) BuildProfileLocalBaseline(ctx context.Context, draft app.ProfileCustomization) ([]byte, error) {
	b.baselineReads++
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if b.localBaseline != nil {
		return b.localBaseline(draft)
	}
	if !draft.ProfileOverrideEnabled && draft.Edits.Empty() {
		return draft.Effective, nil
	}
	opts := mihomo.BuildOptions{Base: draft.Source, Controller: "127.0.0.1:9091", MixedPort: 7901, Secret: "fixture"}
	if draft.GlobalOverrideEnabled {
		opts.GlobalOverride = draft.GlobalOverride
	}
	return mihomo.Build(opts)
}

func (b *customizationFixtureBackend) SetProfileOverrideEnabled(_ context.Context, id string, enabled bool) error {
	b.overrideWrites++
	if id == "" {
		b.saved.GlobalOverrideEnabled = enabled
	} else {
		b.saved.ProfileOverrideEnabled = enabled
	}
	return nil
}

func (b *customizationFixtureBackend) GetProfileDocument(ctx context.Context, id string, kind app.ProfileDocumentKind) (app.ProfileDocument, error) {
	if id != "" || kind != app.ProfileOverrides {
		return b.fakeBackend.GetProfileDocument(ctx, id, kind)
	}
	return app.ProfileDocument{ID: id, Kind: kind, Bytes: b.saved.GlobalOverride, OverrideEnabled: b.saved.GlobalOverrideEnabled}, ctx.Err()
}

func (b *customizationFixtureBackend) SaveProfileDocument(ctx context.Context, doc app.ProfileDocument, raw []byte) error {
	if doc.ID != "" || doc.Kind != app.ProfileOverrides {
		return b.fakeBackend.SaveProfileDocument(ctx, doc, raw)
	}
	b.overrideWrites++
	b.saved.GlobalOverride = raw
	b.saved.HasGlobalOverride = len(raw) != 0
	if !b.saved.HasGlobalOverride {
		b.saved.GlobalOverrideEnabled = false
	}
	return ctx.Err()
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

func chooseWorkspaceEditor(t *testing.T, m Model, editor string) (Model, tea.Cmd) {
	t.Helper()
	if incrementalPreviewKind(m.profileDialogs.customization.page.name) != editor {
		index := slices.IndexFunc(m.customizationRail(), func(row customizationItem) bool { return row.action == editor })
		m, _ = click(m, findTarget(t, m, customizationRailAction(m.profileDialogs.customization.page.name == "hub", index)))
	}
	return click(m, findTarget(t, m, customIncrementalEdit))
}

func openWorkspaceEditorFromCard(t *testing.T, m Model, editor string) Model {
	t.Helper()
	if m.form != customizationForm {
		m = profileMenuRightClick(t, m, "profile.0")
		var cmd tea.Cmd
		m, cmd = chooseProfileMenuItem(t, m, "customize")
		m = acceptCustomizationFixture(t, m, cmd)
	}
	m, _ = chooseWorkspaceEditor(t, m, editor)
	return m
}

func TestProfileCustomizationBlocksReferencedSourceNodeAndShowsTheGroup(t *testing.T) {
	m, backend := customizationFixtureModel(t)
	m = openWorkspaceEditorFromCard(t, m, "proxies")
	m, cmd := click(m, findTarget(t, m, incrementalOutboundActionID("remove", 0)))
	c := &m.profileDialogs.customization
	if cmd != nil || m.busy || c.draft.BuildError != nil || c.dirty || c.canSave() || len(c.draft.View.Proxies) != 2 {
		t.Fatal("blocked deletion must not start preview, change a clean draft, or alter Save")
	}
	if warning := m.incrementalDeleteWarning(); warning != "Cannot delete: 1 references to node first" {
		t.Fatalf("missing reference count: %q", warning)
	}
	m, _ = click(m, findTarget(t, m, incrementalReferences))
	if m.form != "runtime-config" || !slices.Equal(m.profileDialogs.runtimeConfig.lines, []string{"Proxy group choice · member 1"}) {
		t.Fatal("the read-only view did not show the referencing group and member")
	}
	m, _ = click(m, findTarget(t, m, runtimeCloseID))
	if c = &m.profileDialogs.customization; m.form != customizationForm || c.page.name != "proxies" ||
		c.page.focus != incrementalReferences || c.dirty || backend.saveCount != 0 {
		t.Fatal("closing references did not return to the unmodified editor")
	}
}

func TestProfileCustomizationVisualEditorsHaveNoHistoryControl(t *testing.T) {
	for _, page := range []string{"rules", "proxies", "groups"} {
		t.Run(page, func(t *testing.T) {
			m, backend := customizationFixtureModel(t)
			backend.saved.Edits.Rules.Remove = []string{"MATCH,DIRECT"}
			backend.saved.Edits.Proxies = []mihomo.OutboundEdit{{
				Name: "added-node", Action: mihomo.OutboundAdd, Fields: map[string]any{"type": "direct"},
			}}
			backend.saved.Edits.Groups = []mihomo.OutboundEdit{{
				Name: "added-group", Action: mihomo.OutboundAdd, Fields: map[string]any{"type": "select", "proxies": []any{"DIRECT"}},
			}}
			m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
			m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(backend.snapshot.Applied, "", page))
			findTarget(t, m, incrementalYAMLTab)
			if strings.Contains(ansi.Strip(m.View().Content), "Review and restore changes") {
				t.Fatal("saved edits must not add a history button")
			}
		})
	}
}

func TestProfileCustomizationWorkspaceCancelRetainsParentDraft(t *testing.T) {
	m, backend := customizationFixtureModel(t)
	m = profileMenuRightClick(t, m, "profile.0")
	m, cmd := chooseProfileMenuItem(t, m, "customize")
	m = acceptCustomizationFixture(t, m, cmd)
	parent := m.profileDialogs.customization.draft.Edits
	const retained = "DOMAIN,retained.example,DIRECT"
	parent.Rules.Prepend = []string{retained}
	m = acceptCustomizationFixture(t, m, m.updateCustomizationEdits(parent))
	act := func(id string) tea.Cmd {
		var command tea.Cmd
		m, command = click(m, findTarget(t, m, id))
		return command
	}
	m, _ = chooseWorkspaceEditor(t, m, "proxies")
	act(customBack)
	if c := m.profileDialogs.customization; c.page.name != "delta-proxies" || !c.dirty {
		t.Fatal("closing an untouched editor should keep the earlier workspace draft without a prompt")
	}
	m, _ = chooseWorkspaceEditor(t, m, "proxies")
	m.profileDialogs.customization.incremental.links.SetValue("socks5://127.0.0.1:1082#discard")
	m.layout()
	cmd = act(incrementalPrepend)
	m = acceptCustomizationFixture(t, m, cmd)
	act(customBack)
	if m.profileDialogs.customization.page.name != "confirm" {
		t.Fatal("modified workspace editor should ask before discarding")
	}
	act(customSave)
	if c := m.profileDialogs.customization; c.page.name != "delta-proxies" || !c.dirty || !slices.Equal(c.draft.Edits.Rules.Prepend, []string{retained}) || len(c.draft.Edits.Proxies) != 0 {
		t.Fatal("discard should restore the earlier workspace draft only")
	}
	m, _ = chooseWorkspaceEditor(t, m, "groups")
	m.profileDialogs.customization.incremental.name.SetValue("new group")
	m.profileDialogs.customization.incremental.picked = []string{"first"}
	m.layout()
	cmd = act(incrementalAppend)
	m = acceptCustomizationFixture(t, m, cmd)
	cmd = act(customSave)
	m = acceptCustomizationFixture(t, m, cmd)
	got := backend.saved.Edits
	if backend.saveCount != 1 || m.form != customizationForm || m.profileDialogs.customization.page.name != "delta-groups" || !slices.Equal(got.Rules.Prepend, []string{retained}) || len(got.Groups) != 1 {
		t.Fatalf("editor Save should commit the full workspace draft and return to preview: %+v", got)
	}
}

func TestProfileCustomizationDirectSaveReportsWhenChangesApply(t *testing.T) {
	for _, tc := range []struct {
		name, state, message      string
		applied, active, reloaded bool
	}{
		{"confirmed reload", "active", "Saved and applied", true, true, true},
		{"running unchanged", "active", "Saved", true, true, false},
		{"stopped", "inactive", "Saved", true, false, false},
		{"unused", "active", "Saved", false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, backend := customizationFixtureModel(t)
			if !tc.applied {
				backend.snapshot.Applied = "default"
			}
			backend.snapshot.Service.Active, backend.snapshot.Service.State = tc.active, tc.state
			backend.saveReloaded = tc.reloaded
			m.adoptSnapshot(backend.snapshot)
			cmd := m.openProfileCustomizationPage("p-stable-profile-id", "profile-card", "rules")
			m = acceptCustomizationFixture(t, m, cmd)
			if hasAction(m.targets, customSave) {
				t.Fatal("fresh editor has an actionable Save button")
			}

			m.profileDialogs.customization.incremental.rule.SetValue("save.example")
			m.layout()
			m, cmd = click(m, findTarget(t, m, incrementalPrepend))
			m = acceptCustomizationFixture(t, m, cmd)
			if backend.saveCount != 0 {
				t.Fatal("adding a rule persisted the draft")
			}

			for _, size := range []tea.WindowSizeMsg{{Width: 120, Height: 32}, {Width: 80, Height: 24}} {
				m, _ = update(m, size)
				back, save := findTarget(t, m, customBack), findTarget(t, m, customSave)
				buttons := m.incrementalFooterButtons()
				if len(buttons) != 2 || buttons[0].Label != "Cancel" || buttons[1].Label != "Save" || back.Y != save.Y || back.X >= save.X {
					t.Fatalf("width %d: unexpected action order: %v, %v", size.Width, back, save)
				}
				m.focusIncremental(customBack)
				m, _ = update(m, special(tea.KeyTab))
				if focus := m.profileDialogs.customization.page.focus; focus != customSave {
					t.Fatalf("width %d: Tab focused %q, want Save", size.Width, focus)
				}
			}
			m, cmd = update(m, special(tea.KeyEnter))
			m, _ = update(m, special(tea.KeyEscape))
			if !m.busy || m.opCtx.Err() != nil || m.form != customizationForm || backend.saveCount != 0 ||
				len(m.notification.items) != 0 || slices.ContainsFunc(m.incrementalFooterButtons(), func(b components.FooterButton) bool { return !b.Options.Disabled }) {
				t.Fatal("editor allowed input, dismissal or a notice before save acknowledgment")
			}
			m = acceptCustomizationFixture(t, m, cmd)
			if m.form != "" || m.message != tc.message || len(m.notification.items) != 1 {
				t.Fatalf("save did not close with one notice: form=%q message=%q notices=%+v", m.form, m.message, m.notification.items)
			}
			notice := m.notification.items[0]
			if notice.Silent || notice.Page != "profiles" || notice.Context != "" || notice.Message != tc.message {
				t.Fatalf("unexpected subscription notice: %+v", notice)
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
			m.layout()
			m, cmd = click(m, findTarget(t, m, tc.placement))
			m = acceptCustomizationFixture(t, m, cmd)
			m, _ = click(m, otherIncrementalModeTab(t, m))
			findTarget(t, m, incrementalYAMLText)
			c := &m.profileDialogs.customization
			if !strings.Contains(c.incremental.yaml.Value(), "DOMAIN,preview-new.example,DIRECT") {
				t.Fatal("switching to Advanced omitted the new rule from the editable YAML")
			}
			if hasAction(m.targets, customizationAction(c.page.selected)) || hasAction(m.targets, incrementalFilter) {
				t.Fatal("the advanced editor should not contain a second list or filter")
			}
			m, _ = click(m, otherIncrementalModeTab(t, m))
			selected := m.profileDialogs.customization.page.selected
			findTarget(t, m, customizationAction(selected))
			if got := m.profileDialogs.customization.rules()[selected].Text; got != "DOMAIN,preview-new.example,DIRECT" {
				t.Fatalf("returning to Visual should reveal the most recent edit, got %q", got)
			}
			m, _ = click(m, otherIncrementalModeTab(t, m))
			m, _ = click(m, findTarget(t, m, customBack))
			if m.profileDialogs.customization.page.name != "confirm" {
				t.Fatal("Cancel in dirty Advanced should ask before discarding")
			}
			m, _ = click(m, findTarget(t, m, customSave))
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
		{"proxies", "prepend", 128, 36}, {"groups", "prepend", 128, 36},
	} {
		t.Run(tc.page, func(t *testing.T) {
			m, backend := customizationFixtureModel(t)
			m.locale = i18n.New(i18n.Chinese)
			m, _ = update(m, tea.WindowSizeMsg{Width: tc.width, Height: tc.height})
			m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(backend.snapshot.Applied, "", tc.page))
			m, _ = click(m, otherIncrementalModeTab(t, m))
			area := findTarget(t, m, incrementalYAMLText)
			mode := findTarget(t, m, incrementalYAMLTab)
			back := findTarget(t, m, customBack)
			screen := ansi.Strip(m.View().Content)
			line := layout.Slice(strings.Split(screen, "\n")[area.Y], area.X, area.X+area.W)
			if area.Y != mode.Y+mode.H || area.X+area.W != mode.X+mode.W || area.Y+area.H != back.Y ||
				!strings.HasPrefix(strings.TrimSpace(line), "1│ "+tc.firstKey+":") || strings.Contains(screen, "增量配置 / YAML") {
				t.Fatalf("expected full-width numbered YAML starting on the first row with no caption: %q, YAML %+v, mode %+v", line, area, mode)
			}
			if ids := m.incrementalFocusOrder(); !slices.Equal(ids, []string{incrementalFormTab, incrementalYAMLTab, incrementalYAMLText, yamlToolZoom, yamlToolPaste, yamlToolFormat, customBack}) ||
				hasAction(m.targets, "customization.editor.import") || hasAction(m.targets, incrementalFilter) || hasAction(m.targets, customList) {
				t.Fatalf("advanced mode left a hidden import button, list or filter in its navigation: %v", ids)
			}
			m, _ = update(m, special(tea.KeyTab))
			m, _ = update(m, key("/"))
			if got := m.profileDialogs.customization.page.focus; got != yamlToolZoom {
				t.Fatalf("Tab should reach the first footer tool; slash must not focus a hidden filter, got %q", got)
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
	initialProxies := []mihomo.OutboundEdit{{Name: "FlatNode", Action: mihomo.OutboundAdd, Fields: map[string]any{"type": "direct"}}}
	initialGroups := []mihomo.OutboundEdit{{Name: "FlatGroup", Action: mihomo.OutboundAdd, Fields: map[string]any{"type": "select", "proxies": []any{"FlatNode"}}}}
	backend.saved.Edits.Proxies, backend.saved.Edits.Groups = initialProxies, initialGroups
	m = openWorkspaceEditorFromCard(t, m, "rules")
	var cmd tea.Cmd
	openYAML := func() {
		t.Helper()
		m, _ = click(m, otherIncrementalModeTab(t, m))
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
	if got := m.profileDialogs.customization.incremental.yaml.Value(); got != "prepend: []\nappend: []\nremove: []\n" {
		t.Fatalf("empty scoped rule editor should start with the three operations, not other categories: %q", got)
	}
	for _, unsupported := range []string{"rules: {}\n", "changes: []\n", "proxies: []\n", "groups: []\n"} {
		replaceYAML(unsupported)
		m, _ = click(m, findTarget(t, m, customSave))
		c := &m.profileDialogs.customization
		if m.busy || backend.saveCount != 0 || m.failure == "" || c.page.focus != incrementalYAMLText || c.incremental.yaml.Value() != unsupported {
			t.Fatalf("invalid YAML %q was saved, lost, or failed to report an error", unsupported)
		}
	}

	const authored = "prepend: ['DOMAIN,updated.example,FlatGroup']\n"
	replaceYAML(authored)
	m, cmd = click(m, otherIncrementalModeTab(t, m))
	m = acceptCustomizationFixture(t, m, cmd)
	c := &m.profileDialogs.customization
	if c.incremental.mode != incrementalFormMode || c.rules()[0].Text != "DOMAIN,updated.example,FlatGroup" || backend.saveCount != 0 {
		t.Fatal("switching back did not update the visual draft without saving")
	}
	openYAML()
	if got := m.profileDialogs.customization.incremental.yaml.Value(); got != authored {
		t.Fatalf("reopening the staged draft should show the author's scoped rule YAML: %q", got)
	}
	m, cmd = click(m, findTarget(t, m, customSave))
	m = acceptCustomizationFixture(t, m, cmd)
	saved := backend.saved.Edits
	if backend.saveCount != 1 || !slices.Equal(saved.Rules.Prepend, []string{"DOMAIN,updated.example,FlatGroup"}) ||
		!reflect.DeepEqual(initialProxies, saved.Proxies) || !reflect.DeepEqual(initialGroups, saved.Groups) || m.profileDialogs.customization.page.name != "delta-rules" {
		t.Fatalf("Save affected another category or failed to persist the scoped rule YAML: %+v", saved)
	}

	m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(backend.snapshot.Applied, "", "rules"))
	openYAML()
	replaceYAML("prepend: []\nappend: []\nremove: []\n")
	m, cmd = click(m, findTarget(t, m, customSave))
	m = acceptCustomizationFixture(t, m, cmd)
	saved = backend.saved.Edits
	if backend.saveCount != 2 || saved.Rules.Count() != 0 || !reflect.DeepEqual(initialProxies, saved.Proxies) || !reflect.DeepEqual(initialGroups, saved.Groups) {
		t.Fatalf("Clearing rules affected another category: %+v", saved)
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
			m, _ = click(m, otherIncrementalModeTab(t, m))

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

			// The complete search toolbar leaves fewer YAML rows visible on a
			// narrow terminal. Scroll to the mapping header before checking its
			// line number, then return to the wrapped rule for the pointer test.
			area := findTarget(t, m, incrementalYAMLText)
			wheel := tea.MouseWheelMsg{X: area.X + 4, Y: area.Y, Button: tea.MouseWheelUp}
			if size.width < 100 {
				m, _ = update(m, wheel)
			}
			x, y := locate("101│ prepend:")
			area = findTarget(t, m, incrementalYAMLText)
			line := strings.Split(ansi.Strip(m.screen), "\n")[y]
			if prefix := strings.TrimSpace(ansi.Cut(line, area.X, x)); prefix != "" {
				t.Fatalf("unexpected prefix before YAML line number: %q", prefix)
			}
			if size.width < 100 {
				wheel.Button = tea.MouseWheelDown
				m, _ = update(m, wheel)
			}
			locate("103│ ")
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
		m, _ = click(m, otherIncrementalModeTab(t, m))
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
		if !strings.HasPrefix(strings.TrimSpace(first), "4│ ") {
			t.Fatalf("%dx%d first visible line after scroll: %q", width, height, first)
		}
		point := strings.Index(first, "test.example")
		if point == -1 {
			t.Fatalf("%dx%d missing rule on scrolled line: %q", width, height, first)
		}
		m, _ = update(m, tea.MouseClickMsg{X: area.X + ansi.StringWidth(first[:point]), Y: area.Y, Button: tea.MouseLeft})
		m, _ = update(m, tea.MouseReleaseMsg{X: area.X + ansi.StringWidth(first[:point]), Y: area.Y, Button: tea.MouseLeft})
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

func TestProfileCustomizationSelectCommitsOnlyOnSelection(t *testing.T) {
	for _, tc := range []struct {
		page, field, initial, next string
		tabs                       int
	}{
		{"rules", incrementalRuleType, "DOMAIN", "DOMAIN-SUFFIX", 0},
		{"rules", incrementalPolicy, "DIRECT", "PASS", 2},
		{"groups", incrementalGroupType, "select", "url-test", 0},
	} {
		t.Run(tc.field, func(t *testing.T) {
			m, _ := customizationFixtureModel(t)
			m, _ = update(m, tea.WindowSizeMsg{Width: 210, Height: 46})
			m = openWorkspaceEditorFromCard(t, m, tc.page)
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

func TestProfileCustomizationPreviewAndNarrowDiscard(t *testing.T) {
	m, b := customizationFixtureModel(t)
	m = profileMenuRightClick(t, m, "profile.0")
	m, cmd := chooseProfileMenuItem(t, m, "customize")
	m = acceptCustomizationFixture(t, m, cmd)
	if b.lastReadID != "p-stable-profile-id" {
		t.Fatalf("subscription editor loaded %q", b.lastReadID)
	}
	c := &m.profileDialogs.customization
	c.draft.Source = append(append([]byte(nil), c.draft.Source...), []byte(strings.Repeat("# retained config\n", 7_000))...)
	m, _ = click(m, findTarget(t, m, customizationPreviewPrefix+"source"))
	if m.form != customizationForm || !strings.Contains(ansi.Strip(m.View().Content), "proxy-groups:") {
		t.Fatal("selecting the original YAML should update the inline preview")
	}
	m, cmd = click(m, findTarget(t, m, customOpenDocument))
	m, _ = update(m, profileJobMessage(t, cmd))
	if m.form != "runtime-config" || !strings.Contains(ansi.Strip(m.View().Content), "Original configuration") {
		t.Fatal("selected source preview did not use the shared viewer")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.form != customizationForm || m.profileDialogs.customization.page.name != "hub" ||
		m.profileDialogs.customization.page.focus != customOpenDocument {
		t.Fatal("closing the full viewer should return focus to its workspace button")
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

func TestProfileCustomizationWorkspaceLayoutAndFocus(t *testing.T) {
	for _, tc := range []struct {
		name          string
		width, height int
		wide          bool
	}{
		{name: "split", width: 120, height: 32, wide: true},
		{name: "stacked", width: 80, height: 24},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, b := customizationFixtureModel(t)
			b.saved = app.ProfileCustomization{
				GlobalOverride:    []byte("dns:\n  nameserver: [223.5.5.5]\n"),
				ProfileOverride:   []byte("dns:\n  nameserver: [1.1.1.1]\n"),
				HasGlobalOverride: true, GlobalOverrideEnabled: true, HasProfileOverride: true,
				Edits: mihomo.ConfigEdits{Rules: mihomo.RuleEdits{
					Prepend: []string{"DOMAIN,work.example,DIRECT"},
					Append:  []string{"DOMAIN,after-match.example,DIRECT"},
				}},
			}
			m = profileMenuRightClick(t, m, "profile.0")
			m, cmd := chooseProfileMenuItem(t, m, "customize")
			m = acceptCustomizationFixture(t, m, cmd)
			m, _ = update(m, tea.WindowSizeMsg{Width: tc.width, Height: tc.height})
			assertCanvas(t, m.View().Content, tc.width, tc.height)

			global := findTarget(t, m, customizationAction(0))
			rail := m.workspaceRailIDs()
			assertCustomizationReadingOrder(t, m, rail)
			if !tc.wide {
				assertCustomizationTabs(t, &m, append(rail, customClose))
				if hasAction(m.targets, customDocument) || hasAction(m.targets, customizationPreviewPrefix+"source") {
					t.Fatal("narrow list unexpectedly painted aggregate preview")
				}
				m = enterAggregatePreview(t, m)
			} else if preview := findTarget(t, m, customizationPreviewPrefix+"source"); preview.X < global.X+global.W {
				t.Fatalf("wide preview should sit beside the navigation: global=%+v preview=%+v", global, preview)
			}
			document, close := findTarget(t, m, customDocument), findTarget(t, m, customClose)
			if close.X+close.W != document.X+document.W || hasAction(m.targets, customIncrementalEdit) ||
				hasAction(m.targets, customizationPreviewPrefix+"rules") {
				t.Fatal("aggregate preview exposed a delta edit shortcut")
			}
			if screen := ansi.Strip(m.View().Content); m.profileDialogs.customization.previewTab != "effective" ||
				!strings.Contains(screen, "Final config") || !strings.Contains(screen, "223.5.5.5") {
				t.Fatalf("subscription preview did not show the final configuration by default:\n%s", screen)
			}

			title, raw, available := m.workspaceDocument()
			if title != "effective" || !available || !strings.Contains(string(raw), "work.example") ||
				!strings.Contains(string(raw), "MATCH,DIRECT") {
				t.Fatal("final configuration lost the effective rules")
			}

			focus := []string{customizationPreviewPrefix + "source", customizationPreviewPrefix + "effective",
				customizationPreviewPrefix + "diff", customizationPreviewPrefix + "diagnostics", customDocument}
			if tc.wide {
				focus = append(rail, focus...)
			} else {
				focus = append(focus, customBack)
			}
			focus = append(focus, customClose)
			focusCustomizationByTab(t, &m, focus[0])
			assertCustomizationTabs(t, &m, focus)
			focusCustomizationByTab(t, &m, customizationPreviewPrefix+"diagnostics")
			m, _ = update(m, special(tea.KeyEnter))
			if screen := ansi.Strip(m.View().Content); m.form != customizationForm || !strings.Contains(screen, "An earlier MATCH rule") {
				t.Fatalf("diagnostics should open in the preview panel:\n%s", screen)
			}

			// Open global management directly, keeping diagnostics and the draft guard.
			if !tc.wide {
				m, _ = update(m, special(tea.KeyEscape))
			}
			global = findTarget(t, m, customizationAction(workspaceGlobalItem))
			m.profileDialogs.customization.dirty = true
			m, cmd = click(m, global)
			if cmd != nil || m.profileDialogs.customization.page.name != "hub" ||
				!m.profileDialogs.customization.dirty || m.failure != m.tr("customization.finish_draft") {
				t.Fatal("global management did not protect the unsaved profile draft")
			}
			m.profileDialogs.customization.dirty = false
			m, cmd = click(m, findTarget(t, m, customizationAction(workspaceGlobalItem)))
			m = acceptCustomizationFixture(t, m, cmd)
			screen := ansi.Strip(m.View().Content)
			if got := m.profileDialogs.customization.page.name; got != globalOverridePage ||
				hasAction(m.targets, customizationRailAction(false, workspaceGlobalItem)) ||
				!strings.Contains(screen, "223.5.5.5") || strings.Contains(screen, "1.1.1.1") {
				t.Fatalf("link did not open the independent global manager: %q\n%s", got, screen)
			}
			actions := []string{customBack, customOverrideToggle, customOverrideDelete, customOverrideEdit}
			assertCustomizationReadingOrder(t, m, actions)
			assertCustomizationTabs(t, &m, append(actions, customDocument, customBack))
			assertCustomizationTabs(t, &m, actions[:3])
			m, _ = update(m, special(tea.KeyEnter))
			if m.profileDialogs.customization.page.name != "confirm" || m.profileDialogs.customization.page.focus != customBack {
				t.Fatal("deleting an override must open a confirmation focused on Cancel")
			}
			m, _ = update(m, special(tea.KeyEnter))
			if !b.saved.HasGlobalOverride || b.overrideWrites != 0 || m.profileDialogs.customization.page.name != globalOverridePage {
				t.Fatal("the default action deleted the saved override")
			}
			m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
			m, cmd = update(m, special(tea.KeyEnter))
			m = acceptCustomizationFixture(t, m, cmd)
			m, cmd = update(m, special(tea.KeyEscape))
			m = acceptCustomizationFixture(t, m, cmd)
			c := &m.profileDialogs.customization
			if b.overrideWrites != 1 || c.page.name != "hub" || c.page.focus != customizationAction(workspaceGlobalItem) ||
				c.draft.GlobalOverrideEnabled || c.previewTab != "diagnostics" {
				t.Fatal("return from management did not refresh the status and restore the prior workspace and tab")
			}

			focusCustomizationByTab(t, &m, customizationAction(workspaceProfileItem))
			m, _ = update(m, special(tea.KeyEnter))
			if screen := ansi.Strip(m.View().Content); !strings.Contains(screen, "1.1.1.1") || strings.Contains(screen, "223.5.5.5") {
				t.Fatalf("the disabled scope should retain and show its saved YAML:\n%s", screen)
			}
			if hasAction(m.targets, customOverrideToggle) || hasAction(m.targets, customOverrideDelete) ||
				b.saved.ProfileOverrideEnabled || strings.Contains(string(m.profileDialogs.customization.draft.Effective), "1.1.1.1") {
				t.Fatal("a disabled local override should not have management controls or affect the effective config")
			}

			m, _ = update(m, special(tea.KeyEscape))
			if got := m.profileDialogs.customization.page.focus; got != customizationAction(1) {
				t.Fatalf("return from the scope focused %q, want the profile override entry", got)
			}
		})
	}
}

func TestGlobalOverrideEntryWorksWithoutProfiles(t *testing.T) {
	m, original := profileClickModel(t, false, false, true, false)
	b := &customizationFixtureBackend{fakeBackend: original.fakeBackend, failProfileRead: true}
	b.snapshot.Applied, b.snapshot.Profiles, b.snapshot.ProfileDetails = "", nil, nil
	m.adoptSnapshot(b.snapshot)
	m.backend = b
	for _, size := range [][2]int{{120, 32}, {40, 16}, {24, 16}} {
		m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		findTarget(t, m, profileGlobalOverrideAction)
		if !m.pageHeader().enabled(profileGlobalOverrideAction) || hasAction(m.contentTargets(), profileGlobalOverrideAction) {
			t.Fatal("an empty library must offer Global override only in the shared toolbar")
		}
		m.focus = profileGlobalOverrideAction
		m, _ = update(m, special(tea.KeyTab))
		if m.focus == profileGlobalOverrideAction {
			t.Fatal("Tab should move past global override without focusing another configuration entry")
		}
		m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
		if m.focus != profileGlobalOverrideAction {
			t.Fatal("Shift+Tab did not return to global override")
		}
	}
	m.focus = profileGlobalOverrideAction
	m, cmd := update(m, special(tea.KeyEnter))
	m = acceptCustomizationFixture(t, m, cmd)
	if b.lastReadID != "" || !hasAction(m.targets, customOverrideEdit) || hasAction(m.targets, customOverrideToggle) {
		t.Fatal("empty global scope requires a profile or exposes an enable action")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.form != "" || m.focus != profileGlobalOverrideAction {
		t.Fatal("closing global management did not return focus to the text entry")
	}
}

func TestGlobalOverrideManagerDeletesTheDisplayedDocument(t *testing.T) {
	m, b := customizationFixtureModel(t)
	b.saved = app.ProfileCustomization{
		GlobalOverride:        []byte("dns: {enable: false}\n"),
		GlobalOverrideEnabled: true,
		HasGlobalOverride:     true,
	}
	m = openGlobalOverrideThroughProfileForTest(t, m)
	m, _ = click(m, findTarget(t, m, customOverrideDelete))
	if !strings.Contains(ansi.Strip(m.View().Content), "both with and without a selected subscription") {
		t.Fatal("delete confirmation did not identify the instance-wide effect")
	}
	m, cmd := click(m, findTarget(t, m, customSave))
	m = acceptCustomizationFixture(t, m, cmd)
	if b.overrideWrites != 1 || b.saved.HasGlobalOverride || hasAction(m.targets, customOverrideDelete) ||
		m.profileDialogs.customization.page.focus != customOverrideEdit {
		t.Fatal("confirmed global deletion did not update the manager")
	}
}

func focusCustomizationByTab(t *testing.T, m *Model, id string) {
	t.Helper()
	for range len(m.customizationFocusOrder(len(m.customizationRows()) != 0)) {
		if m.profileDialogs.customization.page.focus == id {
			return
		}
		*m, _ = update(*m, special(tea.KeyTab))
	}
	t.Fatalf("Tab did not reach customization action %q", id)
}

func assertCustomizationTabs(t *testing.T, m *Model, ids []string) {
	t.Helper()
	for i, id := range ids {
		if i != 0 {
			*m, _ = update(*m, special(tea.KeyTab))
		}
		if got := m.profileDialogs.customization.page.focus; got != id {
			t.Fatalf("Tab focus = %q, want %q", got, id)
		}
	}
	for i := len(ids) - 2; i >= 0; i-- {
		*m, _ = update(*m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
		if got := m.profileDialogs.customization.page.focus; got != ids[i] {
			t.Fatalf("Shift+Tab focus = %q, want %q", got, ids[i])
		}
	}
	for range len(ids) - 1 {
		*m, _ = update(*m, special(tea.KeyTab))
	}
}

func assertCustomizationReadingOrder(t *testing.T, m Model, ids []string) {
	t.Helper()
	var last layout.Region
	for i, id := range ids {
		target := findTarget(t, m, id)
		if i != 0 && (target.Y < last.Y || target.Y == last.Y && target.X < last.X+last.W) {
			t.Fatalf("targets are not in visual order: %+v, %+v", last, target)
		}
		last = target
	}
}

func TestProfileCustomizationWorkspaceVisibleFocusAtCompactSizes(t *testing.T) {
	for _, tc := range []struct {
		name          string
		width, height int
		draft         bool
	}{
		{name: "wide", width: 120, height: 24},
		{name: "narrow", width: 40, height: 16},
		{name: "compact", width: 24, height: 16},
		{name: "compact draft", width: 24, height: 16, draft: true},
	} {
		for _, lang := range []string{i18n.English, i18n.Chinese} {
			t.Run(lang+"/"+tc.name, func(t *testing.T) {
				m, _ := customizationFixtureModel(t)
				m.locale = i18n.New(lang)
				cmd := m.openProfileCustomization("p-stable-profile-id", "profile-card")
				m = acceptCustomizationFixture(t, m, cmd)
				if tc.draft {
					c := &m.profileDialogs.customization
					c.dirty, c.previewTab = true, "source"
				}
				m, _ = update(m, tea.WindowSizeMsg{Width: tc.width, Height: tc.height})
				ids := m.customizationFocusOrder(true)
				start := slices.Index(ids, m.profileDialogs.customization.page.focus)
				if start < 0 {
					t.Fatal("initial focus does not belong to the workspace")
				}
				ids = append(append([]string(nil), ids[start:]...), ids[:start]...)
				for _, id := range ids {
					if got := m.profileDialogs.customization.page.focus; got != id {
						t.Fatalf("focus = %q, want %q", got, id)
					}
					findTarget(t, m, id)
					m, _ = update(m, special(tea.KeyTab))
				}
			})
		}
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
			rows, err := parseOutboundInput(tc.value, "proxies")
			if tc.want == 0 && err == nil || tc.want != len(rows) {
				t.Fatalf("invalid YAML parse result: count=%d err=%v", len(rows), err)
			}
		})
	}
	diff := customizationDiff([]byte("rules: [A, B, C]\nmode: rule\n"), []byte("rules: [A, D, C]\nmode: rule\n"), "unchanged", "rule diff limit")
	if diff != "@@ rules @@\n-   - B\n+   - D\n" {
		t.Fatalf("diff did not isolate the changed rule: %q", diff)
	}
}
