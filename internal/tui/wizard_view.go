package tui

import (
	"fmt"
	"runtime"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type wizardButton struct{ ID, Label string }
type wizardDocument struct {
	locale   i18n.Localizer
	lines    []string
	targets  []layout.Region
	width    int
	hover    string
	plain    bool
	busy     bool
	disabled func(string) bool

	// End of the focused row, including any caption below its input.
	focusedRowEnd int
	// Framed option list in document coordinates, before viewport clipping.
	optionList layout.Region
}

func (d *wizardDocument) tr(id string, args ...any) string { return d.locale.T(id, args...) }

func wizardStepLabel(locale i18n.Localizer, step wizardStep) string {
	switch step {
	case stepCore:
		return locale.T("wizard.step.core")
	case stepUpdate:
		return locale.T("core_update.title")
	case stepVersion:
		return locale.T("wizard.step.version")
	case stepConfirm, stepRemoveCore:
		return locale.T("wizard.step.confirm")
	case stepInstalling:
		return locale.T("wizard.step.installing")
	case stepResult:
		return locale.T("wizard.step.result")
	default:
		return layout.Clean(string(step))
	}
}

func (d *wizardDocument) line(s string) {
	d.lines = append(d.lines, strings.Split(layout.Wrap(s, d.width), "\n")...)
}
func (d *wizardDocument) space() { d.lines = append(d.lines, "") }
func (d *wizardDocument) label(s string) {
	d.line(theme.Render(lipgloss.NewStyle().Bold(true).Render(s), theme.Foreground, modalBackground, false))
}
func (d *wizardDocument) control(id, label, focused string) {
	blocked := d.disabled != nil && d.disabled(id)
	if id != "reinstall" {
		kind := components.ButtonModalSecondary
		if id == "details" || id == "url-preview" || strings.HasPrefix(id, "terminal.copy") {
			kind = components.ButtonText
		} else if id == "remove-core" {
			kind = components.ButtonDanger
		}
		value := components.Button(label, components.ButtonOptions{
			Kind: kind, Surface: modalBackground, Focused: id == focused, Hovered: id == d.hover,
			Disabled: blocked && !d.busy, Busy: blocked && d.busy, Plain: d.plain,
		})
		y := len(d.lines)
		d.lines = append(d.lines, layout.Crop(value, d.width))
		if !blocked {
			d.targets = append(d.targets, layout.Region{ID: id, Y: y, W: min(d.width, ansi.StringWidth(value)), H: 1})
		}
		return
	}
	prefix := "  "
	color, background := theme.Foreground, modalBackground
	if strings.HasPrefix(label, "[x]") {
		color, background = theme.SelectionForeground, theme.SelectionBackground
	}
	if id == focused {
		prefix = "› "
		color, background = theme.Focus, modalBackground
	}
	y := len(d.lines)
	value := prefix + label
	if id == d.hover && id != focused {
		background = theme.HoverBackground
		value = lipgloss.NewStyle().Underline(true).Render(value)
	}
	if blocked {
		color, background = theme.Disabled, modalBackground
		value += d.tr("wizard.busy_suffix")
	}
	d.line(theme.Render(value, color, background, false))
	if !blocked {
		d.targets = append(d.targets, layout.Region{ID: id, Y: y, W: d.width, H: len(d.lines) - y})
	}
}
func (d *wizardDocument) field(id, label string, input *textinput.Model, focus string) {
	labelColor := theme.Muted
	if input.Err != nil {
		labelColor = theme.Error
		label += d.tr("wizard.invalid_suffix")
	}
	if len(d.lines) > 0 && d.lines[len(d.lines)-1] != "" {
		d.space()
	}
	d.line(theme.Render(label, labelColor, modalBackground, false))
	if id == focus {
		if !input.Focused() {
			input.Focus()
		}
	} else if input.Focused() {
		input.Blur()
	}
	width := min(d.width, components.MaxInputWidth)
	*input = components.PrepareInput(*input, components.InputFieldTextWidth(width, 0, true), modalBackground, input.Err != nil)
	blocked := d.disabled != nil && d.disabled(id)
	clearGlyph := ""
	if id == "prefix" || id == "proxy-url" {
		clearGlyph = "×"
	}
	field := components.InputField(*input, components.InputFieldOptions{ID: id, ClearID: id + ".clear", ClearGlyph: clearGlyph, ClearHovered: d.hover == id+".clear", ClearFocused: focus == id+".clear", Width: width, Surface: modalBackground,
		Focused: id == focus, Hovered: id == d.hover, Invalid: input.Err != nil, Disabled: blocked})
	for _, hit := range field.Targets {
		hit.Y += len(d.lines)
		d.targets = append(d.targets, hit)
	}
	d.lines = append(d.lines, field.Lines...)
	d.space()
}
func checkColor(status string) string {
	switch status {
	case checkPassed:
		return theme.Success
	case checkFailed:
		return theme.Error
	case checkTesting:
		return theme.Info
	default:
		return theme.Muted
	}
}
func (d *wizardDocument) check(label string, state checkState) {
	color := checkColor(state.Status)
	status := state.Status
	switch state.Status {
	case checkNotTested:
		status = d.tr("wizard.check.not_tested")
	case checkTesting:
		status = d.tr("wizard.check.testing")
	case checkNotApplicable:
		status = d.tr("wizard.check.not_applicable")
	case checkPassed:
		status = d.tr("wizard.check.passed")
	case checkFailed:
		status = d.tr("wizard.check.failed")
	}
	d.line(theme.Render(label+": ", theme.Muted, modalBackground, false) + theme.Render(status, color, modalBackground, false))
	if state.Detail != "" {
		d.line(theme.Render(layout.Clean(state.Detail), color, modalBackground, false))
	}
}
func (d *wizardDocument) pair(label, value string) {
	d.line(theme.Render(label+": ", theme.Muted, modalBackground, false) + theme.Render(layout.Clean(value), theme.Foreground, modalBackground, false))
}
func (m *Model) wizardSourceName(cfg download.Config) string {
	return m.tr("wizard.method." + cfg.Normalized().Method)
}
func (m *Model) wizardByteSize(n int64) string {
	if n < 0 {
		return m.tr("wizard.unknown")
	}
	units := []string{"B", "KiB", "MiB", "GiB"}
	v := float64(n)
	i := 0
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f %s", v, units[i])
}

func (m *Model) wizardOperation(operation string) string {
	switch operation {
	case "install", "update", "reinstall":
		return m.tr("wizard.operation." + operation)
	case "use existing":
		return m.tr("wizard.operation.use_existing")
	default:
		return operation
	}
}

func (m *Model) stageLabel(stage string) string {
	switch stage {
	case "query", "download", "extract", "verify", "deploy", "geodata", "restart", "rollback", "done":
		return m.tr("wizard.stage." + stage)
	default:
		return layout.Clean(stage)
	}
}

func (m *Model) wizardFailedStage(stage string) string {
	// Legacy test fixtures and already-built documents can still contain an
	// English label. New operation results retain the stable stage identifier.
	for _, id := range []string{"query", "download", "extract", "verify", "deploy", "restart", "rollback", "done"} {
		if stage == id || stage == stageLabel(id) {
			return m.stageLabel(id)
		}
	}
	return stage
}

func (m *Model) wizardControlDisabled(id string) bool {
	if m.job == "save-network" {
		return true
	}
	if id == "test" && m.job == "network" {
		return false
	}
	if m.busy {
		switch id {
		case "test", "resolve", "retry", "continue", "install", "reinstall", "check-update", "upgrade":
			return true
		}
	}
	return m.wizard.cancelling && id == "cancel"
}
func (m *Model) wizardDocument(width int) (wizardDocument, []wizardButton, string) {
	w := &m.wizard
	d := wizardDocument{locale: m.locale, width: max(1, width), hover: m.hover, plain: m.buttonPlain(), busy: m.busy, disabled: m.wizardControlDisabled}
	title := m.tr("wizard.title")
	if w.upgrading {
		title = m.tr("core_update.title")
	}
	if w.networkOpen {
		return m.downloadDocument(d)
	}
	switch w.step {
	case stepRemoveCore:
		return m.coreRemovalDocument(d)
	case stepUpdate:
		return m.coreUpdateDocument(d)
	case stepCore:
		title = m.tr("wizard.manage.title")
		existing := m.snapshot.Version
		if existing == "" {
			existing = m.tr("wizard.unknown")
		}
		d.pair(m.tr("wizard.installed_version"), existing)
		if m.snapshot.Service.Active {
			running := m.snapshot.RunningVersion
			if running == "" {
				running = m.tr("wizard.running_unknown")
			}
			d.pair(m.tr("wizard.running_version"), running)
			if elapsed, ok := corestatus.Uptime(m.snapshot.Service, time.Now()); ok && m.snapshotReady && m.snapshot.ServiceError == "" {
				d.pair(m.tr("wizard.uptime"), corestatus.FormatUptime(elapsed))
			}
		}
		d.pair(m.tr("wizard.platform_detected"), runtime.GOOS+"/"+release.RecommendedVariant())
		d.pair(m.tr("dashboard.setup.manager"), m.installManagerLabel())
		d.space()
		d.line(m.tr("core_update.read_only"))
		d.space()
		d.control("network", m.tr("wizard.network.title"), w.focus)
		d.control("manual-install", m.tr("wizard.manual_install"), w.focus)
		d.space()
		if issue := m.coreRemovalIssue(); issue != "" {
			d.label(m.tr("settings.remove"))
			d.line(issue)
		} else {
			d.control("remove-core", m.tr("settings.remove"), w.focus)
		}
		return d, []wizardButton{{"cancel", m.tr("wizard.back")}, {"check-update", m.tr("core_update.check")}}, title
	case stepVersion:
		existing := m.snapshot.Version
		if existing == "" {
			existing = m.tr("wizard.not_installed")
		}
		d.pair(m.tr("wizard.installed_version"), existing)
		d.pair(m.tr("wizard.platform_detected"), runtime.GOOS+"/"+release.RecommendedVariant())
		if m.height >= 20 {
			d.space()
		}
		if w.localMode {
			d.field("local", m.tr("wizard.local.executable"), &w.local, w.focus)
			d.line(m.tr("wizard.local.version_check"))
			if m.busy {
				d.line(m.spinner.View() + " " + layout.Clean(m.message))
			}
		} else {
			mode := m.tr("wizard.version.latest")
			if w.specific {
				mode = m.tr("wizard.version.specific")
			}
			d.control("version-mode", mode, w.focus)
			if w.specific {
				d.field("version-input", m.tr("wizard.version.identifier"), &w.version, w.focus)
			}
			if m.busy {
				d.line(m.spinner.View() + " " + layout.Clean(m.message))
			} else {
				version := w.updateCheck.LatestVersion
				if w.release.Version != "" {
					version = w.release.Version
				}
				if w.specific {
					version = w.release.Version
				}
				if version != "" {
					d.pair(m.tr("wizard.version.recommended"), version)
				} else if w.err == "" {
					d.line(m.tr("wizard.version.pending"))
				}
			}
			d.control("resolve", m.tr("wizard.version.check_again"), w.focus)
			d.line(m.tr("wizard.device_auto"))
		}
		if w.err != "" {
			d.space()
			d.line(theme.Render(layout.Clean(w.err), theme.Error, modalBackground, false))
		}
		d.space()
		localLabel := m.tr("wizard.local.choose")
		if w.localMode {
			localLabel = m.tr("wizard.local.selected")
		}
		d.control("local-mode", localLabel, w.focus)
		if m.snapshot.Installed {
			mark := "[ ]"
			if w.reinstall {
				mark = "[x]"
			}
			d.control("reinstall", mark+m.tr("wizard.reinstall"), w.focus)
		}
		d.control("network", m.tr("wizard.network.title"), w.focus)
		if m.height >= 24 {
			d.line(m.tr("wizard.network.summary", m.wizardSourceName(w.cfg)))
		}
		if w.release.Asset != "" {
			d.control("details", map[bool]string{false: m.tr("wizard.details_show"), true: m.tr("wizard.details_hide")}[w.details], w.focus)
			if w.details {
				d.pair(m.tr("wizard.asset"), w.release.Asset)
				d.pair(m.tr("wizard.verification"), m.tr("wizard.verification.download"))
				d.line(m.tr("wizard.verification.no_signature"))
			}
		}
		d.space()
		if m.snapshot.Installed {
			d.line(m.tr("wizard.replace_summary"))
		} else {
			d.line(m.tr("wizard.install_summary"))
		}
		install := m.tr("wizard.download_install")
		if w.localMode {
			install = m.tr("wizard.install")
		}
		return d, []wizardButton{{"back", m.tr("wizard.back")}, {"install", install}}, title
	case stepConfirm:
		p := w.plan
		d.label(m.tr("wizard.review"))
		d.space()
		d.pair(m.tr("wizard.step.core"), "Mihomo")
		d.pair(m.tr("wizard.step.version"), p.Release.Version)
		platform := p.Release.Platform
		if platform == "" {
			platform = runtime.GOOS + "/" + runtime.GOARCH
		}
		d.pair(m.tr("wizard.platform"), platform)
		d.pair(m.tr("dashboard.setup.manager"), m.installManagerLabel())
		d.pair(m.tr("wizard.asset"), p.Release.Asset)
		d.pair(m.tr("wizard.install_path"), p.ActualPath)
		current := p.ExistingVersion
		if current == "" {
			current = m.tr("wizard.none")
		}
		d.pair(m.tr("wizard.existing_version"), current)
		if p.RunningVersion != "" {
			d.pair(m.tr("wizard.running_current"), p.RunningVersion)
		}
		d.pair(m.tr("wizard.operation"), m.wizardOperation(p.Operation))
		if p.DiskKnown {
			d.pair(m.tr("wizard.disk_space"), m.wizardByteSize(int64(p.FreeBytes)))
		} else {
			d.pair(m.tr("wizard.disk_space"), m.tr("wizard.disk_unknown"))
		}
		d.pair(m.tr("wizard.permissions"), m.tr("wizard.permissions_current"))
		d.pair(m.tr("wizard.download_source"), m.wizardSourceName(w.cfg))
		if p.Local != "" {
			d.pair(m.tr("wizard.binary_source"), m.tr("wizard.local.verification"))
		} else {
			d.pair(m.tr("wizard.verification"), m.tr("wizard.verification.download"))
			d.line(m.tr("wizard.verification.no_signature"))
		}
		for _, s := range p.Warnings {
			d.line(theme.Render(layout.Clean(m.localizeDetail(s)), theme.Warning, modalBackground, false))
		}
		if p.ExistingVersion != "" && p.ExistingVersion == p.Release.Version {
			mark := "[ ]"
			if w.reinstall {
				mark = "[x]"
			}
			d.control("reinstall", mark+m.tr("wizard.reinstall"), w.focus)
		}
		d.space()
		d.control("network", m.tr("wizard.network.title"), w.focus)
		d.line(m.tr("wizard.confirm_boundary"))
		if p.BlockedReason != "" {
			d.space()
			d.line(theme.Render(m.tr("wizard.cannot_install", layout.Clean(m.locale.Diagnostic(p.BlockedReason, p.BlockedDiagnostic))), theme.Error, modalBackground, false))
		}
		if w.err != "" {
			d.line(theme.Render(layout.Clean(w.err), theme.Error, modalBackground, false))
		}
		install := m.tr("wizard.install")
		if p.Operation == "use existing" {
			install = m.tr("wizard.use_existing")
		}
		buttons := []wizardButton{{"back", m.tr("wizard.back")}}
		if p.BlockedReason == "" {
			buttons = append(buttons, wizardButton{"install", install})
		}
		return d, buttons, title
	case stepInstalling:
		label := m.stageLabel(w.progress.Stage)
		if w.cancelling {
			label = m.tr("wizard.cancelling")
		}
		d.label(label)
		d.space()
		if w.upgrading {
			d.pair(m.tr("wizard.step.version"), w.updateCheck.LatestVersion)
		} else {
			d.pair(m.tr("wizard.step.version"), w.plan.Release.Version)
			d.pair(m.tr("wizard.asset"), w.plan.Release.Asset)
		}
		if w.progress.Stage == "download" || w.progress.Stage == "geodata" {
			summary := m.wizardByteSize(w.progress.Downloaded)
			if w.progress.Total > 0 {
				summary += " / " + m.wizardByteSize(w.progress.Total) + fmt.Sprintf("  %.1f%%", min(100, float64(w.progress.Downloaded)*100/float64(w.progress.Total)))
			} else {
				summary += m.tr("wizard.total_unknown")
			}
			d.line(summary)
			d.pair(m.tr("wizard.speed"), m.wizardByteSize(int64(w.progress.BytesPerSecond))+"/s")
			if w.progress.Total > 0 {
				count := min(36, max(1, width-4))
				filled := int(min(float64(count), float64(w.progress.Downloaded)*float64(count)/float64(w.progress.Total)))
				d.line(theme.Render(strings.Repeat("━", filled), theme.Info, modalBackground, false) + theme.Render(strings.Repeat("─", count-filled), theme.Border, modalBackground, false))
			} else {
				d.line(m.spinner.View() + m.tr("wizard.download_unknown"))
			}
		}
		d.space()
		d.line(layout.Clean(m.localizeDetail(w.progress.Detail)))
		if w.progress.Stage == "geodata" {
			d.line(m.tr("geo.install.cancelHint"))
		} else {
			d.line(m.tr("wizard.cancel_boundary"))
		}
		d.control("details", map[bool]string{false: m.tr("wizard.details_show"), true: m.tr("wizard.details_hide")}[w.details], w.focus)
		if w.details {
			d.space()
			for _, s := range w.logs {
				d.line(theme.Render(layout.Clean(s), theme.Muted, modalBackground, false))
			}
		}
		return d, []wizardButton{{"cancel", m.tr("wizard.cancel")}}, title
	case stepResult:
		if w.upgrading {
			return m.coreUpgradeResultDocument(d)
		}
		if w.err != "" {
			d.line(theme.Render(m.tr("wizard.incomplete"), theme.Error, modalBackground, false))
			d.pair(m.tr("wizard.failed_stage"), m.wizardFailedStage(w.failedStage))
			d.line(theme.Render(layout.Clean(w.err), theme.Error, modalBackground, false))
			d.space()
			d.line(m.tr("wizard.retry_boundary"))
			d.control("network", m.tr("wizard.network.title"), w.focus)
			d.control("details", map[bool]string{false: m.tr("wizard.details_view"), true: m.tr("wizard.details_hide")}[w.details], w.focus)
			if w.details {
				for _, s := range w.logs {
					d.line(theme.Render(layout.Clean(s), theme.Muted, modalBackground, false))
				}
			}
			return d, []wizardButton{{"done", m.tr("wizard.overview")}, {"retry", m.tr("wizard.retry")}}, title
		}
		d.line(theme.Render(m.tr("wizard.installed"), theme.Success, modalBackground, false))
		if geo := w.result.GeoData; geo != nil {
			d.line(geo.Summary(m.locale))
		}
		d.pair(m.tr("wizard.installed_version"), w.result.InstalledVersion)
		d.pair(m.tr("wizard.install_path"), w.result.ActualPath)
		d.pair(m.tr("wizard.operation"), m.wizardOperation(w.result.Operation))
		if w.result.RunningVersion != "" {
			d.pair(m.tr("wizard.running_current"), w.result.RunningVersion)
			if w.result.RestartRequired {
				d.line(m.tr("wizard.restart_required"))
			}
		} else if m.snapshot.Service.Active {
			d.line(m.tr("wizard.running_preserved"))
		} else {
			d.line(m.tr("wizard.stopped"))
		}
		d.line(m.tr("wizard.validated"))
		d.space()
		d.control("import", m.tr("wizard.import"), w.focus)
		return d, []wizardButton{{"done", m.tr("wizard.done")}}, title
	}
	return d, []wizardButton{{"cancel", m.tr("wizard.back")}}, title
}

func (m *Model) renderWizard(base string) (string, []layout.Region) {
	w := &m.wizard
	// A bounded modal needs both its minimum width and minimum height. A wide,
	// short terminal uses the same single-column document without a background.
	modal := m.canFloatDocument()
	boxW, boxH := m.width, m.modalHeight()
	if modal {
		boxW = min(86, m.width-12)
		boxH = min(33, m.height-4)
	}
	if boxW < 24 || boxH < 10 {
		w.controls = nil
		title := wizardStepLabel(m.locale, w.step)
		if w.networkOpen {
			title = m.tr("wizard.network.title")
		}
		lines := []string{logo + " · " + title, m.resizeDialogMessage()}
		if w.cancelling {
			lines = append(lines, m.tr("wizard.cancelling_progress"))
		}
		if w.progress.Stage != "" {
			lines = append(lines, m.stageLabel(w.progress.Stage))
		}
		surface := m.newModalSurface(boxW, boxH)
		for y, line := range lines {
			surface.Put(0, y, layout.Crop(line, boxW))
		}
		return surface.Render(base), nil
	}
	innerW := boxW - 2*components.DialogInset
	doc, buttons, title := m.wizardDocument(innerW)
	footer := m.wizardFooter(buttons, innerW)
	footerH := len(footer.Lines)
	if modal {
		boxH = min(boxH, len(doc.lines)+footerH+7)
	}
	bodyY := 5
	if boxH < 16 {
		bodyY = 2
	}
	bodyH := max(1, boxH-bodyY-footerH-2)
	w.controls = nil
	for _, r := range doc.targets {
		if w.networkOpen && strings.HasPrefix(r.ID, "method-") && r.ID != "method-"+w.draft.Normalized().Method {
			continue // The arrow keys navigate the tab strip as one focus stop.
		}
		// The clear button wins overlapping mouse hits, but follows the
		// text field in the keyboard reading order.
		last := len(w.controls) - 1
		if w.networkOpen && last >= 0 && w.controls[last] == r.ID+".clear" {
			w.controls[last], r.ID = r.ID, w.controls[last]
		}
		w.controls = append(w.controls, r.ID)
	}
	for _, hit := range footer.Targets {
		w.controls = append(w.controls, hit.ID)
	}
	if w.reveal {
		for _, r := range doc.targets {
			if r.ID == w.focus {
				if r.Y < w.scroll {
					w.scroll = r.Y
				}
				if r.Y+r.H > w.scroll+bodyH {
					w.scroll = r.Y + r.H - bodyH
				}
			}
		}
		w.reveal = false
	}
	w.scroll = max(0, min(w.scroll, max(0, len(doc.lines)-bodyH)))
	surface := m.newModalSurface(boxW, boxH)
	surface.Put(components.DialogInset, 1, lipgloss.NewStyle().Bold(true).Render(layout.Crop(title, innerW)))
	step := wizardStepLabel(m.locale, w.step)
	if w.networkOpen {
		step = m.tr("wizard.network.subtitle")
		if ansi.StringWidth(step) > innerW {
			step = m.tr("wizard.network.subtitle_short")
		}
	}
	if bodyY == 5 {
		surface.Put(components.DialogInset, 2, theme.Render(layout.Crop(step, innerW), theme.Muted, modalBackground, false))
		surface.Divider(3)
	}
	for i := 0; i < bodyH && w.scroll+i < len(doc.lines); i++ {
		surface.Put(components.DialogInset, bodyY+i, layout.Pad(doc.lines[w.scroll+i], innerW))
	}
	var hits []layout.Region
	for _, r := range doc.targets {
		r.X += components.DialogInset
		r.Y += bodyY - w.scroll
		if clipped, ok := layout.Clip(r, components.DialogInset, bodyY, innerW, bodyH); ok {
			hits = append(hits, surface.Screen(clipped))
		}
	}
	footerY := boxH - footerH - 1
	surface.Divider(footerY - 1)
	hits = append(hits, surface.PutBlock(components.DialogInset, footerY, footer)...)
	if len(doc.lines) > bodyH {
		surface.Put(boxW-components.DialogInset, bodyY+bodyH-1, theme.Render("↕", theme.Info, modalBackground, false))
	}
	return surface.Render(base), hits
}

func (m *Model) wizardFooter(buttons []wizardButton, width int) layout.Block {
	w := &m.wizard
	var actions []components.FooterButton
	for _, b := range buttons {
		kind := components.ButtonSecondary
		switch b.ID {
		case "confirm-removal":
			kind = components.ButtonDangerConfirm
		case "continue", "install", "upgrade", "save-network", "retry":
			kind = components.ButtonPrimary
		case "check-update":
			kind = components.ButtonPrimary
			for _, other := range buttons {
				if other.ID == "upgrade" {
					kind = components.ButtonSecondary
				}
			}
		case "done":
			if w.err == "" {
				kind = components.ButtonPrimary
			}
		}
		blocked := m.wizardControlDisabled(b.ID)
		action := m.modalButton(b.ID, b.Label, kind, w.focus)
		action.Options.Disabled, action.Options.Busy = blocked && !m.busy, blocked && m.busy
		actions = append(actions, action)
	}
	return components.FooterButtons(width, actions...)
}
