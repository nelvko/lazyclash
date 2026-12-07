package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
)

// All six editors use the effective settings from backend preparation, including
// changes outside the visible fields (for example, publishing GEO data).
func settingsSaveWarnings(plan app.RuntimeSettingsPlan) []string {
	before, after := plan.Current, plan.Proposed
	var warnings []string
	if plan.RestartRequired {
		warnings = append(warnings, "ports.restart_warning")
	}
	if plan.SecretChanged {
		warnings = append(warnings, "ports.replaceKey")
	}
	opensLAN := hasOpenLANProxy(after) && !hasOpenLANProxy(before)
	if opensLAN {
		warnings = append(warnings, "ports.openLAN")
	}
	if hasProxyListener(before) && !hasProxyListener(after) {
		warnings = append(warnings, "ports.lastListener")
	}
	if (before.LANAllowedIPs != after.LANAllowedIPs || before.LANDisallowedIPs != after.LANDisallowedIPs) &&
		after.DeniesAllSources() && !before.DeniesAllSources() {
		warnings = append(warnings, "ports.denyAllSources")
	}
	beforeAuth := before.ProxyUserCount > 0 && !before.SkipsAuthForAllSources()
	afterAuth := after.ProxyUserCount > 0 && !after.SkipsAuthForAllSources()
	switch {
	case !beforeAuth && afterAuth:
		warnings = append(warnings, "ports.requireAuth")
	case before.ProxyUserCount > 0 && after.ProxyUserCount == 0:
		warnings = append(warnings, "ports.lastUser")
	case beforeAuth && !afterAuth && !opensLAN:
		warnings = append(warnings, "ports.bypassAuth")
	}
	return warnings
}

type keepAliveReview struct {
	setting, value string
	confirmation   app.KeepAliveRestartConfirmation
}

// Preparation can finish after the user leaves Settings or cancels the job.
func (m *Model) reviewKeepAliveChange(review *keepAliveReview, cancelled bool) {
	op := m.notification.operation
	if i := m.notification.itemIndex(op.ID, op.Key); i >= 0 && m.notification.items[i].Kind == "working" {
		m.dismissNotificationID(m.notification.items[i].ID)
	}
	if cancelled || !m.pageSelectionMenuAvailable("settings") || m.menu.IsOpen() || !m.snapshot.Installed {
		return
	}
	p := newPortsState()
	p.kind, p.keepAlive = "keepalive", review
	p.open, p.step, p.focus = true, "review", "ports.cancel"
	p.returnFocus, p.reveal = m.focus, true
	m.ports = p
}

func (m *Model) keepAliveReviewValue(review *keepAliveReview) string {
	if review.setting == "settings.tcpKeepAlive" {
		if review.value == "on" { // Mihomo's setting is disable-keep-alive.
			return m.tr("dashboard.status.disabled")
		}
		return m.tr("dashboard.status.enabled")
	}
	return m.tr("settings.seconds", review.value)
}

func (m *Model) applyReviewedKeepAlive() tea.Cmd {
	review, backend := m.ports.keepAlive, m.backend
	m.closePorts()
	label := m.tr(review.setting)
	return m.begin(m.tr("settings.coreSaving", label), m.tr("settings.coreSaved", label), func(ctx context.Context) error {
		return backend.ConfirmKeepAliveSetting(ctx, review.confirmation)
	}, notificationOperation{Key: review.setting, Context: label})
}
