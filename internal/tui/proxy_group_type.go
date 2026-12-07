package tui

import (
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func proxyGroupSelectable(group controller.Group) bool {
	return group.Type == "Selector"
}

// Mihomo's control API and YAML configuration use different names for these types.
func proxyGroupConfigType(apiType string) string {
	switch apiType {
	case "Selector":
		return "select"
	case "URLTest":
		return "url-test"
	case "Fallback":
		return "fallback"
	case "LoadBalance":
		return "load-balance"
	case "Relay":
		return "relay"
	}
	return ""
}

func (m *Model) proxyGroupTypeLabel(apiType string) string {
	if name := layout.Clean(apiType); name != "" {
		return name
	}
	return m.tr("proxies.unknown_type")
}
