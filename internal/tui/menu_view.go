package tui

import "github.com/nelvko/lazyclash/internal/preferences"

func (m *Model) markDropdownFocus() bool {
	return m.monochrome() || m.effectiveTheme() == preferences.ThemeLight
}

func (m *Model) renderMenu(base string, contentBottom int) string {
	return m.menu.View(base, m.width, m.height, contentBottom, m.markDropdownFocus() || m.ownsIncrementalMenu())
}
