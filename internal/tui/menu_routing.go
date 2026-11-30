package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"
)

// Each menu shares presentation and input; its owner validates the result
// against current page state before applying an action or selection.
func (m *Model) applyMenuResult(result menuResult) tea.Cmd {
	switch {
	case m.websiteMenu.URL != "":
		return m.websiteMenuResult(result)
	case m.form == "profile-delete":
		if result.Closed && result.Action != "" && !m.busy && !m.quitting {
			m.profilesUI.deleteReplacement = result.Action
		}
		return nil
	case m.logs.levelMenu:
		return m.logsLevelMenuResult(result)
	case m.menu.anchor.ID == "setup.version" || m.menu.anchor.ID == "setup.method":
		if result.Closed {
			m.hover = ""
			return m.applyInstallChoice(m.menu.anchor.ID, result.Action)
		}
		return nil
	case m.menu.anchor.ID == overviewRouteGroupTarget:
		m.applyOverviewGroupChoice(result)
		return nil
	case m.page == "settings":
		if result.Closed {
			m.hover = ""
			if result.Action != "" && m.pageSelectionMenuAvailable("settings") {
				switch m.menu.anchor.ID {
				case "settings.language":
					return m.changeLanguage(result.Action)
				case "settings.startPage":
					return m.changeStartPage(result.Action)
				case "settings.theme":
					return m.changeTheme(result.Action)
				case "settings.logLevel":
					return m.saveCoreSetting(m.menu.anchor.ID, "log-level", m.snapshot.CoreSettings.LogLevel, result.Action)
				case "settings.geodataLoader":
					return m.saveCoreSetting(m.menu.anchor.ID, "geodata-loader", m.snapshot.CoreSettings.GeodataLoader, result.Action)
				case "settings.findProcessMode":
					return m.saveCoreSetting(m.menu.anchor.ID, "find-process-mode", m.snapshot.CoreSettings.FindProcessMode, result.Action)
				}
			}
		}
		return nil
	case m.proxies.sortMenu:
		return m.proxyMenuResult(result)
	default:
		return m.profileMenuResult(result)
	}
}

func (m *Model) reconcileMenu() {
	switch {
	case m.websiteMenu.URL != "":
		if !m.menu.open || !slices.Contains(m.websites, m.websiteMenu) || !m.websiteInteractionsAvailable() {
			m.dismissWebsiteMenu()
		}
	case m.form == "profile-delete":
		if m.menu.open {
			m.profileReplacementDropdown().sync(&m.menu)
		}
	case m.logs.levelMenu:
		m.reconcileLogsLevelMenu()
	case m.menu.dropdownOpen("setup.version") || m.menu.dropdownOpen("setup.method"):
		if !m.wizard.inline || m.wizard.step != stepVersion || !m.wizard.more || !m.pageSelectionMenuAvailable("overview") {
			m.menu.dismiss()
		} else {
			m.installDropdown(m.menu.anchor.ID).sync(&m.menu)
		}
	case m.menu.dropdownOpen(overviewRouteGroupTarget):
		m.reconcileOverviewGroupMenu()
	case m.page == "settings":
		if m.menu.open {
			if !m.pageSelectionMenuAvailable("settings") {
				m.menu.dismiss()
			} else {
				m.navigationOptions().settingsDropdown(m.menu.anchor.ID).sync(&m.menu)
			}
		}
	case m.proxies.sortMenu:
		if m.page != "proxies" || m.busy {
			m.menu.dismiss()
			m.proxies.sortMenu = false
		}
	default:
		m.reconcileProfileMenu()
	}
}

func (m *Model) dismissMenu() {
	if m.websiteMenu.URL != "" {
		m.dismissWebsiteMenu()
		return
	}
	if m.form == "profile-delete" || m.page == "settings" || m.menu.dropdownOpen(overviewRouteGroupTarget) {
		m.menu.dismiss()
		return
	}
	if m.logs.levelMenu || m.proxies.sortMenu {
		m.applyMenuResult(menuResult{Closed: true})
		return
	}
	m.dismissProfileMenu()
}

func (m *Model) pageSelectionMenuAvailable(page string) bool {
	lookup := page == "overview" && m.wizard.inline && m.wizard.step == stepVersion && m.job == "check-update"
	return m.page == page && (!m.busy || lookup) && !m.quitting && !m.sidebarOpen &&
		!m.providers.open && !m.ports.open && !m.wizard.open &&
		!m.wizard.networkOpen && m.form == "" && !m.notification.panel.open
}

func (m *Model) openPageSelectionMenu(page, trigger string, control dropdown) bool {
	if m.menu.open || !m.pageSelectionMenuAvailable(page) {
		return false
	}
	m.focus, m.hover = trigger, ""
	m.revealContentFocus()
	m.layout()
	for _, target := range m.targets {
		if target.ID == trigger {
			control.show(&m.menu, target)
			return m.menu.open
		}
	}
	return false
}

func (m *Model) anchorPageSelectionMenu(targets []hitRegion) {
	if m.menu.dropdown == nil {
		return
	}
	if m.proxies.sortMenu {
		if hit, ok := m.proxySortMenuAnchor(targets); ok {
			m.menu.setAnchor(hit)
		} else {
			m.dismissMenu()
		}
		return
	}
	for _, target := range targets {
		if target.ID == m.menu.anchor.ID {
			m.menu.setAnchor(target)
			return
		}
	}
	// A hidden trigger must not leave a floating, unreachable menu behind.
	m.dismissMenu()
}
