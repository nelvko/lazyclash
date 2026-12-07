package tui

import (
	"context"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func (m *Model) startingInstalledCore() bool {
	return m.busy && m.completedInstall != nil && m.completedInstall.startRequest == m.id
}

// Keep the completed transfer record, but choose the next action from the
// latest service observation. Start rechecks the same switch before acting.
func (m *Model) installResultAction() string {
	if m.startingInstalledCore() {
		return "start"
	}
	if !m.snapshotReady || m.snapshotStale || m.snapshot.ServiceError != "" {
		return "refresh"
	}
	core, status := corestatus.Switch(m.snapshot, m.locale, "", false, false)
	if status == "?" {
		return "refresh"
	}
	if core.Enabled() && !core.On {
		return "start"
	}
	return "done"
}

func (m *Model) canImportAfterInstall() bool {
	return m.snapshotReady && !m.snapshotStale && m.snapshot.Installed
}

func (m *Model) installResultFocus() string {
	if m.canImportAfterInstall() {
		return "setup.import"
	}
	return "setup." + m.installResultAction()
}

func (m *Model) reconcileInstallResult() {
	if m.completedInstall == nil {
		return
	}
	focused := m.inlineInstallFocused() && !m.feedbackDialogOpen()
	if m.snapshotReady && !m.snapshotStale && !m.snapshot.Installed {
		m.completedInstall = nil
		if focused {
			m.focus, m.scroll = "setup.install", 0
		}
		return
	}
	if !m.snapshotStale && m.snapshot.ServiceError == "" && m.snapshot.Service.Active && m.snapshot.Service.State == "active" {
		m.completedInstall.startError = ""
	}
	if focused && m.focus == "setup.import" && !m.canImportAfterInstall() {
		m.focus = m.installResultFocus()
		m.revealContentFocus()
	}
	if focused && (m.focus == "setup.start" || m.focus == "setup.refresh") {
		action := "setup." + m.installResultAction()
		if m.focus != action {
			m.focus = action
			m.revealContentFocus()
		}
	}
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
	if v.actionSucceeded && v.snapshotErr != nil {
		// The result card already shows the failed read until a fresh status arrives.
		return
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
	case w.step == stepInstalling && w.coreInstalled():
		status = m.tr("dashboard.sidebar.installed")
	case w.readingInstallStatus():
		status = m.tr("model.refreshing")
	case w.step == stepInstalling:
		status = m.inlineInstallPhase(w)
		if !w.cancelling {
			status = theme.Render("·", theme.Warning, surface, false) + " " + status
		}
	case w.step == stepResult && w.err != "":
		status = theme.Render("×", theme.Error, surface, false) + " " + m.tr("wizard.incomplete")
	}
	d.heading(lipgloss.NewStyle().Bold(true).Render(title), theme.Render(status, theme.Muted, surface, false), surface, w, o.Now)
}

func (d *inlineInstallDocument) heading(title, status, surface string, w wizardState, now time.Time) {
	left := title
	if status != "" {
		left += "  " + status
	}
	left = theme.Render(left, theme.Foreground, surface, false)
	if w.step != stepInstalling && w.step != stepResult {
		d.Lines = append(d.Lines, strings.Split(layout.Wrap(left, d.width), "\n")...)
		return
	}
	clock := d.model.installElapsed(w, now, d.width)
	x := d.width - ansi.StringWidth(clock)
	clockWidth := max(ansi.StringWidth(clock), ansi.StringWidth(d.model.tr("dashboard.setup.elapsed", "99:59:59")))
	// Reserve the wrapped rows before the clock for the whole transfer. These
	// are the longest phase, cancellation and result headings in the supported locales.
	headings := []string{left}
	if surface == theme.Panel {
		headings = append(headings,
			title+"  · "+d.model.stageLabel("extract"),
			title+"  "+d.model.tr("wizard.cancelling_progress"),
			title+"  × "+d.model.tr("wizard.incomplete"))
	}
	rows := 0
	for _, heading := range headings {
		if ansi.StringWidth(heading)+2+clockWidth > d.width {
			rows = max(rows, 1+strings.Count(layout.Wrap(heading, d.width), "\n"))
		}
	}
	if rows > 0 {
		lines := strings.Split(layout.Wrap(left, d.width), "\n")
		d.Lines = append(d.Lines, lines...)
		for n := len(lines); n < rows; n++ {
			d.space()
		}
		left = ""
	}
	d.clock = inlineInstallClock{x: x, y: len(d.Lines), label: clock}
	d.Lines = append(d.Lines, layout.Pair(left, theme.Render(clock, theme.Muted, surface, false), d.width))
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
	grid := newInstallTransferGrid(d, rows, !w.localMode && w.plan.Local == "")
	d.transferRow(grid, rows[0])
	files := rows[1:]
	if len(files) == 0 {
		return false
	}

	title := lipgloss.NewStyle().Bold(true).Render("GeoData")
	summary := d.model.tr("dashboard.setup.geoReady", ready, len(files))
	if w.step == stepResult && w.err == "" && w.result.GeoData != nil && !w.result.GeoData.Cancelled && ready == len(files) {
		d.completedGeoFiles(w, summary, files)
		return false
	}
	if w.step == stepInstalling && !w.cancelling && slices.ContainsFunc(w.transfers.files, func(f installFile) bool {
		return f.Stage == "geodata" && f.FileStatus == "" && (f.Total <= 0 || f.Downloaded < f.Total)
	}) {
		active := d.model.tr("dashboard.setup.downloading") + " · " + summary
		if ansi.StringWidth(title+"  "+active) <= d.width {
			summary = active
		}
	}
	d.line(title+"  "+theme.Render(summary, theme.Muted, theme.Panel, false), theme.Foreground)
	d.space()
	for _, file := range files {
		d.transferRow(grid, file)
	}
	return ready < len(files)
}

// At completion the name, final size and checkmark fit on a single row per file.
func (d *inlineInstallDocument) completedGeoFiles(w wizardState, summary string, files []installTransferRow) {
	m := d.model
	const id = "setup.geo-details"
	marker := "▸ "
	if w.details {
		marker = "▾ "
	}
	label := components.Button(marker+"GeoData "+summary, components.ButtonOptions{
		Kind: components.ButtonText, Surface: theme.Panel, Compact: true, Plain: m.buttonPlain(),
		Focused: m.focus == id, Hovered: m.hover == id,
	})
	d.Targets = append(d.Targets, layout.Region{ID: id, Y: len(d.Lines), W: d.width, H: 1})
	d.Lines = append(d.Lines, layout.Crop(label, d.width))
	if w.details {
		width := d.width - len(installFileIndent)
		for _, file := range files {
			status := theme.Render(file.state, file.stateColor, theme.Panel, false)
			if file.size != "" {
				status = theme.Render(file.size, theme.Muted, theme.Panel, false) + "  " + status
			}
			d.fileLine(layout.Pair(file.name, status, width), width, theme.Foreground)
		}
	}
}

func (d *inlineInstallDocument) installJob(w wizardState, now time.Time) {
	m := d.model
	missingGeo := d.transferRows(w, now)
	var actions []wizardButton
	switch {
	case w.readingInstallStatus():
		d.space()
		d.line(strings.Repeat("─", d.width), theme.Divider)
		d.line(m.tr("dashboard.setup.readingStatus"), theme.Muted)
		return
	case w.step == stepInstalling:
		actions = []wizardButton{{"cancel", m.installCancelLabel(w)}}
	case w.err != "":
		d.space()
		d.line(layout.Clean(w.err), theme.Warning)
		actions = []wizardButton{{"done", m.tr("dashboard.setup.backToInstall")}}
		if !w.localMode {
			actions = append(actions, wizardButton{"job-route", m.tr("dashboard.setup.changeRoute")})
		}
		actions = append(actions, wizardButton{"retry", m.tr("wizard.retry")})
	default:
		geo := w.result.GeoData
		if geo == nil {
			d.space()
			d.line(m.tr("dashboard.setup.installed"), theme.Foreground)
		}
		if geo != nil && geo.Warning != "" {
			d.space()
			d.line(layout.Clean(m.locale.Diagnostic(geo.Warning, geo.Diagnostic)), theme.Warning)
		}
		if missingGeo && geo != nil && (len(geo.Failed) > 0 || geo.Cancelled || geo.Warning != "") {
			d.space()
			d.line(m.tr("dashboard.setup.geoIncomplete"), theme.Muted)
		}
		if !m.snapshotReady || m.snapshotStale {
			d.space()
			d.line(m.tr("dashboard.setup.refreshFailed"), theme.Warning)
		}
		if w.startError != "" {
			d.space()
			d.line(layout.Clean(w.startError), theme.Warning)
		}
		actions = []wizardButton{{"done", m.tr("dashboard.setup.viewOverview")}}
		switch m.installResultAction() {
		case "start":
			label := m.tr("dashboard.action.start")
			if m.startingInstalledCore() {
				label = m.tr("dashboard.status.starting")
			}
			actions = append(actions, wizardButton{"start", label})
		case "refresh":
			actions = append(actions, wizardButton{"refresh", m.tr("header.refresh")})
		}
		if m.canImportAfterInstall() {
			actions = append(actions, wizardButton{"import", m.tr("dashboard.setup.importSubscription")})
		}
	}

	d.space()
	d.line(strings.Repeat("─", d.width), theme.Divider)
	d.buttonGroup(actions, true)
}

type wizardMsg struct {
	installCommitted bool
	updateCheck      app.CoreUpdateCheck
	upgradeResult    app.CoreUpgradeResult
	refreshError     error
	progress         download.Progress
	transfers        installTransfers
	id               uint64
	kind             string
	release          release.Info
	plan             app.InstallPlan
	result           app.InstallResult
	snapshot         app.Snapshot
	hasSnapshot      bool
	err              error
}

type progressMsg struct {
	id        uint64
	progress  download.Progress
	transfers installTransfers
}

type nextProgressMsg struct {
	progressMsg
	ctx     context.Context
	updates <-chan progressMsg
}

func waitProgress(ctx context.Context, updates <-chan progressMsg) tea.Cmd {
	return func() tea.Msg {
		select {
		case <-ctx.Done():
			return nil
		case msg, ok := <-updates:
			if !ok {
				return nil
			}
			return nextProgressMsg{progressMsg: msg, ctx: ctx, updates: updates}
		}
	}
}

func (m *Model) advanceInstallProgress(v nextProgressMsg) tea.Cmd {
	if v.id == m.id && m.job == "install" {
		m.wizard.progress = v.progress
		m.wizard.transfers = v.transfers
		if m.wizard.readingInstallStatus() {
			m.message = m.tr("dashboard.setup.readingStatus")
			if m.page == "overview" && m.focus == "setup.cancel" {
				m.focus = "content"
			}
		} else {
			m.wizard.logs = append(m.wizard.logs, m.stageLabel(v.progress.Stage)+": "+layout.Clean(m.localizeDetail(v.progress.Detail)))
			if len(m.wizard.logs) > 80 {
				m.wizard.logs = m.wizard.logs[len(m.wizard.logs)-80:]
			}
		}
		return waitProgress(v.ctx, v.updates)
	}
	return nil
}

func (m *Model) acceptWizardResult(v wizardMsg) tea.Cmd {
	if v.hasSnapshot {
		m.adoptSnapshot(v.snapshot)
	}
	cmd := m.handleInlineWizardResult(v)
	if v.kind == "install" || v.kind == "upgrade" {
		m.notification.operation.Context = m.tr("notification.install")
		if v.kind == "upgrade" {
			m.notification.operation.Context = m.tr("core_update.title")
		}
		m.notification.critical = diagnostic.RequiresAttention(v.err)
		if !v.hasSnapshot && m.snapshotReady {
			m.markOperationStateUnknown()
		}
		if m.notification.critical || m.notification.retainDialog {
			m.notification.details = m.locale.Error(v.err)
			m.failure = m.localizeError(v.err)
		}
	}
	return cmd
}
