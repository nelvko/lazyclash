package networkview

import (
	"strings"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/shellintegration"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type View struct {
	Snapshot               app.Snapshot
	Locale                 i18n.Localizer
	PendingOperation       string
	Busy, StateUnavailable bool
}

func (o View) HasDesktop() bool {
	// A desktop may still need releasing after removal of the managed core.
	return o.Snapshot.Capabilities.SystemProxy.Supported && (o.Snapshot.Installed || o.Snapshot.SystemProxy.CanDisable)
}

func (o View) CanOpenSettings() bool {
	return o.Snapshot.Installed || o.HasDesktop()
}

func (o View) DesktopSwitch() components.Switch {
	control := o.networkSwitch()
	s := o.Snapshot.SystemProxy
	if !o.HasDesktop() || o.StateUnavailable {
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

func (o View) DesktopAction() string {
	on, ok := o.DesktopSwitch().Intent()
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

func (o View) networkSwitch() components.Switch {
	return components.Switch{
		Variant: components.SwitchStatus, CenterStatus: true, Disabled: o.Busy,
		OnLabel: o.Locale.T("dashboard.network.on"), OffLabel: o.Locale.T("dashboard.network.off"),
	}
}

func (o View) TerminalSwitch() components.Switch {
	tr, s := o.Locale.T, o.Snapshot
	t := s.TerminalProxy
	control := o.networkSwitch()
	// The switch edits the saved request. Settings also shows when the shell applied it.
	control.On = t.Desired
	if o.StateUnavailable {
		control.Disabled, control.Message = true, tr("dashboard.status.unknown")
		return control
	}
	switch t.State {
	case "off", "disabling":
		control.On = false
	case "on", "enabling":
		control.On = true
	case "uninstalled", "incomplete":
		label := "dashboard.network.notSetUp"
		if t.State == "incomplete" {
			label = "dashboard.network.incomplete"
		}
		control.OffLabel = tr(label)
	case "pending", "waiting":
		control.Message, control.Color = "◌ "+tr("dashboard.network."+t.State), theme.Accent
	case "customized":
		control.Message = tr("dashboard.network.customized")
	case "conflict":
		control.Disabled, control.Message = true, tr("dashboard.network.conflict")
	case "error":
		control.Message = tr("dashboard.network.syncError")
		// A shell acknowledgment can fail after the saved request was read.
		// Without its revision even the direction to request is unknown.
		control.Disabled = control.Disabled || t.Revision == 0
	case "unsupported":
		control.Disabled, control.Message = true, tr("dashboard.network.unsupported")
	default:
		control.Disabled, control.Message = true, tr("dashboard.status.unknown")
	}
	control.Disabled = control.Disabled || !control.On && (!s.Installed || !s.Service.Active || s.ServiceError != "")
	if s.TerminalAuthRequired && s.RuntimeSettings.ProxyUserCount == 0 {
		switch t.State {
		case "waiting":
			control.Message = tr("network.terminalConfig.authRequired") // Still allows cancelling the wait.
		case "off", "uninstalled", "incomplete":
			control.Disabled, control.Message = true, tr("network.terminalConfig.authRequired")
		}
	}
	if o.PendingOperation == "terminal-proxy" {
		control.Pending, control.Message, control.Color = true, tr("terminal.updating"), theme.Accent
	}
	return control
}

func (o View) TUNSwitch() components.Switch {
	tr, s := o.Locale.T, o.Snapshot
	control := o.networkSwitch()
	// The switch edits the saved policy, including when Mihomo has yet to apply it.
	control.On = s.TUN
	switch {
	case o.StateUnavailable:
		control.Disabled, control.Message = true, tr("dashboard.status.unknown")
	case !s.Capabilities.TUN.Supported:
		control.Disabled, control.Message = true, tr("dashboard.network.unsupported")
	case !s.Installed:
		control.Disabled, control.Message = true, tr("dashboard.status.unavailable")
	case o.PendingOperation == "tun":
		control.Pending, control.Message = true, tr("tun.applying")
	case corestatus.ControlIssue(s, o.Locale) != "":
		control.Disabled, control.Message = true, tr("dashboard.status.unknown")
	case !s.Service.Active && (s.Service.State == "inactive" || s.Service.State == "failed"):
		control.OnLabel = tr("tun.onNextStart")
	case !s.Service.Active || s.TUNActual == nil || s.APIError != "":
		control.OnLabel, control.OffLabel, control.Color = tr("dashboard.status.unknown"), tr("dashboard.status.unknown"), theme.Muted
	case *s.TUNActual != s.TUN:
		control.OnLabel, control.OffLabel, control.Color = tr("tun.notApplied"), tr("tun.notApplied"), theme.Warning
	}
	return control
}

func (o View) HasAutomaticTerminal() bool {
	state := o.Snapshot.TerminalProxy.State
	return state != "" && state != "unsupported"
}

func (o View) CanConfigure() bool {
	return !o.Busy && !o.StateUnavailable && o.FirstDetail() != ""
}

func (o View) FirstDetail() string {
	switch {
	case o.Snapshot.Installed:
		return "network.terminalDetails"
	case o.HasDesktop():
		return "network.systemDetails"
	default:
		return ""
	}
}

func (o View) ManualStatusKey() string {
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

func ManualPort(s app.Snapshot) int {
	if !s.Service.Active || s.ServiceError != "" {
		return 0
	}
	return s.TerminalPort
}

func ActivationCommand(status shellintegration.Status) string {
	if status.State == "pending" && status.Pending {
		return status.ActivationCommand
	}
	return ""
}
