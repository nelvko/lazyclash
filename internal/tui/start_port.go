package tui

import (
	"context"
	"errors"
	"strconv"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// Consume an actionable start conflict in the originating view only. A failed
// readback or a newer service observation must not offer to change a live port.
func (m *Model) handleStartPortResult(v resultMsg, cancelled bool) bool {
	op := &m.notification.operation
	if op.Key != "service.start" {
		return false
	}
	if m.ports.open && m.ports.startConflict != nil && m.ports.step == "starting" {
		m.closePorts()
		op.Dialog = false
	}
	var conflict *app.StartPortConflict
	if cancelled || m.quitting || !errors.As(v.err, &conflict) || !v.hasSnapshot || !m.canChooseStartPort() ||
		op.Page != m.page || m.feedbackDialogOpen() || m.menu.IsOpen() || m.notification.panel.open {
		return false
	}
	p := newPortsState()
	p.open, p.kind, p.step = true, "startPort", "choose"
	p.startConflict, p.returnFocus = conflict, m.focus
	p.focus = "ports.cancel"
	p.current = m.snapshot.RuntimeSettings
	m.ports = p
	if w := m.completedInstall; w != nil && w.startRequest == v.id {
		w.startRequest, w.startError = 0, ""
	}
	// The dialog now owns this decision. A working toast from the preceding
	// Start attempt must not outlive it.
	if i := m.notification.itemIndex(op.ID, op.Key); i >= 0 && m.notification.items[i].Kind == "working" {
		m.dismissNotificationID(m.notification.items[i].ID)
	}
	m.message, m.failure = "", ""
	return true
}

func (m *Model) canChooseStartPort() bool {
	control, _ := corestatus.Switch(m.snapshot, m.locale, "", false, false)
	return m.snapshotReady && !m.snapshotStale && control.Enabled() && !control.On
}

func (m *Model) reconcileStartPort() {
	if m.ports.open && m.ports.startConflict != nil && !m.busy && !m.canChooseStartPort() {
		m.closePorts()
	}
}

func (m *Model) startPortLabel() string {
	if m.ports.step == "edit" {
		return m.tr("ports.startConflict.save")
	}
	return m.tr("ports.startConflict.use")
}

func (m *Model) startPortDocument(d *wizardDocument) []wizardButton {
	p := &m.ports
	buttons := []wizardButton{{"ports.cancel", m.tr("ports.cancel")}}
	switch p.step {
	case "starting":
		d.line(m.spinner.View() + " " + m.message)
	case "edit":
		d.field("ports.mixed", m.tr("network.terminalConfig.port"), &p.mixed, p.focus)
		buttons = []wizardButton{{"ports.back", m.tr("ports.back")}, {"ports.start", m.startPortLabel()}}
	case "choose":
		d.line(theme.Render(m.localizeError(p.startConflict.Err), theme.Warning, modalBackground, false))
		d.space()
		buttons = append(buttons, wizardButton{"ports.manual", m.tr("ports.startConflict.manual")})
		if port := p.startConflict.SuggestedPort; port != 0 {
			d.pair(m.tr("ports.startConflict.suggested"), strconv.Itoa(port))
			d.line(m.tr("ports.startConflict.persist"))
			buttons = append(buttons, wizardButton{"ports.start", m.startPortLabel()})
		} else {
			d.line(m.tr("ports.startConflict.noCandidate"))
		}
	}
	return buttons
}

func (m *Model) startPortAction(id string) tea.Cmd {
	p := &m.ports
	if p.startConflict == nil || m.busy || m.quitting {
		return nil
	}
	switch id {
	case "ports.cancel":
		m.closePorts()
	case "ports.back":
		if p.step == "edit" {
			p.step, p.focus, p.err = "choose", "ports.manual", ""
			p.viewport.GotoTop()
		}
	case "ports.manual":
		if p.step == "choose" {
			p.step, p.focus, p.err, p.reveal = "edit", "ports.mixed", "", true
			if p.mixed.Value() == "" && p.startConflict.SuggestedPort != 0 {
				p.mixed.SetValue(strconv.Itoa(p.startConflict.SuggestedPort))
			}
			p.mixed.Err = nil
			return p.mixed.Focus()
		}
	case "ports.mixed":
		if p.step == "edit" {
			p.focus, p.reveal = id, true
			return textinput.Blink
		}
	case "ports.start":
		conflict := p.startConflict
		port := conflict.SuggestedPort
		if p.step == "edit" {
			settings, valid := m.terminalPortProposal()
			if !valid {
				return nil
			}
			port = settings.MixedPort
		} else if p.step != "choose" || port == 0 {
			return nil
		}
		backend := m.backend
		p.step, p.focus, p.err = "starting", "ports.cancel", ""
		cmd := m.begin(m.tr("model.service_start"), m.tr("model.service_start_done"), func(ctx context.Context) error {
			return backend.StartWithPort(ctx, conflict, port)
		}, notificationOperation{Key: "service.start", Context: m.tr("notification.service.start")})
		if m.completedInstall != nil {
			m.completedInstall.startRequest = m.id
			m.notification.operation.Inline = true
		}
		return cmd
	}
	return nil
}
