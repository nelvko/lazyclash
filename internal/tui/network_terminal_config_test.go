package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/shellintegration"
)

func terminalConfigModel(t *testing.T, backend *fakeBackend) Model {
	t.Helper()
	backend.snapshot.TerminalProxy = shellintegration.Status{State: "off", Shell: "bash"}
	m := ready(backend)
	m.page, m.focus = "settings", "network.terminalDetails"
	cmd := m.activate(m.focus)
	m, _ = update(m, actionCmd(t, cmd)())
	if !m.ports.open || m.ports.step != "edit" || m.ports.focus != "ports.mixed" {
		t.Fatalf("terminal settings did not open for editing: %s, %s", m.ports.step, m.ports.focus)
	}
	return m
}

func TestTerminalConfigReviewsOnlySharedPort(t *testing.T) {
	m := terminalConfigModel(t, &fakeBackend{snapshot: app.Snapshot{Installed: true}})
	m.ports.mixed.SetValue("9097")
	m, _ = update(m, special(tea.KeyEnter))
	if m.busy || m.ports.focus != "ports.mixed" || m.ports.mixed.Err == nil {
		t.Fatal("port conflict did not focus the visible mixed-port input")
	}
	m.ports.mixed.SetValue("443")
	m, cmd := update(m, special(tea.KeyEnter))
	m, _ = update(m, actionCmd(t, cmd)())
	if m.ports.step != "review" || m.ports.plan.Proposed != (app.RuntimeSettings{ControllerPort: 9097, MixedPort: 443}) {
		t.Fatalf("wrong port proposal: %+v", m.ports.plan)
	}
	if strings.Contains(ansi.Strip(m.screen), "9097") {
		t.Fatal("terminal settings exposed the controller in its review")
	}
	m, _ = update(m, special(tea.KeyEscape))
	m, _ = update(m, special(tea.KeyEscape))
	if m.ports.open || m.page != "settings" || m.focus != "network.terminalDetails" {
		t.Fatal("cancel did not return to the terminal row in Settings")
	}
}

func TestTerminalPortRestartReviewDefaultsToBack(t *testing.T) {
	m := terminalConfigModel(t, &fakeBackend{snapshot: app.Snapshot{Installed: true, Service: service.Status{Active: true}}})
	m.ports.mixed.SetValue("18080")
	m, cmd := update(m, special(tea.KeyEnter))
	m, _ = update(m, actionCmd(t, cmd)())
	if m.ports.step != "review" || m.ports.focus != "ports.back" {
		t.Fatal("terminal port restart review did not focus Back")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if !m.ports.open || m.busy || m.ports.step != "edit" || m.ports.mixed.Value() != "18080" {
		t.Fatal("Enter did not return to the draft without a restart")
	}
}

func TestTerminalSettingsShowShellSyncDiagnostic(t *testing.T) {
	m := terminalConfigModel(t, &fakeBackend{snapshot: app.Snapshot{Installed: true}})
	m.snapshot.TerminalProxy.State = "error"
	m.snapshot.TerminalProxy.Detail = "the shell hook could not apply or restore proxy variables"
	d := wizardDocument{locale: m.locale, width: 78}
	m.terminalConfigFields(&d)
	if !strings.Contains(ansi.Strip(strings.Join(d.lines, "\n")), m.locale.Detail(m.snapshot.TerminalProxy.Detail)) {
		t.Fatal("terminal settings omitted the shell synchronization diagnostic")
	}
}

func TestTerminalConfigRejectsConcurrentControllerPortChange(t *testing.T) {
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true}}
	b.prepareSettings = func(_ context.Context, proposed app.RuntimeSettings) (app.RuntimeSettingsPlan, error) {
		return app.RuntimeSettingsPlan{Current: app.RuntimeSettings{MixedPort: 7897, ControllerPort: 9200}, Proposed: proposed}, nil
	}
	m := terminalConfigModel(t, b)
	m.ports.mixed.SetValue("18080")
	m, cmd := update(m, special(tea.KeyEnter))
	m, _ = update(m, actionCmd(t, cmd)())
	if m.ports.step != "edit" || m.ports.err == "" || hasAction(m.targets, "ports.apply") {
		t.Fatal("a hidden controller-port change could be submitted")
	}
}

