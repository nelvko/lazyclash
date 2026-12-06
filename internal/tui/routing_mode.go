package tui

import (
	"cmp"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

func observedRoutingMode(s app.Snapshot) string {
	if s.Service.Active && s.ServiceError == "" && s.APIError == "" && s.Mode.Error == "" && mihomo.ValidMode(s.Mode.Actual) {
		return s.Mode.Actual
	}
	return ""
}

func routingModeControl(s app.Snapshot, locale i18n.Localizer) SegmentedControl {
	control := SegmentedControl{Selected: "mode." + cmp.Or(observedRoutingMode(s), s.Mode.Desired)}
	for _, mode := range []string{"rule", "global", "direct"} {
		control.Items = append(control.Items, Segment{ID: "mode." + mode, Label: locale.T("dashboard.mode." + mode)})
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
