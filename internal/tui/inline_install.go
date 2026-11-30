package tui

import (
	"errors"
	"path/filepath"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/downloadnet"
)

// First installation uses the shared installation state machine, while the
// overview owns its layout, scrolling and navigation. Installed-core management
// keeps the modal because replacement and upgrades need an impact review.
func (m *Model) inlineInstallVisible() bool {
	return m.completedInstall != nil || m.wizard.inline && m.snapshotReady &&
		(m.wizard.step == stepInstalling || m.wizard.step == stepResult || !m.snapshot.Installed && !m.snapshotStale)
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
	if m.completedInstall != nil || m.wizard.inline || m.busy || m.quitting || m.page != "overview" || m.feedbackDialogOpen() || !overviewSetupVisible(m.navigationOptions()) {
		return nil
	}
	return m.beginInlineInstall(false, false)
}

func (m *Model) beginInlineInstall(local, takeFocus bool) tea.Cmd {
	if m.job == "install" || m.quitting {
		return nil
	}
	if m.busy {
		if !m.wizard.inline {
			return nil
		}
		m.abortLookup()
	}
	if !m.wizard.inline || m.wizard.step == stepResult {
		cfg := m.wizard.cfg
		m.wizard = newWizard()
		m.wizard.cfg, m.wizard.draft = cfg, cfg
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
	if local {
		if !m.wizard.localMode {
			m.wizardActivate("local-mode")
			m.message, m.failure = "", ""
		}
		m.wizard.more = true
		m.focus, m.wizard.focus = "setup.local", "local"
		m.wizard.local.Focus()
		m.revealContentFocus()
		return textinput.Blink
	}
	m.wizard.localMode = false
	if m.wizard.updateCheck.LatestVersion != "" || m.wizard.specific {
		return nil
	}
	return m.checkInstallVersion()
}

func (m *Model) openWizard(local bool) tea.Cmd {
	if m.snapshotReady && !m.snapshot.Installed {
		return m.beginInlineInstall(local, true)
	}
	if m.busy || m.quitting {
		return nil
	}
	m.wizard.inline, m.wizard.more = false, false
	return m.openManagementWizard(local)
}

func (m *Model) handleInlineWizardResult(v wizardMsg) tea.Cmd {
	previous := m.focus
	// A failed follow-up read cannot undo the completed installation.
	// Update still receives the original error for its status notification.
	if m.wizard.inline && v.installCommitted && v.refreshError != nil {
		v.err = nil
	}
	cmd := m.handleWizardResult(v)
	if !m.wizard.inline || v.kind == "save-network" {
		return cmd
	}
	var transport *downloadnet.Error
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
	if m.page == "overview" && strings.HasPrefix(previous, "setup.") && !m.wizard.networkOpen {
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
			m.focus = "setup.start"
			if m.wizard.installCancelled {
				m.focus = "setup.install"
			} else if m.wizard.err != "" {
				m.focus = "setup.retry"
			}
		case "prepare":
			if m.job == "install" {
				m.focus = "setup.cancel"
			} else if m.wizard.step == stepConfirm && m.wizard.focus == "back" {
				m.focus = "setup.back"
			}
		}
		if m.wizard.err != "" && (previous == "setup.install" || previous == "setup.resolve") && (v.kind == "resolve" || v.kind == "prepare") {
			m.focus = "setup.resolve"
			if v.kind == "prepare" && m.wizard.localMode {
				m.wizard.more = true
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
		if v.refreshError != nil {
			m.completedInstall.refreshError = m.tr("dashboard.setup.refreshFailed")
		}
		m.wizard.inline = false
	}
	return cmd
}

func (m *Model) inlineInputActive() bool {
	return m.page == "overview" && m.inlineInstallVisible() && !m.sidebarOpen &&
		!m.wizard.open && !m.wizard.networkOpen &&
		!m.inlineInstallCompact(dashboardBodyWidth(m.dashboardOptions())) &&
		(m.focus == "setup.local" || m.focus == "setup.version-input")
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
}

func (m *Model) inlineCanInstall() bool {
	if m.busy || m.quitting || m.wizard.err != "" || m.inlineInstallCompact(dashboardBodyWidth(m.dashboardOptions())) {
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
	return w.updateCheck.LatestVersion != "" && (!w.specific || strings.TrimSpace(w.version.Value()) != "")
}

func (m *Model) inlineInstallHint() string {
	if m.inlineInputActive() {
		return m.tr("dashboard.setup.inputHint")
	}
	w := m.inlineInstallState()
	if w.step == stepInstalling {
		return m.tr("dashboard.setup.progressHint", m.installCancelLabel(w))
	}
	if w.step == stepResult {
		return m.tr("dashboard.setup.resultHint")
	}
	return m.tr("dashboard.setup.hint")
}

func (m *Model) inlineInstallKey(k tea.KeyPressMsg) (bool, tea.Cmd) {
	if m.page != "overview" || !m.inlineInstallVisible() || m.sidebarOpen || !strings.HasPrefix(m.focus, "setup.") {
		return false, nil
	}
	key := k.String()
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
		case "q", "?", "？", "ctrl+n", "tab", "shift+tab", "1", "2", "3", "4", "5", "6", "7":
			return false, nil
		default:
			return true, nil
		}
	}
	if m.completedInstall != nil {
		switch key {
		case "enter", "space", " ":
			if k.IsRepeat {
				return true, nil
			}
			return true, m.inlineInstallActivate(m.focus)
		}
		return false, nil
	}
	if m.inlineInputActive() {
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
		case "enter":
			return true, m.inlineInstallActivate("setup.install")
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
	case "enter", "space", " ":
		return true, m.inlineInstallActivate(m.focus)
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
		case "done":
			if !m.startingInstalledCore() {
				m.dismissInstallResult()
			}
		case "start":
			if !m.busy {
				cmd := m.setCoreRunning(true)
				m.completedInstall.startRequest = m.id
				m.completedInstall.startError = ""
				m.notification.operation.Inline = true
				return cmd
			}
		}
		return nil
	}
	w.focus = action
	if m.job == "install" {
		if action == "cancel" || action == "details" {
			return m.wizardActivate(action)
		}
		return nil
	}
	if m.busy {
		switch action {
		case "more", "network", "version", "method", "local", "version-input":
		default:
			return nil
		}
	}
	switch action {
	case "more":
		w.more = !w.more
		m.blurInlineInput()
		m.focus = "setup.more"
		if w.more {
			m.focus = "setup.version"
		}
		m.revealContentFocus()
	case "version", "method":
		if w.more && w.step == stepVersion {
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
			m.returnToInstallForm()
			w.more, w.focus, m.focus = true, "method", "setup.method"
			m.revealContentFocus()
		}
	case "network":
		m.openNetwork()
	case "change-route":
		if w.failedKind == "install-check" {
			w.more, w.focus, m.focus = true, "method", "setup.method"
			m.revealContentFocus()
		}
	case "choose-file":
		if w.failedKind == "install-check" {
			return m.beginInlineInstall(true, false)
		}
	case "local", "version-input":
		if m.busy && m.job != "check-update" {
			m.abortLookup()
		}
		m.focus = id
		return m.updateInlineInput(nil)
	case "install", "retry", "resolve", "details":
		if action == "resolve" && w.step == stepVersion && !w.localMode && w.updateCheck.LatestVersion == "" {
			return m.checkInstallVersion()
		}
		if action == "install" && !m.inlineCanInstall() {
			return nil
		}
		cmd := m.wizardActivate(action)
		m.revealContentFocus()
		return cmd
	}
	return nil
}

