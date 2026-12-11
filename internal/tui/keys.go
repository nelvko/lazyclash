package tui

import (
	"strings"

	bubbleskey "charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/pages/logs"
	profilepage "github.com/nelvko/lazyclash/internal/tui/pages/profiles"
	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

func (m *Model) handleKey(v tea.KeyPressMsg) (tea.Cmd, bool) {
	var cmd tea.Cmd
	m.notification.pointerID = 0
	if m.page == "settings" || m.page == "overview" || m.tooltip.pointer.ID != "" {
		m.hover = ""
	}
	key := v.String()
	profileDragging := m.profilesUI.Drag.Active()
	m.cancelProfileDrag()
	if profileDragging && key == "esc" {
		return cmd, false
	}
	if m.overview.Dragging() {
		m.overview.CancelDrag()
		if key == "esc" {
			return cmd, false
		}
	}
	if key == "ctrl+c" {
		cmd = m.requestQuit()
		if cmd != nil {
			return cmd, true
		}
		return cmd, false
	}
	if key == "esc" || key == "?" || key == "？" || key == "f1" {
		_, _, editing := m.activeInputField()
		if m.tooltip.key(v, m.tooltipFocus(), editing || m.ports.open && m.ports.editingText()) {
			if m.tooltip.open != "" && m.tooltip.open == m.tooltip.offscreen.ID {
				if m.ports.open {
					m.ports.reveal = true
				} else {
					m.revealBodyTarget(m.tooltip.offscreen)
				}
			}
			return cmd, false
		}
	} else if key == "enter" || key == "space" || key == " " {
		m.tooltip.dismiss()
	}
	if m.settings.Number.ID != "" {
		return m.updateCoreNumber(v), false
	}
	if m.providersOpen {
		frame := m.providerFrame()
		cmd = m.applyProviderFrame(frame, frame.Key(v))
		return cmd, false
	}
	if m.menu.IsOpen() {
		return m.applyMenuResult(m.menu.Key(v)), false
	}
	if m.ports.open {
		return m.portsKey(v), false
	}
	// A size notice replaces the dialog controls. Keep Escape available
	// without letting an invisible button receive focus or activation.
	if (m.wizard.open || m.wizard.networkOpen || m.form != "") && len(m.targets) == 0 && key != "esc" {
		return cmd, false
	}
	if m.wizard.open || m.wizard.networkOpen {
		return m.wizardKey(v), false
	}
	if m.notification.panel.open {
		m.notificationAction(m.notification.panel.key(v))
		return cmd, false
	}
	if m.form != "" {
		return m.formKey(v), false
	}
	if handled, next := m.inlineInstallKey(v); handled {
		return next, false
	}
	if handled, next := m.profileURLKey(v); handled {
		return next, false
	}
	if m.page == "connections" && m.connections.editing {
		return m.connectionSearchKey(v), false
	}
	if m.page == "proxies" && m.proxies.Editing {
		return m.proxySearchKey(v), false
	}
	if m.page == "rules" && m.rules.Editing {
		return m.applyRuleAction(m.rulesView().SearchKey(v)), false
	}
	if m.page == "logs" && m.logs.Editing() {
		return m.applyLogs(m.logs.SearchKey(v, m.focus)), false
	}
	if m.page == "connections" && (m.connections.detail != nil || m.connections.confirming) {
		_, cmd = m.connectionKey(v)
		return cmd, false
	}
	if bubbleskey.Matches(v, toggleKeyHintsKey) {
		if !v.IsRepeat {
			cmd = m.activate("key-hints.toggle")
		}
		return cmd, false
	}
	// Editors and overlays above own their keys. Only page navigation or
	// activation makes a mouse-focused settings control visibly focused.
	switch key {
	case "tab", "shift+tab", "enter", "space", " ":
		m.settings.PointerFocus = false
	}
	if m.websiteMenuKey(key) {
		return cmd, false
	}
	if m.settingsTabNavigation(key) || m.settingsDirectionKey(key) || m.segmentNavigation(key) {
		m.settings.PointerFocus = false
		return cmd, false
	}
	if key == "esc" && m.page == "profiles" && m.importingProfile() && !m.sidebarOpen &&
		!strings.HasPrefix(m.focus, "notification.") && !strings.HasPrefix(m.focus, "nav.") && m.focus != "menu" {
		m.cancelTask(false)
		return cmd, false
	}
	if (key == "left" || key == "h") && (m.page != "proxies" || m.sidebarOpen || m.focus == "menu" || strings.HasPrefix(m.focus, "nav.")) {
		// Editors and overlays above own their keys. Let horizontal controls
		// handle the original key before reusing the existing Escape hierarchy.
		if m.profileGridKey(v) {
			return cmd, false
		}
		v = tea.KeyPressMsg{Code: tea.KeyEscape}
		key = v.String()
	}
	if strings.HasPrefix(m.focus, "notification.") {
		handled := true
		switch key {
		case "enter", "space", " ":
			m.notificationAction(m.focus)
		case "esc":
			m.dismissFocusedNotification()
		case "tab":
			m.cycleFocus(1)
		case "shift+tab":
			m.cycleFocus(-1)
		default:
			handled = false
		}
		if handled {
			return cmd, false
		}
	}
	if m.page == "proxies" && !m.sidebarOpen {
		if key == "/" {
			return m.focusProxySearch(), false
		}
		if v.Code == tea.KeyEscape && m.closeProxySearch() {
			return cmd, false
		}
	}
	if key == "q" {
		cmd = m.requestQuit()
		if cmd != nil {
			return cmd, true
		}
		return cmd, false
	}
	if m.profileMenuKey(v) {
		return cmd, false
	}
	if m.navigationKey(v) {
		m.settings.PointerFocus = false
		return cmd, false
	}
	if m.sidebarOpen {
		// The compact navigation popup owns input until a page is opened or
		// it is dismissed. Page searches must not activate behind the menu.
		allowed := false
		switch key {
		case "1", "2", "3", "4", "5", "6", "7", "enter", "space", " ", "esc", "tab", "shift+tab":
			allowed = true
		}
		if !allowed {
			return cmd, false
		}
	}
	if key >= "1" && key <= "7" && len(key) == 1 {
		m.settings.PointerFocus = false
		m.navigate(navPages()[int(key[0]-'1')])
		return cmd, false
	}
	if key == "esc" && m.settings.Shortcut != "" && !m.sidebarOpen {
		m.navigate("overview")
		return cmd, false
	}
	if strings.HasPrefix(m.focus, "nav.") {
		switch key {
		case "enter", "space", " ", "tab", "shift+tab":
			if key == "tab" || key == "shift+tab" {
				if m.sidebarOpen {
					m.enterContent()
				} else if key == "tab" {
					m.cycleFocus(1)
				} else {
					m.cycleFocus(-1)
				}
			} else {
				m.enterContent()
			}
		case "esc":
			if m.sidebarOpen {
				m.sidebarOpen, m.focus = false, "menu"
			}
		}
		return cmd, false
	}
	if m.focus == "menu" && (key == "enter" || key == "space" || key == " ") {
		return m.activate("menu"), false
	}
	if m.busy {
		if m.focus == settingspage.GeoID && (key == "enter" || key == "space" || key == " ") {
			return m.manageGeo(), false
		}
		if (key == "enter" || key == "space" || key == " ") && (m.focus == "key-hints.toggle" || m.focus == "profiles.install" || m.focus == profilepage.CancelImportID) {
			return m.activateControl(m.focus, &v), false
		}
		switch key {
		case "up", "down", "left", "right", "j", "k", "h", "l", "home", "end", "pgup", "pgdown", "esc":
			if handled, _ := m.proxyKey(v); handled {
				return cmd, false
			}
			if m.contentNavigationKey(v) {
				return cmd, false
			}
			handled, next := m.listKey(v, key)
			if !handled {
				m.scrollContentKey(key)
			}
			return next, false
		case "tab":
			m.cycleFocus(1)
		case "shift+tab":
			m.cycleFocus(-1)
		}
		return cmd, false
	}
	if m.page == "proxies" {
		if handled, next := m.proxyKey(v); handled {
			return next, false
		}
	}
	if m.contentNavigationKey(v) {
		return cmd, false
	}
	if handled, next := m.listKey(v, key); handled {
		return next, false
	}
	switch key {
	case "c":
		m.navigate("connections")
	case "i":
		if m.page != "proxies" {
			cmd = m.openWizard(false)
		}
	case "b":
		cmd = m.openWizard(true)
	case "n":
		m.openNetwork()
	case "a":
		if m.page == "profiles" {
			cmd = m.activate("profiles.url")
		} else {
			cmd = m.openForm()
		}
	case "s", "x", "r":
		if key != "r" || m.page != "proxies" && m.page != "overview" {
			action := map[string]string{"s": "start", "x": "stop", "r": "restart"}[key]
			cmd = m.serviceAction(action)
		}
	case "tab":
		m.cycleFocus(1)
	case "shift+tab":
		m.cycleFocus(-1)
	case "enter", "space", " ":
		cmd = m.activateControl(m.focus, &v)
	case "g", "ctrl+r":
		if m.page != "proxies" && m.page != "connections" && m.page != "logs" {
			cmd = m.refresh()
		}
	default:
		m.scrollContentKey(key)
	}
	return cmd, false
}

func (m *Model) formKey(k tea.KeyPressMsg) tea.Cmd {
	switch m.form {
	case clientUpdateForm:
		return m.clientUpdateKey(k.String())
	case "runtime-config":
		return m.runtimeConfigKey(k)
	case customizationForm:
		return m.customizationKey(k)
	case "website-list":
		return m.websiteListKey(k.String())
	case "website-editor":
		return m.websiteEditorKey(k)
	case "profile-document":
		return m.profileEditorKey(k)
	case "profile-delete":
		return m.profileDeleteKey(k)
	case "tun-confirm":
		return m.tunConfirmationKey(k)
	case "editor-preference", "source", clientPreferenceForm:
		return m.singleInputKey(k)
	}
	_, cmd := m.profileCreateKey(k)
	return cmd
}

func (m *Model) listKey(v tea.KeyPressMsg, key string) (bool, tea.Cmd) {
	var handled bool
	var cmd tea.Cmd
	switch m.page {
	case "connections":
		handled, cmd = m.connectionKey(v)
	case "rules":
		action, handled := m.rulesView().Key(v)
		return handled, m.applyRuleAction(action)
	case "logs":
		if !m.busy || key != "esc" {
			var result logs.Result
			handled, result = m.logs.Key(v, m.logViewport())
			cmd = m.applyLogs(result)
		}
	}
	return handled || m.profileGridKey(v) || m.bodyListKey(v), cmd
}

func (m *Model) scrollContentKey(key string) {
	switch key {
	case "down", "j":
		m.scroll++
	case "up", "k":
		m.scroll = max(0, m.scroll-1)
	case "pgdown":
		g := dashboardGeometry(m.dashboardOptions())
		m.scroll += max(1, g.height-1)
	case "pgup":
		g := dashboardGeometry(m.dashboardOptions())
		m.scroll = max(0, m.scroll-max(1, g.height-1))
	case "home":
		m.scroll = 0
	case "end":
		m.scroll = m.total
	case "esc":
		m.returnToNavigation()
	}
}
