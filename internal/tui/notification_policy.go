package tui

import (
	"slices"
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/internal/routemode"
	overview "github.com/nelvko/lazyclash/internal/tui/pages/overview"
	proxies "github.com/nelvko/lazyclash/internal/tui/pages/proxies"
	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

// A resource suffix identifies the item to update on retry. Delivery depends
// on the operation itself and where its result can already be seen.
func (op notificationOperation) announcesSuccess(page string) bool {
	action, _, _ := strings.Cut(op.Key, ":")
	switch action {
	case settingspage.GeoID, "core.remove", "profile.customization.save":
		return true
	case "profile.apply", "profile.deactivate", "profile.add", "profile.create", "profile.validate",
		"profile.delete", "profile.refresh", "profile.refresh-all", "service.restart", "terminal-proxy":
		return true
	case "service.start", "service.stop", "tun", "system-proxy":
		return page != "overview"
	case "install", "upgrade", "ports-apply":
		return page != op.Page
	default:
		return false
	}
}

// The command has succeeded. Use its own follow-up snapshot to distinguish a
// confirmed change from a saved setting or an unconfirmed live selection.
func (m *Model) controlCompletion(result resultMsg) (string, bool) {
	s, message := result.snapshot, result.success
	key := m.notification.operation.Key
	switch {
	case key == "terminal-proxy" && networkview.ActivationCommand(s.TerminalProxy) != "":
		return m.tr("terminal.savedActivation"), true
	case strings.HasPrefix(key, "system-proxy:"):
		p := s.SystemProxy
		if !s.Capabilities.SystemProxy.Supported || key == "system-proxy:enable" && p.State != "on" ||
			key == "system-proxy:disable" && (p.CanDisable || p.State != "off" && p.State != "conflict") {
			return m.tr("system.unconfirmed"), true
		}
	case s.TUNWarning != "" && (key == "tun" || key == "service.start" || key == "service.restart"):
		return m.locale.Diagnostic(s.TUNWarning, s.TUNWarningDiagnostic), true
	case key == "tun":
		switch {
		case s.ServiceError == "" && !s.Service.Active && (s.Service.State == "inactive" || s.Service.State == "failed"):
			return m.tr("tun.savedForStart"), false
		case s.ServiceError != "" || s.APIError != "" || s.TUNError != "" || s.TUNActual == nil || *s.TUNActual != s.TUN:
			return m.tr("tun.savedUnconfirmed"), true
		case s.TUN:
			return m.tr("tun.enabled"), false
		default:
			return m.tr("tun.disabled"), false
		}
	case key == overview.ReapplyModeID:
		if routemode.Observed(s) == "" || s.Mode.Actual != s.Mode.Desired {
			return m.tr("notification.modeUnconfirmed"), true
		}
	case strings.HasPrefix(key, "mode."):
		requested := strings.TrimPrefix(key, "mode.")
		if s.Mode.Desired != requested || s.ServiceError != "" || (s.Service.Active && (s.Mode.Error != "" || s.APIError != "" || s.Mode.Actual != s.Mode.Desired)) {
			return m.tr("notification.modeUnconfirmed"), true
		}
	case strings.HasPrefix(key, "node.select:") && m.proxies.PendingGroup != "":
		if s.Service.Active && s.APIError == "" && s.ServiceError == "" {
			for _, group := range s.Groups {
				if group.Name == m.proxies.PendingGroup && proxies.Selectable(group) && group.Now == m.proxies.PendingNode && slices.Contains(group.All, group.Now) {
					return message, false
				}
			}
		}
		return m.tr("notification.nodeUnconfirmed"), true
	}
	return message, false
}
