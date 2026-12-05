package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"
	"github.com/nelvko/lazyclash/internal/app"
)

type keepAliveReview struct {
	setting, value string
	confirmation   app.KeepAliveRestartConfirmation
}

// Preparation can finish after the user leaves Settings or cancels the job.
func (m *Model) reviewSettingChange(result resultMsg, cancelled bool) {
	op := m.notification.operation
	if i := m.notification.itemIndex(op.ID, op.Key); i >= 0 && m.notification.items[i].Kind == "working" {
		m.dismissNotificationID(m.notification.items[i].ID)
	}
	if cancelled || !m.pageSelectionMenuAvailable("settings") || m.menu.open || !m.snapshot.Installed {
		return
	}
	p := newPortsState()
	if plan := result.lanReview; plan != nil {
		if m.settingsTab != accessTab || m.snapshot.RuntimeSettings.AllowLAN != plan.Current.AllowLAN {
			return
		}
		p.kind, p.plan = "lan", *plan
		p.lanExposure = unrestrictedLAN(plan.Proposed)
	} else {
		p.kind, p.keepAlive = "keepalive", result.keepAliveReview
	}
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
