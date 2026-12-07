package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

type systemProxyBackend struct {
	*fakeBackend
	requests []bool
	external bool
}

func (b *systemProxyBackend) SetSystemProxy(_ context.Context, enabled bool) error {
	b.requests = append(b.requests, enabled)
	s := &b.snapshot.SystemProxy
	if b.external {
		s.State, s.CanDisable, s.CanEnable = "conflict", true, false
		return errors.New("desktop settings changed externally")
	}
	s.State, s.CanDisable, s.CanEnable = "off", enabled, !enabled
	if enabled {
		s.State = "on"
	}
	return nil
}

func TestSystemProxyRoundTripUsesDesktopReadback(t *testing.T) {
	b := &systemProxyBackend{fakeBackend: hostTUNBackend()}
	b.snapshot.Capabilities.SystemProxy.Supported = true
	b.snapshot.SystemProxy = app.SystemProxyStatus{Desktop: "KDE Plasma", State: "off", CanEnable: true}
	b.snapshot.TerminalProxy.State = "off"
	m := ready(b.fakeBackend)
	defer m.stopRuntime()
	m.width, m.height, m.backend, m.focus = 80, 24, b, "network.configure"
	m, _ = update(m, special(tea.KeyEnter))
	if m.page != "settings" || m.focus != "network.terminalDetails" {
		t.Fatalf("configuration did not open on the desktop row: %s %s", m.page, m.focus)
	}
	m.focus = "network.systemDetails"
	m, _ = update(m, special(tea.KeyEnter))
	if !m.ports.open || m.ports.focus != "ports.cancel" || !slices.Equal(m.ports.controls, []string{"bypass.open", "ports.cancel", "system.enable"}) {
		t.Fatalf("unexpected desktop controls: %v", m.ports.controls)
	}
	m.layout()
	if screen := ansi.Strip(m.screen); !strings.Contains(screen, "KDE Plasma") ||
		!strings.Contains(screen, strings.Fields(m.tr("system.plasmaReload"))[0]) {
		t.Fatal("the Plasma details did not explain application reloads")
	}
	m, _ = update(m, special(tea.KeyEscape))
	m, _ = update(m, special(tea.KeyEscape))
	if m.page != "overview" || m.focus != "network.configure" {
		t.Fatalf("Escape lost the overview entry: %s %s", m.page, m.focus)
	}
	for _, want := range []bool{true, false} {
		m.focus = "system.toggle"
		cmd := m.activate(m.focus)
		if !m.navigationOptions().networkView().DesktopSwitch().Pending || m.activate(m.focus) != nil {
			t.Fatal("the in-flight desktop operation accepted repeated input")
		}
		m, _ = update(m, actionCmd(t, cmd)())
		control := m.navigationOptions().networkView().DesktopSwitch()
		if !control.Enabled() || control.On != want || !hasAction(overviewFrame(m.navigationOptions()).Card("overview.card.dashboard.overview.network", 80).Targets, "system.toggle") ||
			m.snapshot.TUN || m.snapshot.TerminalProxy.State != "off" {
			t.Fatalf("incorrect network controls after toggling system proxy to %t", want)
		}
	}
	if !slices.Equal(b.requests, []bool{true, false}) {
		t.Fatalf("incorrect desktop requests: %v", b.requests)
	}
	b.external = true
	cmd := m.activate("system.toggle")
	m, _ = update(m, actionCmd(t, cmd)())
	if m.failure == "" || m.navigationOptions().networkView().DesktopAction() != "system.release" {
		t.Fatal("an external change was shown as a successful enable")
	}
	b.snapshot.Capabilities.SystemProxy.Supported = false
	m.adoptSnapshot(b.snapshot)
	if m.activate("system.toggle") != nil || hasAction(overviewFrame(m.navigationOptions()).Card("overview.card.dashboard.overview.network", 80).Targets, "system.toggle") {
		t.Fatal("an unavailable desktop still exposed a toggle")
	}
}

func TestUninstalledCoreCanReleaseOwnedDesktopSettings(t *testing.T) {
	b := &systemProxyBackend{fakeBackend: hostTUNBackend()}
	b.snapshot.Installed = false
	b.snapshot.Capabilities.SystemProxy.Supported = true
	b.snapshot.SystemProxy = app.SystemProxyStatus{Desktop: "GNOME", State: "conflict", CanDisable: true}
	m := ready(b.fakeBackend)
	defer m.stopRuntime()
	m.backend, m.page, m.focus = b, "settings", "network.systemDetails"
	m.width, m.height = 120, 32
	m.layout()
	card := settingspage.NetworkCard(m.navigationOptions().settingsView(), 80)
	if !hasAction(card.Targets, m.focus) || len(card.Targets) != 1 {
		t.Fatalf("expected the remaining desktop receipt only: %v", card.Targets)
	}
	m.activate(m.focus)
	m.layout()
	if !m.ports.open || m.ports.focus != "ports.cancel" || !hasAction(m.targets, "system.release") ||
		!strings.Contains(ansi.Strip(m.screen), m.tr("system.keepExternal")) {
		t.Fatal("external changes are missing their explicit release action")
	}
	cmd := m.portsActivate("system.release")
	m, _ = update(m, actionCmd(t, cmd)())
	if !slices.Equal(b.requests, []bool{false}) || m.ports.open || m.focus != "install" ||
		len(settingspage.NetworkCard(m.navigationOptions().settingsView(), 80).Targets) != 0 {
		t.Fatal("release did not clear the residual desktop settings entry")
	}
}

func TestSystemProxyVisibilityAndUnknownState(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		o := dashboardOptions{Snapshot: hostTUNBackend().snapshot, Locale: i18n.New(lang)}
		o.Snapshot.TerminalProxy.State = "off"
		o.Snapshot.SystemProxy = app.SystemProxyStatus{State: "unavailable", CanDisable: true}
		for _, width := range []int{16, 36, 80} {
			if hasAction(overviewFrame(o).Card("overview.card.dashboard.overview.network", width).Targets, "system.toggle") || !hasAction(settingspage.NetworkCard(o.settingsView(), width).Targets, "network.systemDetails") {
				t.Fatal("headless session must expose saved settings without a desktop switch")
			}
			o.Snapshot.Capabilities.SystemProxy.Supported = true
			for _, state := range []string{"unavailable", "unapplied", "conflict"} {
				o.Snapshot.SystemProxy.State = state
				card := overviewFrame(o).Card("overview.card.dashboard.overview.network", width)
				assertRegions(t, card.Targets, width, len(card.Lines))
				if !hasAction(card.Targets, "system.toggle") || !strings.Contains(ansi.Strip(strings.Join(card.Lines, "\n")), o.Locale.T("system.summary."+state)) {
					t.Fatalf("%s, width %d: desktop %q is not visible and releasable", lang, width, state)
				}
			}
			o.Snapshot.SystemProxy.State = "error"
			o.Snapshot.SystemProxy.CanDisable = false
			if hasAction(overviewFrame(o).Card("overview.card.dashboard.overview.network", width).Targets, "system.toggle") || !hasAction(settingspage.NetworkCard(o.settingsView(), width).Targets, "network.systemDetails") {
				t.Fatal("failed desktop readback must leave only the settings diagnostic")
			}
			o.Snapshot.Capabilities.SystemProxy.Supported = false
			o.Snapshot.SystemProxy.CanDisable = true
		}
	}
}
