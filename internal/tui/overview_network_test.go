package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/service"
)

func TestNetworkCardTabVisitsHeaderAndSwitchesInReadingOrder(t *testing.T) {
	for _, size := range [][2]int{{220, 50}, {120, 32}, {40, 16}} {
		b := hostTUNBackend()
		b.snapshot.Service = service.Status{State: "active", Active: true}
		terminal := &b.snapshot.TerminalProxy
		terminal.State, terminal.Pending, terminal.ActivationCommand = "pending", true, "source shell-hook"
		b.snapshot.Capabilities.SystemProxy.Supported = true
		b.snapshot.SystemProxy = app.SystemProxyStatus{Desktop: "GNOME", State: "off", CanEnable: true}
		m := ready(b)
		m.width, m.height = size[0], size[1]
		m.focus = "overview.card.dashboard.overview.network"
		m.layout()
		tab := special(tea.KeyTab)
		back := tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
		m, _ = update(m, special(tea.KeyEnter))
		actions := []string{"network.configure", "terminal.toggle", "terminal.activation", "system.toggle", "tun.toggle"}
		if size[0] == 220 {
			// In columns, every switch is above the optional activation command.
			actions = []string{"network.configure", "terminal.toggle", "system.toggle", "tun.toggle", "terminal.activation"}
		}
		if m.focus != actions[0] {
			t.Fatal("card entry skipped its configuration action")
		}
		for _, key := range []tea.KeyPressMsg{tab, back} {
			if key.Mod == tea.ModShift {
				slices.Reverse(actions)
			}
			for _, want := range actions[1:] {
				m, _ = update(m, key)
				if m.focus != want || m.ports.open || m.form != "" || m.busy {
					t.Fatalf("%dx%d %s focused %q, want %q", size[0], size[1], key.String(), m.focus, want)
				}
				findTarget(t, m, want)
			}
		}
		m.stopRuntime()
	}
}

func TestNetworkToggleFocusFollowsNewObservation(t *testing.T) {
	snapshot := hostTUNBackend().snapshot
	snapshot.TerminalProxy.State = "on"
	snapshot.TerminalProxy.Desired = true
	m := Model{page: "overview", width: 120, height: 32, focus: "terminal.toggle"}
	m.adoptSnapshot(snapshot)
	if m.focus != "terminal.toggle" {
		t.Fatalf("updated terminal switch lost focus: %s", m.focus)
	}
	m.focus = "tun.toggle"
	snapshot.TUN = true
	m.adoptSnapshot(snapshot)
	if m.focus != "tun.toggle" {
		t.Fatalf("updated host TUN switch lost focus: %s", m.focus)
	}
	snapshot.Capabilities.TUN.Supported = false
	m.adoptSnapshot(snapshot)
	if m.focus != "network.configure" {
		t.Fatalf("unavailable switch stole focus from the TUN row: %s", m.focus)
	}
}

func TestPortsDetailsShowFreshAddressesAndKeepControllerCredentialsPrivate(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		t.Run(language, func(t *testing.T) {
			m := Model{locale: i18n.New(language), ports: newPortsState(), snapshot: app.Snapshot{
				Installed: true, MixedPort: 17890,
				Controller: "http://private-user:private-password@[::1]:19191/private-path?token=private-token#private-fragment",
			}}
			m.ports.kind, m.ports.step = "control", "edit"
			m.ports.current = app.RuntimeSettings{MixedPort: 18080, ControllerPort: 19090, ControllerHost: "::1"}
			m.initAccessDraft()
			doc, _, _ := m.portsDocument(80)
			plain := ansi.Strip(strings.Join(doc.lines, "\n"))
			for _, want := range []string{"[::1]:19090", m.tr("access.secret")} {
				if !strings.Contains(plain, want) {
					t.Fatalf("freshly loaded endpoint %q missing from settings: %s", want, plain)
				}
			}
			for _, hidden := range []string{"127.0.0.1:17890", "127.0.0.1:18888", "[::1]:19191", "[::1]:19999", "private-user", "private-password", "private-path", "private-token", "private-fragment"} {
				if strings.Contains(plain, hidden) {
					t.Fatalf("settings showed stale/proposed endpoint or leaked %q: %s", hidden, plain)
				}
			}
		})
	}
}

// A saved shell request and the foreground command producing it are distinct.
// While the command runs the switch cannot be reversed, including by mouse.
func TestOverviewTerminalSwitchWaitsForReadbackAndRejectsRepeatedInput(t *testing.T) {
	b := &terminalBackend{fakeBackend: hostTUNBackend()}
	b.snapshot.Service = service.Status{State: "active", Active: true}
	b.snapshot.TerminalProxy.State = "off"
	m := ready(b.fakeBackend)
	m.backend = b
	defer m.stopRuntime()
	m.focus, m.width, m.height = "terminal.toggle", 160, 45
	m.layout()
	initial := findTarget(t, m, m.focus)
	m, cmd := update(m, tea.MouseClickMsg{X: initial.X, Y: initial.Y, Button: tea.MouseLeft})
	s := m.navigationOptions().networkView().TerminalSwitch()
	if !m.busy || s.Enabled() || !s.Pending || s.On || b.calls != 0 || hasAction(m.targets, "terminal.toggle") {
		t.Fatal("in-flight switch advertised an applied value or remained clickable")
	}
	repeat := special(tea.KeyEnter)
	repeat.IsRepeat = true
	id := m.id
	m, _ = update(m, repeat)
	if m.id != id || m.activate("terminal.toggle") != nil {
		t.Fatal("in-flight switch accepted another activation")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	s = m.navigationOptions().networkView().TerminalSwitch()
	if b.calls != 1 || m.busy || !s.Enabled() || !s.On || s.Pending || s.Message != "◌ "+m.tr("dashboard.network.pending") {
		t.Fatal("observed shell activation requirement was lost or presented as applied")
	}
	m, _ = update(m, repeat)
	if m.busy || m.id != id {
		t.Fatal("held key reversed the saved request after completion")
	}
}

func TestNetworkSwitchesShowUnknownAfterActionReadbackFails(t *testing.T) {
	for _, id := range []string{"terminal.toggle", "tun.toggle"} {
		t.Run(id, func(t *testing.T) {
			b := &terminalBackend{fakeBackend: hostTUNBackend()}
			b.snapshot.Service = service.Status{State: "active", Active: true}
			b.snapshot.TerminalProxy.State = "off"
			b.snapshot.TUN = true
			m := ready(b.fakeBackend)
			defer m.stopRuntime()
			m.backend = b
			m.focus = id
			m.width, m.height = 120, 32
			m.layout()
			cmd := m.activate(id)
			b.snapshotErr = errors.New("fixture readback unavailable")
			m, _ = update(m, actionCmd(t, cmd)())
			s, _ := m.overviewFrame().Switch(id)
			if s.Enabled() || s.Message != m.tr("dashboard.status.unknown") || m.failure == "" || m.activate(id) != nil {
				t.Fatal("failed readback presented the earlier value as confirmed")
			}
			b.snapshotErr = nil
			m.adoptSnapshot(b.snapshot)
			s, _ = m.overviewFrame().Switch(id)
			if !s.Enabled() {
				t.Fatal("successful observation did not restore the switch")
			}
		})
	}
}
