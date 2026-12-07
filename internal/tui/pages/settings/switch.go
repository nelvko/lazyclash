package settings

import (
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
)

// The UI names Keep-alive positively, while Mihomo stores disable-keep-alive.
type coreBoolSetting struct {
	key, current string
	inverted     bool
}

func coreBool(s mihomo.GeneralSettings, id string) coreBoolSetting {
	switch id {
	case "settings.geoAutoUpdate":
		return coreBoolSetting{"geo-auto-update", s.GeoAutoUpdate, false}
	case "settings.storeFakeIP":
		return coreBoolSetting{"profile.store-fake-ip", s.StoreFakeIP, false}
	case "settings.ipv6":
		return coreBoolSetting{"ipv6", s.IPv6, false}
	case "settings.tcpKeepAlive":
		return coreBoolSetting{"disable-keep-alive", s.DisableKeepAlive, true}
	case "settings.unifiedDelay":
		return coreBoolSetting{"unified-delay", s.UnifiedDelay, false}
	case "settings.tcpConcurrent":
		return coreBoolSetting{"tcp-concurrent", s.TCPConcurrent, false}
	case "settings.etagSupport":
		return coreBoolSetting{"etag-support", s.ETagSupport, false}
	}
	return coreBoolSetting{}
}

func (o Options) Switch(id string) (components.Switch, bool) {
	if id == "key-hints.toggle" {
		return components.Switch{On: !o.HideKeyHints, Pending: o.KeyHintsPending}, true
	}
	s := o.Snapshot
	control := components.Switch{Disabled: o.Busy || o.StateUnavailable || !s.Installed, Pending: o.PendingOperation == id}
	switch id {
	case AutostartID:
		control.On = s.Service.Enabled
		control.Disabled = control.Disabled || corestatus.StopIssue(s, o.Locale) != "" || !AutostartKnown(s)
	case "settings.ipv6", "settings.tcpConcurrent", "settings.tcpKeepAlive", "settings.unifiedDelay",
		"settings.geoAutoUpdate", "settings.etagSupport", "settings.storeFakeIP":
		setting := coreBool(s.CoreSettings, id)
		control.On = (setting.current == "on") != setting.inverted
		control.Disabled = control.Disabled || (setting.current != "on" && setting.current != "off") || (id == "settings.ipv6" && s.TUN)
	default:
		return components.Switch{}, false
	}
	return control, true
}

// ToggleEdit translates a switch's displayed value into a Mihomo setting.
func ToggleEdit(settings mihomo.GeneralSettings, id string, on bool) (key, current, value string) {
	option := coreBool(settings, id)
	value = "off"
	if on != option.inverted {
		value = "on"
	}
	return option.key, option.current, value
}
