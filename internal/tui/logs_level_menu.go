package tui

import (
	"strconv"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/components"
)

var logLevelKeys = [...]string{"logs.level_all", "logs.level_info", "logs.level_warn", "logs.level_error"}

func (m *Model) logLevelDropdown() components.Dropdown {
	items := make([]components.MenuItem, len(logLevelKeys))
	for level, key := range logLevelKeys {
		items[level] = components.MenuItem{ID: strconv.Itoa(level), Label: m.tr(key)}
	}
	return components.Dropdown{Items: items, Value: strconv.Itoa(m.logs.level)}
}

func (m *Model) openLogLevelMenu() {
	if m.openPageSelectionMenu("logs", "logs.level", m.logLevelDropdown()) {
		m.logs.editing = false
		m.logs.search.Blur()
		m.logs.levelMenu = true
	}
}

func (m *Model) reconcileLogsLevelMenu() {
	if !m.menu.IsOpen() || !m.pageSelectionMenuAvailable("logs") {
		m.logsLevelMenuResult(components.MenuResult{Closed: true})
		return
	}
	m.logLevelDropdown().Sync(&m.menu)
}

func (m *Model) logsLevelMenuResult(result components.MenuResult) tea.Cmd {
	if !result.Closed || !m.logs.levelMenu {
		return nil
	}
	available := m.pageSelectionMenuAvailable("logs")
	m.menu.Dismiss()
	m.logs.levelMenu, m.hover = false, ""
	if m.page == "logs" {
		m.focus = "logs.level"
	}
	if available && result.Action != "" {
		level, err := strconv.Atoi(result.Action)
		if err == nil && level >= 0 && level < len(logLevelKeys) && level != m.logs.level {
			m.logs.level = level
			m.resetLogsView()
		}
	}
	return nil
}
