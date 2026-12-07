package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/shellintegration"
)

type terminalBackend struct {
	*fakeBackend
	calls int
	fail  bool
}

func (b *terminalBackend) SetTerminalProxy(_ context.Context, enabled bool) error {
	b.calls++
	if b.fail {
		return errors.New("installation failed")
	}
	b.snapshot.TerminalProxy.Desired = enabled
	if enabled && !b.snapshot.TerminalProxy.Loaded {
		b.snapshot.TerminalProxy.Installed = true
		b.snapshot.TerminalProxy.State = "pending"
	}
	return nil
}

func (b *terminalBackend) UpdateTerminalIntegration(context.Context) error {
	b.snapshot.TerminalProxy.State = "off"
	b.snapshot.TerminalProxy.Installed = true
	return nil
}

func TestOutdatedTerminalIntegrationCanUpdateWithStoppedCore(t *testing.T) {
	b := &terminalBackend{fakeBackend: hostTUNBackend()}
	b.snapshot.Service.Active = false
	b.snapshot.TerminalProxy = shellintegration.Status{Shell: "bash", State: "outdated"}
	m := ready(b.fakeBackend)
	m.backend = b
	defer m.stopRuntime()
	card := overviewFrame(m.navigationOptions()).Card("overview.card.dashboard.overview.network", 80)
	if !hasAction(card.Targets, "terminal.updateIntegration") || hasAction(card.Targets, "terminal.toggle") {
		t.Fatal("expected an independent integration update")
	}
	cmd := m.activate("terminal.updateIntegration")
	if cmd == nil || !m.busy {
		t.Fatal("missing update operation")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	if b.calls != 0 || !m.snapshot.TerminalProxy.Installed || m.snapshot.TerminalProxy.Desired {
		t.Fatal("update changed session proxy intent or failed to refresh the snapshot")
	}
}

func TestFirstTerminalProxyEnableInstallsWithoutConfirmationAndAwaitsActivation(t *testing.T) {
	b := &terminalBackend{fakeBackend: hostTUNBackend()}
	b.snapshot.Service.State, b.snapshot.Service.Active = "active", true
	b.snapshot.TerminalProxy = shellintegration.Status{Shell: "bash", State: "uninstalled"}
	m := ready(b.fakeBackend)
	m.backend = b
	defer m.stopRuntime()
	m.width, m.height = 120, 32
	cmd := m.activate("terminal.toggle")
	if m.form != "" || b.calls != 0 || !m.busy || cmd == nil {
		t.Fatal("first enable must directly start the asynchronous operation")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	if b.calls != 1 || !m.snapshot.TerminalProxy.Installed || m.snapshot.TerminalProxy.Applied || m.snapshot.TerminalProxy.State != "pending" {
		t.Fatal("saved request was confused with applied environment")
	}
	cmd = m.activate("terminal.toggle")
	m, _ = update(m, actionCmd(t, cmd)())
	if b.calls != 2 || m.snapshot.TerminalProxy.Desired {
		t.Fatal("disable reinstalled or lost request")
	}
}

func TestTerminalProxyInstallationFailureDoesNotSaveSuccess(t *testing.T) {
	b := &terminalBackend{fakeBackend: hostTUNBackend(), fail: true}
	b.snapshot.Service.State, b.snapshot.Service.Active = "active", true
	b.snapshot.TerminalProxy = shellintegration.Status{Shell: "zsh", State: "uninstalled"}
	m := ready(b.fakeBackend)
	m.backend = b
	defer m.stopRuntime()
	m.width, m.height = 120, 32
	cmd := m.activate("terminal.toggle")
	m, _ = update(m, actionCmd(t, cmd)())
	if b.calls != 1 || m.snapshot.TerminalProxy.Desired || m.snapshot.TerminalProxy.Installed || m.failure == "" {
		t.Fatal("failed install claimed success")
	}
}

func TestOverviewTerminalProxyShowsDesiredAndAppliedSeparately(t *testing.T) {
	for state, label := range map[string]string{"uninstalled": "notSetUp", "incomplete": "incomplete", "conflict": "conflict", "off": "off", "on": "on", "customized": "customized", "pending": "pending", "enabling": "on", "disabling": "off", "unsupported": "unsupported", "error": "syncError"} {
		o := dashboardOptions{Snapshot: hostTUNBackend().snapshot}
		o.Snapshot.TerminalProxy = shellintegration.Status{State: state, Desired: state == "pending" || state == "customized", Pending: state == "pending", ActivationCommand: "source '/private/example/bash.sh'"}
		for _, width := range []int{16, 40, 100} {
			card := overviewFrame(o).Card("overview.card.dashboard.overview.network", width)
			assertCanvas(t, strings.Join(card.Lines, "\n"), width, len(card.Lines))
			assertRegions(t, card.Targets, width, len(card.Lines))
			if state == "unsupported" {
				if hasAction(card.Targets, "terminal.toggle") || width >= 40 && !strings.Contains(ansi.Strip(strings.Join(card.Lines, "\n")), o.Locale.T("terminal.title")) {
					t.Fatal("unsupported shell exposed a terminal proxy control")
				}
				continue
			}
			if width >= 100 && !strings.Contains(ansi.Strip(strings.Join(card.Lines, "\n")), o.Locale.T("dashboard.network."+label)) {
				t.Fatalf("lost %s state", state)
			}
			if state == "customized" {
				if enabled, ok := o.networkView().TerminalSwitch().Intent(); enabled || !ok || !hasAction(card.Targets, "terminal.toggle") {
					t.Fatal("customized environment must still allow turning the terminal proxy off")
				}
			}
			if state == "pending" && !hasAction(card.Targets, "terminal.activation") {
				t.Fatal("pending activation command unreachable")
			}
		}
	}
}

func TestLoadedTerminalCanToggleAfterAnotherTerminalUninstallsFiles(t *testing.T) {
	b := &terminalBackend{fakeBackend: hostTUNBackend()}
	b.snapshot.Service.State, b.snapshot.Service.Active = "active", true
	b.snapshot.TerminalProxy = shellintegration.Status{Shell: "bash", State: "off", Loaded: true}
	m := ready(b.fakeBackend)
	m.backend = b
	defer m.stopRuntime()
	cmd := m.activate("terminal.toggle")
	if m.form != "" || !m.busy || cmd == nil {
		t.Fatal("loaded terminal requested another install")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	if b.calls != 1 || m.snapshot.TerminalProxy.Installed {
		t.Fatal("loaded hook was not reused")
	}
}

func TestTerminalSwitchNeedsAnObservedRequestToRecoverFromShellErrors(t *testing.T) {
	o := dashboardOptions{Snapshot: hostTUNBackend().snapshot}
	o.Snapshot.Service.State, o.Snapshot.Service.Active = "active", true
	for _, state := range []string{"", "conflict", "error"} {
		o.Snapshot.TerminalProxy = shellintegration.Status{State: state}
		if _, actionable := o.networkView().TerminalSwitch().Intent(); actionable {
			t.Fatalf("offered to invert an unread request in state %q", state)
		}
	}
	o.Snapshot.TerminalProxy = shellintegration.Status{State: "error", Loaded: true, Revision: 7, Desired: true}
	if target, ok := o.networkView().TerminalSwitch().Intent(); !ok || target {
		t.Fatal("a failed shell acknowledgment should still allow cancelling a known request")
	}
}

func TestTerminalAuthAllowsSavedAccountsAndKeepsWaitingCancellable(t *testing.T) {
	o := dashboardOptions{Snapshot: hostTUNBackend().snapshot}
	o.Snapshot.Service.Active = true
	o.Snapshot.TerminalAuthRequired = true
	for _, state := range []string{"off", "waiting"} {
		o.Snapshot.TerminalProxy = shellintegration.Status{State: state, Desired: state == "waiting"}
		sw := o.networkView().TerminalSwitch()
		want, canToggle := sw.Intent()
		if sw.Message != o.Locale.T("network.terminalConfig.authRequired") || canToggle != (state == "waiting") || want {
			t.Fatalf("incorrect authentication action for %s", state)
		}
	}
	o.Snapshot.RuntimeSettings.ProxyUserCount = 2
	o.Snapshot.TerminalProxy = shellintegration.Status{State: "off", Loaded: true}
	sw := o.networkView().TerminalSwitch()
	if want, ok := sw.Intent(); !ok || !want || sw.Message != "" {
		t.Fatal("saved proxy accounts should allow enabling an authenticated listener")
	}
}
