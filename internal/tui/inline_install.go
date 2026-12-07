package tui

import (
	"errors"
	"path/filepath"
	"strings"

	bubbleskey "charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// First installation uses the shared installation state machine, while the
// overview owns its layout, scrolling and navigation. Installed-core management
// keeps the modal because replacement and upgrades need an impact review.
func (m *Model) inlineInstallVisible() bool {
	rechecking := m.wizard.failedKind == "prepare" || m.wizard.step == stepConfirm && m.wizard.plan.ExistingVersion != ""
	return m.completedInstall != nil || m.wizard.inline && m.snapshotReady &&
		(m.wizard.step == stepInstalling || m.wizard.step == stepResult || !m.snapshotStale && (!m.snapshot.Installed || rechecking))
}

func (m *Model) inlineInstallFocused() bool {
	return m.page == "overview" && !m.sidebarOpen && m.inlineInstallVisible() &&
		(strings.HasPrefix(m.focus, "setup.") || m.focus == "content" && m.inlineInstallState().step == stepInstalling)
}

// The overview owns the result until acknowledgement. Settings can use the
// shared wizard for unrelated network and core-management dialogs meanwhile.
func (m *Model) inlineInstallState() wizardState {
	if m.completedInstall != nil {
		return *m.completedInstall
	}
	return m.wizard
}

func (m *Model) syncInlineInstall() tea.Cmd {
	m.reconcileInstallResult()
	if m.inlineVersionCtx != nil && (!m.wizard.inline || m.snapshot.Installed || m.snapshotStale || m.installPlatformUnavailable() || m.snapshot.ReleaseDownloadDiagnostic != nil) {
		m.stopInlineVersionCheck()
	}
	if m.completedInstall != nil || m.wizard.inline || m.busy || m.quitting || m.page != "overview" || m.feedbackDialogOpen() || !overviewSetupVisible(m.navigationOptions()) {
		return nil
	}
	return m.beginInlineInstall(false, false)
}

func installPlatformReason(s app.Snapshot, locale i18n.Localizer) string {
	runtime := s.Capabilities.Runtime
	if runtime.Supported || runtime.Reason == "" && s.Service.State != "unsupported" {
		return ""
	}
	reason := runtime.Reason
	if reason == "" {
		reason = s.ServiceError
	}
	if reason == "" {
		return locale.T("diagnostic.service.platform")
	}
	return layout.Clean(locale.Diagnostic(reason, s.ServiceDiagnostic))
}

func (m *Model) installPlatformUnavailable() bool {
	return installPlatformReason(m.snapshot, m.locale) != ""
}

func (m *Model) beginInlineInstall(local, takeFocus bool) tea.Cmd {
	if m.job == "install" || m.quitting {
		return nil
	}
	if m.busy {
		if !m.wizard.inline || (m.job != "check-update" && m.job != "resolve" && m.job != "prepare") {
			return nil
		}
		m.abortLookup()
	}
	if !m.wizard.inline || m.wizard.step == stepResult {
		cfg := m.wizard.cfg
		m.wizard = newWizard()
		m.wizard.cfg = cfg
		m.wizard.resetDownloadDraft()
		m.wizard.prefix.Placeholder = m.tr("wizard.network.prefix_placeholder")
		m.wizard.inline = true
	}
	m.wizard.open, m.wizard.networkOpen = false, false
	m.wizard.step = stepVersion
	m.wizard.focus, m.wizard.installRequested = "install", false
	if takeFocus {
		m.browsePage("overview")
		m.focus, m.scroll = "setup.install", 0
	} else if m.page == "overview" && m.focus == "core.install" {
		m.focus = "setup.install"
	}
	if m.installPlatformUnavailable() {
		m.blurInlineInput()
		if strings.HasPrefix(m.focus, "setup.") {
			m.focus, m.scroll = "content", 0
		}
		return nil
	}
	if local || m.snapshot.ReleaseDownloadDiagnostic != nil {
		if !m.wizard.localMode {
			m.wizardActivate("local-mode")
			m.message, m.failure = "", ""
		}
		if local || takeFocus || m.focus == "setup.install" {
			m.focus, m.wizard.focus = "setup.local", "local"
			m.wizard.local.Focus()
			m.revealContentFocus()
			return textinput.Blink
		}
		return nil
	}
	m.wizard.localMode = false
	if m.wizard.updateCheck.LatestVersion != "" || m.wizard.specific {
		return nil
	}
	return m.checkInstallVersion()
}

func (m *Model) openWizard(local bool) tea.Cmd {
	if !m.snapshotReady || m.snapshotStale && !m.snapshot.Installed {
		return nil
	}
	if m.snapshotReady && !m.snapshot.Installed {
		return m.beginInlineInstall(local, true)
	}
	if m.busy || m.quitting {
		return nil
	}
	m.wizard.inline = false
	return m.openManagementWizard(local)
}

func (m *Model) handleInlineWizardResult(v wizardMsg) tea.Cmd {
	previous := m.focus
	focused := m.inlineInstallFocused()
	// A failed follow-up read cannot undo the completed installation.
	// Update still receives the original error for its status notification.
	if m.wizard.inline && v.installCommitted && v.refreshError != nil {
		v.err = nil
	}
	cmd := m.handleWizardResult(v)
	if !m.wizard.inline || v.kind == "save-network" {
		return cmd
	}
	var transport *download.Error
	if v.kind == "install" && m.wizard.failedStage == "download" && v.refreshError == nil &&
		errors.As(v.err, &transport) && !diagnostic.RequiresAttention(v.err) && !m.wizard.cancelling {
		m.wizard.err = m.tr("dashboard.setup.packageInterrupted")
	}
	if v.kind == "install" && m.wizard.cancelling && diagnostic.CancellationOnly(v.err) && !m.snapshot.Installed {
		m.wizard.step, m.wizard.focus = stepVersion, "install"
		m.wizard.err, m.wizard.failedKind, m.wizard.failedStage = "", "", ""
		m.wizard.cancelling, m.wizard.installCancelled = false, true
		m.wizard.transfers = installTransfers{}
		m.message = m.tr("dashboard.setup.installCancelled")
	}
	// Results may arrive after a page switch or a Tab. Only replace the control
	// that owned this operation; a background result never moves page focus.
	if focused && !m.wizard.networkOpen {
		switch v.kind {
		case "install-check":
			switch previous {
			case "setup.install", "setup.resolve", "setup.change-route", "setup.choose-file":
				m.focus = "setup.install"
				if v.err != nil {
					m.focus = "setup.resolve"
				}
			}
		case "install", "upgrade":
			m.focus = m.installResultFocus()
			if m.wizard.installCancelled {
				m.focus = "setup.install"
			} else if m.wizard.err != "" {
				m.focus = "setup.retry"
			}
		case "prepare":
			if m.wizard.step == stepConfirm && m.wizard.focus == "back" {
				m.focus = "setup.back"
			}
		}
		if m.wizard.err != "" && (previous == "setup.install" || previous == "setup.resolve") && (v.kind == "resolve" || v.kind == "prepare") {
			m.focus = "setup.resolve"
			if v.kind == "prepare" && m.wizard.localMode {
				m.focus = "setup.local"
				m.wizard.local.Focus()
			}
		}
		if m.focus != previous {
			m.revealContentFocus()
		}
	}
	if m.wizard.err != "" {
		m.failure = m.wizard.err
	} else {
		m.failure = ""
	}
	if v.kind == "install" && v.err == nil {
		w := &m.wizard
		m.completedInstall = &wizardState{step: stepResult, result: v.result, localMode: w.localMode,
			transfers: w.transfers, progress: w.progress, plan: w.plan}
		m.wizard.inline = false
	}
	return cmd
}

func (m *Model) inlineInputActive() bool {
	return m.page == "overview" && m.inlineInstallVisible() && !m.sidebarOpen &&
		!m.wizard.open && !m.wizard.networkOpen &&
		!m.inlineInstallCompact(dashboardBodyWidth(m.dashboardOptions())) &&
		m.inlineField(m.focus) != nil
}

func (m *Model) inlineField(id string) *textinput.Model {
	w := &m.wizard
	if w.step != stepVersion {
		return nil
	}
	switch id {
	case "setup.local":
		if w.localMode {
			return &w.local
		}
	case "setup.version-input":
		if !w.localMode && w.specific {
			return &w.version
		}
	case "setup.prefix", "setup.proxy-url":
		if !w.localMode {
			return w.downloadField(strings.TrimPrefix(id, "setup."))
		}
	}
	return nil
}

func (m *Model) inlineInstallCompact(width int) bool {
	return width < 34 || m.width < 38 || dashboardGeometry(m.dashboardOptions()).height < 6
}

func (m *Model) updateInlineInput(msg tea.Msg) tea.Cmd {
	if !m.inlineInputActive() {
		return nil
	}
	m.wizard.focus = strings.TrimPrefix(m.focus, "setup.")
	return m.updateWizardInput(msg)
}

func (m *Model) blurInlineInput() {
	m.wizard.local.Blur()
	m.wizard.version.Blur()
	m.wizard.prefix.Blur()
	m.wizard.proxy.Blur()
}

func (m *Model) inlineCanInstall() bool {
	if m.busy || m.quitting || m.installPlatformUnavailable() || (m.wizard.err != "" && m.wizard.failedKind != "save-network") || m.inlineInstallCompact(dashboardBodyWidth(m.dashboardOptions())) {
		return false
	}
	w := m.wizard
	if w.step == stepConfirm {
		return w.plan.BlockedReason == ""
	}
	if w.step != stepVersion {
		return false
	}
	if w.localMode {
		return filepath.IsAbs(strings.TrimSpace(w.local.Value()))
	}
	if m.snapshot.ReleaseDownloadDiagnostic != nil || m.inlineDownloadRoute().ValidateForSave() != nil {
		return false
	}
	if w.specific {
		return strings.TrimSpace(w.version.Value()) != ""
	}
	return w.updateCheck.LatestVersion != "" || m.inlineRouteChanged()
}

func (m *Model) inlineInstallHint() string {
	if m.inlineInstallCompact(dashboardBodyWidth(m.dashboardOptions())) && m.job != "install" {
		return m.tr("navigation.hints.back")
	}
	if m.inlineInputActive() {
		if m.focus == "setup.prefix" || m.focus == "setup.proxy-url" {
			return m.controlActionHelp(m.tr("dashboard.setup.finishAddress"))
		}
		if m.wizard.err != "" && (m.wizard.failedKind == "resolve" || m.wizard.failedKind == "prepare") {
			return m.controlActionHelp(m.tr("empty.retry"))
		}
		if !m.inlineCanInstall() {
			return m.tr("navigation.hints.browse")
		}
		return m.tr("dashboard.setup.inputHint")
	}
	if m.focus == "setup.install" && !m.inlineCanInstall() {
		return m.tr("navigation.hints.browse")
	}
	w := m.inlineInstallState()
	if w.readingInstallStatus() {
		return m.tr("navigation.content")
	}
	if w.step == stepInstalling {
		if m.focus == "content" {
			return m.tr("dashboard.setup.progressBrowseHint", m.installCancelLabel(w))
		}
		return m.tr("dashboard.setup.progressHint", m.installCancelLabel(w))
	}
	if w.step == stepResult {
		switch m.focus {
		case "setup.import":
			if !m.busy && m.canImportAfterInstall() {
				return m.controlActionHelp(m.tr("dashboard.setup.importSubscription"))
			}
		case "setup.geo-details":
			if w.details {
				return m.controlActionHelp(m.tr("wizard.details_hide"))
			}
			return m.controlActionHelp(m.tr("wizard.details_show"))
		}
		return m.tr("dashboard.setup.resultHint")
	}
	return m.tr("dashboard.setup.hint")
}

func (m *Model) inlineInstallKey(k tea.KeyPressMsg) (bool, tea.Cmd) {
	if !m.inlineInstallFocused() {
		return false, nil
	}
	key := k.String()
	if key == "esc" && m.wizard.readingInstallStatus() {
		m.returnToNavigation()
		return true, nil
	}
	if m.inlineInstallCompact(dashboardBodyWidth(m.dashboardOptions())) {
		if key == "esc" {
			if m.job == "install" {
				m.cancelTask(false)
			} else {
				m.returnToNavigation()
			}
			return true, nil
		}
		switch key {
		case "q", "tab", "shift+tab", "1", "2", "3", "4", "5", "6", "7":
			return false, nil
		default:
			return !bubbleskey.Matches(k, toggleKeyHintsKey), nil
		}
	}
	editing := m.completedInstall == nil && m.inlineInputActive()
	if key == "enter" || !editing && (key == "space" || key == " ") {
		if k.IsRepeat {
			return true, nil
		}
		if editing {
			if m.focus == "setup.prefix" || m.focus == "setup.proxy-url" {
				if m.busy {
					return true, nil
				}
				if err := m.inlineDownloadRoute().ValidateForSave(); err != nil {
					m.downloadFieldError(err)
					m.wizard.failedKind = "save-network"
					return true, nil
				}
				m.blurInlineInput()
				m.focus, m.wizard.focus = "setup.install", "install"
				m.revealContentFocus()
				return true, nil
			}
			if m.wizard.err != "" && (m.wizard.failedKind == "prepare" || m.wizard.failedKind == "resolve") {
				return true, m.inlineInstallActivate("setup.resolve")
			}
			return true, m.inlineInstallActivate("setup.install")
		}
		return true, m.inlineInstallActivate(m.focus)
	}
	if m.completedInstall != nil {
		return false, nil
	}
	if editing {
		switch key {
		case "tab", "shift+tab":
			delta := 1
			if key == "shift+tab" {
				delta = -1
			}
			m.blurInlineInput()
			m.cycleFocus(delta)
			return true, textinput.Blink
		case "esc":
			m.blurInlineInput()
			m.returnToNavigation()
			return true, nil
		default:
			return true, m.updateInlineInput(k)
		}
	}
	// A read-only first-run query must not trap users who want to import a
	// profile, choose another route, or use an executable they already have.
	if key == "n" && m.job != "install" {
		m.openNetwork()
		return true, nil
	}
	if m.job != "install" && (key == "a" || key == "b" || key == "i") {
		if m.busy {
			m.abortLookup()
		}
		m.wizard.installRequested = false
		return false, nil
	}
	switch key {
	case "esc":
		if m.job == "install" {
			m.cancelTask(false)
			return true, nil
		}
	}
	return false, nil
}

func (m *Model) inlineInstallActivate(id string) tea.Cmd {
	if handled, cmd := m.clearInputField(id); handled {
		return cmd
	}
	if !strings.HasPrefix(id, "setup.") || m.page != "overview" || !m.inlineInstallVisible() || m.quitting {
		return nil
	}
	w := &m.wizard
	action := strings.TrimPrefix(id, "setup.")
	if m.completedInstall != nil {
		switch action {
		case "geo-details":
			m.completedInstall.details = !m.completedInstall.details
			m.revealContentFocus()
		case "done":
			if !m.startingInstalledCore() {
				m.dismissInstallResult()
			}
		case "import":
			if !m.busy && m.canImportAfterInstall() {
				m.dismissInstallResult()
				m.navigate("profiles")
				m.focusProfileControl("profiles.url")
				_, cmd := m.profileAction("profiles.url")
				return cmd
			}
		case "start":
			if !m.busy && m.installResultAction() == "start" {
				cmd := m.setCoreRunning(true)
				m.completedInstall.startRequest = m.id
				m.completedInstall.startError = ""
				m.notification.operation.Inline = true
				return cmd
			}
		case "refresh":
			if !m.busy && m.installResultAction() == "refresh" {
				return m.refresh()
			}
		}
		return nil
	}
	w.focus = action
	if m.installPlatformUnavailable() && w.step != stepInstalling {
		return nil
	}
	if m.job == "install" {
		if action == "cancel" || action == "details" {
			return m.wizardActivate(action)
		}
		return nil
	}
	if m.busy {
		switch action {
		case "network", "version", "method":
		case "local", "version-input", "prefix", "proxy-url":
			if m.job != "resolve" && m.job != "prepare" && m.job != "check-update" {
				return nil
			}
			m.abortLookup()
		default:
			return nil
		}
	}
	switch action {
	case "version", "method":
		if w.step == stepVersion {
			m.openPageSelectionMenu("overview", id, m.installDropdown(id))
		}
	case "back":
		if w.step != stepConfirm {
			return nil
		}
		return m.beginInlineInstall(w.localMode, true)
	case "done":
		if w.step != stepResult {
			return nil
		}
		if w.err != "" {
			w.transfers = installTransfers{}
			m.returnToInstallForm()
			break
		}
		w.inline = false
		m.failure, m.message = "", ""
		m.scroll = 0
		m.blurInlineInput()
		m.returnToNavigation()
	case "job-route":
		if w.step == stepResult && w.err != "" && !w.localMode {
			m.openNetwork()
		}
	case "network":
		m.openNetwork()
	case "change-route":
		if w.failedKind == "install-check" {
			w.focus, m.focus = "method", "setup.method"
			m.revealContentFocus()
		}
	case "choose-file":
		if w.failedKind == "install-check" {
			return m.beginInlineInstall(true, false)
		}
	case "local", "version-input", "prefix", "proxy-url":
		m.focus = id
		return m.updateInlineInput(nil)
	case "install", "retry", "resolve", "details":
		if action == "install" {
			if !m.inlineCanInstall() {
				return nil
			}
			if w.step == stepVersion && !w.localMode && m.inlineRouteChanged() {
				m.stopInlineVersionCheck()
				w.installRequested = true
				return m.saveInlineRoute()
			}
		}
		cmd := m.wizardActivate(action)
		m.revealContentFocus()
		return cmd
	}
	return nil
}

type inlineInstallDocument struct {
	layout.Block
	model *Model
	width int
	clock inlineInstallClock
}

type inlineInstallClock struct {
	x, y  int
	label string
}

func (d *inlineInstallDocument) line(value, color string) {
	d.Lines = append(d.Lines, strings.Split(layout.Wrap(theme.Render(value, color, theme.Panel, false), d.width), "\n")...)
}

func (d *inlineInstallDocument) space() { d.Lines = append(d.Lines, "") }

func (d *inlineInstallDocument) control(action, label string) {
	id := "setup." + action
	kind := components.ButtonSecondary
	if action == "details" {
		kind = components.ButtonText
	}
	value := components.Button(label, components.ButtonOptions{Kind: kind, Surface: theme.Panel,
		Focused: d.model.focus == id, Hovered: d.model.hover == id, Plain: d.model.buttonPlain()})
	row := len(d.Lines)
	d.Lines = append(d.Lines, layout.Crop(value, d.width))
	d.Targets = append(d.Targets, layout.Region{ID: id, Y: row, W: min(d.width, ansi.StringWidth(value)), H: 1})
}

func (d *inlineInstallDocument) field(action string, input textinput.Model, width int) layout.Block {
	id := "setup." + action
	if d.model.focus == id {
		input.Focus()
	} else {
		input.Blur()
	}
	hovered := d.model.hover == id
	inactive := (d.model.busy && d.model.job != "check-update") || d.model.quitting
	surface := theme.FilledFieldSurface(hovered, inactive)
	return components.InputField(input, components.InputFieldOptions{
		ID: id, ClearID: id + ".clear", ClearHovered: d.model.hover == id+".clear", ClearFocused: d.model.focus == id+".clear",
		Width: min(width, components.MaxInputWidth), Surface: surface, Focused: d.model.focus == id, Hovered: hovered,
		FieldFace: true, Plain: d.model.buttonPlain(),
		Invalid: input.Err != nil, Disabled: inactive,
	})
}

func (d *inlineInstallDocument) buttons(buttons ...wizardButton) {
	d.buttonGroup(buttons, false)
}

func (d *inlineInstallDocument) actionFooter(buttons ...wizardButton) {
	d.space()
	d.line(strings.Repeat("─", d.width), theme.Divider)
	d.space()
	d.buttonGroup(buttons, true)
}

func (d *inlineInstallDocument) buttonGroup(buttons []wizardButton, footer bool) {
	line := ""
	for i, button := range buttons {
		id := "setup." + button.ID
		primary := i == len(buttons)-1 && (button.ID == "install" || button.ID == "retry" || button.ID == "start" || button.ID == "refresh" || button.ID == "import")
		kind := components.ButtonSecondary
		if primary {
			kind = components.ButtonPrimary
		} else if footer {
			kind = components.ButtonText
		}
		blocked := button.ID == "install" && !d.model.inlineCanInstall() || d.model.wizard.cancelling && button.ID == "cancel" ||
			(button.ID == "start" || button.ID == "refresh" || button.ID == "import") && d.model.busy || button.ID == "done" && d.model.startingInstalledCore()
		compact := button.ID == "change-route" || button.ID == "choose-file" || button.ID == "resolve"
		options := components.ButtonOptions{
			Kind: kind, Surface: theme.Panel, Compact: compact, Focused: !blocked && d.model.focus == id, Hovered: d.model.hover == id,
			Disabled: blocked && !d.model.busy, Busy: blocked && d.model.busy, Plain: d.model.buttonPlain(),
		}
		if button.ID == "install" && d.model.wizard.step == stepVersion {
			options.Compact = true
			options.Width = max(ansi.StringWidth(d.model.tr("wizard.download_install")), ansi.StringWidth(d.model.tr("dashboard.setup.installLocal")))
		}
		label := components.Button(button.Label, options)
		label = layout.Crop(label, d.width)
		width := ansi.StringWidth(label)
		if line != "" && ansi.StringWidth(line)+width > d.width {
			d.Lines = append(d.Lines, line)
			line = ""
		}
		if footer && primary {
			line += strings.Repeat(" ", d.width-ansi.StringWidth(line)-width)
		}
		if !blocked {
			d.Targets = append(d.Targets, layout.Region{ID: id, X: ansi.StringWidth(line), Y: len(d.Lines), W: width, H: 1})
		}
		line += label
	}
	if line != "" {
		d.Lines = append(d.Lines, line)
	}
}

func (m *Model) inlineInstallBody(width int) (string, []layout.Region) {
	card := m.inlineInstallCard(m.navigationOptions(), width)
	return strings.Join(card.Lines, "\n"), card.Targets
}

func (m *Model) inlineInstallCard(o dashboardOptions, width int) inlineInstallDocument {
	w := m.inlineInstallState()
	title := m.tr("dashboard.overview.service")
	inset := 2
	if w.step == stepVersion {
		title = m.tr("dashboard.setup.coreTitle")
		width = min(width, 72)
		if width == 72 {
			inset = 3
		}
	}
	d := inlineInstallDocument{model: m, width: width}
	if m.inlineInstallCompact(width) {
		if reason := installPlatformReason(m.snapshot, m.locale); w.step == stepVersion && reason != "" {
			d.heading(layout.Crop(title, width), "", theme.Background, w, o.Now)
			d.line(reason, theme.Warning)
			return d
		}
		status, _, color := headerCoreState(o)
		if w.coreInstalled() {
			d.installHeader(w, o, title, theme.Background)
			row := m.installTransferRow(w, "Mihomo", o.Now)
			status, color = row.state, row.stateColor
		} else {
			d.heading(layout.Crop(title, width), "", theme.Background, w, o.Now)
		}
		d.Lines = append(d.Lines,
			layout.Crop(theme.Render("Mihomo   ", theme.Foreground, theme.Background, false)+theme.Render(status, color, theme.Background, false), width),
			theme.Render(layout.Crop(m.tr("wizard.enlarge"), width), theme.Foreground, theme.Background, false),
		)
		if w.readingInstallStatus() {
			d.Lines = append(d.Lines, theme.Render(layout.Crop(m.tr("dashboard.setup.readingStatus"), width), theme.Muted, theme.Background, false))
		} else if w.step == stepInstalling && !w.coreInstalled() {
			d.Lines = append(d.Lines, theme.Render(layout.Crop(m.inlineInstallPhase(w), width), theme.Muted, theme.Background, false))
		}
		return d
	}
	d.width = max(1, width-2*inset)
	if w.step == stepVersion {
		status, _, color := headerCoreState(o)
		if !o.StateUnavailable && !o.Snapshot.Installed && o.CoreAction == "" {
			status = "○ " + m.tr("dashboard.status.notInstalled")
		}
		heading := theme.Render(lipgloss.NewStyle().Bold(true).Render(title), theme.PageTitleForeground, theme.Panel, o.Dim)
		d.Lines = append(d.Lines, profileCardPair(heading, theme.Render(status, color, theme.Panel, o.Dim), d.width))
	} else {
		d.installHeader(w, o, title, theme.Panel)
		d.space()
	}
	switch w.step {
	case stepInstalling, stepResult:
		d.installJob(w, o.Now)
	case stepConfirm:
		// An external installation can appear after the initial snapshot. Its
		// replacement still requires the same reviewed plan as core management.
		buttons := []wizardButton{{"back", m.tr("wizard.back")}}
		if w.plan.BlockedReason != "" {
			d.line(layout.Clean(m.locale.Diagnostic(w.plan.BlockedReason, w.plan.BlockedDiagnostic)), theme.Error)
		} else {
			if w.plan.ExistingVersion != "" {
				d.line(m.tr("wizard.replace_summary"), theme.Warning)
				d.line(w.plan.ExistingVersion+" → "+w.plan.Release.Version, theme.Foreground)
			}
			buttons = append(buttons, wizardButton{"install", m.tr("wizard.install")})
		}
		d.buttons(buttons...)
	default:
		d.installOptions(o)
	}
	d.Lines = paddedOverviewSurface(d.Lines, width, len(d.Lines)+2, inset, o)
	if d.clock.label != "" {
		d.clock.x += inset
		d.clock.y++ // Match the card surface's top and side padding.
	}
	for i := range d.Targets {
		if width >= 4 {
			d.Targets[i].X += inset
			d.Targets[i].Y++
		}
	}
	return d
}
