package tui

import (
	"context"
	"net"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/localproxy"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func (o dashboardOptions) hasSystemNetworkSetting() bool {
	// A desktop may still need releasing after removal of the managed core.
	return o.Snapshot.Capabilities.SystemProxy.Supported && (o.Snapshot.Installed || o.Snapshot.SystemProxy.CanDisable)
}

func (o dashboardOptions) canOpenSystemSettings() bool {
	return o.Snapshot.Installed || o.hasSystemNetworkSetting()
}

func (o dashboardOptions) systemProxySwitch() components.Switch {
	control := o.networkSwitch()
	s := o.Snapshot.SystemProxy
	if !o.hasSystemNetworkSetting() || o.StateUnavailable {
		control.Disabled, control.Message = true, o.Locale.T("dashboard.status.unknown")
		return control
	}
	switch s.State {
	case "on":
		control.On = true
		control.OnLabel = o.Locale.T("dashboard.network.applied")
	case "off":
	case "unavailable", "unapplied", "conflict":
		// The face names the observation. Where a receipt can be released,
		// the only allowed intent is an explicit disable.
		control.On = s.CanDisable
		control.Message, control.Color = o.Locale.T("system.summary."+s.State), theme.Warning
	case "error":
		control.On = s.CanDisable
		control.Message = o.Locale.T("dashboard.status.unknown")
	default:
		control.Disabled, control.Message = true, o.Locale.T("dashboard.status.unknown")
		return control
	}
	control.Disabled = control.Disabled || !(control.On && s.CanDisable || !control.On && s.CanEnable)
	if strings.HasPrefix(o.PendingOperation, "system-proxy:") {
		control.Pending, control.Message = true, o.Locale.T("system.updating")
	}
	return control
}

func (o dashboardOptions) systemProxyDetailAction() string {
	on, ok := o.systemProxySwitch().Intent()
	switch {
	case !ok:
		return ""
	case on:
		return "system.enable"
	case o.Snapshot.SystemProxy.State == "conflict":
		return "system.release"
	default:
		return "system.disable"
	}
}

func (m *Model) systemProxyDocument(d *wizardDocument) []wizardButton {
	buttons := []wizardButton{{"ports.cancel", m.tr("profiles.close")}}
	o := m.navigationOptions()
	if !o.canOpenSystemSettings() || o.StateUnavailable {
		d.line(m.tr("dashboard.status.unavailable"))
		return buttons
	}
	if o.hasSystemNetworkSetting() {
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
	if action := o.systemProxyDetailAction(); action != "" {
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
	if o.systemProxyDetailAction() == "system.release" {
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
