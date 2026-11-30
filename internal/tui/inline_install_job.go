package tui

import (
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/app"
)

func (m *Model) startingInstalledCore() bool {
	return m.busy && m.completedInstall != nil && m.completedInstall.startRequest == m.id
}

func (m *Model) dismissInstallResult() {
	m.completedInstall = nil
	if m.page == "overview" && !m.feedbackDialogOpen() {
		m.scroll = 0
		if strings.HasPrefix(m.focus, "setup.") {
			m.returnToNavigation()
		}
	}
}

func (m *Model) finishInstallStart(v resultMsg) {
	w := m.completedInstall
	if w == nil || w.startRequest == 0 || w.startRequest != v.id {
		return
	}
	w.startRequest = 0
	if v.hasSnapshot {
		w.refreshError = ""
	}
	if v.err != nil {
		w.startError = m.localizeError(v.err)
		return
	}
	s := m.snapshot
	if v.actionSucceeded && v.hasSnapshot && s.Installed && s.ServiceError == "" && s.Service.Active && s.Service.State == "active" {
		m.dismissInstallResult()
		return
	}
	w.startError = m.tr("dashboard.setup.startUnconfirmed")
	if v.hasSnapshot && s.ServiceError != "" {
		w.startError = m.locale.Diagnostic(s.ServiceError, s.ServiceDiagnostic)
	}
	m.message, m.notification.warning = w.startError, true
}

func (m *Model) returnToInstallForm() {
	w := &m.wizard
	w.step, w.focus = stepVersion, "install"
	w.err, w.failedKind, w.failedStage = "", "", ""
	w.cancelling, w.installRequested = false, false
	m.message, m.failure = "", ""
	m.focus, m.scroll = "setup.install", 0
	if !m.inlineInstallVisible() {
		m.returnToNavigation()
	}
}

func (w wizardState) downloadingCore() bool {
	return w.progress.Stage == "download" && !w.localMode && w.plan.Local == ""
}

func (w wizardState) coreInstalled() bool {
	// Online installation starts GeoData after committing the core. A local
	// install reports done here, while an online archive also reports done
	// before the executable has been deployed.
	switch w.step {
	case stepInstalling:
		return w.transfers.geoStarted || w.plan.Local != "" && w.progress.Stage == "done"
	case stepResult:
		return w.err == ""
	}
	return false
}

func (m *Model) inlineInstallPhase(w wizardState) string {
	if w.cancelling {
		return m.tr("wizard.cancelling_progress")
	}
	switch w.progress.Stage {
	case "query":
		return m.tr("header.connecting")
	case "download":
		if w.downloadingCore() {
			return m.tr("dashboard.setup.downloading")
		}
		return m.tr("dashboard.setup.copyingCore")
	case "extract", "verify":
		return m.stageLabel(w.progress.Stage)
	}
	return m.tr("wizard.step.installing")
}

func (d *inlineInstallDocument) installHeader(w wizardState, o dashboardOptions, title, surface string) {
	m := d.model
	status, _, _ := headerCoreState(o)
	switch {
	case w.coreInstalled():
		status = m.tr("dashboard.sidebar.installed")
	case w.step == stepInstalling:
		status = m.inlineInstallPhase(w)
		if !w.cancelling {
			status = themed("·", warning, surface, false) + " " + status
		}
	case w.step == stepResult:
		status = themed("×", errorColor, surface, false) + " " + m.tr("wizard.incomplete")
	}
	d.heading(lipgloss.NewStyle().Bold(true).Render(title)+"  "+themed(status, muted, surface, false), surface, w, o.Now)
}

func (d *inlineInstallDocument) heading(left, surface string, w wizardState, now time.Time) {
	left = themed(left, text, surface, false)
	if w.step != stepInstalling && w.step != stepResult {
		d.lines = append(d.lines, strings.Split(wrapText(left, d.width), "\n")...)
		return
	}
	clock := d.model.installElapsed(w, now, d.width)
	x := d.width - ansi.StringWidth(clock)
	if ansi.StringWidth(left)+2 > x {
		d.lines = append(d.lines, strings.Split(wrapText(left, d.width), "\n")...)
		left = ""
	}
	d.clock = inlineInstallClock{x: x, y: len(d.lines), label: clock}
	d.lines = append(d.lines, profileCardPair(left, themed(clock, muted, surface, false), d.width))
}

