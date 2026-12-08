package tui

import (
	"path/filepath"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const replacementSourceID = "version"

func (m *Model) beginCoreReplacement(local bool) tea.Cmd {
	w := &m.wizard
	w.replacing = true
	w.version.Reset()
	w.local.Reset()
	source := "specific"
	if local || m.snapshot.ReleaseDownloadDiagnostic != nil {
		source = "local"
	}
	w.step = stepVersion
	w.updateCheck = app.CoreUpdateCheck{}
	m.selectReplacementSource(source)
	return textinput.Blink
}

func (m *Model) replacementSourceMenuAvailable() bool {
	w := &m.wizard
	return w.open && w.step == stepVersion && !w.networkOpen && !m.busy &&
		!m.quitting && m.snapshot.ReleaseDownloadDiagnostic == nil
}

func (m *Model) openReplacementSourceMenu() {
	if m.menu.IsOpen() || !m.replacementSourceMenuAvailable() {
		return
	}
	for _, target := range m.targets {
		if target.ID == replacementSourceID {
			m.installDropdown(replacementSourceID).Show(&m.menu, target)
			return
		}
	}
}

func (m *Model) selectReplacementSource(source string) {
	w := &m.wizard
	w.local.Blur()
	w.version.Blur()
	w.localMode, w.specific = source == "local", source == "specific"
	w.reinstall, w.installRequested = false, false
	w.release, w.plan = release.Info{}, app.InstallPlan{}
	w.err, w.failedKind = "", ""
	w.focus, w.scroll, w.reveal = replacementSourceID, 0, true
	switch source {
	case "specific":
		w.focus = "version-input"
	case "local":
		w.focus = "local"
	}
}

func (m *Model) replacementSourceReady() bool {
	w := &m.wizard
	switch {
	case w.localMode:
		return filepath.IsAbs(strings.TrimSpace(w.local.Value()))
	case m.snapshot.ReleaseDownloadDiagnostic != nil:
		return false
	case w.specific:
		return strings.TrimSpace(w.version.Value()) != ""
	default:
		return true
	}
}

func (m *Model) replacementReview(d wizardDocument) (wizardDocument, []wizardButton, string) {
	w, p := &m.wizard, m.wizard.plan
	title := m.tr("wizard.replace_title")
	buttons := []wizardButton{{"back", m.tr("wizard.back")}}
	if p.ExistingVersion != "" && p.Release.Version != "" {
		target := theme.Render(layout.Clean(p.Release.Version), theme.Accent, modalBackground, false)
		d.line(layout.Clean(p.ExistingVersion) + " → " + target)
	}
	switch {
	case p.BlockedReason != "":
		message := m.locale.Diagnostic(p.BlockedReason, p.BlockedDiagnostic)
		d.line(theme.Render(layout.Clean(message), theme.Error, modalBackground, false))
	case p.ExistingVersion == "":
		d.line(m.tr("core_update.not_installed"))
	case p.Operation == "use existing":
		d.line(m.tr("wizard.replace_same_version"))
	case p.ServiceActive:
		d.line(theme.Render(m.tr("wizard.replace_after_restart"), theme.Warning, modalBackground, false))
	default:
		d.line(m.tr("wizard.replace_on_start"))
	}
	if p.ExistingVersion != "" && p.ExistingVersion == p.Release.Version {
		d.space()
		mark := "[ ] "
		if w.reinstall {
			mark = "[x] "
		}
		d.control("reinstall", mark+m.tr("wizard.reinstall_same_version"), w.focus)
	}
	if m.busy {
		d.line(m.spinner.View() + " " + m.tr("wizard.preflight.checking"))
		return d, buttons, title
	}
	if !m.wizardControlDisabled("install") {
		buttons = append(buttons, wizardButton{"install", m.tr("wizard.confirm_replace")})
	}
	return d, buttons, title
}
