package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

func TestCoreNumberValidatesAndSavesInPlace(t *testing.T) {
	b := &fakeBackend{snapshot: settingsTestSnapshot()}
	m := ready(b)
	directionCleanup(t, &m)
	m.page, m.focus, m.settings.Tab, m.width, m.height = "settings", "settings.keepAliveIdle", settingspage.Network, 160, 45
	b.setCoreSetting = func(_ context.Context, key, value string) error {
		if key != "keep-alive-idle" {
			t.Fatalf("edited %s", key)
		}
		next, err := b.snapshot.CoreSettings.With(key, value)
		b.snapshot.CoreSettings = next
		return err
	}
	m.layout()
	m, _ = update(m, special(tea.KeyEnter))
	m, _ = update(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	hit := findTarget(t, m, "settings.keepAliveIdle")
	if m.form != "" || hit.InputWidth == 0 || m.settings.Number.ID != m.focus {
		t.Fatal("expected an editable field in the row")
	}
	m, _ = update(m, tea.PasteMsg{Content: "invalid"})
	m, _ = update(m, special(tea.KeyEnter))
	if !m.settings.Number.Invalid || m.busy || m.contextHelp() != m.tr("settings.numberInvalid") {
		t.Fatal("invalid draft escaped validation")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.settings.Number.ID != "" || m.focus != "settings.keepAliveIdle" {
		t.Fatal("cancel lost focus")
	}
	m, _ = update(m, special(tea.KeyEnter))
	m, _ = update(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m, _ = update(m, tea.PasteMsg{Content: "0033"})
	m, cmd := update(m, special(tea.KeyEnter))
	m = finishProfileJob(t, m, cmd)
	if got := m.snapshot.CoreSettings.KeepAliveIdle; got != "33" {
		t.Fatalf("saved %q", got)
	}
	m, _ = update(m, special(tea.KeyEnter))
	if got := m.settings.Number.Input.Value(); got != "33" {
		t.Fatalf("editor opened with %q", got)
	}
	m, _ = update(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m, _ = update(m, tea.PasteMsg{Content: "19"})
	tab := findTarget(t, m, "settings.tab.resources")
	m, cmd = update(m, tea.MouseClickMsg{X: tab.X, Y: tab.Y, Button: tea.MouseLeft})
	if m.settings.Tab != settingspage.Resources || m.settings.Number.ID != "" || !m.busy {
		t.Fatal("clicking another tab should save the valid draft and switch tabs")
	}
	m = finishProfileJob(t, m, cmd)
	if m.snapshot.CoreSettings.KeepAliveIdle != "19" {
		t.Fatal("switching tabs lost the draft")
	}
}

func TestKeepAliveSwitchPreservesReadOnlyTimers(t *testing.T) {
	const toggle = "settings.tcpKeepAlive"
	m, b := keepAliveModel(t, toggle, false, false)
	directionCleanup(t, &m)
	b.snapshot.CoreSettings.KeepAliveIdle, b.snapshot.CoreSettings.KeepAliveInterval = "47", "9"
	m.snapshot = b.snapshot
	m.layout()
	timers := []struct {
		id, seconds string
		hit         layout.Region
	}{
		{"settings.keepAliveIdle", "47", findTarget(t, m, "settings.keepAliveIdle")},
		{"settings.keepAliveInterval", "9", findTarget(t, m, "settings.keepAliveInterval")},
	}
	m, cmd := click(m, findTarget(t, m, toggle))
	m = finishProfileJob(t, m, cmd)
	for _, timer := range timers {
		if hasAction(m.targets, timer.id) || !strings.Contains(m.screen, m.tr("settings.seconds", timer.seconds)) {
			t.Fatalf("disabled %s should display its saved duration without an input", timer.id)
		}
		m, _ = click(m, timer.hit)
		if m.settings.Number.ID != "" || m.openCoreNumber(timer.id) != nil {
			t.Fatalf("disabled %s opened for editing", timer.id)
		}
	}
	m.focus = toggle
	m, _ = update(m, special(tea.KeyTab))
	if m.focus != "settings.unifiedDelay" {
		t.Fatalf("Tab landed on %q", m.focus)
	}
	m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	if m.focus != toggle {
		t.Fatalf("Shift+Tab landed on %q", m.focus)
	}
	m, cmd = update(m, special(tea.KeyEnter))
	m = finishProfileJob(t, m, cmd)
	for _, timer := range timers {
		m, _ = click(m, findTarget(t, m, timer.id))
		if m.settings.Number.ID != timer.id || m.settings.Number.Input.Value() != timer.seconds {
			t.Fatalf("enabling keepalive did not restore %s", timer.id)
		}
		m, _ = update(m, special(tea.KeyEscape))
	}
	if len(b.commits) != 2 || b.commits[0] != [2]string{"disable-keep-alive", "on"} || b.commits[1] != [2]string{"disable-keep-alive", "off"} {
		t.Fatalf("unexpected writes %v", b.commits)
	}
}

func TestLeavingEmptyKeepAlivePreservesSavedSeconds(t *testing.T) {
	for _, id := range []string{"settings.keepAliveIdle", "settings.keepAliveInterval"} {
		t.Run(id, func(t *testing.T) {
			b := &fakeBackend{snapshot: settingsTestSnapshot()}
			m := ready(b)
			directionCleanup(t, &m)
			m.page, m.focus, m.settings.Tab, m.width, m.height = "settings", id, settingspage.Network, 160, 45
			m.snapshot.CoreSettings.KeepAliveIdle, m.snapshot.CoreSettings.KeepAliveInterval = "45", "9"
			_, before, _ := settingspage.NumberSetting(id, m.snapshot.CoreSettings)
			m.layout()
			m, _ = update(m, special(tea.KeyEnter))
			m, _ = update(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
			tab := findTarget(t, m, "settings.tab.resources")
			m, _ = update(m, tea.MouseClickMsg{X: tab.X, Y: tab.Y, Button: tea.MouseLeft})
			_, value, _ := settingspage.NumberSetting(id, m.snapshot.CoreSettings)
			if m.busy || m.settings.Number.ID != "" || m.settings.Tab != settingspage.Resources || value != before {
				t.Fatalf("leaving empty editor: busy=%t, editor=%q, tab=%v, value=%q", m.busy, m.settings.Number.ID, m.settings.Tab, value)
			}
		})
	}
}

func TestKeepAliveRefreshClosesDisabledTimer(t *testing.T) {
	m, b := keepAliveModel(t, "settings.keepAliveIdle", false, false)
	directionCleanup(t, &m)
	m, _ = update(m, special(tea.KeyEnter))
	m, _ = update(m, tea.PasteMsg{Content: "99"})
	b.snapshot.CoreSettings.DisableKeepAlive = "on"
	m.adoptSnapshot(b.snapshot)
	m.layout()
	if m.settings.Number.ID != "" || hasAction(m.targets, "settings.keepAliveIdle") || len(b.requests) != 0 {
		t.Fatal("refresh retained or saved the disabled timer editor")
	}
}
