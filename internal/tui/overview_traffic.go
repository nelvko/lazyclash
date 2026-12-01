package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

func overviewTrafficCard(o dashboardOptions, width int) dashboardBlock {
	tr := o.Locale.T
	inner := overviewInnerWidth(width)
	control, state := o.coreStatus()
	title := overviewHeading(o, tr("dashboard.overview.traffic"))
	notice := func(value string) string { return themed(value, muted, panel, o.Dim) }
	if state != "ON" {
		message := control.Message
		switch {
		case state == "?" || o.Snapshot.ServiceError != "":
			message = tr("dashboard.core.unknownHint")
		case state == "OFF" || !o.Snapshot.Installed || o.Snapshot.Service.State == "failed":
			message = tr("dashboard.traffic.startHint")
		}
		return overviewPanel(o, width, overviewTrafficHeading(o, inner, title, false), overviewTextBlock([]string{notice(message)}, inner), nil)
	}
	lines, gap, idle := overviewTrafficSeries(o, inner)
	s := o.Runtime
	ready := o.RuntimeReceived && s.State == "ready" && s.Error == ""
	switch {
	case ready && s.TrafficError == "" && s.Traffic != nil && idle:
		lines = append(lines, notice(tr("dashboard.overview.trafficIdle")))
	case (!o.RuntimeReceived || ready && s.Traffic == nil) && s.TrafficError == "" && o.Snapshot.APIError == "" && !gap:
		lines = append(lines, notice(tr("dashboard.overview.trafficWaiting")))
	}
	var diagnostic string
	for _, issue := range []struct {
		message string
		cause   error
	}{{s.Error, s.Diagnostic}, {s.TrafficError, s.TrafficDiagnostic}, {s.ConnectionsError, s.ConnectionsDiagnostic}, {s.MemoryError, s.MemoryDiagnostic}} {
		if issue.message != "" {
			diagnostic = clean(o.Locale.Diagnostic(issue.message, issue.cause))
			break
		}
	}
	if diagnostic == "" && !o.RuntimeReceived && o.Snapshot.APIError != "" {
		diagnostic = clean(o.Locale.Diagnostic(o.Snapshot.APIError, o.Snapshot.APIDiagnostic))
	} else if diagnostic == "" && o.RuntimeReceived && !ready {
		diagnostic = runtimeStatus(s, o.RuntimeReceived, o.RuntimePending, o.Snapshot.Installed, o.Locale)
	}
	if diagnostic != "" {
		lines = append(lines, themed(diagnostic, warning, panel, o.Dim))
	}
	if o.RuntimeReceived {
		lines = append(lines, overviewTrafficReadings(o, ready, inner)...)
	}
	return overviewPanel(o, width, overviewTrafficHeading(o, inner, title, gap), overviewTextBlock(lines, inner), nil)
}

func overviewTrafficHeading(o dashboardOptions, inner int, title string, hasGap bool) dashboardBlock {
	window := o.Locale.T("dashboard.overview.historyWindow")
	if hasGap {
		withKey := trafficChartGapMark + " " + o.Locale.T("dashboard.overview.trafficGap") + "   " + window
		if ansi.StringWidth(title)+2+ansi.StringWidth(withKey) <= inner {
			window = withKey
		}
	}
	stamp := themed(window, muted, panel, o.Dim)
	if ansi.StringWidth(window) > inner {
		return overviewTextBlock([]string{title, stamp}, inner)
	}
	return overviewLabelSlot(o, inner, title, stamp, "", true)
}

// Keep a label with its value whenever it fits. On small screens each value,
// including its unit, stays together even when the label needs a separate row.
func overviewTrafficReadings(o dashboardOptions, ready bool, width int) []string {
	s := o.Runtime
	up, down, connections, memory := "--", "--", "--", "--"
	if ready && s.TrafficError == "" && s.Traffic != nil {
		up, down = formatBytes(s.Traffic.UpTotal), formatBytes(s.Traffic.DownTotal)
	}
	if ready && s.ConnectionsError == "" && s.Connections != nil {
		connections = fmt.Sprint(len(s.Connections.Connections))
	}
	if ready && s.MemoryError == "" && s.Memory != nil {
		memory = formatBytes(*s.Memory)
	}
	var rows []string
	row := ""
	for _, field := range []struct{ key, value string }{
		{"dashboard.overview.totalUpload", up}, {"dashboard.overview.totalDownload", down},
		{"dashboard.field.connections", connections}, {"dashboard.field.coreMemory", memory},
	} {
		label := o.Locale.T(field.key)
		item := label + " " + field.value
		if row != "" && ansi.StringWidth(row+"   "+item) > width {
			rows = append(rows, row)
			row = ""
		}
		switch {
		case ansi.StringWidth(item) > width:
			rows = append(rows, label, field.value)
		case row == "":
			row = item
		default:
			row += "   " + item
		}
	}
	if row != "" {
		rows = append(rows, row)
	}
	for i, row := range rows {
		rows[i] = themed(strings.TrimSpace(row), muted, panel, o.Dim)
	}
	return rows
}
