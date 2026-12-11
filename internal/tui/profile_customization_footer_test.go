package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

func openWorkspaceFooterFixture(t *testing.T, language string, width, height int) Model {
	t.Helper()
	m, _ := customizationFixtureModel(t)
	m.locale = i18n.New(language)
	m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: height})
	m = profileMenuRightClick(t, m, "profile.0")
	m, cmd := chooseProfileMenuItem(t, m, "customize")
	return enterAggregatePreview(t, acceptCustomizationFixture(t, m, cmd))
}

func enterAggregatePreview(t *testing.T, m Model) Model {
	t.Helper()
	if m.profileDialogs.customization.page.name == "hub" && !m.customizationWide() {
		m, _ = click(m, findTarget(t, m, customizationRailPreview))
	}
	return m
}

func TestWorkspaceFullConfigsAppearOnlyAfterByteLimit(t *testing.T) {
	for _, tab := range []string{"source", "effective"} {
		for _, limit := range []int{2_000, workspacePreviewByteLimit, workspacePreviewByteLimit + 1} {
			t.Run(fmt.Sprintf("%s/%d", tab, limit), func(t *testing.T) {
				m := openWorkspaceFooterFixture(t, i18n.English, 100, 24)
				c := &m.profileDialogs.customization
				// The preview cannot fit on screen at any size, but only
				// clipping its stored bytes calls for a full-view button.
				data := []byte(strings.Repeat("# x\n", limit/4) + strings.Repeat(" ", limit%4))
				if tab == "source" {
					c.draft.Source = data
				} else {
					c.draft.Effective = data
					c.inlineKey = ""
				}
				m, _ = click(m, findTarget(t, m, customizationPreviewPrefix+tab))
				full := limit > workspacePreviewByteLimit
				if hasAction(m.targets, customOpenDocument) != full || m.profileDialogs.customization.inlineLimited != full {
					t.Fatal("buffer and button disagreed about whether the full config fits")
				}
				m, _ = click(m, findTarget(t, m, customDocument))
				if hint := m.customizationHelp(); strings.Contains(hint, "Enter Expand view") != full || !strings.Contains(hint, "Scroll") {
					t.Fatalf("the keyboard hint disagreed with the available actions: %q", hint)
				}
				m, cmd := update(m, special(tea.KeyEnter))
				if full {
					m, _ = update(m, profileJobMessage(t, cmd))
					if m.form != "runtime-config" || !m.profileDialogs.runtimeConfig.expanded || m.profileDialogs.runtimeConfig.diff != nil ||
						strings.Join(m.profileDialogs.runtimeConfig.lines, "\n") != strings.TrimSuffix(string(data), "\n") {
						t.Fatal("keyboard full-view action did not show the entire original buffer")
					}
					m, _ = update(m, special(tea.KeyEscape))
					if m.form != customizationForm || m.profileDialogs.customization.previewTab != tab ||
						m.profileDialogs.customization.page.focus != customDocument {
						t.Fatal("closing the full viewer did not restore the current preview")
					}
				} else if m.form != customizationForm || m.openWorkspaceDocument() != nil {
					t.Fatal("a complete inline preview still invokes fullscreen")
				}
			})
		}
	}
}

