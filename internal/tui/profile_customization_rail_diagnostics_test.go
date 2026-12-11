package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

func TestWorkspaceDiagnosticCountStaysWithConfigurationPreview(t *testing.T) {
	for _, width := range []int{132, 80} {
		m, b := customizationFixtureModel(t)
		m.locale = i18n.New(i18n.Chinese)
		b.saved.Documents.Rules = "append: ['DOMAIN,after-match.invalid,DIRECT']\n"
		b.saved.ProfileOverride, b.saved.HasProfileOverride = []byte("log-level: info\n"), true
		m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 24})
		m = acceptCustomizationFixture(t, m, m.openProfileCustomization(b.snapshot.Applied, "profile.0"))

		c := &m.profileDialogs.customization
		c.draft.View.Notices = []mihomo.EditNotice{{Path: "rules", Code: "test.notice", Message: "aggregate notice fixture"}}
		c.draft.View.Managed = []string{"mixed-port"}
		c.draft.BuildError = errors.New("aggregate failure fixture")
		c.inlineStale = true
		m.layout()

		rail := []string{customizationRailPreview, customizationAction(workspaceProfileItem), customizationAction(workspaceRulesItem),
			customizationAction(workspaceProxiesItem), customizationAction(workspaceGroupsItem), customizationAction(workspaceGlobalItem)}
		if !slices.Equal(m.workspaceRailIDs(), rail) {
			t.Fatalf("width %d: focus order did not follow reading order: %v", width, m.workspaceRailIDs())
		}
		assertCustomizationReadingOrder(t, m, rail)
		pin := findTarget(t, m, customizationRailPreview)
		text := ansi.Strip(m.View().Content)
		line := ansi.Cut(strings.Split(text, "\n")[pin.Y], pin.X, pin.X+pin.W)
		if !strings.Contains(line, "配置预览") || !strings.HasSuffix(line, "3 ") || strings.Contains(text, "aggregate failure fixture") {
			t.Fatalf("width %d: expected a preview badge, not a repeated aggregate error:\n%s", width, text)
		}
		m = enterAggregatePreview(t, m)
		m, _ = click(m, findTarget(t, m, customizationPreviewPrefix+"diagnostics"))
		if text := ansi.Strip(m.View().Content); !strings.Contains(text, "aggregate failure fixture") ||
			!strings.Contains(text, "aggregate notice fixture") || !strings.Contains(text, "mixed-port") {
			t.Fatalf("width %d: diagnostics tab lost error, warning, or managed field:\n%s", width, text)
		}
		if width < customizationWideWidth {
			m, _ = update(m, special(tea.KeyEscape))
		}
		m, _ = click(m, findTarget(t, m, customizationAction(workspaceProfileItem)))
		text = ansi.Strip(m.View().Content)
		if strings.Contains(text, "aggregate failure fixture") || strings.Contains(text, "aggregate notice fixture") ||
			!strings.Contains(text, "log-level: info") {
			t.Fatalf("width %d: aggregate errors leaked into an unrelated YAML detail:\n%s", width, text)
		}
		m.failure = "item failure fixture"
		m.layout()
		if text := ansi.Strip(m.View().Content); !strings.Contains(text, "item failure fixture") ||
			strings.Contains(text, "aggregate failure fixture") {
			t.Fatalf("width %d: actual item error was lost or obscured:\n%s", width, text)
		}
	}
}
