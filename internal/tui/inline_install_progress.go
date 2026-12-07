package tui

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/progress"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const stalledTransfer = 10 * time.Second

type installFile struct {
	download.Progress
	sampling, lastData time.Time
	baseBytes          int64
	etaSeconds         float64
}

type installTransfers struct {
	files                       []installFile
	geoStarted, archiveComplete bool
	started, stopped            time.Time
	previous                    time.Duration
	retryable                   bool
	version, asset              string
}

func (s installTransfers) start(plan app.InstallPlan, now time.Time) installTransfers {
	next := installTransfers{started: now, version: plan.Release.Version, asset: plan.Release.Asset}
	if s.retryable && plan.Local == "" && next.version == s.version && next.asset == s.asset {
		next.previous = s.elapsed(now)
	}
	return next
}

func (s installTransfers) elapsed(now time.Time) time.Duration {
	if s.started.IsZero() {
		return s.previous
	}
	if !s.stopped.IsZero() {
		now = s.stopped
	}
	return s.previous + max(0, now.Sub(s.started))
}

func (m *Model) installElapsed(w wizardState, now time.Time, width int) string {
	seconds := int(w.transfers.elapsed(now) / time.Second)
	value := fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
	if seconds >= 3600 {
		value = fmt.Sprintf("%d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
	}
	label := m.tr("dashboard.setup.elapsed", value)
	if ansi.StringWidth(label) > width {
		return layout.Crop(value, width)
	}
	return label
}

func (f installFile) name() string {
	if f.Stage == "download" {
		return "Mihomo"
	}
	return f.Detail
}

func (s installTransfers) file(name string) installFile {
	for _, f := range s.files {
		if f.name() == name {
			return f
		}
	}
	return installFile{}
}

// GEO workers may report progress while the UI renders an earlier snapshot.
func (s installTransfers) observe(p download.Progress, now time.Time) installTransfers {
	switch p.Stage {
	case "geodata":
		s.geoStarted, s.archiveComplete = true, true
		if p.Detail == "" {
			return s
		}
	case "download":
	case "extract", "verify", "done":
		s.archiveComplete = true
		return s
	default:
		return s
	}
	next := installFile{Progress: p, sampling: now, lastData: now, baseBytes: p.Downloaded}
	s.files = slices.Clone(s.files)
	for i, old := range s.files {
		if old.name() != next.name() {
			continue
		}
		if p.Downloaded == old.Downloaded {
			next.sampling, next.lastData, next.baseBytes = old.sampling, old.lastData, old.baseBytes
			if next.BytesPerSecond == 0 {
				next.BytesPerSecond = old.BytesPerSecond
			}
		} else if old.Downloaded > 0 && p.Downloaded > old.Downloaded && now.Sub(old.lastData) < stalledTransfer {
			next.sampling, next.baseBytes = old.sampling, old.baseBytes
		}
		// Exclude any resumed prefix and time spent waiting for the first bytes.
		window := next.lastData.Sub(next.sampling)
		if window >= 3*time.Second && next.Downloaded > next.baseBytes {
			next.BytesPerSecond = float64(next.Downloaded-next.baseBytes) / window.Seconds()
			remaining := float64(next.Total-next.Downloaded) / next.BytesPerSecond
			// Once visible, keep updating the estimate through the end of this transfer.
			if next.FileStatus == "" && remaining > 0 && (remaining >= 30 || old.Total == next.Total && old.etaSeconds > 0) {
				next.etaSeconds = remaining
			}
		}
		s.files[i] = next
		return s
	}
	s.files = append(s.files, next)
	return s
}

type installTransferRow struct {
	name, state, size, rate, detail, eta string
	stateColor, detailColor, meterColor  string
	fraction                             float64
	ready                                bool
}

func (m *Model) installTransferRow(w wizardState, name string, now time.Time) installTransferRow {
	f := w.transfers.file(name)
	core := name == "Mihomo"
	local := core && (w.localMode || w.plan.Local != "")
	row := installTransferRow{name: layout.Clean(name), stateColor: theme.Muted, detailColor: theme.Muted, meterColor: theme.Info}
	if local {
		row.name = m.tr("dashboard.setup.verifyLocal")
	}
	total := f.Total
	if core && total == 0 && f.Stage == "" {
		total = w.plan.Release.Size
	}
	if total > 0 {
		row.fraction = min(1, float64(f.Downloaded)/float64(total))
	}
	if !local && (total > 0 || f.Downloaded > 0) {
		row.size = m.wizardByteSize(f.Downloaded)
		if total > 0 {
			totalSize := m.wizardByteSize(total)
			_, unit, _ := strings.Cut(totalSize, " ")
			if f.Downloaded == 0 && total >= 1024 {
				row.size = "0.0"
			} else {
				row.size = strings.TrimSuffix(row.size, " "+unit)
			}
			row.size += " / " + totalSize
		}
	}
	done := w.step == stepResult
	outcome := f.FileStatus
	if core && w.err == "" && (w.coreInstalled() || w.transfers.archiveComplete && !local) {
		outcome = download.FileComplete
	}
	if geo := w.result.GeoData; !core && done && geo != nil {
		final := geo.FileStatus(name)
		switch {
		case final != "":
			outcome = final
		case geo.Cancelled && (outcome == "" || outcome == download.FileStaged || outcome == download.FileComplete):
			outcome = download.FileCancelled
		case outcome == download.FileStaged || outcome == download.FileComplete:
			// Transfer finished, but publication did not confirm this asset.
			row.state = m.tr("dashboard.setup.transferNotReady")
			return row
		}
	}
	switch outcome {
	case download.FileStaged, download.FileComplete:
		row.fraction = 1
		if outcome == download.FileComplete {
			row.state, row.stateColor, row.ready = "✓", theme.Success, true
		} else {
			row.state = m.tr("dashboard.setup.transferStaged")
		}
		if row.size != "" {
			row.size = m.wizardByteSize(max(total, f.Downloaded))
		}
		return row
	case download.FileFailed, download.FileTimedOut:
		row.state, row.stateColor = m.tr("dashboard.setup.transferFailed"), theme.Error
		if f.FileStatus == download.FileTimedOut {
			row.detail, row.detailColor = m.tr("dashboard.setup.transferTimeout"), theme.Error
		}
		return row
	case download.FileSkipped:
		row.state = m.tr("dashboard.setup.transferSkipped")
		return row
	case download.FileCancelled:
		row.state, row.meterColor = m.tr("dashboard.setup.transferCancelled"), theme.Disabled
		return row
	}
	if done {
		if core && w.err != "" {
			row.state = m.tr("dashboard.setup.transferFailed")
			if w.failedStage == "download" && f.Downloaded > 0 {
				row.state = m.tr("dashboard.setup.interrupted")
			}
			row.stateColor = theme.Warning
		} else {
			row.state = m.tr("dashboard.setup.notStarted")
		}
		return row
	}
	row.state = m.tr("dashboard.setup.transferWaiting")
	if local {
		row.state = m.tr("wizard.step.installing")
		return row
	}
	if f.Stage == "" {
		return row
	}
	if total > 0 {
		row.state = fmt.Sprintf("%d%%", min(f.Downloaded, total)*100/total)
	} else if f.Downloaded > 0 {
		row.state = m.tr("dashboard.setup.receiving")
	}
	if f.Downloaded >= total && total > 0 {
		return row
	}
	idle := now.Sub(f.lastData)
	if idle >= stalledTransfer {
		row.detail = m.tr("dashboard.setup.idleSeconds", int(idle/time.Second))
		row.detailColor = theme.Warning
	} else if f.BytesPerSecond > 0 {
		row.rate = m.wizardByteSize(int64(f.BytesPerSecond)) + "/s"
		if remaining := f.etaSeconds; remaining > 0 {
			key, value := "dashboard.setup.etaSeconds", int(math.Ceil(remaining/10))*10
			if remaining >= 60 {
				key, value = "dashboard.setup.etaMinutes", int(math.Round(remaining/60))
			}
			row.eta = m.tr(key, value)
		}
	} else if idle >= 2*time.Second {
		row.detail = m.tr("dashboard.setup.waitingData")
	}
	return row
}

const (
	installFileIndent = "  "
	installColumnGap  = "  "
)

type installTransferGrid struct {
	nameWidth, stateWidth, sizeWidth, rateWidth int
	narrow, remote                              bool
	etaWidth                                    int
	bar                                         progress.Model
}

func newInstallTransferGrid(d *inlineInstallDocument, rows []installTransferRow, remote bool) installTransferGrid {
	// Size the grid for all phases, including the result. Live values change
	// cell contents, never the track width or the choice of stacked layout.
	g := installTransferGrid{
		nameWidth: 12, sizeWidth: len("1023.9 KiB / 1023.9 MiB"), rateWidth: len("1023.9 KiB/s"),
		stateWidth: max(6, ansi.StringWidth(d.model.tr("dashboard.setup.interrupted")),
			ansi.StringWidth(d.model.tr("dashboard.setup.notStarted"))),
		remote: remote,
	}
	for _, r := range rows {
		g.nameWidth = max(g.nameWidth, ansi.StringWidth(r.name))
	}
	contentWidth := d.width - len(installFileIndent)
	barWidth := contentWidth - g.nameWidth - g.stateWidth - g.sizeWidth - 3*len(installColumnGap)
	if remote {
		barWidth -= len(installColumnGap) + g.rateWidth
		etaWidth := ansi.StringWidth(d.model.tr("dashboard.setup.etaMinutes", 999))
		if barWidth-etaWidth-len(installColumnGap) >= 16 {
			g.etaWidth = etaWidth
			barWidth -= len(installColumnGap) + etaWidth
		}
	}
	g.narrow = d.width <= 62 || barWidth < 5
	if g.narrow {
		barWidth = contentWidth
	}
	fill, track := '▂', '▂'
	if d.model.lowColor() {
		fill, track = '━', '─'
	}
	g.bar = progress.New(progress.WithWidth(max(1, barWidth)), progress.WithoutPercentage(), progress.WithFillCharacters(fill, track))
	g.bar.EmptyColor = lipgloss.Color(theme.Divider)
	return g
}

func (d *inlineInstallDocument) transferRow(g installTransferGrid, r installTransferRow) {
	g.bar.FullColor = lipgloss.Color(r.meterColor)
	meter := g.bar.ViewAs(r.fraction)
	status := theme.Render(r.state, r.stateColor, theme.Panel, false)
	width := max(1, d.width-len(installFileIndent))
	detail := r.detail
	if g.narrow {
		if g.nameWidth+1+g.stateWidth > width {
			d.fileLine(r.name, width, theme.Foreground)
			d.fileLine(profileCardPair("", status, width), width, theme.Foreground)
		} else {
			d.fileLine(profileCardPair(r.name, status, width), width, theme.Foreground)
		}
		d.fileLine(meter, width, theme.Muted)
		if g.remote || r.size != "" {
			d.fileLine(r.size, width, theme.Muted)
		}
		if r.rate != "" {
			detail = r.rate
			if r.eta != "" {
				detail += " · " + r.eta
			}
		}
	} else {
		line := installFileIndent + layout.Pad(r.name, g.nameWidth) + installColumnGap + meter + installColumnGap +
			strings.Repeat(" ", g.stateWidth-ansi.StringWidth(status)) + status
		if r.rate != "" {
			line += installColumnGap + theme.Render(layout.Pad(r.size, g.sizeWidth), theme.Muted, theme.Panel, false) + installColumnGap
			if r.eta != "" && ansi.StringWidth(r.eta) <= g.etaWidth {
				line += theme.Render(layout.Pad(r.rate, g.rateWidth)+installColumnGap+r.eta, theme.Muted, theme.Panel, false)
			} else {
				line += theme.Render(r.rate, theme.Muted, theme.Panel, false)
				detail = r.eta
			}
		} else if r.size != "" {
			line += installColumnGap + theme.Render(r.size, theme.Muted, theme.Panel, false)
		}
		d.line(line, theme.Foreground)
	}
	if detail == "" {
		if g.remote {
			d.space()
		}
		return
	}
	if g.narrow {
		d.fileLine(detail, width, r.detailColor)
	} else {
		d.line(profileCardPair("", detail, d.width), r.detailColor)
	}
}

func (d *inlineInstallDocument) fileLine(value string, width int, color string) {
	d.line(installFileIndent+layout.Crop(value, width), color)
}
