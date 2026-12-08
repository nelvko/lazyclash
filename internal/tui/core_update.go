package tui

import (
	"cmp"
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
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
	if m.busy || !m.wizard.open || m.quitting {
		return nil
	}
	w := &m.wizard
	w.upgrading = false
	w.upgradeCheck = app.CoreUpdateCheck{}
	w.installRequested = false
	w.step, w.focus, w.scroll, w.reveal = stepCore, "cancel", 0, true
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
	w.upgrading = false
	w.step, w.focus, w.reveal = stepVersion, "install", true
	w.release, w.plan = release.Info{}, app.InstallPlan{}
	w.updateCheck = app.CoreUpdateCheck{}
	if w.inline && !w.installRequested {
		w.err, w.failedKind, w.refreshError = "", "", ""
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
	w.err, w.failedKind, w.refreshError = "", "", ""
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

func (m *Model) coreUpgradeAvailable() bool {
	check := m.wizard.upgradeCheck
	return !check.CheckedAt.IsZero() && check.Status == mihomo.UpdateAvailable && check.Channel == mihomo.ChannelStable
}

func (m *Model) coreManagementDocument(d wizardDocument) (wizardDocument, []wizardButton, string) {
	w := &m.wizard
	title := m.tr("wizard.manage.title")
	buttons := []wizardButton{{"back", m.tr("wizard.back")}}
	check, s := w.upgradeCheck, m.snapshot
	checked := !check.CheckedAt.IsZero()
	installed := cmp.Or(layout.Clean(s.Version), m.tr("wizard.unknown"))
	if checked {
		installed = cmp.Or(layout.Clean(check.InstalledVersion), m.tr("wizard.unknown"))
		if check.Status == mihomo.UpdateNotInstalled {
			installed = m.tr("wizard.not_installed")
		}
	}
	serviceKnown := m.snapshotReady && !m.snapshotStale && s.ServiceError == "" && s.Service.State != ""
	canUpgrade := m.coreUpgradeAvailable()
	if canUpgrade {
		latest := theme.Render(layout.Clean(check.LatestVersion), theme.Accent, modalBackground, false)
		d.line(installed + " → " + latest + "  " + m.tr("core_update.stable"))
	} else {
		d.pair(m.tr("wizard.installed_version"), installed)
	}
	serviceStatus := m.tr("dashboard.status.unknown")
	if serviceKnown || s.ServiceError != "" {
		serviceStatus, _ = corestatus.Summary(s, m.locale)
	}
	d.pair(m.tr("core_update.service_status"), serviceStatus)
	if serviceKnown && s.Service.Active && s.RunningVersion != installed {
		d.pair(m.tr("wizard.running_version"), cmp.Or(s.RunningVersion, m.tr("wizard.unknown")))
	}
	if canUpgrade {
		impact := "core_update.impact_unknown"
		if serviceKnown {
			switch {
			case s.Service.State == "active" && s.Service.Active:
				impact = "core_update.impact_running"
			case (s.Service.State == "inactive" || s.Service.State == "failed") && !s.Service.Active:
				impact = "core_update.impact_stopped"
			}
		}
		d.line(theme.Render(m.tr(impact), theme.Warning, modalBackground, false))
	} else if checked {
		if check.LatestVersion != "" && check.Status != mihomo.UpdateCurrent {
			d.pair(m.tr("core_update.latest"), check.LatestVersion)
		}
		if status := m.updateStatusLabel(check.Status); status != "" {
			d.line(status)
		}
		if check.InstalledError != "" {
			d.line(theme.Render(layout.Clean(m.locale.Diagnostic(check.InstalledError, check.InstalledDiagnostic)), theme.Error, modalBackground, false))
		}
	}
	if m.busy {
		d.space()
		d.line(m.spinner.View() + " " + m.tr("core_update.checking"))
		return d, []wizardButton{{"cancel", m.tr("wizard.cancel")}}, title
	}
	checkLabel := "core_update.check"
	if w.err != "" {
		d.space()
		d.line(theme.Render(layout.Clean(w.err), theme.Error, modalBackground, false))
		buttons = append(buttons, wizardButton{"network", m.tr("wizard.network.title")})
		checkLabel = "wizard.retry"
	} else if checked {
		checkLabel = "core_update.recheck"
	}
	buttons = append(buttons, wizardButton{"check-update", m.tr(checkLabel)})
	if canUpgrade {
		buttons = append(buttons, wizardButton{"upgrade", m.tr("core_update.upgrade")})
	}
	m.coreMaintenanceActions(&d)
	return d, buttons, title
}

func (m *Model) coreMaintenanceActions(d *wizardDocument) {
	d.space()
	issue := m.coreRemovalIssue()
	if issue != "" && m.wizard.focus == "remove-core" {
		m.wizard.focus = "back"
	}
	button := func(id, label string, kind components.ButtonKind, disabled bool) layout.Block {
		options := m.modalButton(id, label, kind, m.wizard.focus).Options
		options.Disabled = disabled
		face := layout.Crop(components.Button(label, options), d.width)
		block := layout.Block{Lines: []string{face}}
		if !disabled {
			block.Targets = []layout.Region{{ID: id, W: ansi.StringWidth(face), H: 1}}
		}
		return block
	}
	change := button("manual-install", m.tr("wizard.manual_install"), components.ButtonSecondary, false)
	remove := button("remove-core", m.tr("settings.remove")+"…", components.ButtonDanger, issue != "")
	actions := components.Join(1, change, remove)
	if ansi.StringWidth(actions.Lines[0]) > d.width {
		actions = change
		actions.Append(remove)
	}
	body := layout.Block{Lines: d.lines, Targets: d.targets}
	body.Append(actions)
	d.lines, d.targets = body.Lines, body.Targets
	if issue != "" {
		d.line(theme.Render(issue, theme.Muted, modalBackground, false))
	}
}

func (m *Model) coreUpgradeResultDocument(d wizardDocument) (wizardDocument, []wizardButton, string) {
	w := &m.wizard
	buttons := []wizardButton{{"done", m.tr("core_update.done")}}
	if w.upgradeCancelled {
		d.line(m.tr("core_update.cancelled"))
	} else if w.err != "" {
		d.line(theme.Render(m.tr("core_update.failed"), theme.Error, modalBackground, false))
		d.pair(m.tr("wizard.failed_stage"), m.wizardFailedStage(w.failedStage))
		d.line(theme.Render(layout.Clean(w.err), theme.Error, modalBackground, false))
		d.line(m.tr("core_update.retry"))
		buttons = append(buttons, wizardButton{"check-update", m.tr("core_update.recheck")})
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
