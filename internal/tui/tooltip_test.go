package tui

import (
	"image"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestTooltipLabelUsesRenderedCells(t *testing.T) {
	tip := layout.Tooltip{Owner: "toggle", Text: "Help"}
	for _, width := range []int{40, 8, 3} {
		for _, hover := range []string{"", tip.ID()} {
			block := components.TooltipLabel(tip, "\x1b[1m内核 e\u0301 👩‍💻\x1b[m", theme.Panel, width, hover, false, true)
			icon := block.Targets[0]
			line := block.Lines[icon.Y]
			if icon.Tooltip != tip || ansi.Strip(ansi.Cut(line, icon.X, icon.X+icon.W)) != components.TooltipIcon {
				t.Fatalf("width %d: icon cells %+v on %q", width, icon, line)
			}
			ink := theme.Muted
			if hover != "" {
				ink = theme.Accent
			}
			if !strings.Contains(line, theme.Render(components.TooltipIcon, ink, theme.Panel, false)) {
				t.Fatalf("expected icon color %s for hover %q: %q", ink, hover, line)
			}
		}
	}
}

func TestTooltipHoverDelayAndKeyboardOwnership(t *testing.T) {
	first := layout.Tooltip{Owner: "first", Text: "A"}
	second := layout.Tooltip{Owner: "second", Text: "B"}
	tip := tooltipState{anchors: []layout.Region{
		{ID: first.ID(), Tooltip: first, W: 1, H: 1},
		{ID: second.ID(), Tooltip: second, X: 4, W: 1, H: 1},
	}}
	if tip.motion(first.ID(), image.Pt(0, 0)) == nil || tip.open != "" {
		t.Fatal("entering the icon should arm one timer")
	}
	stale := tip.generation
	if tip.motion(first.ID(), image.Pt(0, 0)) != nil || tip.generation != stale {
		t.Fatal("repeated motion over the icon rescheduled its timer")
	}
	tip.motion("", image.Pt(2, 0))
	tip.motion(first.ID(), image.Pt(0, 0))
	if tip.showAfterDelay(stale) {
		t.Fatal("re-entering an icon accepted an older timer")
	}
	if !tip.showAfterDelay(tip.generation) || tip.open != first.ID() {
		t.Fatal("dwelling on an icon did not open its tooltip")
	}
	tip.motion("", image.Pt(2, 0))
	if tip.open != "" {
		t.Fatal("leaving the icon kept a mouse tooltip open")
	}
	tip.key(special(tea.KeyF1), first.Owner, false)
	tip.motion(second.ID(), image.Pt(4, 0))
	stale = tip.generation
	tip.motion(first.ID(), image.Pt(0, 0))
	tip.showAfterDelay(stale)
	tip.motion("", image.Pt(2, 0))
	if !tip.keyboard || tip.open != first.ID() {
		t.Fatal("passing another icon stole the keyboard tooltip")
	}
	tip.motion(second.ID(), image.Pt(4, 0))
	tip.showAfterDelay(tip.generation)
	if tip.keyboard || tip.open != second.ID() {
		t.Fatal("dwelling on another icon did not switch to its explanation")
	}
	tip.key(special(tea.KeyF1), first.Owner, false)
	if !tip.keyboard || tip.open != first.ID() {
		t.Fatal("keyboard did not take ownership of the focused control's tooltip")
	}
}

func TestFocusedGroupTestTooltipDismissalAndActivation(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	const action = "proxies.test.0"
	for range len(m.focusTargets()) {
		m, _ = update(m, special(tea.KeyTab))
		if m.focus == action {
			break
		}
	}
	if m.focus != action || m.tooltip.open != action || m.tooltip.bounds.W == 0 {
		t.Fatalf("Tab did not open the focused group test tooltip: focus=%q tip=%q", m.focus, m.tooltip.open)
	}
	rows := strings.Split(ansi.Strip(m.screen), "\n")
	if footer := rows[len(rows)-1]; !strings.Contains(footer, m.tr("navigation.proxies.action.testGroup")) || !strings.Contains(footer, m.tr("tooltip.dismiss")) {
		t.Fatalf("expected activation and tooltip dismissal keys in footer: %q", footer)
	}
	m, _ = update(m, special(tea.KeyEscape))
	m.layout() // Repainting with the same focused action must keep the dismissal.
	if m.focus != action || m.tooltip.open != "" {
		t.Fatal("dismissing the group tooltip should keep focus on the action")
	}
	m, _ = update(m, special(tea.KeyF1))
	if m.tooltip.open != action {
		t.Fatal("the focused action's tooltip did not reopen on F1")
	}
	m, _ = update(m, special(tea.KeyEnter))
	defer m.proxies.StopTests()
	if !m.proxyFrame().GroupTesting("PROXY") || m.tooltip.open != "" || m.tooltip.bounds.W != 0 {
		t.Fatal("Enter must start the group test and hide its tooltip")
	}
}

func TestProfileHeaderIconTooltipsFollowKeyboardAndPointer(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		m := headerModel("profiles", 80, 24)
		m.locale, m.snapshot.ConfigReady = i18n.New(lang), true
		m.focus = "profiles.update-all"
		m.layout()
		viewer := findTarget(t, m, "profiles.runtime")
		m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
		label := m.tr("profiles.runtime_title")
		assertShown := func() {
			t.Helper()
			box := m.tooltip.bounds
			if m.tooltip.open != viewer.ID || box.H == 0 || layout.Overlap(box, viewer) {
				t.Fatalf("%s: expected a visible tooltip clear of its icon, got %+v", lang, box)
			}
			rows := strings.Split(ansi.Strip(m.screen), "\n")
			if !strings.Contains(strings.Join(rows[box.Y:box.Y+box.H], "\n"), label) {
				t.Fatalf("%s: tooltip missing its localized action", lang)
			}
			if !strings.Contains(rows[m.height-1], m.tr("tooltip.dismiss")) {
				t.Fatalf("%s: the footer should explain what Escape does while help is open", lang)
			}
		}
		assertShown()
		for _, toggle := range []tea.KeyPressMsg{key("?"), key("？")} {
			m, _ = update(m, toggle)
			if m.focus != viewer.ID || m.tooltip.open != "" || m.form != "" {
				t.Fatal("toggling the description moved focus or activated the viewer")
			}
			m, _ = update(m, toggle)
			assertShown()
		}
		m, _ = update(m, special(tea.KeyEscape))
		m, _ = update(m, special(tea.KeyTab))
		if m.tooltip.open != "profiles.update-all" {
			t.Fatal("Tab did not replace the dismissed description with the next icon's")
		}
		m, _ = update(m, special(tea.KeyEscape))
		m, _ = update(m, tea.MouseMotionMsg{X: viewer.X + viewer.W/2, Y: viewer.Y})
		if m.tooltip.open != "" || m.tooltip.pointer.ID != viewer.ID {
			t.Fatal("hover did not wait for the pointer to dwell")
		}
		m, _ = update(m, m.tooltip.generation)
		assertShown()
		if m.focus != "profiles.update-all" || m.tooltip.keyboard {
			t.Fatal("mouse hover claimed keyboard focus")
		}
		m, _ = click(m, viewer)
		if m.form != "runtime-config" || m.tooltip.open != "" {
			t.Fatal("a tooltip intercepted the click on its icon")
		}
		m, _ = update(m, special(tea.KeyEscape))
		m, _ = click(m, findTarget(t, m, "profiles.url"))
		m, _ = update(m, key("?"))
		m, _ = update(m, key("？"))
		if m.profilesUI.URL.Value() != "?？" || m.tooltip.open != "" {
			t.Fatal("typing question marks into the subscription address invoked help")
		}
	}
}

