package tui

import (
	"context"
	"net"
	"strconv"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/localproxy"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func (m *Model) systemProxyDocument(d *wizardDocument) []wizardButton {
	buttons := []wizardButton{{"ports.cancel", m.tr("profiles.close")}}
	o := m.navigationOptions()
	if !o.networkView().CanOpenSettings() || o.StateUnavailable {
		d.line(m.tr("dashboard.status.unavailable"))
		return buttons
	}
	if o.networkView().HasDesktop() {
		m.systemProxyReadback(d)
	} else {
		d.line(m.tr("bypass.offline"))
	}
	d.space()
	m.bypassFields(d)
	if m.ports.bypassChanged() {
		_, err := m.ports.bypassValue()
		d.disabled = func(id string) bool { return id == "ports.save" && err != nil }
		return []wizardButton{{"ports.cancel", m.tr("ports.cancel")}, {"ports.save", m.tr("profile_settings.save")}}
	}
	if action := o.networkView().DesktopAction(); action != "" {
		buttons = append(buttons, wizardButton{action, m.tr(action)})
	}
	return buttons
}

func (m *Model) systemProxyReadback(d *wizardDocument) {
	o := m.navigationOptions()
	s := o.Snapshot.SystemProxy
	d.pair(m.tr("system.desktop"), layout.Clean(s.Desktop))
	state := m.tr("dashboard.status.unknown")
	switch s.State {
	case "on", "off", "unavailable", "unapplied", "conflict":
		state = m.tr("system.state." + s.State)
	}
	d.pair(m.tr("dashboard.field.systemProxy"), state)
	if s.Port > 0 {
		d.pair(m.tr("ports.proxy_address"), net.JoinHostPort(localproxy.Host, strconv.Itoa(s.Port)))
	}
	if s.Detail != "" {
		d.line(layout.Clean(m.locale.Detail(s.Detail)))
	} else if s.State == "off" && !s.CanEnable {
		d.line(m.tr("system.listenerRequired"))
	}
	if s.Desktop == "KDE Plasma" {
		d.line(m.tr("system.plasmaReload"))
	}
	if o.networkView().DesktopAction() == "system.release" {
		d.line(m.tr("system.keepExternal"))
	}
}

func (m *Model) systemProxyAction(enabled bool) tea.Cmd {
	backend, ok := m.backend.(interface {
		SetSystemProxy(context.Context, bool) error
	})
	if !ok {
		return nil
	}
	action := "disable"
	if enabled {
		action = "enable"
	}
	return m.begin(m.tr("system.updating"), m.tr("system.updated"), func(ctx context.Context) error {
		return backend.SetSystemProxy(ctx, enabled)
	}, notificationOperation{Key: "system-proxy:" + action, Context: m.tr("dashboard.field.systemProxy")})
}
