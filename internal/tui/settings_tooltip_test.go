package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

func settingsTooltipModel() Model {
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	m.locale = i18n.New(i18n.Chinese)
	m.page, m.settings.Tab, m.focus = "settings", settingspage.Network, "settings.tcpConcurrent"
	m.width, m.height = 160, 45
	m.layout()
	return m
}

func TestFooterShortcutAppearsInSettingTooltipOnly(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		m := settingsTooltipModel()
		m.locale, m.settings.Tab, m.focus = i18n.New(language), settingspage.Access, "key-hints.toggle"
		m.layout()
		icon := findTarget(t, m, layout.TooltipPrefix+m.focus)
		row := ansi.Strip(strings.Split(m.screen, "\n")[icon.Y])
		if !strings.Contains(row, m.tr("dashboard.interface.keyHints")+" "+components.TooltipIcon) || strings.Contains(row, "Ctrl+T") {
			t.Fatalf("unexpected footer setting label: %q", row)
		}
		m, _ = update(m, key("?"))
		if m.tooltip.open != icon.ID || !strings.Contains(icon.Tooltip.Text, "Ctrl+T") {
			t.Fatal("the settings tooltip should explain the shortcut")
		}
		body := dashboardGeometry(m.dashboardOptions())
		if box := m.tooltip.bounds; box.X != body.x || box.Y+box.H != icon.Y {
			t.Fatalf("tooltip %+v should sit above the icon within the left edge of the settings body at %d", box, body.x)
		}
	}
}

func TestTooltipKeyboardNavigationAndOverlays(t *testing.T) {
	m := settingsTooltipModel()
	owner := m.focus
	info := m.tr("tooltip.shortcut")
	footer := func() string { return ansi.Strip(strings.Split(m.screen, "\n")[m.height-1]) }
	if !strings.Contains(footer(), info) || !strings.Contains(footer(), m.tr("dashboard.footer.hideHints")) {
		t.Fatalf("missing tooltip or footer shortcut: %s", footer())
	}
	for _, hidden := range []bool{true, false} {
		var save tea.Cmd
		m, save = update(m, ctrlT())
		m = finishKeyHintsSave(t, m, save)
		if m.focus != owner || m.tooltip.open != "" || m.keyHints.hidden != hidden {
			t.Fatal("Ctrl+T on an annotated setting changed tooltip or focus, or failed to toggle the footer")
		}
	}
	for _, target := range m.focusTargets() {
		if target.Tooltip.Text != "" {
			t.Fatalf("icon %s became a keyboard stop", target.ID)
		}
	}
	icon := findTarget(t, m, layout.TooltipPrefix+owner)
	m, _ = click(m, icon)
	if m.focus != owner || m.busy {
		t.Fatal("clicking the icon activated a control")
	}
	for _, open := range []tea.KeyPressMsg{key("?"), key("？"), special(tea.KeyF1)} {
		m, _ = update(m, open)
		if m.tooltip.bounds.W == 0 || m.keyHints.hidden || !strings.Contains(footer(), m.tr("tooltip.dismiss")) {
			t.Fatal("keyboard should show the focused explanation")
		}
		repeated := open
		repeated.IsRepeat = true
		m, _ = update(m, repeated)
		if m.tooltip.open == "" {
			t.Fatalf("holding %s closed the explanation", open)
		}
		m, _ = update(m, open)
		if m.tooltip.open != "" || m.focus != owner || m.keyHints.pending {
			t.Fatalf("%s did not dismiss just the tooltip", open)
		}
	}
	m, _ = update(m, key("?"))
	m, _ = update(m, special(tea.KeyEscape))
	if m.tooltip.open != "" || m.focus != owner {
		t.Fatal("Escape should dismiss just the explanation")
	}
	m, _ = update(m, special(tea.KeyF1))
	m, _ = update(m, special(tea.KeyTab))
	if m.focus != "settings.tcpKeepAlive" || m.tooltip.open != "" || strings.Contains(footer(), info) {
		t.Fatal("Tab did not advance directly to the next control")
	}
	m, _ = update(m, key("？"))
	if m.tooltip.open != "" || m.keyHints.pending || m.keyHints.hidden || m.focus != "settings.tcpKeepAlive" {
		t.Fatal("a control without an explanation should ignore the question mark")
	}
	m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	m, _ = update(m, special(tea.KeyF1))
	m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: 16})
	if m.tooltip.bounds.W == 0 || m.focus != owner {
		t.Fatal("resizing lost a visible keyboard tooltip")
	}
	assertCanvas(t, m.screen, 40, 16)
	m, _ = update(m, key("1"))
	if m.page == "settings" || m.tooltip.open != "" {
		t.Fatal("leaving the page kept its tooltip")
	}
}

func TestTooltipRevealsFocusedSettingAfterScrolling(t *testing.T) {
	m := settingsTooltipModel()
	m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: 16})
	for m.scroll > 0 {
		m, _ = update(m, tea.MouseWheelMsg{X: 30, Y: 6, Button: tea.MouseWheelUp})
	}
	if m.tooltip.offscreen.Tooltip.Owner != m.focus {
		t.Fatal("expected to have scrolled the focused control out of view")
	}
	m, _ = update(m, special(tea.KeyF1))
	if m.keyHints.generation != 0 || m.tooltip.bounds.W == 0 || m.tooltip.offscreen.ID != "" {
		t.Fatal("F1 did not reveal the off-screen focused explanation")
	}
}

func TestTooltipReadOnlyIconDoesNotActivateTheSetting(t *testing.T) {
	m := settingsTooltipModel()
	m.snapshotStale, m.focus = true, settingspage.Network.ID()
	m.layout()
	icon := findTarget(t, m, layout.TooltipPrefix+"settings.unifiedDelay")
	before := strings.Split(m.screen, "\n")[icon.Y]
	m, _ = update(m, tea.MouseMotionMsg{X: icon.X, Y: icon.Y})
	if m.tooltip.open != "" || strings.Split(m.screen, "\n")[icon.Y] != before {
		t.Fatal("hover changed the read-only row before the tooltip delay elapsed")
	}
	m, _ = update(m, m.tooltip.generation)
	if m.tooltip.open != icon.ID || hasAction(m.focusTargets(), icon.ID) || hasAction(m.targets, icon.Tooltip.Owner) {
		t.Fatal("a retained read-only setting should still offer hover information")
	}
}
