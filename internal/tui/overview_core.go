package tui

import (
	"fmt"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/service"
)

func overviewCoreCard(o dashboardOptions, width int) dashboardBlock {
	tr := o.Locale.T
	s := o.Snapshot
	style := func(value, color string) string { return themed(clean(value), color, panel, o.Dim) }
	control, compact := o.coreStatus()
	inner := overviewInnerWidth(width)
	var diagnostics []string
	transition := control.Pending
	if !o.StateUnavailable && !transition {
		failedResult := s.Service.Result != "" && s.Service.Result != "success"
		if failedResult {
			diagnostics = append(diagnostics, style(tr("dashboard.core.serviceResult", clean(s.Service.Result), s.Service.ExitCode), warning))
		}
		if s.ServiceError != "" {
			diagnostics = append(diagnostics, style(o.Locale.Diagnostic(s.ServiceError, s.ServiceDiagnostic), warning))
		}
		if failedResult || s.Service.State == "failed" || s.ServiceError != "" {
			diagnostics = append(diagnostics, style(tr("dashboard.core.doctorHint"), muted))
		}
	}
	if !s.Installed && !o.StateUnavailable {
		state, color := control.statusFace()
		lines := append([]string{overviewHeading(o, "Mihomo"), style(state, color)}, diagnostics...)
		return overviewControlPanel(o, width, tr("dashboard.overview.service"), lines, []overviewControlButton{
			{id: "core.install", label: tr("dashboard.action.install"), enabled: !o.Busy},
		})
	}
	running := !o.StateUnavailable && s.Service.Active && s.ServiceError == ""
	if running && s.RunningVersion != "" && s.Version != "" && s.RunningVersion != s.Version {
		diagnostics = append(diagnostics, style(tr("dashboard.kernel.running", clean(s.RunningVersion)), warning),
			style(tr("dashboard.kernel.installed", clean(s.Version)), warning), style(tr("dashboard.core.restartVersion"), warning))
	}
	if !o.StateUnavailable && s.ServiceError == "" && (s.Service.Active || s.Service.PID != 0) && s.Desired.Known && !s.Desired.Running && !transition {
		diagnostics = append(diagnostics, style(tr("dashboard.core.stopRequested"), warning))
	}
	if s.Service.State == "inactive" && s.Desired.Known && s.Desired.Running && !transition {
		diagnostics = append(diagnostics, style(tr("dashboard.core.exitHint"), warning))
	}
	monitorUnavailable := s.APIError != ""
	if o.RuntimeReceived && o.Runtime.State == "ready" {
		if o.Runtime.RunningVersion != "" && (o.Runtime.Traffic != nil || o.Runtime.Memory != nil || o.Runtime.Connections != nil) {
			monitorUnavailable = false
		}
		monitorUnavailable = monitorUnavailable || o.Runtime.Error != "" || o.Runtime.TrafficError != "" || o.Runtime.MemoryError != "" || o.Runtime.ConnectionsError != ""
	}
	if running && monitorUnavailable {
		diagnostics = append(diagnostics, style(tr("dashboard.core.monitorUnavailable"), warning))
	} else if compact == "?" && !o.StateUnavailable {
		diagnostics = append(diagnostics, style(tr("dashboard.core.unknownHint"), muted))
	}
	if issue := runtimeStopIssue(s, o.Locale); !o.StateUnavailable && issue != "" {
		diagnostics = append(diagnostics, style(issue, muted))
	}
	var content dashboardBlock
	o.switchControl("core.toggle", control).place(&content, 0, 0, inner)
	if elapsed, ok := o.coreUptime(); ok {
		clock := style(formatCoreUptime(elapsed), muted)
		right := inner - ansi.StringWidth(clock)
		if len(content.lines) == 1 && right >= ansi.StringWidth(content.lines[0])+2 {
			content.lines[0] = cellPad(content.lines[0], right) + clock
		} else {
			content.append(overviewTextBlock([]string{clock}, inner))
		}
	}
	content.append(overviewTextBlock(diagnostics, inner))
	if len(content.lines) == 1 || len(diagnostics) > 0 {
		content.blank()
	}
	content.footerY = len(content.lines)
	identity := "Mihomo"
	switch s.Capabilities.Scope {
	case "user":
		identity += " · " + tr("settings.userService")
	case "system":
		identity += " · " + tr("settings.systemService")
	}
	if s.Capabilities.Backend == service.BuiltinBackend {
		identity = "Mihomo · " + managerLabel(o.Locale, s.Capabilities)
	}
	content.append(overviewTextBlock([]string{style(identity, muted)}, inner))

	return overviewPanel(o, width, coreManagementHeading(o, inner), content, nil)
}

func coreManagementHeading(o dashboardOptions, inner int) dashboardBlock {
	manage := dashboardButtonOptions("core.manage", o, false, panel)
	manage.Kind, manage.Disabled = buttonText, !o.Snapshot.Installed || o.StateUnavailable || o.Busy
	id := "core.manage"
	if manage.Disabled {
		id = ""
	}
	face := renderButton(o.Locale.T("dashboard.core.manageAction"), manage)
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
