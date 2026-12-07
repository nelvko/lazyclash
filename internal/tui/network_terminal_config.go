package tui

import (
	"net"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/localproxy"
	"github.com/nelvko/lazyclash/internal/shellintegration"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func pendingActivationCommand(status shellintegration.Status) string {
	if status.State == "pending" && status.Pending {
		return status.ActivationCommand
	}
	return ""
}

func (m *Model) openTerminalActivation() {
	if m.busy || m.quitting || !m.snapshotReady || pendingActivationCommand(m.snapshot.TerminalProxy) == "" {
		return
	}
	p := newPortsState()
	p.kind, p.open = "activation", true
	p.focus, p.returnFocus, p.reveal = "terminal.copyActivation", m.focus, true
	m.ports = p
}

func (m *Model) terminalActivationDocument(d *wizardDocument) []wizardButton {
	buttons := []wizardButton{{"ports.cancel", m.tr("profiles.close")}}
	command := pendingActivationCommand(m.snapshot.TerminalProxy)
	if command == "" {
		d.line(m.tr("terminal.activationInactive"))
		return buttons
	}
	m.activationCommand(d, command)
	d.space()
	d.line(m.tr("terminal.activation"))
	return buttons
}

func (m *Model) activationCommand(d *wizardDocument, command string) {
	// Preserve spaces inside quoted paths, including at a soft line break.
	for line := range strings.SplitSeq(ansi.Hardwrap(layout.Clean(command), d.width, true), "\n") {
		d.lines = append(d.lines, theme.Render(line, theme.Info, modalBackground, false))
	}
	m.appendInlineCopy(d, "terminal.copyActivation")
}

func (m *Model) appendInlineCopy(d *wizardDocument, id string) {
	label, ink := m.tr("access.copyAddress"), theme.Accent
	if m.busy {
		ink = theme.Disabled
	} else if m.ports.focus == id {
		label = lipgloss.NewStyle().Underline(true).Bold(true).Render(label)
		ink = theme.Focus
	}
	const gap = 2
	x := ansi.StringWidth(d.lines[len(d.lines)-1])
	if x+gap+ansi.StringWidth(label) > d.width {
		d.space()
		x = 0
	}
	y := len(d.lines) - 1
	face := ansi.Cut(strings.Repeat(" ", gap)+theme.Render(label, ink, modalBackground, false), 0, d.width-x)
	d.lines[y] += face
	if !m.busy {
		d.targets = append(d.targets, layout.Region{ID: id, X: x, Y: y, W: ansi.StringWidth(face), H: 1})
	}
}

func (p *portsState) terminalDraftChanged() bool {
	port, err := strconv.Atoi(strings.TrimSpace(p.mixed.Value()))
	return err != nil || port != p.current.MixedPort || p.terminalPreferencesChanged()
}

func (p *portsState) terminalPreferencesChanged() bool {
	return p.defaultOriginal != p.defaultEnabled || p.bypassChanged()
}

func (m *Model) terminalConfigFields(d *wizardDocument) {
	status := m.snapshot.TerminalProxy
	if status.Shell != "" {
		d.pair(m.tr("network.terminalConfig.shell"), status.Shell)
	}
	state := status.State
	if state == "" {
		state = "unsupported"
	}
	if state == "unsupported" {
		d.pair(m.tr("network.terminalConfig.state"), m.tr(m.navigationOptions().manualStatusKey()))
		m.manualViewControls(d)
		for _, button := range m.manualCopyButtons() {
			d.control(button.ID, button.Label, m.ports.focus)
		}
	} else {
		d.pair(m.tr("network.terminalConfig.state"), m.tr("terminal.state."+state))
	}
	if m.snapshot.TerminalAuthRequired && state != "unsupported" {
		if m.snapshot.RuntimeSettings.ProxyUserCount > 0 {
			d.line(m.tr("network.terminalConfig.authHelp"))
		} else {
			d.line(m.tr("network.terminalConfig.authUnavailable"))
		}
	}
	if (state == "conflict" || state == "error") && status.Detail != "" {
		d.line(layout.Clean(m.locale.Diagnostic(status.Detail, status.Diagnostic)))
	}
	if command := pendingActivationCommand(status); command != "" {
		m.activationCommand(d, command)
	}
	p := &m.ports
	address := m.tr("access.disabled")
	if port := p.current.LoopbackMixedPort(); port > 0 {
		address = net.JoinHostPort(localproxy.Host, strconv.Itoa(port))
	}
	d.pair(m.tr("ports.proxy_address"), address)
	d.field("ports.mixed", m.tr("network.terminalConfig.port"), &p.mixed, p.focus)
	if port, err := strconv.Atoi(strings.TrimSpace(p.mixed.Value())); err == nil && port > 0 && port <= 65535 && port != p.current.MixedPort {
		d.line(m.tr("ports.portChange", p.current.MixedPort, port))
	} else {
		d.line(m.tr("network.terminalConfig.shared"))
	}
	check := "[ ] "
	if p.defaultEnabled {
		check = "[x] "
	}
	d.space()
	d.control("terminal.default", check+m.tr("network.terminalConfig.default"), p.focus)
	d.line(m.tr("network.terminalConfig.defaultHelp"))
	d.space()
	m.bypassFields(d)
}
