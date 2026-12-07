package tui

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type inlineVersionMsg struct {
	ctx   context.Context
	check app.CoreUpdateCheck
	err   error
}

func (m *Model) stopInlineVersionCheck() {
	if m.inlineVersionCancel != nil {
		m.inlineVersionCancel()
		m.inlineVersionCtx, m.inlineVersionCancel = nil, nil
	}
}

func (m *Model) acceptInlineVersion(v inlineVersionMsg) {
	if v.ctx != m.inlineVersionCtx || m.inlineVersionCtx == nil {
		return
	}
	m.stopInlineVersionCheck()
	w := &m.wizard
	if !w.inline || w.networkOpen || w.step != stepVersion || w.localMode || w.specific || m.snapshot.Installed || m.quitting {
		return
	}
	w.updateCheck = v.check
	if v.err != nil {
		w.err, w.failedKind = m.localizeError(v.err), "install-check"
		if m.inlineInstallFocused() && m.focus == "setup.install" {
			m.focus = "setup.resolve"
			m.revealContentFocus()
		}
	}
}

func (m *Model) checkCoreUpdate() tea.Cmd {
	if m.busy {
		return nil
	}
	w := &m.wizard
	w.updateMode, w.upgrading = true, false
	w.installRequested = false
	w.step, w.focus, w.scroll, w.reveal = stepUpdate, "cancel", 0, true
	return m.queryCoreVersion("check-update", "")
}

func (m *Model) checkInstallVersion(operation ...notificationOperation) tea.Cmd {
	if m.busy || m.installPlatformUnavailable() || m.snapshot.ReleaseDownloadDiagnostic != nil {
		return nil
	}
	w := &m.wizard
	if w.inline && !w.localMode && m.inlineRouteChanged() {
		return nil
	}
	if w.inline && !w.installRequested && m.inlineVersionCtx != nil {
		return nil
	}
	if w.inline && m.focus == "setup.resolve" {
		// Retry disappears while checking. Use the same focus as the initial query.
		m.focus = "setup.install"
	}
	w.updateMode, w.upgrading = false, false
	w.step, w.focus, w.reveal = stepVersion, "install", true
	w.release, w.plan = release.Info{}, app.InstallPlan{}
	if w.inline && !w.installRequested {
		w.updateCheck, w.err, w.failedKind, w.refreshError = app.CoreUpdateCheck{}, "", "", ""
		ctx, cancel := context.WithCancel(m.ctx)
		m.inlineVersionCtx, m.inlineVersionCancel = ctx, cancel
		backend, cfg := m.backend, w.cfg
		return func() tea.Msg {
			check, err := readCoreVersion(ctx, backend, mihomo.ChannelStable, cfg, "install-check")
			return inlineVersionMsg{ctx: ctx, check: check, err: err}
		}
	}
	m.stopInlineVersionCheck()
	return m.queryCoreVersion("install-check", mihomo.ChannelStable, operation...)
}

// Installation and upgrades share the same read-only version query. Only an
// explicit install action proceeds from this observation to asset resolution.
func (m *Model) queryCoreVersion(kind string, channel mihomo.Channel, operation ...notificationOperation) tea.Cmd {
	w := &m.wizard
	w.updateCheck, w.err, w.failedKind, w.refreshError = app.CoreUpdateCheck{}, "", "", ""
	ctx := m.newJob("check-update", operation...)
	id, backend, cfg := m.id, m.backend, w.cfg
	m.message = m.tr("core_update.checking")
	return tea.Batch(func() tea.Msg {
		check, err := readCoreVersion(ctx, backend, channel, cfg, kind)
		return wizardMsg{id: id, kind: kind, updateCheck: check, err: err}
	}, m.spinner.Tick)
}

func readCoreVersion(ctx context.Context, backend Backend, channel mihomo.Channel, cfg download.Config, kind string) (app.CoreUpdateCheck, error) {
	check, err := backend.CheckUpdate(ctx, channel, cfg)
	if err == nil && kind == "install-check" && check.LatestVersion == "" {
		err = diagnostic.New("diagnostic.release.versionChoice", "choose latest or a stable Mihomo version such as v1.19.33")
	}
	return check, err
}

