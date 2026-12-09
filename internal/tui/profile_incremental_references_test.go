package tui

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestIncrementalOutboundReferenceGuardPreservesDirtyDraftAndSave(t *testing.T) {
	for _, tc := range []struct {
		category, kind string
		keyboard       bool
	}{
		{"proxies", "socks5", false},
		{"groups", "select", true},
	} {
		t.Run(tc.category, func(t *testing.T) {
			const target = "Target added"
			const rule = "DOMAIN,branch.example.invalid," + target
			m, backend := customizationFixtureModel(t)
			m.locale = i18n.New(i18n.Chinese)
			m.noColor, m.colorProfile, m.theme = false, colorprofile.TrueColor, preferences.ThemeDark
			accent, neutral, primary := theme.ModalButtonAccentBackground, theme.ModalButtonSecondaryBackground, theme.PrimaryButtonBackground
			if tc.keyboard {
				m.theme = preferences.ThemeLight
				accent, neutral, primary = "#d6e5f5", "#bac6cf", theme.MistBlue
			}
			fields := map[string]any{"type": tc.kind}
			if tc.category == "proxies" {
				fields["server"], fields["port"], fields["password"] = "192.0.2.1", 1080, "do-not-show"
			} else {
				fields["proxies"] = []any{"DIRECT"}
			}
			added := mihomo.OutboundEdit{Name: target, Action: mihomo.OutboundAdd, Prepend: true, Fields: fields}
			backend.saved.Edits.Rules.Prepend = []string{rule}
			if tc.category == "proxies" {
				backend.saved.Edits.Proxies = []mihomo.OutboundEdit{added}
			} else {
				backend.saved.Edits.Groups = []mihomo.OutboundEdit{added}
			}
			m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
			m = profileMenuRightClick(t, m, "profile.0")
			m, cmd := chooseProfileMenuItem(t, m, "edit-"+tc.category)
			m = acceptCustomizationFixture(t, m, cmd)
			edited := m.profileDialogs.customization.draft.Edits
			edited.Rules.Append = []string{"DOMAIN,unsaved.example.invalid,DIRECT"}
			m = acceptCustomizationFixture(t, m, m.updateCustomizationEdits(edited))
			c := &m.profileDialogs.customization
			request := m.id
			if !c.dirty || !c.canSave() || !hasAction(m.targets, customSave) {
				t.Fatal("fixture must begin with a valid unsaved draft")
			}
			if tc.keyboard {
				m, _ = click(m, findTarget(t, m, customizationAction(0)))
				m, _ = update(m, special(tea.KeyTab)) // Move to relocate.
				m, _ = update(m, special(tea.KeyTab)) // Move to delete.
				m, cmd = update(m, special(tea.KeyEnter))
			} else {
				m, cmd = click(m, findTarget(t, m, incrementalOutboundActionID("remove", 0)))
			}
			c = &m.profileDialogs.customization
			if cmd != nil || m.busy || m.id != request || !reflect.DeepEqual(c.draft.Edits, edited) ||
				!c.dirty || !c.canSave() || !hasAction(m.targets, customSave) || c.page.focus != incrementalReferences || c.draft.BuildError != nil {
				t.Fatal("the blocked deletion changed or revalidated a saveable draft")
			}
			if c.outbounds()[0].Name != target || c.outbounds()[0].Removed ||
				!strings.Contains(ansi.Strip(m.View().Content), "仍有 1 处引用") {
				t.Fatal("the target must stay present and the reference count must be visible")
			}
			expectActionFill(t, m, incrementalReferences, m.incrementalLabel("view_references"), accent)
			expectActionFill(t, m, customBack, m.tr("customization.cancel"), neutral)
			expectActionFill(t, m, customSave, m.tr("customization.save"), primary)
			if tc.keyboard {
				m, _ = update(m, special(tea.KeyEnter))
			} else {
				m, _ = click(m, findTarget(t, m, incrementalReferences))
			}
			if m.form != "runtime-config" || !strings.Contains(ansi.Strip(m.View().Content), "引用："+target) ||
				!slices.Equal(m.profileDialogs.runtimeConfig.lines, []string{"第 1 条规则：" + rule}) ||
				strings.Contains(m.View().Content, "do-not-show") {
				t.Fatal("reference details did not show exactly the rule without node details")
			}
			m, _ = update(m, special(tea.KeyEscape))
			c = &m.profileDialogs.customization
			if m.form != customizationForm || c.page.name != tc.category || c.page.selected != 0 || c.page.focus != incrementalReferences || !c.canSave() || backend.saveCount != 0 {
				t.Fatal("the reference viewer did not return to the same saveable draft and focus")
			}

			// Simulate the next validated draft after removing the referencing
			// rule. The guard must not retain a remembered block.
			edited.Rules.Prepend = nil
			m = acceptCustomizationFixture(t, m, m.updateCustomizationEdits(edited))
			if hasAction(m.targets, incrementalReferences) {
				t.Fatal("the previous draft's reference warning survived a new preview")
			}
			m, cmd = click(m, findTarget(t, m, incrementalOutboundActionID("remove", 0)))
			m = acceptCustomizationFixture(t, m, cmd)
			if slices.ContainsFunc(m.profileDialogs.customization.outbounds(), func(row mihomo.OutboundRow) bool { return row.Name == target }) {
				t.Fatal("after reference removal a custom outbound should be deletable")
			}
		})
	}
}
