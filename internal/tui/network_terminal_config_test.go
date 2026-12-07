package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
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

func TestTerminalConfigSavesOnlySharedPort(t *testing.T) {
	m := terminalConfigModel(t, &fakeBackend{snapshot: app.Snapshot{Installed: true}})
	m.ports.mixed.SetValue("9097")
	m, _ = update(m, special(tea.KeyEnter))
	if m.busy || m.ports.focus != "ports.mixed" || m.ports.mixed.Err == nil {
		t.Fatal("port conflict did not focus the visible mixed-port input")
	}
	m.ports.mixed.SetValue("443")
	m, cmd := update(m, special(tea.KeyEnter))
	m = finishDirectSave(t, m, cmd)
	if m.ports.result.Settings != (app.RuntimeSettings{ControllerPort: 9097, MixedPort: 443}) || m.focus != "network.terminalDetails" {
		t.Fatal("saving the mixed port modified the controller or lost the origin")
	}
}

func TestTerminalPortRestartReviewDefaultsToBack(t *testing.T) {
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true, Service: service.Status{Active: true}}}
	b.prepareSettings = func(_ context.Context, next app.RuntimeSettings) (app.RuntimeSettingsPlan, error) {
		return app.RuntimeSettingsPlan{Current: app.RuntimeSettings{MixedPort: 7897, ControllerPort: 9097}, Proposed: next, Changed: true, Active: true, RestartRequired: true}, nil
	}
	m := terminalConfigModel(t, b)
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
		rows := strings.Split(ansi.Strip(m.screen), "\n")
		if width == 120 && !strings.Contains(rows[copyButton.Y-1], command) ||
			width == 40 && !strings.Contains(rows[copyButton.Y], "bash.sh'  "+m.tr("access.copyAddress")) {
			t.Fatalf("%d columns: misplaced copy action: %q", width, rows[copyButton.Y])
		}
		var cmd tea.Cmd
		m, cmd = update(m, special(tea.KeyEnter))
		if cmd == nil {
			t.Fatal("Enter on Copy command did not write to the terminal clipboard")
		}
		if actionCmd(t, cmd)() != tea.SetClipboard(command)() {
			t.Fatal("clipboard request lost shell quoting")
		}
		notice := requireCopyNotification(t, m, m.tr("notification.copyRequested"))
		if copyButton.W != ansi.StringWidth(m.tr("access.copyAddress"))+2 ||
			findTarget(t, m, "ports.cancel") != closeButton || findTarget(t, m, "terminal.copyActivation") != copyButton {
			t.Fatal("Copy should keep its natural width and position while feedback is visible")
		}
		m, _ = update(m, special(tea.KeyTab))
		if m.ports.focus != closeButton.ID {
			t.Fatal("Tab from the inline copy action should reach Close")
		}
		m, _ = update(m, special(tea.KeyTab))
		if !strings.HasPrefix(m.ports.focus, "notification.close.") || !noticeByID(t, m, notice.ID).started.IsZero() {
			t.Fatal("Tab should reach the toast and pause its timer")
		}
		m, _ = update(m, special(tea.KeyEnter))
		if m.notification.copyNotificationIndex() >= 0 || m.ports.focus != copyButton.ID || !m.ports.open {
			t.Fatal("dismissing the toast should return focus to Copy")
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

func TestTerminalSettingsCopyPendingCommandBesideDraft(t *testing.T) {
	const command = "source '/home/用户/my  tools/it'\\''s/bash.sh'"
	const copyID = "terminal.copyActivation"
	for _, width := range []int{120, 40} {
		m := terminalConfigModel(t, &fakeBackend{snapshot: app.Snapshot{Installed: true}})
		m.snapshot.TerminalProxy = shellintegration.Status{State: "pending", Shell: "bash", Pending: true, ActivationCommand: command}
		m.ports.mixed.SetValue("18080")
		m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 24})
		back := tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
		m, _ = update(m, back)
		if m.ports.focus != copyID {
			t.Fatalf("%d columns: Shift+Tab from the port focused %s", width, m.ports.focus)
		}
		hit := findTarget(t, m, copyID)
		row := strings.Split(ansi.Strip(m.screen), "\n")[hit.Y]
		if !strings.Contains(row, "bash.sh'") || width == 120 && !strings.Contains(row, command) {
			t.Fatalf("%d columns: Copy did not follow the last line of the command", width)
		}
		m, _ = update(m, special(tea.KeyTab))
		if m.ports.focus != "ports.mixed" {
			t.Fatalf("%d columns: Tab from Copy focused %s", width, m.ports.focus)
		}
		var cmd tea.Cmd
		if width == 120 {
			m, cmd = click(m, findTarget(t, m, copyID))
		} else {
			m, _ = update(m, back)
			m, cmd = update(m, special(tea.KeyEnter))
		}
		if actionCmd(t, cmd)() != tea.SetClipboard(command)() || !m.ports.open || m.ports.mixed.Value() != "18080" {
			t.Fatal("copy lost shell quoting or discarded the port draft")
		}
		requireCopyNotification(t, m, m.tr("notification.copyRequested"))

		m.snapshot.TerminalProxy.Pending = false
		m.layout()
		if hasAction(m.targets, copyID) || m.ports.focus == copyID || m.portsActivate(copyID) != nil {
			t.Fatal("copy remained available after activation")
		}
	}
}

func TestTerminalActivationCopyFitsAfterWrappedCommand(t *testing.T) {
	const firstLine = "source '/示例/abcde/"
	width := ansi.StringWidth(firstLine)
	m := Model{locale: i18n.New(i18n.Chinese)}
	for _, tc := range []struct {
		name, lastLine string
		inline         bool
	}{
		{"room to spare", "bash.sh'", true},
		{"exactly fits", "路径/xbash.sh'", true},
		{"one cell short", "路径/xxbash.sh'", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := wizardDocument{width: width}
			m.activationCommand(&d, firstLine+tc.lastLine)
			want := []string{firstLine, tc.lastLine}
			x := ansi.StringWidth(tc.lastLine)
			if tc.inline {
				want[1] += "  复制"
			} else {
				want = append(want, "  复制")
				x = 0
			}
			if len(d.lines) != len(want) {
				t.Fatalf("rendered %d lines, want %d", len(d.lines), len(want))
			}
			for i, line := range d.lines {
				if got := strings.TrimRight(ansi.Strip(line), " "); got != want[i] || ansi.StringWidth(line) > width {
					t.Errorf("line %d = %q, want %q within %d cells", i, got, want[i], width)
				}
			}
			hit := findTarget(t, Model{targets: d.targets}, "terminal.copyActivation")
			if hit.X != x || hit.Y != len(want)-1 || hit.W < ansi.StringWidth("  复制") || hit.X+hit.W > width {
				t.Fatalf("copy hit region does not cover the rendered action: %+v", hit)
			}
		})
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

func TestTerminalDefaultWaitsForSaveAndReturnsDirectly(t *testing.T) {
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
	cmd = m.portsActivate("ports.save")
	m = finishDirectSave(t, m, cmd)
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
	m = finishDirectSave(t, m, cmd)
	if !m.ports.applied || !b.snapshot.TerminalDefault || m.ports.result.Settings.MixedPort != 0 {
		t.Fatal("preference change unexpectedly enabled the mixed listener")
	}
}
