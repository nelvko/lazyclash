package tui

import (
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
)

const trafficChartGapMark = "┄"

type trafficBin struct {
	up, down   int64
	valid, gap bool
}

// Bucket by elapsed time and keep each direction's peak. On wider terminals,
// hold the last rate only between adjacent observations from a continuous stream.
func trafficBins(history []trafficPoint, now time.Time, columns int) []trafficBin {
	bins := make([]trafficBin, columns)
	if columns == 0 {
		return bins
	}
	start := now.Add(-trafficHistoryWindow)
	var previous trafficPoint
	last := -1
	for _, point := range history {
		if point.At.IsZero() || point.At.Before(start) || point.At.After(now) || !point.At.After(previous.At) {
			continue
		}
		x := int(math.Round(float64(point.At.Sub(start)) / float64(trafficHistoryWindow) * float64(columns-1)))
		point.Valid = point.Valid && point.Up >= 0 && point.Down >= 0
		if last >= 0 {
			continuous := previous.Valid && point.Valid && point.At.Sub(previous.At) <= trafficHistoryMaxGap
			for i := last + 1; i < x; i++ {
				bins[i] = trafficBin{up: previous.Up, down: previous.Down, valid: continuous, gap: !continuous}
			}
		}
		bin := &bins[x]
		if point.Valid {
			bin.up, bin.down, bin.valid, bin.gap = max(bin.up, point.Up), max(bin.down, point.Down), true, false
		} else if !bin.valid {
			bin.gap = true
		}
		previous, last = point, x
	}
	if last >= 0 && (!previous.Valid || now.Sub(previous.At) > trafficHistoryMaxGap) {
		for i := last + 1; i < columns; i++ {
			bins[i].gap = true
		}
	}
	return bins
}

func trafficSparkline(bins []trafficBin, scale trafficChartScale, upload bool) string {
	var line strings.Builder
	for _, bin := range bins {
		value := bin.down
		if upload {
			value = bin.up
		}
		switch {
		case bin.gap:
			line.WriteString(trafficChartGapMark)
		case !bin.valid:
			line.WriteByte(' ')
		case value == 0:
			line.WriteRune('─')
		default:
			level := min(8, max(1, int(math.Ceil(8*float64(value)/scale.maximum))))
			line.WriteRune('▁' + rune(level-1))
		}
	}
	return line.String()
}

func overviewTrafficSeries(o dashboardOptions, width int) (lines []string, hasGap, idle bool) {
	now := o.TrafficNow
	if now.IsZero() {
		now = o.Now
	}
	if now.IsZero() && len(o.TrafficHistory) > 0 {
		now = o.TrafficHistory[len(o.TrafficHistory)-1].At
	}
	up, down, sampled := trafficWindowPeaks(o.TrafficHistory, now)
	upload, download := o.UploadScale, o.DownloadScale
	if upload.maximum <= 0 {
		upload = makeTrafficChartScale(up)
	}
	if download.maximum <= 0 {
		download = makeTrafficChartScale(down)
	}
	labels := []string{o.Locale.T("dashboard.overview.upload"), o.Locale.T("dashboard.overview.download")}
	if sidebarGeometry(o, false).footerHeight < 3 {
		upRate, downRate := sidebarRates(o)
		labels[0] += " " + upRate
		labels[1] += " " + downRate
	}
	scales := []trafficChartScale{upload, download}
	scaleWidth := max(12, 2+max(ansi.StringWidth(upload.top), ansi.StringWidth(download.top)))
	labelWidth := max(ansi.StringWidth(labels[0]), ansi.StringWidth(labels[1]))
	plotWidth := width - labelWidth - scaleWidth - 2
	left, right := o.Locale.T("dashboard.overview.trafficWindowStart"), o.Locale.T("dashboard.overview.trafficNow")
	axisWidth := ansi.StringWidth(left) + 1 + ansi.StringWidth(right)
	stack := plotWidth < max(8, axisWidth)
	if stack {
		plotWidth = width
	}
	bins := trafficBins(o.TrafficHistory, now, plotWidth)
	for _, bin := range bins {
		hasGap = hasGap || bin.gap
	}
	for i, label := range labels {
		color := trafficUploadColor
		if i == 1 {
			color = trafficDownloadColor
		}
		label = themed(label, color, panel, o.Dim)
		scale := "—"
		if sampled {
			scale = "0–" + scales[i].top
		}
		scale = themed(scale, muted, panel, o.Dim)
		bars := themed(trafficSparkline(bins, scales[i], i == 0), color, panel, o.Dim)
		if stack {
			lines = append(lines, overviewLabelSlot(o, width, label, scale, "", true).lines...)
			lines = append(lines, bars)
		} else {
			lines = append(lines, cellPad(label, labelWidth)+" "+bars+" "+strings.Repeat(" ", scaleWidth-ansi.StringWidth(scale))+scale)
		}
	}
	if axisWidth <= plotWidth {
		axis := cellPad(left, plotWidth-ansi.StringWidth(right)) + right
		if !stack {
			axis = strings.Repeat(" ", labelWidth+1) + axis
		}
		lines = append(lines, themed(axis, muted, panel, o.Dim))
	}
	idle = sampled && up == 0 && down == 0 && !hasGap
	return
}
