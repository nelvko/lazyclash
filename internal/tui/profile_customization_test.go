package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo"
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
	saved      app.ProfileCustomization
	lastReadID string
	saveCount  int
}

func buildCustomizationFixture(draft app.ProfileCustomization) app.ProfileCustomization {
	source := strings.Replace(customizationFixture, "rules: [MATCH, DIRECT]", "rules: ['MATCH,DIRECT']", 1)
	draft.Source = []byte(source)
	draft.Effective, draft.View, draft.BuildError = mihomo.BuildWithReport(mihomo.BuildOptions{
		Base: draft.Source, Edits: draft.Edits, Controller: "127.0.0.1:9091", MixedPort: 7901, Secret: "fixture",
	})
	return draft
}

func (b *customizationFixtureBackend) GetProfileCustomization(_ context.Context, id string) (app.ProfileCustomization, error) {
	b.lastReadID = id
	draft := b.saved
	draft.ProfileID, draft.ProfileName, draft.Token = id, "Office", "test-token"
	draft.Applied = id == b.snapshot.Applied
	return buildCustomizationFixture(draft), nil
}

func (b *customizationFixtureBackend) PreviewProfileCustomization(_ context.Context, draft app.ProfileCustomization) (app.ProfileCustomization, error) {
	return buildCustomizationFixture(draft), nil
}

func (b *customizationFixtureBackend) SaveProfileCustomization(_ context.Context, draft app.ProfileCustomization) (app.ProfileCustomization, error) {
	b.saveCount++
	b.saved = buildCustomizationFixture(draft)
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
	m, _ = clickCustomizationRow(t, m, "rule-row")
	m, cmd = clickCustomizationRow(t, m, "down")
	m = acceptCustomizationFixture(t, m, cmd)
	if got := m.profileDialogs.customization.rules()[0].Text; got != "DOMAIN,b.example,DIRECT" {
		t.Fatalf("move did not change effective rule order: %s", got)
	}
	m, _ = update(m, special(tea.KeyEscape))
	m, _ = clickCustomizationRow(t, m, "proxies")
	m, _ = clickCustomizationRow(t, m, "outbound-row")
	m, cmd = clickCustomizationRow(t, m, "remove")
	m = acceptCustomizationFixture(t, m, cmd)
	if m.profileDialogs.customization.draft.BuildError == nil ||
		strings.Contains(ansi.Strip(m.View().Content), "Save & apply") {
		t.Fatal("removing a still-referenced node should produce a draft error")
	}
	m, _ = update(m, special(tea.KeyEscape))
	m, _ = clickCustomizationRow(t, m, "groups")
	m, _ = clickCustomizationRow(t, m, "outbound-row")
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
		len(b.saved.Edits.Proxies) != 1 || len(b.saved.Edits.Groups) != 1 || len(b.saved.Edits.Rules.Prepend) != 2 {
		t.Fatalf("Save did not commit all three editing categories: %+v", b.saved.Edits)
	}
}

func TestProfileCustomizationPreviewAndNarrowDiscard(t *testing.T) {
	m, b := customizationFixtureModel(t)
	m, cmd := click(m, findTarget(t, m, "profiles.customize"))
	m = acceptCustomizationFixture(t, m, cmd)
	if b.lastReadID != "default" {
		t.Fatalf("direct configuration entry loaded %q", b.lastReadID)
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
	if m.form != "" || m.focus != "profiles.customize" || b.saveCount != 0 {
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