func TestWorkspaceDiagnosticsAreFullyBrowsableInline(t *testing.T) {
	m := openWorkspaceFooterFixture(t, i18n.English, 100, 24)
	const end = "last-diagnostic-is-visible"
	c := &m.profileDialogs.customization
	c.draft.View.Notices = make([]mihomo.EditNotice, 41)
	for i := range c.draft.View.Notices {
		c.draft.View.Notices[i] = mihomo.EditNotice{Path: "synthetic", Code: "fixture", Message: strings.Repeat("x", 3_200)}
	}
	c.draft.View.Notices[40].Message = end
	m, _ = click(m, findTarget(t, m, customizationPreviewPrefix+"diagnostics"))
	m, _ = click(m, findTarget(t, m, customDocument))
	if hasAction(m.targets, customOpenDocument) || m.profileDialogs.customization.inlineLimited || strings.Contains(m.customizationHelp(), "Enter") {
		t.Fatal("diagnostics should have only an uncapped inline viewer")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.form != customizationForm || m.openWorkspaceDocument() != nil {
		t.Fatal("diagnostics unexpectedly opened a modal")
	}
	for range 8 {
		m, _ = update(m, special(tea.KeyPgDown))
	}
	if !strings.Contains(ansi.Strip(m.View().Content), end) {
		t.Fatal("inline diagnostics could not scroll to text after the YAML preview's byte cap")
	}
}

func TestWorkspaceFooterStacksWithoutPhantomFocusOnTinyWindows(t *testing.T) {
	m := openWorkspaceFooterFixture(t, i18n.English, 80, 24)
	m.profileDialogs.customization.fullDiff = true
	m, _ = click(m, findTarget(t, m, customizationPreviewPrefix+"diff"))
	m, _ = update(m, tea.WindowSizeMsg{Width: 24, Height: 16})
	assertCustomizationReadingOrder(t, m, []string{customBack, customClose, customOpenDocument})
	for range 20 {
		m, _ = update(m, special(tea.KeyTab))
		if id := m.profileDialogs.customization.page.focus; !hasAction(m.targets, id) {
			t.Fatalf("Tab reached an unpainted action at 24×16: %q", id)
		}
	}
	focusCustomizationByTab(t, &m, customOpenDocument)
	m, _ = update(m, tea.WindowSizeMsg{Width: 20, Height: 10})
	m, _ = update(m, special(tea.KeyEnter))
	if m.form != customizationForm || hasAction(m.targets, customOpenDocument) {
		t.Fatal("Enter invoked an invisible full-view action while the resize notice is showing")
	}
}

func TestWorkspaceEachReadonlyPaneClosesToSubscription(t *testing.T) {
	for _, screen := range []struct {
		width, height int
		language      string
	}{
		{132, 38, i18n.Chinese},
		{80, 24, i18n.English},
	} {
		for _, populated := range []bool{true, false} {
			for i, pane := range []string{"preview", "profile", "delta-rules", "delta-proxies", "delta-groups"} {
				t.Run(fmt.Sprintf("%dx%d/%s/populated=%t", screen.width, screen.height, pane, populated), func(t *testing.T) {
					m, b := customizationFixtureModel(t)
					m.locale = i18n.New(screen.language)
					if populated {
						b.saved.GlobalOverride, b.saved.HasGlobalOverride = []byte("log-level: debug\n"), true
						b.saved.ProfileOverride, b.saved.HasProfileOverride = []byte("log-level: info\n"), true
						b.saved.Documents.Rules = "remove: ['DOMAIN,test.invalid,DIRECT']\n"
						b.saved.Documents.Proxies = "remove: [Sample node]\n"
						b.saved.Documents.Groups = "remove: [Sample group]\n"
					}
					m, _ = update(m, tea.WindowSizeMsg{Width: screen.width, Height: screen.height})
					m = acceptCustomizationFixture(t, m, m.openProfileCustomization(b.snapshot.Applied, "profile.0"))
					wide := m.customizationWide()
					if i == 0 {
						m = enterAggregatePreview(t, m)
						if wide {
							pane = "hub"
						}
					} else {
						m, _ = click(m, findTarget(t, m, customizationAction(i)))
					}
					if c := &m.profileDialogs.customization; c.page.name != pane {
						t.Fatalf("fixture entered %q, want %q", c.page.name, pane)
					}
					close := findTarget(t, m, customClose)
					label := m.tr("customization.close")
					row := strings.Split(ansi.Strip(m.View().Content), "\n")[close.Y]
					if strings.Count(row, label) != 1 {
						t.Fatalf("expected a single footer label %q: %q", label, row)
					}
					if wide {
						for _, button := range m.customizationButtons() {
							if button.id == customBack {
								t.Fatal("wide detail duplicated the rail navigation in the footer")
							}
						}
					} else {
						assertCustomizationReadingOrder(t, m, []string{customBack, customClose})
						m, _ = click(m, findTarget(t, m, customBack))
						if c := m.profileDialogs.customization; m.form != customizationForm || c.page.name != "hub" {
							t.Fatal("Back did not return to the workspace list")
						}
						row := customizationRailPreview
						if i > 0 {
							row = customizationAction(i)
						}
						m, _ = click(m, findTarget(t, m, row))
						close = findTarget(t, m, customClose)
					}

					if populated {
						focusCustomizationByTab(t, &m, customClose)
						m, _ = update(m, special(tea.KeyEnter))
					} else {
						m, _ = click(m, close)
					}
					if m.form != "" || m.focus != "profile.0" || b.saveCount != 0 || b.overrideWrites != 0 {
						t.Fatal("Close did not return to the originating subscription card without writes")
					}
				})
			}
		}
	}
}

func TestWorkspaceClosePreservesDraftGuardAndPreviewResize(t *testing.T) {
	m := openWorkspaceFooterFixture(t, i18n.English, 132, 38)
	m, _ = click(m, findTarget(t, m, customizationPreviewPrefix+"source"))
	focusCustomizationByTab(t, &m, customClose)
	m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	if c := m.profileDialogs.customization; c.page.name != "preview" || c.page.focus != customClose || c.previewTab != "source" {
		t.Fatal("resizing with Close focused lost the selected preview or footer focus")
	}
	m, _ = click(m, findTarget(t, m, customBack))
	focusCustomizationByTab(t, &m, customClose)
	m, _ = update(m, tea.WindowSizeMsg{Width: 64, Height: 24})
	if c := m.profileDialogs.customization; c.page.name != "hub" || c.page.focus != customClose {
		t.Fatal("resizing the close-focused narrow list unexpectedly opened a detail")
	}
	m, _ = click(m, findTarget(t, m, customizationAction(2)))
	m.profileDialogs.customization.dirty = true
	m, _ = click(m, findTarget(t, m, customClose))
	if c := m.profileDialogs.customization; c.page.name != "confirm" || c.page.focus != customBack || !c.dirty {
		t.Fatal("Close bypassed the existing draft guard or did not focus its safe action")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if c := m.profileDialogs.customization; c.page.name != "delta-rules" || !c.dirty {
		t.Fatal("canceling the confirmation lost the draft or detail")
	}
	m, _ = click(m, findTarget(t, m, customIncrementalEdit))
	if hasAction(m.targets, customClose) || !hasAction(m.targets, customBack) || !hasAction(m.targets, customSave) {
		t.Fatal("the editable pane should still have Cancel/Save, not a workspace Close")
	}
}

func TestWorkspaceLocalOverrideKeepsCloseOnShortestFooter(t *testing.T) {
	m, b := openPopulatedOverrideScopeFixture(t, i18n.English, 80, 24)
	m, _ = click(m, findTarget(t, m, customizationAction(1)))
	m, _ = update(m, tea.WindowSizeMsg{Width: 24, Height: 8})
	actions := []string{customBack, customClose, customOverrideEdit}
	assertCustomizationReadingOrder(t, m, actions)
	if hasAction(m.targets, customOverrideDelete) || hasAction(m.targets, customOverrideToggle) {
		t.Fatal("local preview should not offer dedicated enable or delete actions")
	}
	focusCustomizationByTab(t, &m, customBack)
	assertCustomizationTabs(t, &m, actions)
	m, _ = update(m, tea.WindowSizeMsg{Width: 24, Height: 16})
	assertCustomizationReadingOrder(t, m, actions)
	m, _ = click(m, findTarget(t, m, customClose))
	if m.form != "" || b.overrideWrites != 0 {
		t.Fatal("approached Close as an action that writes the override")
	}
}
