package tui

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/nelvko/lazyclash/internal/shellintegration"
)

func TestTerminalManualActionsFollowShellAndLiveEndpoint(t *testing.T) {
	for _, shell := range []string{"dash", "nu", ""} {
		b := hostTUNBackend()
		b.snapshot.TerminalProxy = shellintegration.Status{State: "unsupported", Shell: shell}
		b.snapshot.Service.Active = true
		b.snapshot.TerminalPort = 18881
		m := ready(b)
		m.width, m.height, m.focus = 80, 24, "terminal.manual"
		m, _ = update(m, special(tea.KeyEnter))
		if !m.ports.open || m.ports.kind != "manual" {
			t.Fatalf("%s has no manual entry", shell)
		}
		want := []string{"ports.cancel", "terminal.copyRestore", "terminal.copyApply"}
		if shell == "" {
			want = []string{"ports.cancel", "terminal.copyHTTP", "terminal.copySOCKS"}
		}
		wantControls := want
		if shell != "" {
			wantControls = append([]string{"terminal.viewRestore", "terminal.viewApply"}, want...)
		}
		if !slices.Equal(m.ports.controls, wantControls) {
			t.Fatalf("%s controls %v", shell, m.ports.controls)
		}
		for _, id := range want[1:] {
			value := m.manualClipboard(id)
			if value == "" || id != "terminal.copyRestore" && !strings.Contains(value, "18881") {
				t.Fatal("missing live endpoint or restore command", id)
			}
			cmd := m.portsActivate(id)
			if cmd == nil || cmd() != tea.SetClipboard(value)() || !m.ports.manualCopyRequested {
				t.Fatal("copy action failed", id)
			}
		}
		m.snapshot.TerminalPort = 0
		m.snapshot.Service.Active = false
		m.layout()
		if hasAction(m.targets, "terminal.copyApply") || m.manualClipboard("terminal.copyHTTP") != "" || slices.Contains(m.ports.controls, "terminal.copyRestore") != (shell != "") {
			t.Fatal("stopped core lost restore or offered a dead endpoint")
		}
		m.closePorts()
		m.stopRuntime()
	}
}

func TestManualCommandViewPrintsSelectableShellInput(t *testing.T) {
	for _, shell := range []string{"dash", "nu"} {
		for _, restore := range []bool{false, true} {
			command := shellintegration.ManualCommand(shell, 18881, restore)
			var output bytes.Buffer
			view := manualCommandView{command: command, prompt: "Press Enter to return."}
			view.SetStdout(&output)
			view.SetStdin(strings.NewReader("\n"))
			if err := view.Run(); err != nil || output.String() != "\n"+command+"\n\n"+view.prompt+"\n" {
				t.Fatal("viewer lost original whitespace or shell syntax", shell, restore, err)
			}
		}
	}
}

func TestManualFocusFollowsActionsAfterCoreStops(t *testing.T) {
	for _, size := range [][2]int{{40, 16}, {160, 45}} {
		for _, tc := range []struct{ shell, focused, want, back string }{
			{"dash", "terminal.copyApply", "terminal.copyRestore", "terminal.manual"},
			{"nu", "terminal.viewApply", "terminal.viewRestore", "terminal.manual"},
			{"", "terminal.copySOCKS", "ports.cancel", "network.configure"},
		} {
			b := hostTUNBackend()
			b.snapshot.TerminalProxy = shellintegration.Status{State: "unsupported", Shell: tc.shell}
			b.snapshot.Service.Active, b.snapshot.TerminalPort = true, 18881
			m := ready(b)
			m.width, m.height, m.focus = size[0], size[1], "terminal.manual"
			m.openManualTerminal()
			m.layout()
			tab, back := special(tea.KeyTab), tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
			order := slices.Clone(m.ports.controls)
			first := slices.Index(order, m.ports.focus)
			for i := 1; i <= len(order); i++ {
				m, _ = update(m, tab)
				if m.ports.focus != order[(first+i)%len(order)] {
					t.Fatalf("%v Tab to %s", size, m.ports.focus)
				}
			}
			for i := 1; i <= len(order); i++ {
				m, _ = update(m, back)
				if m.ports.focus != order[(first-i+len(order))%len(order)] {
					t.Fatalf("%v Shift+Tab to %s", size, m.ports.focus)
				}
			}
			m.ports.focus = tc.focused
			// A service event can precede the full endpoint readback.
			b.snapshot.Service.Active = false
			m.adoptSnapshot(b.snapshot)
			m.layout()
			if m.ports.focus != tc.want || !hasAction(m.targets, tc.want) {
				t.Fatalf("%v %s returned focus to %s", size, tc.focused, m.ports.focus)
			}
			m, _ = update(m, special(tea.KeyEscape))
			if m.focus != tc.back {
				t.Fatalf("%v %s closed to %s", size, tc.shell, m.focus)
			}
			m.stopRuntime()
		}
	}
}

func TestManualCommandViewAndCopyUsePrivatePromptForAuthenticatedPort(t *testing.T) {
	for _, shell := range []string{"dash", "nu"} {
		b := hostTUNBackend()
		b.snapshot.TerminalProxy = shellintegration.Status{State: "unsupported", Shell: shell}
		b.snapshot.Service.Active = true
		b.snapshot.TerminalPort = 18813
		b.snapshot.TerminalAuthRequired = true
		m := ready(b)
		t.Cleanup(m.stopRuntime)
		got := m.manualClipboard("terminal.copyApply")
		if got == "" || got != shellintegration.ManualAuthenticatedCommand(shell, 18813) || got == shellintegration.ManualCommand(shell, 18813, false) {
			t.Fatalf("%s did not request credentials", shell)
		}
		b.snapshot.Service.Active = false
		m.adoptSnapshot(b.snapshot)
		if m.manualClipboard("terminal.copyApply") != "" || m.manualClipboard("terminal.copyRestore") == "" {
			t.Fatal("stopped authenticated endpoint lost the restore boundary")
		}
	}
}
