package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// The sidebar owns the global core state. Compact layouts keep it in the title
// without taking space from page actions, shedding the repeated logo first.
func dashboardTitle(o dashboardOptions, title, page string, width int) string {
	if width <= 0 {
		return ""
	}
	if dashboardGeometry(o).sidebar || o.Header.coreStatusInBody {
		return layout.Crop(title, width)
	}
	full, compact, color := headerCoreState(o)
	badge := full
	if o.Width < 40 || ansi.StringWidth(page)+1+ansi.StringWidth(full) > width {
		badge = compact
	}
	if ansi.StringWidth(badge) > width {
		return theme.Render("?", color, theme.Background, o.Dim)
	}
	room := width - ansi.StringWidth(badge) - 1
	if title == "" || room <= 0 {
		return theme.Render(badge, color, theme.Background, o.Dim)
	}
	if ansi.StringWidth(title) > room {
		title = page
	}
	return layout.Crop(title, room) + theme.Render(" "+badge, color, theme.Background, o.Dim)
}

func headerCoreState(o dashboardOptions) (full, compact, color string) {
	control, compact := o.coreStatus()
	full, color = control.StatusFace()
	if !o.PlainButtons {
		compact, _, _ = strings.Cut(full, " ")
	}
	return full, compact, color
}

// The badge and card use the same service observation. During an initial
// installation the operation also knows when the core has been committed.
func (o dashboardOptions) coreStatus() (components.Switch, string) {
	s, tr := o.Snapshot, o.Locale.T
	control := components.Switch{
		Variant: components.SwitchStatus, OnLabel: tr("dashboard.status.running"), OffLabel: tr("dashboard.status.stopped"),
		Disabled: true,
	}
	switch {
	case o.StateUnavailable:
		control.Message, control.Color = "? "+tr("dashboard.status.unknown"), theme.Muted
		return control, "?"
	case o.CoreAction == "download-core":
		control.Pending, control.Message, control.Color = true, tr("dashboard.setup.downloading"), theme.Warning
		return control, "WAIT"
	case o.CoreAction == "install":
		control.Pending, control.Message, control.Color = true, tr("wizard.step.installing"), theme.Warning
		return control, "WAIT"
	case o.CoreAction == "finish-install":
		control.Message, control.Color = "○ "+tr("dashboard.status.stopped"), theme.Muted
		return control, "OFF"
	case !s.Installed:
		control.Message, control.Color = "− "+tr("dashboard.status.notInstalled"), theme.Muted
		return control, "N/A"
	}

	var transition string
	switch o.CoreAction {
	case "start":
		transition = "starting"
	case "stop":
		transition = "stopping"
	case "restart":
		transition = "restarting"
	}
	if transition == "" && s.ServiceError == "" {
		switch s.Service.State {
		case "activating":
			transition = "starting"
		case "deactivating":
			transition = "stopping"
		case "reloading":
			transition = "reloading"
		}
	}
	if transition != "" {
		control.Pending, control.Message, control.Color = true, tr("dashboard.status."+transition), theme.Warning
		return control, "WAIT"
	}
	if s.ServiceError != "" {
		label, color := coreSummary(s, o.Locale)
		control.Message, control.Color = "! "+label, color
		return control, "ERR"
	}

	control.Disabled = o.Busy || corestatus.StopIssue(s, o.Locale) != ""
	switch {
	case s.Service.State == "failed":
		control.Disabled = control.Disabled || s.Service.Active
		control.Message, control.Color = "! "+tr("dashboard.status.failed"), theme.Error
		return control, "ERR"
	case s.Service.State == "active" && s.Service.Active:
		control.On, control.Color = true, theme.Success
		return control, "ON"
	case s.Service.State == "inactive" && !s.Service.Active:
		control.Color = theme.Muted
		return control, "OFF"
	case s.Service.State == "unsupported":
		control.Disabled, control.Message, control.Color = true, "! "+tr("dashboard.status.unavailable"), theme.Error
		return control, "N/A"
	default:
		control.Disabled, control.Message, control.Color = true, "? "+tr("dashboard.status.unknown"), theme.Muted
		return control, "?"
	}
}
