package tui

import tea "charm.land/bubbletea/v2"

type settingsState struct {
	tab          coreSettingsTab
	pointerFocus bool
	shortcut     string // Section opened from the overview.
	number       coreNumberEditor
}

func (m *Model) settingsAction(id string) (bool, tea.Cmd) {
	switch id {
	case "runtime-settings":
		return true, m.openNetworkConfig("proxy")
	case "core.checkUpdate":
		if !m.snapshotReady || !m.snapshot.Installed || m.busy || m.quitting {
			return true, nil
		}
		m.openManagementWizard(false)
		m.wizard.directUpdate = true
		return true, m.checkCoreUpdate()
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
	case "settings.tab.access", "settings.tab.network", "settings.tab.resources":
		m.selectSettingsTab(id)
		return true, nil
	case "settings.keepAliveIdle", "settings.keepAliveInterval", "settings.geoUpdateInterval":
		return true, m.openCoreNumber(id)
	case geoMaintenanceID:
		return true, m.manageGeo()
	case "settings.language", "settings.startPage", "settings.theme", "settings.logLevel",
		"settings.findProcessMode", "settings.geodataLoader":
		m.openPageSelectionMenu("settings", id, m.navigationOptions().settingsDropdown(id))
		return true, nil
	case "editor.configure":
		return true, m.openEditorPreference()
	case "network.systemDetails", "network.terminalDetails", "network.tunDetails":
		o := m.navigationOptions()
		if m.pageSelectionMenuAvailable("settings") && o.networkConfigAvailable() {
			if id == "network.systemDetails" && o.canOpenSystemSettings() {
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
		if m.pageSelectionMenuAvailable("settings") && m.settings.shortcut == "settings.network" {
			m.navigate("overview")
		}
		return true, nil
	}
	return false, nil
}
