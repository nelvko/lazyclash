package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

const copyNotificationKey = "clipboard.copy"

func (n *notificationState) copyNotificationIndex() int {
	return slices.IndexFunc(n.items, func(item notificationItem) bool { return item.Key == copyNotificationKey })
}

func (m *Model) notifyCopyRequest(write tea.Cmd, template bool) tea.Cmd {
	message := m.tr("notification.copyRequested")
	if template {
		message = m.tr("access.copyTemplateRequested")
	}
	n := &m.notification
	n.nextOperation++
	n.publish(notificationItem{
		Operation: n.nextOperation, Key: copyNotificationKey, Page: m.page,
		Kind: "done", Message: message, remaining: notificationSuccessDuration,
	}, n.copyNotificationIndex())
	if m.ports.open {
		m.ports.copyAction = m.ports.focus
	}
	return write
}

type controlCopyMsg struct {
	id         uint64
	action     string
	generation string
	write      tea.Cmd
}

func (p *portsState) copyCredentialField(action string) string {
	if p.kind == "control" && action == "ports.copyControlSecret" {
		return "ports.secret"
	}
	if p.kind == "auth" {
		if control, i := p.access.auth.target(action); control == "copy" {
			return authRowID("password", i)
		}
	}
	return ""
}

func (p *portsState) canCopyAccessValue(action string) bool {
	if !p.open || p.step != "edit" {
		return false
	}
	if field := p.copyCredentialField(action); field != "" {
		return p.credentialCopyValue(field) != ""
	}
	if p.kind != "control" || p.access.inputs == nil || !p.current.ExternalControlEnabled() || !p.access.controlEnabled {
		return false
	}
	switch action {
	case "ports.copyHTTPControl":
		return p.field("ports.address").Value() == settingspage.ControllerAddress(p.current) && p.current.ControllerPort != 0
	case "ports.copyHTTPSControl":
		return p.access.sections["ports.tlsSection"] && p.current.HTTPSAddress != "" && p.field("ports.https").Value() == p.current.HTTPSAddress
	default:
		return false
	}
}

func (p *portsState) credentialCopyValue(field string) string {
	if input := p.field(field); input != nil {
		return input.Value()
	}
	if field == "ports.secret" {
		return p.access.savedSecret
	}
	return ""
}

func (m *Model) requestAccessCopy(action string) tea.Cmd {
	p := &m.ports
	if !p.canCopyAccessValue(action) || m.busy {
		return nil
	}
	p.focus, p.reveal, p.err = action, true, ""
	if field := p.copyCredentialField(action); field != "" {
		return m.notifyCopyRequest(tea.SetClipboard(p.credentialCopyValue(field)), false)
	}
	ctx := m.newJob("ports-copy")
	reply := controlCopyMsg{id: m.id, action: action, generation: m.snapshot.Generation}
	backend, saved := m.backend, p.current
	return func() tea.Msg {
		value, err := backend.GetControllerAddress(ctx, saved, action == "ports.copyHTTPSControl")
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
	p := &m.ports
	p.cancelling = false
	if m.quitting {
		return tea.Quit
	}
	if cancelled || !p.canCopyAccessValue(msg.action) {
		return nil
	}
	if msg.write == nil || !m.snapshot.Installed || msg.generation != m.snapshot.Generation {
		p.err = m.tr("access.controlCopyFailed")
		return nil
	}
	return m.notifyCopyRequest(msg.write, false)
}
