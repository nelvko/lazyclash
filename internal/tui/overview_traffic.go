package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/termtext"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func overviewTrafficCard(o dashboardOptions, width int) cardBlock {
	tr := o.Locale.T
	s := o.Runtime
	inner := overviewInnerWidth(width)
	ready := o.RuntimeReceived && s.State == "ready" && s.Error == ""
	showMetrics := ready || o.Snapshot.Installed && o.Snapshot.Service.Active && s.State != "stopped" && s.State != "uninstalled"
	plotHeight := 6
	if width < 76 || o.Height < 24 {
		plotHeight = 4
	}
	title := overviewHeading(o, tr("dashboard.overview.traffic"))
	_, coreState := o.coreStatus()
	stopped := coreState == "OFF"
	if stopped {
		title += theme.Render("  "+tr("dashboard.status.stopped"), theme.Muted, theme.Panel, o.Dim)
	}
	chart := overviewTrafficChart(o, inner, plotHeight)
	heading := overviewTrafficHeading(o, inner, title, strings.Contains(chart[plotHeight], trafficChartGapMark))
	if stopped {
		// Keep the plot and legend in place when the live readings disappear.
		lines := append([]string{""}, chart...)
		lines = append(lines, "", overviewTrafficLegend(o), "")
		return overviewPanel(o, width, heading, overviewTextBlock(lines, inner), nil)
	}

	var lines []string
	starting := !o.RuntimeReceived && showMetrics && o.Snapshot.ServiceError == "" && o.Snapshot.APIError == ""
	partial := (s.Traffic != nil || s.Connections != nil || s.Memory != nil) && (s.Traffic == nil || s.Connections == nil || s.Memory == nil)
	if !ready && !starting || ready && partial {
		status := runtimeStatus(s, o.RuntimeReceived, o.RuntimePending, o.Snapshot.Installed, o.Locale)
		lines = append(lines, theme.Render(status, theme.Muted, theme.Panel, o.Dim))
	}
	lines = append(lines, chart...)
	lines = append(lines, "")
	if showMetrics {
		lines = append(lines, overviewTrafficReadings(o, ready, inner)...)
	} else {
		lines = append(lines, overviewTrafficLegend(o))
	}
	if !showMetrics && (!o.Snapshot.Installed || s.State == "stopped" || s.State == "uninstalled") {
		lines = append(lines, theme.Render(tr("dashboard.traffic.startHint"), theme.Muted, theme.Panel, o.Dim))
	}
	for _, issue := range []struct {
		text  string
		cause error
	}{{s.Error, s.Diagnostic}, {s.ConnectionsError, s.ConnectionsDiagnostic}, {s.TrafficError, s.TrafficDiagnostic}, {s.MemoryError, s.MemoryDiagnostic}} {
		if issue.text != "" {
			lines = append(lines, theme.Render(layout.Clean(o.Locale.Diagnostic(issue.text, issue.cause)), theme.Error, theme.Panel, o.Dim))
			break
		}
	}
	return overviewPanel(o, width, heading, overviewTextBlock(lines, inner), nil)
}

func overviewTrafficHeading(o dashboardOptions, inner int, title string, hasGap bool) layout.Block {
	window := o.Locale.T("dashboard.overview.historyWindow")
	if hasGap {
		withKey := trafficChartGapMark + " " + o.Locale.T("dashboard.overview.trafficGap") + "   " + window
		if ansi.StringWidth(title)+2+ansi.StringWidth(withKey) <= inner {
			window = withKey
		}
	}
	stamp := theme.Render(window, theme.Muted, theme.Panel, o.Dim)
	if ansi.StringWidth(window) > inner {
		return overviewTextBlock([]string{title, stamp}, inner)
	}
	return overviewLabelSlot(o, inner, title, stamp, "", true)
}

