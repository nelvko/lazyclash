package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func TestProfileOverrideEmptyLayoutUsesFooterEdit(t *testing.T) {
	for _, tc := range []struct {
		name, language string
		width, height  int
		heading        string
		labels         [2]string
	}{
		{"wide", i18n.Chinese, 136, 38, "此订阅", [2]string{"全局覆写", "YAML 覆写"}},
		{"narrow", i18n.English, 80, 24, "This subscription", [2]string{"Global override", "YAML override"}},
		{"compact", i18n.Chinese, 24, 16, "此订阅", [2]string{"全局覆写", "YAML 覆写"}},
		{"compact-en", i18n.English, 24, 16, "This subscription", [2]string{"Global", "YAML"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, b := customizationFixtureModel(t)
			m.locale = i18n.New(tc.language)
			m, _ = update(m, tea.WindowSizeMsg{Width: tc.width, Height: tc.height})
			m = profileMenuRightClick(t, m, "profile.0")
			m, cmd := chooseProfileMenuItem(t, m, "customize")
			m = acceptCustomizationFixture(t, m, cmd)
			global, profile := findTarget(t, m, customizationAction(0)), findTarget(t, m, customizationAction(1))
			if global.H != 1 || profile.H != 1 || global.X != profile.X || global.Y != profile.Y+5 {
				t.Fatalf("expected separate single-line scope entries, got %+v and %+v", global, profile)
			}
			screenLines := strings.Split(ansi.Strip(m.View().Content), "\n")
			heading := ansi.Cut(screenLines[profile.Y-1], profile.X, profile.X+profile.W)
			if strings.TrimSpace(heading) != tc.heading {
				t.Fatalf("scope group heading = %q, want %q", heading, tc.heading)
			}
			for i, r := range []layout.Region{global, profile} {
				line := ansi.Cut(screenLines[r.Y], r.X, r.X+r.W)
				suffix := m.tr("customization.workspace.unset")
				if i == workspaceGlobalItem {
					suffix += " ›"
				}
				label, ok := strings.CutSuffix(strings.TrimSpace(line), suffix)
				if !ok || strings.TrimSpace(label) != tc.labels[i] {
					t.Fatalf("scope row label/status = %q, want %q and the unavailable status", line, tc.labels[i])
				}
			}
			if screen := ansi.Strip(m.View().Content); !strings.Contains(screen, m.tr("profile_menu.override")+" · Office") ||
				strings.Contains(screen, "订阅覆写 ·") || strings.Contains(screen, "Subscription override ·") {
				t.Fatal("workspace title did not match the shortened menu in", tc.language)
			}
			m, _ = click(m, profile)
			create := findTarget(t, m, customOverrideEdit)
			assertCustomizationReadingOrder(t, m, []string{customBack, customClose, customOverrideEdit})
			screen := ansi.Strip(m.View().Content)
			wide := tc.width >= customizationWideWidth
			if strings.Count(screen, m.tr("customization.workspace.edit_local")) != 1 {
				t.Fatalf("Edit must appear once in the footer: %s", screen)
			}
			previewLabel := "customization.workspace.back_list"
			if wide {
				previewLabel = "customization.workspace.preview"
			}
			if tc.width >= 80 && (!strings.Contains(screen, m.tr("customization.workspace.no_yaml")) ||
				strings.Count(screen, m.tr(previewLabel)) != 1) {
				t.Fatalf("missing empty-state text or configuration preview label: %s", screen)
			}
			ids := m.customizationFocusOrder(false)
			if !wide && (len(ids) != 3 || ids[0] != customBack || ids[1] != customClose || ids[2] != customOverrideEdit) {
				t.Fatalf("unexpected narrow empty scope focus order: %v", ids)
			}
			focusCustomizationByTab(t, &m, customOverrideEdit)
			reads := 0
			b.getDocument = func(ctx context.Context, id string, kind app.ProfileDocumentKind) (app.ProfileDocument, error) {
				if kind != app.ProfileOverrides || id != "p-stable-profile-id" {
					t.Fatalf("wrong override target: %s/%s", kind, id)
				}
				reads++
				return app.ProfileDocument{ID: id, Kind: kind}, ctx.Err()
			}
			if tc.language == i18n.Chinese {
				m, cmd = update(m, special(tea.KeyEnter))
			} else {
				m, cmd = click(m, create)
			}
			opened, ok := profileJobMessage(t, cmd).(profileEditorOpenedMsg)
			defer opened.state.cleanup()
			if !ok || opened.err != nil || reads != 1 || b.overrideWrites != 0 {
				t.Fatal("footer create did not open the existing editor without writing")
			}
		})
	}
}