func TestProfileCardRefreshTooltipMatchesSource(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		t.Run(lang, func(t *testing.T) {
			m := profilesPreview(false)
			m.locale = i18n.New(lang)
			m.width, m.height = 120, 32
			m.layout()
			for _, tc := range []struct{ id, labelKey string }{
				{"profiles.refresh.0", "profile_menu.update"},
				{"profiles.refresh.1", "profile_menu.update"},
			} {
				tip := m.tooltip.focused(tc.id).Tooltip
				if tip.Text != m.tr(tc.labelKey) || !tip.OnFocus {
					t.Fatalf("%s showed %q, want %q on focus", tc.id, tip.Text, m.tr(tc.labelKey))
				}
			}
		})
	}
}

func TestIncrementalRuleActionTooltipsUseTheSameLabelsForAllRows(t *testing.T) {
	for _, tc := range []struct {
		lang, deleted, restored, prepend, append string
	}{
		{i18n.Chinese, "删除", "恢复", "移到前置", "移到后置"},
		{i18n.English, "Delete", "Restore", "Move to front", "Move to end"},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			m, backend := customizationFixtureModel(t)
			m.locale = i18n.New(tc.lang)
			backend.saved.ProfileOverride = []byte(`rules:
  - DOMAIN,single.example.invalid,DIRECT
  - DOMAIN,duplicate.example.invalid,DIRECT
  - DOMAIN,duplicate.example.invalid,DIRECT
`)
			backend.saved.HasProfileOverride, backend.saved.ProfileOverrideEnabled = true, true
			backend.saved.Edits.Rules.Prepend = []string{"DOMAIN,added-before.example.invalid,DIRECT"}
			backend.saved.Edits.Rules.Append = []string{"DOMAIN,added-after.example.invalid,DIRECT"}
			m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
			m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(backend.snapshot.Applied, "", "rules"))
			hover := func(action string, index int, label string) {
				t.Helper()
				id := incrementalRuleActionID(action, index)
				hit := findTarget(t, m, id)
				m, _ = update(m, tea.MouseMotionMsg{X: hit.X + 1, Y: hit.Y})
				m, _ = update(m, m.tooltip.generation)
				if got := m.tooltip.focused(id).Tooltip.Text; m.tooltip.open != id || got != label || !strings.Contains(ansi.Strip(m.View().Content), label) {
					t.Fatalf("hovering %s showed %q (%s), want %q", id, got, m.tooltip.open, label)
				}
			}
			hover("remove", 0, tc.deleted) // Custom.
			hover("remove", 1, tc.deleted) // Single source row.
			hover("remove", 2, tc.deleted) // Multiple identical source rows.
			hover("relocate", 0, tc.append)
			hover("relocate", 4, tc.prepend)
			for _, index := range []int{1, 2} {
				var cmd tea.Cmd
				m, cmd = click(m, findTarget(t, m, incrementalRuleActionID("remove", index)))
				m = acceptCustomizationFixture(t, m, cmd)
			}
			for _, index := range []int{1, 2, 3} {
				hover("restore", index, tc.restored)
			}
		})
	}
}