func overviewTrafficLegend(o dashboardOptions) string {
	return theme.Render(o.Locale.T("dashboard.overview.upload"), theme.TrafficUploadColor, theme.Panel, o.Dim) + "   " +
		theme.Render(o.Locale.T("dashboard.overview.download"), theme.TrafficDownloadColor, theme.Panel, o.Dim)
}

func overviewTrafficReadings(o dashboardOptions, ready bool, width int) []string {
	tr := o.Locale.T
	s := o.Runtime
	up, down, connections, totalUp, totalDown, memory := "--", "--", "--", "--", "--", "--"
	if ready && s.Traffic != nil && s.TrafficError == "" {
		up, down = termtext.Rate(s.Traffic.Up), termtext.Rate(s.Traffic.Down)
		totalUp, totalDown = termtext.Bytes(s.Traffic.UpTotal), termtext.Bytes(s.Traffic.DownTotal)
	}
	if ready && s.Connections != nil && s.ConnectionsError == "" {
		connections = fmt.Sprint(len(s.Connections.Connections))
	}
	if ready && s.Memory != nil && s.MemoryError == "" {
		memory = termtext.Bytes(*s.Memory)
	}
	groups := []struct {
		label, value, color, detail, detailValue string
		reservedValueWidth                       int
	}{
		{tr("dashboard.overview.upload"), up, theme.TrafficUploadColor, tr("dashboard.overview.totalUpload"), totalUp, len("1024.0 KiB/s")},
		{tr("dashboard.overview.download"), down, theme.TrafficDownloadColor, tr("dashboard.overview.totalDownload"), totalDown, len("1024.0 KiB/s")},
		{tr("dashboard.field.connections"), connections, theme.Muted, tr("dashboard.field.coreMemory"), memory, len("1024.0 MiB")},
	}

	// Reserve space for typical rate and total units so a new sample does not
	// move a group to another row as its readout grows or shrinks.
	minWidth := 0
	for _, g := range groups {
		labelWidth := max(ansi.StringWidth(g.label), ansi.StringWidth(g.detail))
		valueWidth := max(g.reservedValueWidth, len(g.value), len(g.detailValue))
		minWidth = max(minWidth, labelWidth+2+valueWidth)
	}
	columns := min(len(groups), max(1, (width+2)/(minWidth+2)))
	cellWidth := (width - 2*(columns-1)) / columns
	pair := func(label, value string, labelWidth int) []string {
		if ansi.StringWidth(label)+2+ansi.StringWidth(value) <= cellWidth {
			return []string{layout.Pad(label, min(labelWidth, cellWidth-2-ansi.StringWidth(value))) + "  " + value}
		}
		return append(strings.Split(layout.Wrap(label, cellWidth), "\n"), strings.Split(layout.Wrap(value, cellWidth), "\n")...)
	}
	var rows []string
	for start := 0; start < len(groups); start += columns {
		var cells [][]string
		for _, g := range groups[start:min(start+columns, len(groups))] {
			current := theme.Render(lipgloss.NewStyle().Bold(true).Render(g.value), theme.Foreground, theme.Panel, o.Dim)
			labelWidth := max(ansi.StringWidth(g.label), ansi.StringWidth(g.detail))
			cell := pair(theme.Render(g.label, g.color, theme.Panel, o.Dim), current, labelWidth)
			if columns == len(groups) && o.Height >= 24 {
				cell = append(cell, "")
			}
			cell = append(cell, pair(theme.Render(g.detail, theme.Muted, theme.Panel, o.Dim), theme.Render(g.detailValue, theme.Muted, theme.Panel, o.Dim), labelWidth)...)
			cells = append(cells, cell)
		}
		if start > 0 {
			rows = append(rows, "")
			if o.Height >= 24 {
				rows = append(rows, "")
			}
		}
		rows = append(rows, overviewFieldRow(cells, cellWidth, theme.Render("  ", theme.Foreground, theme.Panel, o.Dim))...)
	}
	return rows
}
