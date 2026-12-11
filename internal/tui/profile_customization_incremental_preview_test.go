package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
)

func TestWorkspaceIncrementalPreviewShowsOnlySavedDocument(t *testing.T) {
	for _, width := range []int{132, 80} {
		m, b := customizationFixtureModel(t)
		m.locale = i18n.New(i18n.Chinese)
		b.saved.Documents.Rules = "# rule note\nprepend: ['DOMAIN,sample.invalid,DIRECT']\n"
		b.saved.Documents.Proxies = "# proxy note\nremove: [fixture-proxy]\n"
		m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 24})
		m = acceptCustomizationFixture(t, m, m.openProfileCustomization(b.snapshot.Applied, "profile.0"))
		for i, kind := range []string{"rules", "proxies", "groups"} {
			id := customizationAction(i + 2)
			focusCustomizationByTab(t, &m, id)
			m, _ = update(m, special(tea.KeyEnter))
			c := &m.profileDialogs.customization
			want := []string{"# rule note", "# proxy note", "暂无代理组改动"}[i]
			plain := ansi.Strip(m.View().Content)
			if !c.incrementalPreview() || !strings.Contains(plain, want) || strings.Contains(plain, "proxy-groups:") ||
				hasAction(m.targets, customizationPreviewPrefix+"source") || hasAction(m.targets, incrementalYAMLTab) ||
				hasAction(m.targets, customDocument) != (i != 2) || !hasAction(m.targets, customIncrementalEdit) {
				t.Fatalf("width %d: %s did not show only its document or empty state:\n%s", width, kind, plain)
			}
			label := []string{"规则", "节点", "代理组"}[i]
			if strings.Contains(plain, label+"增量") {
				t.Fatalf("redundant preview heading returned: %s", label)
			}
			lines := strings.Split(plain, "\n")
			if width >= customizationWideWidth {
				previewTop := findTarget(t, m, customBack).Y
				if i != 2 && (findTarget(t, m, customDocument).Y != previewTop || !strings.Contains(lines[previewTop], want)) {
					t.Fatal("wide preview did not reclaim the caption row:", lines[previewTop])
				}
			} else {
				headings := 0
				for _, line := range lines {
					if strings.Trim(line, " │") == label {
						headings++
					}
				}
				if headings != 1 {
					t.Fatalf("narrow preview has %d headings named %q", headings, label)
				}
			}
			if i == 2 && (strings.Contains(plain, "append:") || strings.Contains(plain, "prepend:") || strings.Contains(plain, "remove:")) {
				t.Fatal("empty state presented placeholders as saved YAML")
			}
			m, _ = click(m, findTarget(t, m, customIncrementalEdit))
			if c := m.profileDialogs.customization; c.page.name != kind || c.direct ||
				!strings.Contains(ansi.Strip(m.View().Content), "编辑"+label) || !hasAction(m.targets, incrementalYAMLTab) {
				t.Fatal("edit did not open the existing editor with its edit title and YAML tab", c.page.name)
			}
			m, _ = update(m, special(tea.KeyEscape))
			if c := m.profileDialogs.customization; !c.incrementalPreview() || c.page.focus != customIncrementalEdit || b.saveCount != 0 {
				t.Fatal("cancel did not return to original edit action")
			}
			m, _ = update(m, special(tea.KeyEscape))
			if c := m.profileDialogs.customization; c.page.name != "hub" || c.page.focus != id {
				t.Fatal("back lost the selected row", c.page)
			}
		}
	}
}

func TestWorkspaceNarrowKeyboardSelectsButDoesNotOpenUntilEnter(t *testing.T) {
	m, b := customizationFixtureModel(t)
	m, _ = update(m, tea.WindowSizeMsg{Width: 48, Height: 13})
	m = acceptCustomizationFixture(t, m, m.openProfileCustomization(b.snapshot.Applied, "profile.0"))
	for range 4 {
		m, _ = update(m, special(tea.KeyDown))
	}
	groups := customizationAction(4)
	if c := m.profileDialogs.customization; c.page.name != "hub" || c.page.focus != groups {
		t.Fatal("arrow navigation should select and scroll without opening a detail")
	}
	findTarget(t, m, groups)
	m, _ = update(m, special(tea.KeySpace))
	if m.profileDialogs.customization.page.name != "hub" {
		t.Fatal("space opened the compact list selection")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.profileDialogs.customization.page.name != "delta-groups" || hasAction(m.targets, groups) {
		t.Fatal("Enter did not open single-pane groups preview")
	}
	m, _ = click(m, findTarget(t, m, customBack))
	if m.profileDialogs.customization.page.focus != groups {
		t.Fatal("back lost focus")
	}
	findTarget(t, m, groups)
}

func TestWorkspaceIncrementalSaveRefreshesRawYAMLAndRetainsScroll(t *testing.T) {
	m, b := customizationFixtureModel(t)
	old := "# saved rule file\n" + strings.Repeat("# retained\n", 60) + "append: []\n"
	b.saved.Documents.Rules = old
	m = acceptCustomizationFixture(t, m, m.openProfileCustomization(b.snapshot.Applied, "profile.0"))
	m, _ = click(m, findTarget(t, m, customizationAction(2)))
	m, _ = click(m, findTarget(t, m, customDocument))
	m, _ = update(m, special(tea.KeyPgDown))
	before := m.profileDialogs.customization.inline.view.YOffset()
	if before <= 0 {
		t.Fatal("fixture has no document scroll")
	}
	m, _ = click(m, findTarget(t, m, customIncrementalEdit))
	m, _ = click(m, findTarget(t, m, incrementalYAMLTab))
	edited := strings.ReplaceAll(old, "# retained", "# saved updated")
	m.profileDialogs.customization.incremental.yaml.SetValue(edited)
	m.profileDialogs.customization.incremental.yamlDirty = true
	m.layout()
	var cmd tea.Cmd
	m, cmd = update(m, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	m = acceptCustomizationFixture(t, m, cmd)
	c := &m.profileDialogs.customization
	if c.page.name != "delta-rules" || c.page.focus != customIncrementalEdit || b.saveCount != 1 ||
		c.savedIncrementalYAML() != edited || c.inline.view.YOffset() != before ||
		!strings.Contains(ansi.Strip(m.View().Content), "# saved updated") {
		t.Fatalf("saved bytes, returned focus or scroll lost: page=%+v saves=%d scroll=%d want=%d", c.page, b.saveCount, c.inline.view.YOffset(), before)
	}
}

func TestWorkspaceNarrowAggregateRetainsTabAndFocus(t *testing.T) {
	m := openWorkspaceFooterFixture(t, i18n.English, 80, 24)
	m.profileDialogs.customization.fullDiff = true
	m, _ = click(m, findTarget(t, m, customizationPreviewPrefix+"diff"))
	m, _ = click(m, findTarget(t, m, customDocument))
	m, _ = update(m, special(tea.KeyEscape))
	if c := m.profileDialogs.customization; c.page.name != "hub" || c.page.focus != customizationRailPreview {
		t.Fatal("return from config preview lost the configuration row")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if c := m.profileDialogs.customization; c.page.name != "preview" || c.page.focus != customDocument || c.previewTab != "diff" {
		t.Fatal("config preview forgot its previously viewed tab and document focus")
	}
}