type inlineInstallDocument struct {
	dashboardBlock
	model *Model
	width int
	clock inlineInstallClock
}

type inlineInstallClock struct {
	x, y  int
	label string
}

func (d *inlineInstallDocument) line(value, color string) {
	d.lines = append(d.lines, strings.Split(wrapText(themed(value, color, panel, false), d.width), "\n")...)
}

func (d *inlineInstallDocument) space() { d.lines = append(d.lines, "") }

func (d *inlineInstallDocument) control(action, label string) {
	id := "setup." + action
	kind := buttonSecondary
	if action == "details" {
		kind = buttonText
	}
	value := renderButton(label, buttonOptions{Kind: kind, Surface: panel,
		Focused: d.model.focus == id, Hovered: d.model.hover == id, Plain: d.model.buttonPlain()})
	row := len(d.lines)
	d.lines = append(d.lines, cellCrop(value, d.width))
	d.targets = append(d.targets, hitRegion{ID: id, Y: row, W: min(d.width, ansi.StringWidth(value)), H: 1})
}

func (d *inlineInstallDocument) field(action string, input textinput.Model, width int) dashboardBlock {
	id := "setup." + action
	if d.model.focus == id {
		input.Focus()
	} else {
		input.Blur()
	}
	return renderInputField(input, inputFieldOptions{ID: id, ClearID: id + ".clear", ClearHovered: d.model.hover == id+".clear", ClearFocused: d.model.focus == id+".clear", Width: min(width, inputFieldMaxWidth), Surface: panel,
		Focused: d.model.focus == id, Hovered: d.model.hover == id, Invalid: input.Err != nil,
		Disabled: (d.model.busy && d.model.job != "check-update") || d.model.quitting})
}

