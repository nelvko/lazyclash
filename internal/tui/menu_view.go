package tui

import "github.com/nelvko/lazyclash/internal/app"

func (m *Model) markDropdownFocus() bool {
	return m.monochrome() || m.effectiveTheme() == app.ThemeLight
}

func (m *Model) renderMenu(base string, contentBottom int) string {
	return m.menu.View(base, m.width, m.height, contentBottom, m.markDropdownFocus())
}