func TestProxyGroupArrowTooltipAndFooterUseTheirOwnLabels(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		t.Run(lang, func(t *testing.T) {
			m, _ := proxiesModel(t, 160, 40)
			m.locale = i18n.New(lang)
			m.layout()
			for _, tc := range []struct{ tipKey, hintKey string }{
				{"tooltip.collapse", "navigation.proxies.action.collapse"},
				{"tooltip.expand", "navigation.proxies.action.expand"},
			} {
				arrow := m.tooltip.focused("group.0")
				if arrow.Tooltip.Text != m.tr(tc.tipKey) || arrow.Tooltip.TextAnchor.Empty() || arrow.Tooltip.OnFocus {
					t.Fatalf("group arrow showed %q, want %q on hover", arrow.Tooltip.Text, m.tr(tc.tipKey))
				}
				point := arrow.TooltipTextRect().Min
				m, _ = update(m, tea.MouseMotionMsg{X: point.X, Y: point.Y})
				m, _ = update(m, m.tooltip.generation)
				if m.tooltip.open != arrow.ID {
					t.Fatal("hovering the arrow did not open its tooltip")
				}
				rows := strings.Split(ansi.Strip(m.screen), "\n")
				if footer := rows[len(rows)-1]; !strings.Contains(footer, m.tr(tc.hintKey)) {
					t.Fatalf("group footer lost the shortcut: %q", footer)
				}
				m, _ = update(m, special(tea.KeyEscape))
				m, _ = update(m, special(tea.KeyEnter))
			}
		})
	}
}

func TestDialogIconHelpBelongsToTheOpenInspector(t *testing.T) {
	m := connectionsModel(t, &fakeBackend{})
	m, _ = update(m, special(tea.KeyEnter))
	close := findTarget(t, m, "conn.back")
	if m.tooltip.open != "" || m.focus != close.ID {
		t.Fatal("opening the inspector should leave its close control ready for input")
	}
	m, _ = update(m, key("？"))
	if m.tooltip.open != close.ID || m.tooltip.bounds.H == 0 || !strings.Contains(ansi.Strip(m.screen), m.tr("tooltip.closeDetail")) {
		t.Fatal("help described a background control instead of the inspector")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.connections.detail == nil || m.focus != close.ID || m.tooltip.open != "" {
		t.Fatal("dismissing help closed or unfocused the inspector")
	}
	m, _ = update(m, tea.MouseMotionMsg{X: close.X, Y: close.Y})
	m, _ = update(m, m.tooltip.generation)
	if m.tooltip.open != close.ID || m.tooltip.bounds.H == 0 {
		t.Fatal("hover could not show the inspector's close action")
	}
	m, _ = click(m, close)
	if m.connections.detail != nil || m.tooltip.open != "" {
		t.Fatal("the tooltip intercepted the inspector's close action")
	}
}
