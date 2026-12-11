package tui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func workspaceSavingFixture(t *testing.T, category string, width int, reloaded, pending bool) (Model, layout.Region, tea.Cmd) {
	t.Helper()
	m, b := customizationFixtureModel(t)
	m.locale = i18n.New(i18n.Chinese)
	b.saveReloaded, b.saved.Pending = reloaded, pending
	const old = "# reviewed document\n"
	b.saved.Documents.Rules, b.saved.Documents.Proxies, b.saved.Documents.Groups = old, old, old
	m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 26})
	m = acceptCustomizationFixture(t, m, m.openProfileCustomization(b.snapshot.Applied, "profile.0"))
	index, raw := 2, "prepend: ['DOMAIN,saved.invalid,DIRECT']\n"
	switch category {
	case "proxies":
		index, raw = 3, "prepend: [{name: Fixture node, type: direct}]\n"
	case "groups":
		index, raw = 4, "prepend: [{name: Fixture group, type: select, proxies: [DIRECT]}]\n"
	}
	m, _ = click(m, findTarget(t, m, customizationAction(index)))
	before := findTarget(t, m, customDocument)
	m, _ = click(m, findTarget(t, m, customIncrementalEdit))
	m, _ = click(m, findTarget(t, m, incrementalYAMLTab))
	m, _ = update(m, tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
	m, _ = update(m, tea.PasteMsg{Content: raw})
	m, cmd := click(m, findTarget(t, m, customSave))
	if !m.busy || m.workspaceSaveNotice() != nil {
		t.Fatal("the editor should not show a toast while saving")
	}
	return m, before, cmd
}

func TestWorkspaceSaveNoticeUsesOnlyConfirmedResultAboveSamePreview(t *testing.T) {
	for _, tc := range []struct {
		category, message string
		width             int
		reloaded, pending bool
	}{
		{"rules", "已保存并生效", 132, true, false},
		{"proxies", "已保存", 80, false, false},
		{"groups", "已保存", 80, true, true},
	} {
		t.Run(tc.category, func(t *testing.T) {
			m, before, cmd := workspaceSavingFixture(t, tc.category, tc.width, tc.reloaded, tc.pending)
			m = acceptCustomizationFixture(t, m, cmd)
			item := m.workspaceSaveNotice()
			c := &m.profileDialogs.customization
			if item == nil || item.Message != tc.message || item.Kind != "done" || item.remaining != notificationSuccessDuration ||
				item.started.IsZero() || m.message != "" || len(m.notification.overlays) != 1 || len(m.notification.items) != 1 ||
				c.page.focus != customIncrementalEdit || c.page.name != "delta-"+tc.category {
				t.Fatalf("expected only one timed success above the original preview: item=%+v editor=%+v", item, c.page)
			}
			after := findTarget(t, m, customDocument)
			card := m.notification.overlays[0].Bounds
			screen := ansi.Strip(m.View().Content)
			if after != before || layout.Overlap(after, card) || card.X <= m.width/2 || strings.Count(screen, tc.message) != 1 {
				t.Fatal("notification shifted the document, covered YAML, or echoed success inline")
			}
			m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 34})
			item = m.workspaceSaveNotice()
			if item == nil || item.started.IsZero() || !hasAction(m.targets, workspaceSaveCloseID(item.ID)) ||
				layout.Overlap(findTarget(t, m, customDocument), m.notification.overlays[0].Bounds) {
				t.Fatal("resizing a visible preview lost or duplicated its toast")
			}
			m, _ = update(m, notificationExpiredMsg{id: item.ID, generation: item.generation})
			if len(m.notification.items) != 0 || m.workspaceSaveNotice() != nil || m.profileDialogs.customization.page.focus != customIncrementalEdit {
				t.Fatal("the normal expiry event did not quietly clear the toast")
			}
		})
	}
}

func TestWorkspaceSaveNoticeDismissalAndNavigationCannotReplay(t *testing.T) {
	for _, via := range []string{"mouse", "keyboard", "leave preview", "open editor", "unpainted resize"} {
		t.Run(via, func(t *testing.T) {
			m, _, cmd := workspaceSavingFixture(t, "rules", 132, false, false)
			m = acceptCustomizationFixture(t, m, cmd)
			item := m.workspaceSaveNotice()
			if item == nil {
				t.Fatal("fixture did not publish toast")
			}
			id := workspaceSaveCloseID(item.ID)
			switch via {
			case "mouse":
				m, _ = click(m, findTarget(t, m, id))
			case "keyboard":
				m, _ = update(m, special(tea.KeyTab))
				if c := m.profileDialogs.customization; c.page.focus != id {
					t.Fatal("Tab cannot reach the existing notice close action")
				}
				m, _ = update(m, special(tea.KeyEscape))
			case "leave preview":
				m, _ = update(m, special(tea.KeyEscape))
				m, _ = click(m, findTarget(t, m, customizationAction(2)))
			case "open editor":
				m, _ = click(m, findTarget(t, m, customIncrementalEdit))
				if !m.profileDialogs.customization.incrementalPage() || hasAction(m.targets, id) {
					t.Fatal("toast carried over into the editable surface")
				}
				m, _ = update(m, special(tea.KeyEscape))
			case "unpainted resize":
				m, _ = update(m, tea.WindowSizeMsg{Width: 20, Height: 7})
				m, _ = update(m, tea.WindowSizeMsg{Width: 132, Height: 38})
			}
			if m.profileDialogs.customization.page.name != "delta-rules" || m.workspaceSaveNotice() != nil ||
				len(m.notification.items) != 0 || hasAction(m.targets, id) {
				t.Fatal("cleared preview toast survived, replayed, or dismissed the wrong modal")
			}
			if via == "mouse" || via == "keyboard" {
				if focus := m.profileDialogs.customization.page.focus; focus != customIncrementalEdit {
					t.Fatal("closing the scoped notice stole edit-action focus")
				}
			}
			m, _ = update(m, special(tea.KeyEscape))
			m, _ = update(m, special(tea.KeyEscape))
			if m.form != "" || len(m.notification.items) != 0 || strings.Contains(ansi.Strip(m.View().Content), "已保存") {
				t.Fatal("success replayed on the profile cards after exit")
			}
		})
	}
}