func TestProfileOverrideExistingKeepsYAMLPreviewAndFooterActions(t *testing.T) {
	m, b := customizationFixtureModel(t)
	b.saved.ProfileOverride = []byte("dns:\n  enable: true\n")
	b.saved.HasProfileOverride = true
	m = acceptCustomizationFixture(t, m, m.openProfileCustomization(b.snapshot.Applied, "profile.0"))
	m, _ = click(m, findTarget(t, m, customizationAction(1)))
	preview, edit := findTarget(t, m, customDocument), findTarget(t, m, customOverrideEdit)
	if edit.Y < preview.Y+preview.H || !strings.Contains(ansi.Strip(m.View().Content), "enable: true") ||
		strings.Contains(ansi.Strip(m.View().Content), m.tr("customization.workspace.no_yaml")) {
		t.Fatalf("saved override must have full YAML preview and footer edit: %s", m.View().Content)
	}
	buttons := m.customizationButtons()
	if buttons[len(buttons)-1] != (customizationButton{customOverrideEdit, "workspace.edit_local", components.ButtonPrimary}) {
		t.Fatalf("saved override edit should remain the primary footer action: %v", buttons)
	}
}

func TestProfileOverridePreviewEntryFollowsLayoutWithoutDuplicates(t *testing.T) {
	m, b := customizationFixtureModel(t)
	m, _ = update(m, tea.WindowSizeMsg{Width: 132, Height: 38})
	m = acceptCustomizationFixture(t, m, m.openProfileCustomization(b.snapshot.Applied, "profile.0"))
	preview := findTarget(t, m, customizationRailPreview)
	firstScope := findTarget(t, m, customizationAction(workspaceProfileItem))
	if preview.X != firstScope.X || preview.Y >= firstScope.Y {
		t.Fatalf("configuration preview must lead the rail: %+v vs %+v", preview, firstScope)
	}
	screen := ansi.Strip(m.View().Content)
	if strings.Count(screen, m.tr("customization.workspace.preview")) != 1 {
		t.Fatalf("wide preview should be labeled once: %s", screen)
	}
	m, _ = click(m, findTarget(t, m, customizationPreviewPrefix+"source"))
	m, _ = click(m, findTarget(t, m, customizationAction(1)))
	railBack := findTarget(t, m, customBack)
	if railBack.X != preview.X || railBack.Y != preview.Y {
		t.Fatalf("the scope's return should be at the same rail position: %+v", railBack)
	}
	for _, action := range m.customizationButtons() {
		if action.id == customBack {
			t.Fatal("wide scope rendered a second return in the footer")
		}
	}
	m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	back := findTarget(t, m, customBack)
	assertCustomizationReadingOrder(t, m, []string{customBack, customClose, customOverrideEdit})
	if hasAction(m.targets, customizationRailAction(false, 0)) {
		t.Fatalf("narrow detail should only expose the footer return: %+v", back)
	}
	m, _ = update(m, tea.WindowSizeMsg{Width: 132, Height: 38})
	if findTarget(t, m, customBack) != railBack || m.profileDialogs.customization.page.focus != customBack {
		t.Fatal("resize moved or lost the return action")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if c := m.profileDialogs.customization; c.page.name != "hub" || c.previewTab != "source" || c.page.focus != customizationAction(1) || b.saveCount != 0 {
		t.Fatal("return did not restore the original preview and scope focus")
	}
	m, _ = click(m, findTarget(t, m, customizationRailPreview))
	m, _ = update(m, special(tea.KeyDown))
	if c := m.profileDialogs.customization; c.page.focus != customizationRailAction(false, workspaceProfileItem) || c.page.name != "profile" {
		t.Fatal("Down from preview did not move to the first override entry")
	}
}

func TestOverrideScopesKeepOnePreviewReturnAndNoAggregateTabs(t *testing.T) {
	for _, layoutCase := range []struct {
		name, language string
		width, height  int
		wide           bool
	}{
		{"wide", i18n.Chinese, 132, 38, true},
		{"narrow", i18n.English, 80, 24, false},
	} {
		for _, scope := range []struct {
			name, raw, other, action string
			index                    int
		}{
			{"profile", "log-level: info", "log-level: debug", customOverrideEdit, 1},
		} {
			t.Run(layoutCase.name+"/"+scope.name, func(t *testing.T) {
				m, b := openPopulatedOverrideScopeFixture(t, layoutCase.language, layoutCase.width, layoutCase.height)
				m.profileDialogs.customization.draft.GlobalOverrideEnabled = false
				m.profileDialogs.customization.draft.ProfileOverrideEnabled = false
				m = enterAggregatePreview(t, m)
				m.profileDialogs.customization.fullDiff = true
				m, _ = click(m, findTarget(t, m, customizationPreviewPrefix+"diff"))
				if !layoutCase.wide {
					m, _ = update(m, special(tea.KeyEscape))
				}
				m, _ = click(m, findTarget(t, m, customizationAction(scope.index)))
				back := findTarget(t, m, customBack)
				action := findTarget(t, m, scope.action)
				screen := ansi.Strip(m.View().Content)
				detail := m.tr("customization.workspace.local_title")
				document := findTarget(t, m, customDocument)
				lines := strings.Split(screen, "\n")
				if !strings.Contains(lines[document.Y], scope.raw) || strings.Contains(screen, scope.other) ||
					strings.Contains(screen, m.tr("customization.workspace.saved_yaml")) {
					t.Fatal("scope detail doesn't start with its own saved YAML")
				}
				if layoutCase.wide {
					if document.Y != back.Y || strings.Contains(screen, detail) {
						t.Fatal("wide scope showed duplicate context above the YAML")
					}
				} else if !strings.Contains(lines[document.Y-1], detail) ||
					!strings.Contains(lines[document.Y-1], m.customizationOverrideStatus(true, false)) ||
					strings.Count(screen, detail) != 1 {
					t.Fatal("narrow scope must show exactly one contextual title with its status")
				}
				for _, tab := range customizationPreviewTabs {
					if hasAction(m.targets, customizationPreviewPrefix+tab) {
						t.Fatalf("scope detail replicated aggregate tab %q", tab)
					}
				}
				label, wrong := "customization.workspace.back_list", "customization.workspace.preview"
				if layoutCase.wide {
					label, wrong = wrong, label
					if back.X >= action.X || back.Y >= action.Y {
						t.Fatal("wide return must be in the left rail")
					}
				} else if back.Y < findTarget(t, m, customDocument).Y || hasAction(m.targets, customizationRailAction(false, 0)) {
					t.Fatal("narrow scope must keep its footer return instead of a left rail")
				}
				if strings.Count(screen, m.tr(label)) != 1 || layoutCase.wide && strings.Contains(screen, m.tr(wrong)) {
					t.Fatal("preview return is missing or duplicated")
				}
				if layoutCase.wide {
					focusCustomizationByTab(t, &m, customBack)
					m, _ = update(m, special(tea.KeyEnter))
				} else {
					m, _ = click(m, back)
				}
				if c := m.profileDialogs.customization; c.page.name != "hub" || c.previewTab != "diff" ||
					c.page.focus != customizationAction(scope.index) || b.saveCount != 0 {
					t.Fatal("return discarded the selected preview tab or scope focus, or caused a write")
				}
			})
		}
	}
}

func TestOverrideScopeResizeDoesNotFocusOrOpenAnUnpaintedDocument(t *testing.T) {
	m, b := openPopulatedOverrideScopeFixture(t, i18n.English, 80, 24)
	m = enterAggregatePreview(t, m)
	m, _ = click(m, findTarget(t, m, customizationPreviewPrefix+"source"))
	m, _ = update(m, special(tea.KeyEscape))
	m, _ = click(m, findTarget(t, m, customizationAction(workspaceProfileItem)))
	m, _ = click(m, findTarget(t, m, customDocument))
	m, _ = update(m, tea.WindowSizeMsg{Width: 24, Height: 8})
	findTarget(t, m, customBack)
	if hasAction(m.targets, customDocument) {
		t.Fatal("fixture unexpectedly still has room for the raw YAML pane")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.form != customizationForm || m.busy {
		t.Fatal("Enter opened a raw YAML pane that isn't on screen")
	}
	m, _ = update(m, special(tea.KeyTab))
	if c := m.profileDialogs.customization; !hasAction(m.targets, c.page.focus) {
		t.Fatalf("Tab did not move to a visible action: %q", c.page.focus)
	}
	m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	if c := m.profileDialogs.customization; !hasAction(m.targets, c.page.focus) {
		t.Fatalf("Shift+Tab focused an invisible action: %q", c.page.focus)
	}
	focusCustomizationByTab(t, &m, customBack)
	m, _ = update(m, special(tea.KeyEnter))
	m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	if c := m.profileDialogs.customization; c.page.name != "hub" || c.previewTab != "source" || b.saveCount != 0 {
		t.Fatal("keyboard could not return from a short scope to the unchanged preview")
	}
}

func openPopulatedOverrideScopeFixture(t *testing.T, language string, width, height int) (Model, *customizationFixtureBackend) {
	t.Helper()
	m, b := customizationFixtureModel(t)
	b.saved.GlobalOverride, b.saved.HasGlobalOverride = []byte("log-level: debug\n"), true
	b.saved.ProfileOverride, b.saved.ProfileOverrideEnabled, b.saved.HasProfileOverride = []byte("log-level: info\n"), true, true
	m.locale = i18n.New(language)
	m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: height})
	m = profileMenuRightClick(t, m, "profile.0")
	m, cmd := chooseProfileMenuItem(t, m, "customize")
	return acceptCustomizationFixture(t, m, cmd), b
}

func TestStandaloneGlobalOverrideHasOneScopeTitleBeforeYAML(t *testing.T) {
	for _, width := range []int{118, 80} {
		m, b := customizationFixtureModel(t)
		m.locale = i18n.New(i18n.Chinese)
		b.saved.GlobalOverride = []byte("log-level: debug\n")
		b.saved.HasGlobalOverride = true
		b.saved.GlobalOverrideEnabled = false
		m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 24})
		m = acceptCustomizationFixture(t, m, m.openGlobalOverride())
		doc := findTarget(t, m, customDocument)
		lines := strings.Split(ansi.Strip(m.View().Content), "\n")
		title := m.tr("customization.workspace.global_title")
		if doc.Y != 3 || !strings.Contains(lines[1], title) ||
			!strings.Contains(lines[1], m.customizationOverrideStatus(true, false)) ||
			!strings.Contains(lines[doc.Y], "log-level: debug") {
			t.Fatalf("width %d: expected one scope title, then YAML, got:\n%s", width, strings.Join(lines, "\n"))
		}
	}
}
