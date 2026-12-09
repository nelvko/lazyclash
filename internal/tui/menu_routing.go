package tui

import (
	"slices"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	overview "github.com/nelvko/lazyclash/internal/tui/pages/overview"
)

// Each menu shares presentation and input; its owner validates the result
// against current page state before applying an action or selection.
func (m *Model) applyMenuResult(result components.MenuResult) tea.Cmd {
	switch {
	case m.websiteMenu.URL != "":
		return m.websiteMenuResult(result)
	case m.form == "profile-delete":
		if result.Closed && result.Action != "" && !m.busy && !m.quitting {
			m.profileDialogs.deleteReplacement = result.Action
		}
		return nil
	case m.ownsIncrementalMenu():
		m.applyIncrementalChoice(result)
		return nil
	case m.ownsLogMenu():
		return m.logsLevelMenuResult(result)
	case m.menu.Anchor().ID == replacementSourceID:
		if result.Closed && m.replacementSourceMenuAvailable() && result.Action != "" {
			m.hover = ""
			m.selectReplacementSource(result.Action)
			return textinput.Blink
		}
		return nil
	case m.menu.Anchor().ID == "setup.version" || m.menu.Anchor().ID == "setup.method":
		if result.Closed {
			m.hover = ""
			return m.applyInstallChoice(m.menu.Anchor().ID, result.Action)
		}
		return nil
	case m.menu.Anchor().ID == overview.RouteGroupID:
		m.applyOverviewGroupChoice(result)
		return nil
	case m.page == "settings":
		if result.Closed {
			m.hover = ""
			if result.Action != "" && m.pageSelectionMenuAvailable("settings") {
				switch m.menu.Anchor().ID {
				case "settings.language":
					return m.changeLanguage(result.Action)
				case "settings.startPage":
					return m.changeStartPage(result.Action)
				case "settings.theme":
					return m.changeTheme(result.Action)
				case "settings.logLevel":
					return m.saveCoreSetting(m.menu.Anchor().ID, "log-level", m.snapshot.CoreSettings.LogLevel, result.Action)
				case "settings.geodataLoader":
					return m.saveCoreSetting(m.menu.Anchor().ID, "geodata-loader", m.snapshot.CoreSettings.GeodataLoader, result.Action)
				case "settings.findProcessMode":
					return m.saveCoreSetting(m.menu.Anchor().ID, "find-process-mode", m.snapshot.CoreSettings.FindProcessMode, result.Action)
				}
			}
		}
		return nil
	default:
		return m.profileMenuResult(result)
	}
}

func (m *Model) reconcileMenu() {
	switch {
	case m.websiteMenu.URL != "":
		if !m.menu.IsOpen() || !slices.Contains(m.overview.Sites(), m.websiteMenu) || !m.websiteInteractionsAvailable() {
			m.dismissWebsiteMenu()
		}
	case m.form == "profile-delete":
		if m.menu.IsOpen() {
			m.profileReplacementDropdown().Sync(&m.menu)
		}
	case m.menu.IsOpen() && m.ownsIncrementalMenu():
		value, _ := m.profileDialogs.customization.incrementalChoice(m.menu.Anchor().ID)
		if m.form != customizationForm || value == nil || m.busy || m.quitting {
			m.dismissMenu()
		}
	case m.ownsLogMenu():
		m.reconcileLogsLevelMenu()
	case m.menu.DropdownOpen(replacementSourceID):
		if !m.replacementSourceMenuAvailable() {
			m.menu.Dismiss()
		}
	case m.menu.DropdownOpen("setup.version") || m.menu.DropdownOpen("setup.method"):
		if !m.wizard.inline || m.wizard.step != stepVersion || !m.pageSelectionMenuAvailable("overview") {
			m.menu.Dismiss()
		} else {
			m.installDropdown(m.menu.Anchor().ID).Sync(&m.menu)
		}
	case m.menu.DropdownOpen(overview.RouteGroupID):
		m.reconcileOverviewGroupMenu()
	case m.page == "settings":
		if m.menu.IsOpen() {
			if !m.pageSelectionMenuAvailable("settings") {
				m.menu.Dismiss()
			} else {
				m.navigationOptions().settingsView().Dropdown(m.menu.Anchor().ID).Sync(&m.menu)
			}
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
	if m.ownsIncrementalMenu() {
		m.menu.Dismiss()
		m.hover = ""
		return
	}
	if m.form == "profile-delete" || m.page == "settings" || m.menu.DropdownOpen(overview.RouteGroupID) || m.menu.DropdownOpen(replacementSourceID) {
		m.menu.Dismiss()
		return
	}
	if m.ownsLogMenu() {
		m.applyMenuResult(components.MenuResult{Closed: true})
		return
	}
	m.dismissProfileMenu()
}

func (m *Model) pageSelectionMenuAvailable(page string) bool {
	lookup := page == "overview" && m.wizard.inline && m.wizard.step == stepVersion && m.job == "check-update"
	return m.page == page && (!m.busy || lookup) && !m.quitting && !m.sidebarOpen &&
		!m.providersOpen && !m.ports.open && !m.wizard.open &&
		!m.wizard.networkOpen && m.form == "" && !m.notification.panel.open
}

func (m *Model) openPageSelectionMenu(page, trigger string, control components.Dropdown) bool {
	if m.menu.IsOpen() || !m.pageSelectionMenuAvailable(page) {
		return false
	}
	m.focus, m.hover = trigger, ""
	m.revealContentFocus()
	m.layout()
	for _, target := range m.targets {
		if target.ID == trigger {
			control.Show(&m.menu, target)
			return m.menu.IsOpen()
		}
	}
	return false
}

func (m *Model) anchorSelectionMenu(targets []layout.Region) {
	if !m.menu.HasDropdown() {
		return
	}
	for _, target := range targets {
		if target.ID == m.menu.Anchor().ID {
			m.menu.SetAnchor(target)
			return
		}
	}
	// A hidden trigger must not leave a floating, unreachable menu behind.
	m.dismissMenu()
}
