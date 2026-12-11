package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
)

type globalLinkFixtureBackend struct {
	*customizationFixtureBackend
	globalReads, profileReads int
}

func (b *globalLinkFixtureBackend) GetProfileDocument(ctx context.Context, id string, kind app.ProfileDocumentKind) (app.ProfileDocument, error) {
	if id == "" && kind == app.ProfileOverrides {
		b.globalReads++
	}
	return b.customizationFixtureBackend.GetProfileDocument(ctx, id, kind)
}

func (b *globalLinkFixtureBackend) GetProfileCustomization(ctx context.Context, id string) (app.ProfileCustomization, error) {
	b.profileReads++
	return b.customizationFixtureBackend.GetProfileCustomization(ctx, id)
}

func TestWorkspaceGlobalOverrideIsDirectAndRestoresWorkspaceWithoutDuplicateReads(t *testing.T) {
	for _, width := range []int{118, 80} {
		for _, tc := range []struct {
			label            string
			present, enabled bool
		}{
			{"已启用", true, true},
			{"已停用", true, false},
			{"未配置", false, false},
		} {
			m, old := customizationFixtureModel(t)
			b := &globalLinkFixtureBackend{customizationFixtureBackend: old}
			m.backend, m.locale = b, i18n.New(i18n.Chinese)
			b.saved.ProfileOverride = []byte("log-level: info\n" + strings.Repeat("# preview fixture\n", 70))
			b.saved.HasProfileOverride = true
			b.saved.HasGlobalOverride, b.saved.GlobalOverrideEnabled = tc.present, tc.enabled
			if tc.present {
				b.saved.GlobalOverride = []byte("log-level: debug\n")
			}
			m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 28})
			m = acceptCustomizationFixture(t, m, m.openProfileCustomization(b.snapshot.Applied, "profile.0"))
			endPage, yOffset := "hub", 0
			wide := m.customizationWide()
			if wide {
				m, _ = click(m, findTarget(t, m, customizationAction(workspaceProfileItem)))
				// A wider workspace can invoke the link without leaving the
				// current document behind or treating the link as a preview.
				m, _ = click(m, findTarget(t, m, customDocument))
				m, _ = update(m, special(tea.KeyDown))
				m, _ = update(m, special(tea.KeyDown))
				endPage, yOffset = "profile", m.profileDialogs.customization.inline.view.YOffset()
				if yOffset == 0 {
					t.Fatal("test needs a scrolled document")
				}
			}
			linkID := workspaceRailID(!wide, workspaceGlobalItem)
			hit := findTarget(t, m, linkID)
			row := strings.Split(ansi.Strip(m.View().Content), "\n")[hit.Y]
			if !strings.Contains(row, "全局覆写") || !strings.Contains(row, tc.label) || !strings.Contains(row, "›") {
				t.Fatalf("width %d, state %s: global link is missing scope, status, or chevron: %s", width, tc.label, row)
			}
			var cmd tea.Cmd
			if wide {
				focusCustomizationByTab(t, &m, customizationRailAction(false, workspaceGroupsItem))
				m, cmd = update(m, special(tea.KeyDown))
				c := &m.profileDialogs.customization
				if cmd != nil || c.page.name != endPage || c.page.focus != linkID || b.globalReads != 0 {
					t.Fatal("moving focus opened global management instead of just selecting the link")
				}
				m, cmd = update(m, special(tea.KeyEnter))
			} else {
				m, cmd = click(m, hit)
			}
			m = acceptCustomizationFixture(t, m, cmd)
			if c := m.profileDialogs.customization; c.page.name != globalOverridePage ||
				!strings.Contains(ansi.Strip(m.View().Content), "全局覆写 · 适用于所有订阅") ||
				hasAction(m.targets, linkID) || b.globalReads != 1 || b.profileReads != 1 {
				t.Fatalf("width %d: link did not enter the ordinary global manager directly", width)
			}
			m, cmd = click(m, findTarget(t, m, customBack))
			c := &m.profileDialogs.customization
			if cmd != nil || c.page.name != endPage || c.page.focus != linkID ||
				c.inline.view.YOffset() != yOffset || b.globalReads != 1 || b.profileReads != 1 {
				t.Fatalf("width %d: closing an unchanged global manager lost the workspace state or refetched", width)
			}
		}
	}
}
