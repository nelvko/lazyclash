package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/providers"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func (m *Model) canOpenProviders(kind providers.Kind) bool {
	return m.snapshotReady && m.snapshot.Installed && m.snapshot.Service.Active && m.snapshot.ServiceError == "" &&
		providers.AccessFor(m.backend, kind).Available()
}

func (m *Model) providerFrame() *providers.Frame {
	kind := m.providers.Kind()
	visible := m.providersOpen && m.page == string(kind) && !m.busy && !m.quitting && !m.sidebarOpen &&
		!m.ports.open && !m.wizard.open && !m.wizard.networkOpen && m.form == "" && !m.notification.panel.open && m.ctx.Err() == nil
	return &providers.Frame{
		Model: &m.providers, Context: m.ctx, Access: providers.AccessFor(m.backend, kind), Locale: m.locale,
		Source: providers.Source{Generation: m.snapshot.Generation, Profile: m.snapshot.Applied, Version: m.snapshot.RunningVersion, PID: m.snapshot.Service.PID},
		Focus:  m.focus, Hover: m.hover, Visible: visible, Disabled: m.busy || m.quitting, Plain: m.buttonPlain(),
	}
}

func (m *Model) openProviders(kind providers.Kind) tea.Cmd {
	if !m.canOpenProviders(kind) {
		return nil
	}
	m.providers.Open(kind)
	m.rules.Blur()
	m.rules.Stop()
	m.providersOpen = true
	m.sidebarOpen = false
	m.focus, m.hover = "providers.search", ""
	return m.providerFrame().Sync()
}

func (m *Model) closeProviders() {
	m.providers.Close()
	m.providersOpen = false
	m.focus, m.hover = string(m.providers.Kind())+".providers", ""
}

func (m *Model) applyProviderFrame(frame *providers.Frame, cmd tea.Cmd) tea.Cmd {
	m.focus, m.hover = frame.Focus, frame.Hover
	if frame.CloseRequested {
		m.closeProviders()
	}
	return cmd
}

func (m *Model) updateProviders(msg tea.Msg) tea.Cmd {
	frame := m.providerFrame()
	var refresh tea.Cmd
	// A closed panel discards row completions. A request can still have
	// changed the current core before returning an error or being canceled.
	if result, ok := msg.(providers.UpdateResult); ok && result.Source == frame.Source {
		switch result.Kind {
		case providers.Rules:
			m.rules.Stop()
		case providers.Proxies:
			refresh = m.refreshCoreStatus()
		}
	}
	return tea.Batch(refresh, m.applyProviderFrame(frame, frame.Update(msg)))
}

func (m *Model) providerSurface() components.Surface {
	w, h := m.width, m.modalHeight()
	if m.canFloatDocument() {
		w, h = min(96, w-12), min(34, h-4)
	}
	return m.newModalSurface(w, h)
}

func (m *Model) renderProviders(base string) (string, []layout.Region) {
	frame := m.providerFrame()
	view, hits := frame.Render(base, m.providerSurface)
	m.focus = frame.Focus
	return view, hits
}
