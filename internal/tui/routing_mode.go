package tui

import (
	"cmp"
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
)

func observedRoutingMode(s app.Snapshot) string {
	if s.Service.Active && s.ServiceError == "" && s.APIError == "" && s.Mode.Error == "" && mihomo.ValidMode(s.Mode.Actual) {
		return s.Mode.Actual
	}
	return ""
}

func routingModeControl(s app.Snapshot, locale i18n.Localizer) components.SegmentedControl {
	control := components.SegmentedControl{Selected: "mode." + cmp.Or(observedRoutingMode(s), s.Mode.Desired)}
	for _, mode := range []string{"rule", "global", "direct"} {
		control.Items = append(control.Items, components.Segment{ID: "mode." + mode, Label: locale.T("dashboard.mode." + mode)})
	}
	return control
}

func routingModeLabels(s app.Snapshot, locale i18n.Localizer) (saved, running string) {
	label := func(mode string) string {
		if !mihomo.ValidMode(mode) {
			return locale.T("dashboard.status.unknown")
		}
		return dashboardModeLabel(mode, locale)
	}
	return locale.T("dashboard.control.savedMode", label(s.Mode.Desired)),
		locale.T("dashboard.control.runningMode", label(observedRoutingMode(s)))
}

func (m *Model) activateMode(id string) tea.Cmd {
	if m.busy || m.quitting {
		return nil
	}
	mode := strings.TrimPrefix(id, "mode.")
	label := m.tr("dashboard.control.routingMode") + " · " + mode
	if !mihomo.ValidMode(mode) {
		m.prepareNotification(id, label)
		m.failure = m.tr("model.invalid_mode")
		return nil
	}
	if issue := corestatus.ControlIssue(m.snapshot, m.locale); issue != "" {
		m.prepareNotification(id, label)
		m.failure = issue
		return nil
	}
	return m.begin(m.tr("model.applying_mode"), m.tr("model.mode_saved"), func(ctx context.Context) error { return m.backend.SetMode(ctx, mode) }, notificationOperation{Key: id, Context: label})
}
