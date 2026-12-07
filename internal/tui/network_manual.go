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
	"github.com/nelvko/lazyclash/internal/termtext"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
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

func (m *Model) manualAddress(scheme, userinfo string) string {
	port := m.manualPort()
	if port <= 0 {
		return ""
	}
	if userinfo != "" {
		userinfo += "@"
	}
	return fmt.Sprintf("%s://%s127.0.0.1:%d", scheme, userinfo, port)
}

func (m *Model) manualClipboard(id string) string {
	shell, port := m.snapshot.TerminalProxy.Shell, m.manualPort()
	switch id {
	case "terminal.copyRestore":
		return shellintegration.ManualCommand(shell, 0, true)
	case "terminal.copyApply":
		if m.snapshot.TerminalAuthRequired {
			return shellintegration.ManualAuthenticatedCommand(shell, port, m.snapshot.TerminalBypass.Custom)
		}
		return shellintegration.ManualCommand(shell, port, false, m.snapshot.TerminalBypass.Custom)
	case "terminal.copyHTTP", "terminal.copySOCKS":
		if !m.snapshot.TerminalAuthRequired {
			scheme := "http"
			if id == "terminal.copySOCKS" {
				scheme = "socks5h"
			}
			return m.manualAddress(scheme, "")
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
func (p *portsState) reconcileNetworkFocus(doc wizardDocument, buttons []wizardButton) bool {
	if strings.HasPrefix(p.focus, "notification.close.") || p.kind != "manual" && p.kind != "system" && !(p.kind == "terminal" && p.step == "edit" && strings.HasPrefix(p.focus, "terminal.")) {
		return false
	}
	available := func(id string) bool {
		return slices.ContainsFunc(doc.targets, func(h layout.Region) bool { return h.ID == id }) ||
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

func (m *Model) manualCommandButtons() []wizardButton {
	if !shellintegration.ManualShell(m.snapshot.TerminalProxy.Shell) {
		return nil
	}
	buttons := []wizardButton{{"terminal.copyRestore", m.tr("network.manualConfig.restore")}}
	if m.manualPort() > 0 {
		buttons = append(buttons, wizardButton{"terminal.copyApply", m.tr("network.manualConfig.apply")})
	}
	return buttons
}

func (m *Model) manualAddressCopyID(protocol string) string {
	if m.snapshot.TerminalAuthRequired {
		return "terminal.copyCredential" + protocol
	}
	return "terminal.copy" + protocol
}

func (m *Model) manualCopyButtons() []wizardButton {
	var buttons []wizardButton
	commands := m.manualCommandButtons()
	if m.manualPort() > 0 {
		if len(commands) == 0 || m.snapshot.TerminalAuthRequired {
			buttons = append(buttons, wizardButton{m.manualAddressCopyID("HTTP"), m.tr("network.manualConfig.copyHTTP")})
		}
		if len(commands) == 0 {
			buttons = append(buttons, wizardButton{m.manualAddressCopyID("SOCKS"), m.tr("network.manualConfig.copySOCKS")})
		}
	}
	return append(buttons, commands...)
}

func (m *Model) manualTerminalDocument(width int) (wizardDocument, []wizardButton, string) {
	d := wizardDocument{locale: m.locale, width: width, plain: m.buttonPlain(), hover: m.hover}
	buttons := []wizardButton{{"ports.cancel", m.tr("profiles.close")}}
	if m.manualPort() > 0 {
		userinfo := ""
		if m.snapshot.TerminalAuthRequired {
			userinfo = m.tr("settings.proxyUserinfo")
		}
		for _, endpoint := range []struct{ scheme, protocol string }{{"http", "HTTP"}, {"socks5h", "SOCKS"}} {
			for _, line := range termtext.WrapProxyAddress(m.manualAddress(endpoint.scheme, userinfo), width) {
				d.lines = append(d.lines, theme.Render(line, theme.Foreground, modalBackground, false))
			}
			m.appendInlineCopy(&d, m.manualAddressCopyID(endpoint.protocol))
		}
	} else {
		d.line(m.tr(m.navigationOptions().manualStatusKey()))
	}
	if shellintegration.ManualShell(m.snapshot.TerminalProxy.Shell) {
		d.line(m.tr("network.manualConfig.instructions", m.snapshot.TerminalProxy.Shell))
	}
	m.manualViewControls(&d)
	d.control("terminal.settings", m.tr("network.terminalConfig.title"), m.ports.focus)
	buttons = append(buttons, m.manualCommandButtons()...)
	return d, buttons, ""
}
