package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"

	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestSettingsPointerFocus(t *testing.T) {
	newSettings := func(t *testing.T) Model {
		t.Helper()
		m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
		directionCleanup(t, &m)
		m.page, m.focus = "settings", "nav.settings"
		m.width, m.height = 160, 45
		m.noColor, m.colorProfile = false, colorprofile.TrueColor
		m.layout()
		return m
	}
	checkRow := func(t *testing.T, m Model, id string, highlighted bool) {
		t.Helper()
		if m.focus != id {
			t.Fatalf("expected focus on %s, got %s", id, m.focus)
		}
		hit := findTarget(t, m, id)
		row := uv.NewScreenBuffer(m.width, 1)
		uv.NewStyledString(strings.Split(m.screen, "\n")[hit.Y]).Draw(row, row.Bounds())
		// Include the gap before switches and dropdowns to sample their row background.
		found := false
		for x := max(0, hit.X-1); x < hit.X+hit.W; x++ {
			style := row.CellAt(x, 0).Style
			want := style
			want.Bg = lipgloss.Color(theme.SettingsRowHighlight)
			found = found || style.Equal(&want)
		}
		if found != highlighted {
			t.Errorf("%s has focus background = %t, want %t", id, found, highlighted)
		}
	}

	t.Run("switch and Tab", func(t *testing.T) {
		m := newSettings(t)
		const id = "key-hints.toggle"
		m, save := click(m, findTarget(t, m, id))
		m = finishKeyHintsSave(t, m, save)
		if !m.keyHints.hidden {
			t.Fatal("switch did not hide the footer")
		}
		checkRow(t, m, id, false)
		m, _ = update(m, special(tea.KeyF1))
		if m.tooltip.bounds.W == 0 {
			t.Fatal("mouse-focused switch lost its keyboard tooltip")
		}
		m, _ = update(m, special(tea.KeyEscape))
		checkRow(t, m, id, false)
		m, _ = update(m, special(tea.KeyTab))
		checkRow(t, m, "settings.theme", true)
	})
	t.Run("dropdown", func(t *testing.T) {
		m := newSettings(t)
		const id = "settings.theme"
		m, _ = click(m, findTarget(t, m, id))
		if !m.menu.IsOpen() {
			t.Fatal("theme menu did not open")
		}
		m, _ = update(m, special(tea.KeyUp))
		m, _ = update(m, special(tea.KeyEscape))
		if m.menu.IsOpen() {
			t.Fatal("Esc did not close the menu")
		}
		checkRow(t, m, id, false)
		m, _ = update(m, special(tea.KeyTab))
		checkRow(t, m, "editor.configure", true)
	})
	t.Run("proxy ports", func(t *testing.T) {
		m := newSettings(t)
		const id = "runtime-settings"
		m, cmd := click(m, findTarget(t, m, id))
		m, _ = update(m, actionCmd(t, cmd)())
		if !m.ports.open || m.ports.step != "edit" {
			t.Fatal("port editor did not open")
		}
		m, _ = update(m, special(tea.KeyEscape))
		if m.ports.open {
			t.Fatal("Esc did not close the port editor")
		}
		checkRow(t, m, id, false)
	})
	t.Run("tab strip", func(t *testing.T) {
		m := newSettings(t)
		m, _ = click(m, findTarget(t, m, settingspage.Network.ID()))
		checkTab := func(tab settingspage.Tab, keyboard bool) {
			t.Helper()
			id := settingspage.Tab(tab).ID()
			if m.settings.Tab != tab || m.focus != id {
				t.Fatalf("expected active tab and focus on %s", id)
			}
			hit := findTarget(t, m, id)
			screen := uv.NewScreenBuffer(m.width, m.height)
			uv.NewStyledString(m.screen).Draw(screen, screen.Bounds())
			label := screen.CellAt(hit.X+1, hit.Y)
			underline := screen.CellAt(hit.X+1, hit.Y+1)
			focusMarker := screen.CellAt(hit.X, hit.Y).Content
			if underline.Content != "━" || underline.Style.Fg != lipgloss.Color(theme.Accent) || label.Style.Attrs&uv.AttrBold == 0 {
				t.Errorf("%s did not retain its accent rail and bold title", id)
			}
			if (focusMarker == "›") != keyboard {
				t.Errorf("%s focus marker = %q, want keyboard focus = %t", id, focusMarker, keyboard)
			}
			stops := m.contentTargets()
			for _, other := range settingspage.TabIDs() {
				if hasAction(stops, other) != (other == id) {
					t.Errorf("%s: expected only the open pane to participate in Tab navigation", other)
				}
				if other == id {
					continue
				}
				hit := findTarget(t, m, other)
				label := screen.CellAt(hit.X+1, hit.Y)
				rail := screen.CellAt(hit.X+1, hit.Y+1)
				if label.Style.Attrs&uv.AttrBold != 0 || rail.Content != "─" || rail.Style.Fg != lipgloss.Color(theme.TextTabDivider) {
					t.Errorf("%s has active styling while %s is selected", other, id)
				}
			}
		}
		checkTab(settingspage.Network, false)
		m, _ = update(m, special(tea.KeyRight))
		checkTab(settingspage.Resources, true)
		m, _ = update(m, special(tea.KeyLeft))
		// Selecting a pane while a numeric edit is pending also commits the edit.
		m, _ = click(m, findTarget(t, m, "settings.keepAliveIdle"))
		m, _ = update(m, special(tea.KeyEscape))
		m, _ = update(m, special(tea.KeyEnter))
		m, _ = update(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
		m, _ = update(m, key("5"))
		m, _ = click(m, findTarget(t, m, settingspage.Resources.ID()))
		if m.settings.Number.ID != "" || !m.busy {
			t.Fatal("clicking another tab did not submit the pending edit")
		}
		checkTab(settingspage.Resources, false)
	})
	t.Run("inline number", func(t *testing.T) {
		m := newSettings(t)
		m, _ = click(m, findTarget(t, m, settingspage.Network.ID()))
		const id = "settings.keepAliveIdle"
		m, _ = click(m, findTarget(t, m, id))
		m, _ = update(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
		m, _ = update(m, key("5"))
		if m.settings.Number.ID != id || m.settings.Number.Input.Value() != "5" {
			t.Fatal("mouse-opened inline editor did not accept keyboard input")
		}
		m, _ = update(m, special(tea.KeyEscape))
		if m.settings.Number.ID != "" {
			t.Fatal("Esc did not close the inline editor")
		}
		checkRow(t, m, id, false)
		m, _ = update(m, special(tea.KeyTab))
		checkRow(t, m, "settings.keepAliveInterval", true)
	})
}
