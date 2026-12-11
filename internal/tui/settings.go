package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/preferences"
	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

func (m *Model) settingsAction(id string) (bool, tea.Cmd) {
	if settingspage.IsTabID(id) {
		if m.settings.SelectTab(id) {
			m.cancelUpdateOutsideGeneral()
			m.focus = id
			m.revealContentFocus()
		}
		return true, nil
	}
	switch id {
	case settingspage.ClientUpdateID:
		return true, m.beginClientUpdate()
	case "runtime-settings":
		return true, m.openNetworkConfig("proxy")
	case "settings.allowLAN":
		return true, m.openNetworkConfig("lan")
	case "settings.accessRules":
		return true, m.openNetworkConfig("rules")
	case "settings.copyProxyAddress":
		return true, m.copyProxyAddress()
	case "settings.externalControl":
		return true, m.openNetworkConfig("control")
	case "settings.proxyAuth":
		return true, m.openNetworkConfig("auth")
	case "settings.keepAliveIdle", "settings.keepAliveInterval", "settings.geoUpdateInterval":
		return true, m.openCoreNumber(id)
	case settingspage.GeoID:
		return true, m.manageGeo()
	case "settings.language", "settings.startPage", "settings.theme", "settings.logLevel",
		"settings.findProcessMode", "settings.geodataLoader":
		m.openPageSelectionMenu("settings", id, m.navigationOptions().settingsView().Select(id))
		return true, nil
	case string(preferences.SubscriptionUserAgent), string(preferences.SubscriptionTimeout), string(preferences.ManualDelayEndpoint):
		return true, m.openClientSetting(preferences.ClientSetting(id))
	case "editor.configure":
		return true, m.openEditorPreference()
	case "network.systemDetails", "network.terminalDetails", "network.tunDetails":
		o := m.navigationOptions()
		if m.pageSelectionMenuAvailable("settings") && o.networkView().CanConfigure() {
			if id == "network.systemDetails" && o.networkView().CanOpenSettings() {
				return true, m.openNetworkConfig("system")
			}
			if id == "network.terminalDetails" && o.Snapshot.Installed {
				return true, m.openNetworkConfig("terminal")
			}
			if id == "network.tunDetails" && o.Snapshot.Installed {
				return true, m.openNetworkConfig("tun")
			}
		}
		return true, nil
	case "network.returnOverview":
		if m.pageSelectionMenuAvailable("settings") && m.settings.Shortcut == "settings.network" {
			m.navigate("overview")
		}
		return true, nil
	}
	return false, nil
}

func (o dashboardOptions) settingsView() settingspage.Options {
	return settingspage.Options{
		Snapshot: o.Snapshot, Locale: o.Locale, Tab: o.settingsTab, AppTab: o.appSettingsTab, Number: o.coreNumber,
		InitialSnapshot: o.initialSnapshot, Height: o.Height,
		Focus: o.Focus, Hover: o.Hover, OpenSelect: o.OpenSelect, PendingOperation: o.PendingOperation,
		LanguagePreference: o.LanguagePreference, Theme: o.Theme, EffectiveTheme: o.EffectiveTheme,
		StartPage: o.StartPage, EditorCommand: o.EditorCommand, DownloadMethod: o.DownloadMethod,
		Busy: o.Busy, Dim: o.Dim, PlainButtons: o.PlainButtons, Monochrome: o.Monochrome,
		HideKeyHints: o.HideKeyHints, KeyHintsPending: o.KeyHintsPending, StateUnavailable: o.StateUnavailable,
		PointerFocus: o.settingsPointerFocus, GeoBusy: o.geoMaintenanceBusy,
		SystemSettings: o.networkView().CanOpenSettings(), Tooltips: o.tooltips != nil, ClientUpdatePending: o.clientUpdatePending,
	}
}

func (m *Model) settingsTabNavigation(key string) bool {
	if m.page != "settings" || m.sidebarOpen {
		return false
	}
	id := m.settings.MoveTab(key, m.focus)
	if id == "" {
		return false
	}
	m.cancelUpdateOutsideGeneral()
	m.focus = id
	m.revealContentFocus()
	return true
}

func (m *Model) cancelUpdateOutsideGeneral() {
	if m.settings.AppTab != settingspage.AppGeneral {
		m.cancelClientUpdate()
	}
}

func (m *Model) settingsDirectionKey(key string) bool {
	if m.page != "settings" || m.sidebarOpen {
		return false
	}
	o := m.navigationOptions()
	target, back, ok := o.settingsView().Move(dashboardBodyWidth(o), key)
	if !ok {
		return false
	}
	if back {
		m.returnToNavigation()
	} else {
		m.focus = target.ID
		m.revealBodyTarget(target)
	}
	return true
}