func (m *Model) updateStatusLabel(status mihomo.UpdateStatus) string {
	switch status {
	case mihomo.UpdateCurrent:
		return m.tr("core_update.current")
	case mihomo.UpdateAvailable:
		return m.tr("core_update.available")
	case mihomo.UpdateAhead:
		return m.tr("core_update.ahead")
	case mihomo.UpdateIncomparable:
		return m.tr("core_update.incomparable")
	case mihomo.UpdateNotInstalled:
		return m.tr("core_update.not_installed")
	case mihomo.UpdateUnavailable:
		return m.tr("core_update.unavailable")
	default:
		return ""
	}
}

func (m *Model) coreUpdateDocument(d wizardDocument) (wizardDocument, []wizardButton, string) {
	w := &m.wizard
	compact := m.height < 20
	if !compact {
		d.label(m.tr("core_update.review"))
	}
	if m.busy {
		d.line(m.spinner.View() + " " + m.tr("core_update.checking"))
		return d, []wizardButton{{"cancel", m.tr("wizard.cancel")}}, m.tr("core_update.title")
	}
	buttons := []wizardButton{{"back", m.tr("wizard.back")}, {"check-update", m.tr("core_update.check")}}
	c := w.updateCheck
	if !c.CheckedAt.IsZero() {
		installed := c.InstalledVersion
		if installed == "" {
			installed = m.tr("wizard.unknown")
			if c.Status == mihomo.UpdateNotInstalled {
				installed = m.tr("wizard.not_installed")
			}
		}
		d.pair(m.tr("wizard.installed_version"), installed)
		latest := c.LatestVersion
		if latest == "" {
			latest = m.tr("wizard.unknown")
		}
		d.pair(m.tr("core_update.latest"), latest)
		status := m.updateStatusLabel(c.Status)
		if compact && c.Status == mihomo.UpdateAvailable {
			status = m.tr("core_update.available_short")
		}
		d.line(status)
		if c.InstalledError != "" {
			d.line(theme.Render(layout.Clean(m.locale.Diagnostic(c.InstalledError, c.InstalledDiagnostic)), theme.Error, modalBackground, false))
		}
		if c.Status == mihomo.UpdateAvailable && c.Channel == mihomo.ChannelStable {
			confirmation := m.tr("core_update.confirm_short")
			if !compact {
				d.space()
				confirmation = m.tr("core_update.confirm")
			}
			d.line(theme.Render(confirmation, theme.Warning, modalBackground, false))
			buttons = append(buttons, wizardButton{"upgrade", m.tr("core_update.upgrade")})
		}
		d.space()
		d.pair(m.tr("core_update.channel"), string(c.Channel))
		d.pair(m.tr("core_update.checked_at"), c.CheckedAt.Local().Format("2006-01-02 15:04:05 MST"))
	}
	if w.err != "" {
		d.space()
		d.line(theme.Render(layout.Clean(w.err), theme.Error, modalBackground, false))
	}
	d.space()
	d.control("network", m.tr("wizard.network.title"), w.focus)
	d.line(m.tr("core_update.read_only"))
	return d, buttons, m.tr("core_update.title")
}

func (m *Model) coreUpgradeResultDocument(d wizardDocument) (wizardDocument, []wizardButton, string) {
	w := &m.wizard
	buttons := []wizardButton{{"done", m.tr("wizard.done")}}
	if w.err != "" {
		d.line(theme.Render(m.tr("core_update.failed"), theme.Error, modalBackground, false))
		d.pair(m.tr("wizard.failed_stage"), m.wizardFailedStage(w.failedStage))
		d.line(theme.Render(layout.Clean(w.err), theme.Error, modalBackground, false))
		d.line(m.tr("core_update.retry"))
		buttons = append(buttons, wizardButton{"check-update", m.tr("core_update.check")})
	} else {
		d.line(theme.Render(m.tr("core_update.succeeded"), theme.Success, modalBackground, false))
		d.pair(m.tr("wizard.existing_version"), w.upgradeResult.PreviousVersion)
		d.pair(m.tr("wizard.installed_version"), w.upgradeResult.InstalledVersion)
		if w.upgradeResult.Restarted {
			d.line(m.tr("core_update.restarted"))
		} else {
			d.line(m.tr("core_update.stopped"))
		}
	}
	if w.refreshError != "" {
		d.space()
		d.line(theme.Render(w.refreshError, theme.Warning, modalBackground, false))
	}
	if w.details && len(w.logs) > 0 {
		d.space()
		d.line(strings.Join(w.logs, "\n"))
	}
	return d, buttons, m.tr("core_update.title")
}
