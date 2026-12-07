package corestatus

import (
	"fmt"
	"time"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// The badge and card use the same service observation. During an initial
// installation the operation also knows when the core has been committed.
func Switch(s app.Snapshot, locale i18n.Localizer, action string, busy, unavailable bool) (components.Switch, string) {
	tr := locale.T
	control := components.Switch{
		Variant: components.SwitchStatus, OnLabel: tr("dashboard.status.running"), OffLabel: tr("dashboard.status.stopped"),
		Disabled: true,
	}
	switch {
	case unavailable:
		control.Message, control.Color = "? "+tr("dashboard.status.unknown"), theme.Muted
		return control, "?"
	case action == "download-core":
		control.Pending, control.Message, control.Color = true, tr("dashboard.setup.downloading"), theme.Warning
		return control, "WAIT"
	case action == "install":
		control.Pending, control.Message, control.Color = true, tr("wizard.step.installing"), theme.Warning
		return control, "WAIT"
	case action == "finish-install":
		control.Message, control.Color = "○ "+tr("dashboard.status.stopped"), theme.Muted
		return control, "OFF"
	case !s.Installed:
		control.Message, control.Color = "− "+tr("dashboard.status.notInstalled"), theme.Muted
		return control, "N/A"
	}

	var transition string
	switch action {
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
		label, color := Summary(s, locale)
		control.Message, control.Color = "! "+label, color
		return control, "ERR"
	}

	control.Disabled = busy || StopIssue(s, locale) != ""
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
func Summary(s app.Snapshot, locale i18n.Localizer) (string, string) {
	tr := locale.T
	if s.Service.State == "unknown" && s.ServiceError != "" {
		return tr("dashboard.status.unknown"), theme.Error
	}
	if !s.Installed {
		return tr("dashboard.status.notInstalled"), theme.Muted
	}
	if s.ServiceError != "" {
		return tr("dashboard.status.unavailable"), theme.Error
	}
	if s.Service.Active {
		return tr("dashboard.status.running"), theme.Success
	}
	switch s.Service.State {
	case "activating":
		return tr("dashboard.status.starting"), theme.Warning
	case "deactivating":
		return tr("dashboard.status.stopping"), theme.Warning
	case "reloading":
		return tr("dashboard.status.reloading"), theme.Warning
	case "failed":
		return tr("dashboard.status.failed"), theme.Error
	case "unknown", "unsupported":
		return tr("dashboard.status.unavailable"), theme.Error
	}
	return tr("dashboard.status.stopped"), theme.Muted
}

func Uptime(status service.Status, now time.Time) (time.Duration, bool) {
	if !status.Active || status.State != "active" || status.PID <= 0 || status.StartedAt.IsZero() {
		return 0, false
	}
	if now.IsZero() {
		now = time.Now()
	}
	elapsed := now.Sub(status.StartedAt)
	return elapsed, elapsed >= 0
}

func FormatUptime(elapsed time.Duration) string {
	seconds := int64(max(0, elapsed) / time.Second)
	return fmt.Sprintf("%02d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
}
