package tui

import (
	"fmt"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func overviewCoreCard(o dashboardOptions, width int) cardBlock {
	tr := o.Locale.T
	s := o.Snapshot
	style := func(value, color string) string { return theme.Render(layout.Clean(value), color, theme.Panel, o.Dim) }
	control, compact := o.coreStatus()
	inner := overviewInnerWidth(width)
	var diagnostics []string
	transition := control.Pending
	if !o.StateUnavailable && !transition {
		failedResult := s.Service.Result != "" && s.Service.Result != "success"
		if failedResult {
			diagnostics = append(diagnostics, style(tr("dashboard.core.serviceResult", layout.Clean(s.Service.Result), s.Service.ExitCode), theme.Warning))
		}
		if s.ServiceError != "" {
			diagnostics = append(diagnostics, style(o.Locale.Diagnostic(s.ServiceError, s.ServiceDiagnostic), theme.Warning))
		}
		if failedResult || s.Service.State == "failed" || s.ServiceError != "" {
			diagnostics = append(diagnostics, style(tr("dashboard.core.doctorHint"), theme.Muted))
		}
	}
	if !s.Installed && !o.StateUnavailable {
		state, color := control.StatusFace()
		lines := append([]string{overviewHeading(o, "Mihomo"), style(state, color)}, diagnostics...)
		return overviewControlPanel(o, width, tr("dashboard.overview.service"), lines, []overviewControlButton{
			{id: "core.install", label: tr("dashboard.action.install"), enabled: !o.Busy},
		})
	}
	running := !o.StateUnavailable && s.Service.Active && s.ServiceError == ""
	if running && s.RunningVersion != "" && s.Version != "" && s.RunningVersion != s.Version {
		diagnostics = append(diagnostics, style(tr("dashboard.kernel.running", layout.Clean(s.RunningVersion)), theme.Warning),
			style(tr("dashboard.kernel.installed", layout.Clean(s.Version)), theme.Warning), style(tr("dashboard.core.restartVersion"), theme.Warning))
	}
	if !o.StateUnavailable && s.ServiceError == "" && (s.Service.Active || s.Service.PID != 0) && s.Desired.Known && !s.Desired.Running && !transition {
		diagnostics = append(diagnostics, style(tr("dashboard.core.stopRequested"), theme.Warning))
	}
	if s.Service.State == "inactive" && s.Desired.Known && s.Desired.Running && !transition {
		diagnostics = append(diagnostics, style(tr("dashboard.core.exitHint"), theme.Warning))
	}
	monitorUnavailable := s.APIError != ""
	if o.RuntimeReceived && o.Runtime.State == "ready" {
		if o.Runtime.RunningVersion != "" && (o.Runtime.Traffic != nil || o.Runtime.Memory != nil || o.Runtime.Connections != nil) {
			monitorUnavailable = false
		}
		monitorUnavailable = monitorUnavailable || o.Runtime.Error != "" || o.Runtime.TrafficError != "" || o.Runtime.MemoryError != "" || o.Runtime.ConnectionsError != ""
	}
	if running && monitorUnavailable {
		diagnostics = append(diagnostics, style(tr("dashboard.core.monitorUnavailable"), theme.Warning))
	} else if compact == "?" && !o.StateUnavailable {
		diagnostics = append(diagnostics, style(tr("dashboard.core.unknownHint"), theme.Muted))
	}
	if issue := corestatus.StopIssue(s, o.Locale); !o.StateUnavailable && issue != "" {
		diagnostics = append(diagnostics, style(issue, theme.Muted))
	}
	var content layout.Block
	o.switchControl("core.toggle", control).place(&content, 0, 0, inner)
	if elapsed, ok := o.coreUptime(); ok {
		clock := style(formatCoreUptime(elapsed), theme.Muted)
		right := inner - ansi.StringWidth(clock)
		if len(content.Lines) == 1 && right >= ansi.StringWidth(content.Lines[0])+2 {
			content.Lines[0] = layout.Pad(content.Lines[0], right) + clock
		} else {
			content.Append(overviewTextBlock([]string{clock}, inner))
		}
	}
	content.Append(overviewTextBlock(diagnostics, inner))
	if len(content.Lines) == 1 || len(diagnostics) > 0 {
		content.Blank()
	}
	footerY := len(content.Lines)
	identity := "Mihomo"
	switch s.Capabilities.Scope {
	case "user":
		identity += " · " + tr("settings.userService")
	case "system":
		identity += " · " + tr("settings.systemService")
	}
	if s.Capabilities.Backend == service.BuiltinBackend {
		identity = "Mihomo · " + corestatus.ManagerLabel(o.Locale, s.Capabilities)
	}
	content.Append(overviewTextBlock([]string{style(identity, theme.Muted)}, inner))

	return overviewPanel(o, width, coreManagementHeading(o, inner), content, nil, footerY)
}

func coreManagementHeading(o dashboardOptions, inner int) layout.Block {
	manage := dashboardButtonOptions("core.manage", o, false, theme.Panel)
	manage.Kind, manage.Disabled = components.ButtonText, !o.Snapshot.Installed || o.StateUnavailable || o.Busy
	id := "core.manage"
	if manage.Disabled {
		id = ""
	}
	face := components.Button(o.Locale.T("dashboard.core.manageAction"), manage)
	// End the link at its chevron at the right edge of the card.
	face = ansi.Cut(face, 0, ansi.StringWidth(face)-1)
	return overviewLabelSlot(o, inner, overviewHeading(o, o.Locale.T("dashboard.overview.service")), face, id, true)
}

func (o dashboardOptions) coreUptime() (time.Duration, bool) {
	if o.StateUnavailable || !o.Snapshot.Installed || o.Snapshot.ServiceError != "" || o.CoreAction != "" {
		return 0, false
	}
	return observedCoreUptime(o.Snapshot.Service, o.Now)
}

func observedCoreUptime(status service.Status, now time.Time) (time.Duration, bool) {
	if !status.Active || status.State != "active" || status.PID <= 0 || status.StartedAt.IsZero() {
		return 0, false
	}
	if now.IsZero() {
		now = time.Now()
	}
	elapsed := now.Sub(status.StartedAt)
	return elapsed, elapsed >= 0
}

func formatCoreUptime(elapsed time.Duration) string {
	seconds := int64(max(0, elapsed) / time.Second)
	return fmt.Sprintf("%02d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
}