func (m *Model) installCancelLabel(w wizardState) string {
	if w.transfers.geoStarted {
		return m.tr("dashboard.setup.cancelGeo")
	}
	return m.tr("dashboard.setup.cancelInstall")
}

// A single grid keeps columns aligned across the core and GeoData groups.
func (d *inlineInstallDocument) transferRows(w wizardState, now time.Time) (missingGeo bool) {
	names := []string{"Mihomo"}
	if (w.plan.Operation == "install" || w.transfers.geoStarted || w.result.GeoData != nil) && w.plan.Local == "" && !w.localMode {
		names = append(names, app.DefaultGeoFiles()...)
	}
	for _, file := range w.transfers.files {
		if !slices.Contains(names, file.name()) {
			names = append(names, file.name())
		}
	}

	rows := make([]installTransferRow, len(names))
	ready := 0
	for i, name := range names {
		rows[i] = d.model.installTransferRow(w, name, now)
		if i > 0 && rows[i].ready {
			ready++
		}
	}
	grid := newInstallTransferGrid(d, rows, w.step == stepInstalling && !w.localMode && w.plan.Local == "")
	d.transferRow(grid, rows[0])
	files := rows[1:]
	if len(files) == 0 {
		return false
	}

	d.space()
	title := lipgloss.NewStyle().Bold(true).Render("GeoData")
	summary := d.model.tr("dashboard.setup.geoReady", ready, len(files))
	if w.step == stepInstalling && !w.cancelling && slices.ContainsFunc(w.transfers.files, func(f installFile) bool {
		return f.Stage == "geodata" && f.FileStatus == "" && (f.Total <= 0 || f.Downloaded < f.Total)
	}) {
		summary = d.model.tr("dashboard.setup.downloading") + " · " + summary
	}
	d.line(title+"  "+themed(summary, muted, panel, false), text)
	d.space()
	for i, file := range files {
		if i > 0 {
			d.space()
		}
		d.transferRow(grid, file)
	}
	return ready < len(files)
}

func (d *inlineInstallDocument) installJob(w wizardState, now time.Time) {
	m := d.model
	missingGeo := d.transferRows(w, now)
	var actions []wizardButton
	switch {
	case w.step == stepInstalling:
		actions = []wizardButton{{"cancel", m.installCancelLabel(w)}}
	case w.err != "":
		d.space()
		d.line(clean(w.err), warning)
		actions = []wizardButton{{"done", m.tr("dashboard.setup.backToInstall")}}
		if !w.localMode {
			actions = append(actions, wizardButton{"job-route", m.tr("dashboard.setup.changeRoute")})
		}
		actions = append(actions, wizardButton{"retry", m.tr("wizard.retry")})
	default:
		geo := w.result.GeoData
		if geo == nil {
			d.space()
			d.line(m.tr("dashboard.setup.installed"), text)
		}
		if geo != nil && len(geo.Failed) == 0 && !geo.Cancelled && geo.Warning != "" {
			d.space()
			d.line(clean(m.locale.Diagnostic(geo.Warning, geo.Diagnostic)), warning)
		}
		if missingGeo && geo != nil && (len(geo.Failed) > 0 || geo.Cancelled || geo.Warning != "") {
			d.space()
			d.line(m.tr("dashboard.setup.geoIncomplete"), muted)
		}
		if w.refreshError != "" {
			d.space()
			d.line(w.refreshError, warning)
		}
		if w.startError != "" {
			d.space()
			d.line(clean(w.startError), warning)
		}
		start := m.tr("dashboard.action.start")
		if m.startingInstalledCore() {
			start = m.tr("dashboard.status.starting")
		}
		actions = []wizardButton{{"done", m.tr("dashboard.setup.viewOverview")}, {"start", start}}
	}

	d.space()
	d.line(strings.Repeat("─", d.width), divider)
	d.buttonGroup(actions, true)
}
