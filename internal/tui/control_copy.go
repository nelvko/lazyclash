package tui

import tea "charm.land/bubbletea/v2"

type controlCopyMsg struct {
	id         uint64
	action     string
	generation string
	write      tea.Cmd // Only the clipboard command captures the value.
}

func (p *portsState) canCopyControl(action string) bool {
	if !p.open || p.kind != "control" || p.step != "edit" || p.access.inputs == nil {
		return false
	}
	switch action {
	case "ports.copyHTTPControl":
		return p.current.ControllerPort != 0 && p.field("ports.address").Value() == accessControllerAddress(p.current)
	case "ports.copyHTTPSControl":
		return p.access.sections["ports.tlsSection"] && p.current.HTTPSAddress != "" && p.field("ports.https").Value() == p.current.HTTPSAddress
	case "ports.copyControlSecret":
		return p.field("ports.secret").Value() == ""
	default:
		return false
	}
}

func (m *Model) requestControlCopy(action string) tea.Cmd {
	if !m.ports.canCopyControl(action) {
		return nil
	}
	m.ports.focus, m.ports.reveal, m.ports.err = action, true, ""
	m.ports.access.copiedControl = ""
	ctx := m.newJob("ports-copy")
	reply := controlCopyMsg{id: m.id, action: action, generation: m.snapshot.Generation}
	backend, saved := m.backend, m.ports.current
	return func() tea.Msg {
		var value string
		var err error
		if action == "ports.copyControlSecret" {
			value, err = backend.GetControllerSecret(ctx, saved)
		} else {
			value, err = backend.GetControllerAddress(ctx, saved, action == "ports.copyHTTPSControl")
		}
		if err == nil && value != "" && ctx.Err() == nil {
			reply.write = tea.SetClipboard(value)
		}
		return reply
	}
}

func (m *Model) acceptControlCopy(msg controlCopyMsg) tea.Cmd {
	if msg.id != m.id || m.job != "ports-copy" {
		return nil
	}
	cancelled := m.opCtx.Err() != nil
	m.abortLookup()
	m.ports.cancelling = false
	if m.quitting {
		return tea.Quit
	}
	if cancelled || !m.ports.canCopyControl(msg.action) {
		return nil
	}
	if msg.write == nil || !m.snapshot.Installed || msg.generation != m.snapshot.Generation {
		m.ports.err = m.tr("access.controlCopyFailed")
		return nil
	}
	m.ports.access.copiedControl = msg.action
	return msg.write
}