func TestTerminalActivationShowsAndCopiesThePendingShellCommand(t *testing.T) {
	const command = "source '/home/用户/My Network Tools/.config/custom dir/it'\\''s/bash.sh'"
	b := hostTUNBackend()
	b.snapshot.TerminalProxy = shellintegration.Status{State: "pending", Desired: true, Pending: true, ActivationCommand: command}
	for _, width := range []int{120, 40} {
		m := ready(b)
		defer m.stopRuntime()
		m.width, m.height = width, 16
		m.focus = "terminal.activation"
		m.revealContentFocus()
		m.layout()
		m, _ = click(m, findTarget(t, m, "terminal.activation"))
		if !m.ports.open || m.busy || !strings.Contains(ansi.Strip(m.screen), m.tr("terminal.activationTitle")) {
			t.Fatalf("click did not immediately show the activation dialog at width %d", width)
		}
		if !strings.HasPrefix(strings.ReplaceAll(ansi.Strip(m.ports.viewport.View()), "\n", ""), command) {
			t.Fatal("the complete command must appear at the top of the dialog")
		}
		if width == 120 && !strings.Contains(ansi.Strip(m.screen), command) {
			t.Fatal("a command that fits in a wide terminal was split across rows")
		}
		closeButton := findTarget(t, m, "ports.cancel")
		copyButton := findTarget(t, m, "terminal.copyActivation")
		var cmd tea.Cmd
		m, cmd = update(m, special(tea.KeyEnter))
		if cmd == nil {
			t.Fatal("Enter on Copy command did not write to the terminal clipboard")
		}
		request := cmd()
		if batch, ok := request.(tea.BatchMsg); ok {
			request = batch[0]()
		}
		if request != tea.SetClipboard(command)() || !strings.Contains(ansi.Strip(m.screen), m.tr("terminal.activationCopyRequested")) {
			t.Fatal("clipboard request lost shell quoting or did not show feedback")
		}
		if findTarget(t, m, "ports.cancel") != closeButton || findTarget(t, m, "terminal.copyActivation") != copyButton {
			t.Fatal("showing clipboard feedback moved the buttons")
		}
		m, _ = update(m, special(tea.KeyEscape))
		if m.ports.open || m.focus != "terminal.activation" {
			t.Fatal("Escape did not return to the activation command")
		}
		m, _ = update(m, special(tea.KeyEnter))
		if !m.ports.open {
			t.Fatal("keyboard could not reopen the activation command")
		}
		m, _ = click(m, findTarget(t, m, "ports.cancel"))
		if m.ports.open || m.focus != "terminal.activation" {
			t.Fatal("clicking Close did not return to the command")
		}
	}
}

