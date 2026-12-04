package tui

import (
	"bufio"
	"fmt"
	"io"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/shellintegration"
)

func (o dashboardOptions) manualStatusKey() string {
	switch {
	case o.StateUnavailable || o.Snapshot.ServiceError != "":
		return "dashboard.status.unknown"
	case !o.Snapshot.Service.Active:
		return "network.manualConfig.stopped"
	case o.Snapshot.TerminalPort <= 0:
		return "network.manualConfig.noPort"
	case shellintegration.ManualShell(o.Snapshot.TerminalProxy.Shell):
		return "network.manualConfig.setup"
	default:
		return "network.manualConfig.address"
	}
}

func (m *Model) openManualTerminal() {
	p := newPortsState()
	p.open, p.kind, p.returnFocus, p.focus = true, "manual", m.focus, "ports.cancel"
	m.ports = p
}

func manualEndpointPort(s app.Snapshot) int {
	if !s.Service.Active || s.ServiceError != "" {
		return 0
	}
	return s.TerminalPort
}

func (m *Model) manualPort() int {
	if !m.snapshotReady || m.snapshotStale {
		return 0
	}
	return manualEndpointPort(m.snapshot)
}

func (m *Model) manualClipboard(id string) string {
	shell, port := m.snapshot.TerminalProxy.Shell, m.manualPort()
	switch id {
	case "terminal.copyRestore":
		return shellintegration.ManualCommand(shell, 0, true)
	case "terminal.copyApply":
		if m.snapshot.TerminalAuthRequired {
			return shellintegration.ManualAuthenticatedCommand(shell, port)
		}
		return shellintegration.ManualCommand(shell, port, false)
	case "terminal.copyHTTP", "terminal.copySOCKS":
		if port > 0 {
			scheme := "http"
			if id == "terminal.copySOCKS" {
				scheme = "socks5h"
			}
			return fmt.Sprintf("%s://127.0.0.1:%d", scheme, port)
		}
	}
	return ""
}

// Release the alternate screen so the terminal can wrap, scroll and select
// the original command without adding modal margins or hard line breaks.
type manualCommandView struct {
	command, prompt string
	input           io.Reader
	output          io.Writer
}

func (v *manualCommandView) SetStdin(r io.Reader)  { v.input = r }
func (v *manualCommandView) SetStdout(w io.Writer) { v.output = w }
func (*manualCommandView) SetStderr(io.Writer)     {}
func (v *manualCommandView) Run() error {
	if _, err := fmt.Fprintf(v.output, "\n%s\n\n%s\n", v.command, v.prompt); err != nil {
		return err
	}
	_, err := bufio.NewReader(v.input).ReadString('\n')
	return err
}

type manualCommandViewedMsg struct{ err error }

func (m *Model) viewManualCommand(id string) tea.Cmd {
	copyID := "terminal.copyRestore"
	if id == "terminal.viewApply" {
		copyID = "terminal.copyApply"
	}
	command := m.manualClipboard(copyID)
	if command == "" {
		return nil
	}
	return tea.Exec(&manualCommandView{command: command, prompt: m.tr("network.manualConfig.viewHelp")}, func(err error) tea.Msg {
		return manualCommandViewedMsg{err: err}
	})
}

func (m *Model) manualViewControls(d *wizardDocument) {
	known := shellintegration.ManualShell(m.snapshot.TerminalProxy.Shell)
	if m.snapshot.TerminalAuthRequired && m.manualPort() > 0 {
		key := "network.manualConfig.authAddressHelp"
		if known {
			key = "network.manualConfig.authCommandHelp"
		}
		d.line(m.tr(key))
	}
	if known {
		d.control("terminal.viewRestore", m.tr("network.manualConfig.viewRestore"), m.ports.focus)
		if m.manualPort() > 0 {
			d.control("terminal.viewApply", m.tr("network.manualConfig.viewApply"), m.ports.focus)
		}
	}
}

// A background snapshot can remove the focused action while the modal is
// open. Prefer the matching restore action if the shell still supports it.
func (p *portsState) reconcileManualFocus(doc wizardDocument, buttons []wizardButton) bool {
	if p.kind != "manual" && !(p.kind == "terminal" && p.step == "edit" && strings.HasPrefix(p.focus, "terminal.")) {
		return false
	}
	available := func(id string) bool {
		return slices.ContainsFunc(doc.targets, func(h hitRegion) bool { return h.ID == id }) ||
			slices.ContainsFunc(buttons, func(b wizardButton) bool { return b.ID == id })
	}
	if available(p.focus) {
		return false
	}
	switch {
	case p.focus == "terminal.viewApply" && available("terminal.viewRestore"):
		p.focus = "terminal.viewRestore"
	case available("terminal.copyRestore"):
		p.focus = "terminal.copyRestore"
	default:
		p.focus = "ports.cancel"
	}
	p.reveal = true
	return true
}

func (m *Model) manualCopyButtons() []wizardButton {
	var buttons []wizardButton
	known := shellintegration.ManualShell(m.snapshot.TerminalProxy.Shell)
	if known {
		buttons = append(buttons, wizardButton{"terminal.copyRestore", m.tr("network.manualConfig.restore")})
	}
	if m.manualPort() == 0 {
		return buttons
	}
	if m.snapshot.TerminalAuthRequired {
		buttons = append(buttons, wizardButton{"terminal.copyCredentialHTTP", m.tr("network.manualConfig.copyCredentialHTTP")})
		if !known {
			buttons = append(buttons, wizardButton{"terminal.copyCredentialSOCKS", m.tr("network.manualConfig.copyCredentialSOCKS")})
		}
	}
	if known {
		buttons = append(buttons, wizardButton{"terminal.copyApply", m.tr("network.manualConfig.apply")})
	} else if !m.snapshot.TerminalAuthRequired {
		buttons = append(buttons, wizardButton{"terminal.copyHTTP", m.tr("network.manualConfig.copyHTTP")}, wizardButton{"terminal.copySOCKS", m.tr("network.manualConfig.copySOCKS")})
	}
	return buttons
}

func (m *Model) manualTerminalDocument(width int) (wizardDocument, []wizardButton, string) {
	d := wizardDocument{locale: m.locale, width: width, plain: m.buttonPlain(), hover: m.hover}
	buttons := []wizardButton{{"ports.cancel", m.tr("profiles.close")}}
	if m.manualPort() > 0 {
		d.pair("HTTP", m.manualClipboard("terminal.copyHTTP"))
		d.pair("SOCKS5", m.manualClipboard("terminal.copySOCKS"))
	} else {
		d.line(m.tr(m.navigationOptions().manualStatusKey()))
	}
	if shellintegration.ManualShell(m.snapshot.TerminalProxy.Shell) {
		d.line(m.tr("network.manualConfig.instructions", m.snapshot.TerminalProxy.Shell))
	}
	m.manualViewControls(&d)
	buttons = append(buttons, m.manualCopyButtons()...)
	return d, buttons, ""
}