func TestWorkspaceSaveFailureAndUnsavedStateStayBelowYAML(t *testing.T) {
	m, _, _ := workspaceSavingFixture(t, "rules", 80, false, false)
	msg := "Fixture save validation failed"
	m, _ = update(m, customizationResult{id: m.id, operation: "save", err: errors.New(msg)})
	assertBelow := func(m Model, status string) {
		t.Helper()
		tab := findTarget(t, m, incrementalYAMLTab)
		doc := findTarget(t, m, incrementalYAMLText)
		back := findTarget(t, m, customBack)
		lines := strings.Split(ansi.Strip(m.View().Content), "\n")
		if doc.Y != tab.Y+tab.H || !strings.Contains(lines[back.Y-1], status) || doc.Y+doc.H != back.Y-1 ||
			!m.profileDialogs.customization.hasUnstagedYAML() || m.workspaceSaveNotice() != nil ||
			len(m.notification.items) != 0 {
			t.Fatalf("editable feedback must stay below the YAML without adding a header or a toast:\n%s", m.View().Content)
		}
	}
	assertBelow(m, msg)
	m, _ = click(m, findTarget(t, m, incrementalYAMLText))
	m, _ = update(m, tea.KeyPressMsg{Code: 'x', Text: "x"})
	assertBelow(m, m.tr("customization.dirty"))
}

func TestWorkspaceAggregateStatusDoesNotMovePreviewTabs(t *testing.T) {
	for _, width := range []int{132, 80} {
		m := openWorkspaceFooterFixture(t, i18n.English, width, 26)
		tab := findTarget(t, m, customizationPreviewPrefix+"effective")
		doc := findTarget(t, m, customDocument)
		m.failure = "Fixture preview diagnostic"
		m.layout()
		lines := strings.Split(ansi.Strip(m.View().Content), "\n")
		bottom := findTarget(t, m, customClose).Y - 1
		if findTarget(t, m, customizationPreviewPrefix+"effective").Y != tab.Y ||
			findTarget(t, m, customDocument).Y != doc.Y || !strings.Contains(lines[bottom], m.failure) {
			t.Fatal("the aggregate diagnostic appeared above the preview or shifted the tabs")
		}
	}
}

func TestWorkspaceSaveNoticeDoesNotPromoteOtherNotifications(t *testing.T) {
	m, _, cmd := workspaceSavingFixture(t, "rules", 132, false, false)
	m.notification.publish(Notification{Key: "profile.refresh", Page: "profiles", Kind: "error", Message: "unrelated dashboard error"}, -1)
	ordinary := m.notification.nextID
	m = acceptCustomizationFixture(t, m, cmd)
	item := m.workspaceSaveNotice()
	if item == nil || len(m.notification.items) != 2 || len(m.notification.overlays) != 1 ||
		strings.Contains(ansi.Strip(m.View().Content), "unrelated dashboard error") {
		t.Fatal("opening the scoped completion also surfaced unrelated dashboard feedback")
	}
	m, _ = update(m, special(tea.KeyEscape))
	m, _ = update(m, special(tea.KeyEscape))
	if len(m.notification.items) != 1 || m.notification.items[0].ID != ordinary ||
		!strings.Contains(ansi.Strip(m.View().Content), "unrelated dashboard error") {
		t.Fatal("leaving the workspace dropped or replaced the unrelated dashboard feedback")
	}
}

func TestWorkspaceFooterCloseDiscardsScopedNotice(t *testing.T) {
	m, _, cmd := workspaceSavingFixture(t, "rules", 132, false, false)
	m = acceptCustomizationFixture(t, m, cmd)
	if m.workspaceSaveNotice() == nil {
		t.Fatal("fixture did not show success on the preview")
	}
	profileID := m.profileDialogs.customization.id
	m, _ = click(m, findTarget(t, m, customClose))
	if m.form != "" || m.workspaceSaveNotice() != nil || len(m.notification.items) != 0 {
		t.Fatal("workspace Close failed to remove the one-time save notification")
	}
	m = acceptCustomizationFixture(t, m, m.openProfileCustomization(profileID, "profile.0"))
	m, _ = click(m, findTarget(t, m, customizationAction(2)))
	if len(m.notification.items) != 0 || m.workspaceSaveNotice() != nil {
		t.Fatal("saved notification replayed on a reopened preview")
	}
}