func (d *inlineInstallDocument) buttons(buttons ...wizardButton) {
	d.buttonGroup(buttons, false)
}

func (d *inlineInstallDocument) actionFooter(buttons ...wizardButton) {
	d.space()
	d.line(strings.Repeat("─", d.width), divider)
	d.space()
	d.buttonGroup(buttons, true)
}

func (d *inlineInstallDocument) buttonGroup(buttons []wizardButton, footer bool) {
	line := ""
	for _, button := range buttons {
		id := "setup." + button.ID
		primary := button.ID == "install" || button.ID == "retry" || button.ID == "start"
		kind := buttonSecondary
		if primary {
			kind = buttonPrimary
		} else if footer && button.ID != "more" {
			kind = buttonText
		}
		blocked := button.ID == "install" && !d.model.inlineCanInstall() || d.model.wizard.cancelling && button.ID == "cancel" ||
			button.ID == "start" && d.model.busy || button.ID == "done" && d.model.startingInstalledCore()
		compact := button.ID == "change-route" || button.ID == "choose-file" || button.ID == "resolve"
		label := renderButton(button.Label, buttonOptions{
			Kind: kind, Surface: panel, Compact: compact, Focused: !blocked && d.model.focus == id, Hovered: d.model.hover == id,
			Disabled: blocked && !d.model.busy, Busy: blocked && d.model.busy, Plain: d.model.buttonPlain(),
		})
		label = cellCrop(label, d.width)
		width := ansi.StringWidth(label)
		if line != "" && ansi.StringWidth(line)+width > d.width {
			d.lines = append(d.lines, line)
			line = ""
		}
		if footer && primary {
			line += strings.Repeat(" ", d.width-ansi.StringWidth(line)-width)
		}
		if !blocked {
			d.targets = append(d.targets, hitRegion{ID: id, X: ansi.StringWidth(line), Y: len(d.lines), W: width, H: 1})
		}
		line += label
	}
	if line != "" {
		d.lines = append(d.lines, line)
	}
}

func (m *Model) inlineInstallBody(width int) (string, []hitRegion) {
	card := m.inlineInstallCard(m.navigationOptions(), width)
	return strings.Join(card.lines, "\n"), card.targets
}

func (m *Model) inlineInstallCard(o dashboardOptions, width int) inlineInstallDocument {
	w := m.inlineInstallState()
	title := m.tr("dashboard.overview.service")
	d := inlineInstallDocument{model: m, width: width}
	if m.inlineInstallCompact(width) {
		status, _, color := headerCoreState(o)
		if w.coreInstalled() {
			d.installHeader(w, o, title, bg)
			row := m.installTransferRow(w, "Mihomo", o.Now)
			status, color = row.state, row.stateColor
		} else {
			d.heading(cellCrop(title, width), bg, w, o.Now)
		}
		d.lines = append(d.lines,
			cellCrop(themed("Mihomo   ", text, bg, false)+themed(status, color, bg, false), width),
			themed(cellCrop(m.tr("wizard.enlarge"), width), text, bg, false),
		)
		if w.step == stepInstalling && !w.coreInstalled() {
			d.lines = append(d.lines, themed(cellCrop(m.inlineInstallPhase(w), width), muted, bg, false))
		}
		return d
	}
	d.width = max(1, width-4)
	d.installHeader(w, o, title, panel)
	d.space()
	switch w.step {
	case stepInstalling, stepResult:
		d.installJob(w, o.Now)
	case stepConfirm:
		// An external installation can appear after the initial snapshot. Its
		// replacement still requires the same reviewed plan as core management.
		buttons := []wizardButton{{"back", m.tr("wizard.back")}}
		if w.plan.BlockedReason != "" {
			d.line(clean(m.locale.Diagnostic(w.plan.BlockedReason, w.plan.BlockedDiagnostic)), errorColor)
		} else {
			d.line(m.tr("wizard.replace_summary"), warning)
			d.line(w.plan.ExistingVersion+" → "+w.plan.Release.Version, text)
			buttons = append(buttons, wizardButton{"install", m.tr("wizard.install")})
		}
		d.buttons(buttons...)
	default:
		d.installOptions(o)
	}
	d.lines = overviewSurface(d.lines, width, len(d.lines)+2, o)
	if d.clock.label != "" {
		d.clock.x += 2
		d.clock.y++ // Match the card surface's top and side padding.
	}
	for i := range d.targets {
		if width >= 4 {
			d.targets[i].X += 2
			d.targets[i].Y++
		}
	}
	return d
}