func TestTerminalActivationDropsACommandThatIsNoLongerPending(t *testing.T) {
	b := hostTUNBackend()
	b.snapshot.TerminalProxy = shellintegration.Status{State: "pending", Pending: true, ActivationCommand: "source '/home/test/bash.sh'"}
	m := ready(b)
	defer m.stopRuntime()
	m.width, m.height, m.focus = 120, 32, "terminal.activation"
	m.openTerminalActivation()
	b.snapshot.TerminalProxy.State, b.snapshot.TerminalProxy.Pending = "off", false
	m.adoptSnapshot(b.snapshot)
	m.layout()
	if hasAction(m.targets, "terminal.copyActivation") || strings.Contains(ansi.Strip(m.screen), "bash.sh") {
		t.Fatal("a stale command was still available")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.ports.open || m.focus == "terminal.activation" {
		t.Fatal("closing the dialog restored a missing action")
	}
}

func TestNetworkConfigFloatsCenteredWithVisibleBackground(t *testing.T) {
	for _, kind := range []string{"terminal", "tun"} {
		m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true}})
		cmd := m.openNetworkConfig(kind)
		if cmd != nil {
			m, _ = update(m, actionCmd(t, cmd)())
		}
		for _, size := range [][2]int{{160, 45}, {120, 32}, {80, 24}, {40, 16}} {
			w, h := size[0], size[1]
			m.width, m.height = w, h
			backgroundRow := strings.Repeat(".", w)
			base := strings.TrimSuffix(strings.Repeat(backgroundRow+"\n", h), "\n")
			screen, targets := m.renderPorts(base)
			lines := strings.Split(ansi.Strip(screen), "\n")
			top, bottom, left, right := -1, -1, -1, -1
			for y, line := range lines {
				if line == backgroundRow {
					continue
				}
				if top == -1 {
					top = y
					left = len(line) - len(strings.TrimLeft(line, "."))
					right = len(line) - len(strings.TrimRight(line, "."))
				}
				bottom = h - y - 1
			}
			if left < 1 || top < 1 || right-left < 0 || right-left > 1 || bottom-top < 0 || bottom-top > 1 || lines[0] != strings.Repeat(".", w) {
				t.Fatalf("%s in %dx%d has incorrect margins L%d R%d T%d B%d\n%s", kind, w, h, left, right, top, bottom, strings.Join(lines, "\n"))
			}
			if !hasAction(targets, "ports.cancel") {
				t.Fatalf("%s in %dx%d has no footer action", kind, w, h)
			}
			for _, target := range targets {
				if target.X <= left || target.X+target.W > w-right-1 || target.Y <= top || target.Y+target.H > h-bottom-1 {
					t.Fatalf("hit target outside of centered modal: %+v", target)
				}
			}
		}
	}
}

func TestTerminalDefaultWaitsForSaveAndSurvivesReviewBack(t *testing.T) {
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true}}
	m := terminalConfigModel(t, b)
	defer m.stopRuntime()
	if cmd := m.portsActivate("terminal.default"); cmd != nil || !m.ports.defaultEnabled || b.snapshot.TerminalDefault {
		t.Fatal("editing started a preference write")
	}
	m.ports.mixed.SetValue("18080")
	m.closePorts()
	cmd := m.openNetworkConfig("terminal")
	m, _ = update(m, actionCmd(t, cmd)())
	if m.ports.defaultEnabled || m.ports.mixed.Value() != "7897" {
		t.Fatal("cancelling retained part of the draft")
	}
	m.portsActivate("terminal.default")
	cmd = m.portsActivate("ports.review")
	m, _ = update(m, actionCmd(t, cmd)())
	if m.ports.applyLabel() != "ports.apply" || !strings.Contains(ansi.Strip(m.screen), m.tr("network.terminalConfig.default")) {
		t.Fatal("preference-only change not shown in review")
	}
	m.portsActivate("ports.back")
	if !m.ports.defaultEnabled || b.snapshot.TerminalDefault {
		t.Fatal("review back discarded or persisted preference")
	}
	cmd = m.preparePorts()
	m, _ = update(m, actionCmd(t, cmd)())
	cmd = m.applyPorts()
	m, _ = update(m, actionCmd(t, cmd)())
	if !m.ports.applied || !b.snapshot.TerminalDefault || !m.ports.result.Changed {
		t.Fatal("applying the reviewed preference did not save it")
	}
}

func TestTerminalDefaultCanChangeWithDisabledMixedPort(t *testing.T) {
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true}}
	b.getSettings = func(context.Context) (app.RuntimeSettings, error) {
		return app.RuntimeSettings{ControllerPort: 9097}, nil
	}
	m := terminalConfigModel(t, b)
	defer m.stopRuntime()
	m.portsActivate("terminal.default")
	cmd := m.preparePorts()
	m, _ = update(m, actionCmd(t, cmd)())
	if m.ports.step != "review" || m.ports.plan.Changed {
		t.Fatal("disabled listener blocked the preference-only save")
	}
	cmd = m.applyPorts()
	m, _ = update(m, actionCmd(t, cmd)())
	if !m.ports.applied || !b.snapshot.TerminalDefault || m.ports.result.Settings.MixedPort != 0 {
		t.Fatal("preference change unexpectedly enabled the mixed listener")
	}
}
