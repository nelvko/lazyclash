package tui

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// Bubbles' real cursor currently counts absolute rune positions, without its
// horizontal viewport offset. Measure its own virtual rendering on a copy to
// obtain the visible cell position, including wide characters. This probe is
// never part of the displayed canvas; the terminal draws the actual bar.
func searchCursorColumn(input textinput.Model) (int, bool) {
	marker := lipgloss.Color("#010203")
	styles := input.Styles()
	styles.Cursor.Color, styles.Cursor.Blink = marker, false
	input.SetStyles(styles)
	input.SetVirtualCursor(true)
	open, _, _ := strings.Cut(lipgloss.NewStyle().Foreground(marker).Inline(true).Reverse(true).Render("x"), "x")
	if open == "" {
		return 0, false
	}
	prefix, _, found := strings.Cut(input.View(), open)
	return ansi.StringWidth(prefix), found
}

// activeInputField follows the same modal priority as renderLayout. An input
// behind another surface cannot claim the terminal cursor.
func (m *Model) activeInputField() (textinput.Model, string, bool) {
	if m.busy || m.quitting || m.notification.panel.open || m.menu.IsOpen() || m.sidebarOpen {
		return textinput.Model{}, "", false
	}
	if m.ports.open {
		if m.ports.step == "edit" {
			if input := m.ports.field(m.ports.focus); input != nil {
				return *input, m.ports.focus, true
			}
		}
		return textinput.Model{}, "", false
	}
	if m.settings.Number.ID != "" {
		return m.settings.Number.Input, m.settings.Number.ID, true
	}
	if m.wizard.open || m.wizard.networkOpen {
		if input := m.wizardInput(); input != nil {
			return *input, m.wizard.focus, true
		}
		return textinput.Model{}, "", false
	}
	if m.form == "website-editor" {
		if input := m.websiteEditorInput(); input != nil {
			return *input, m.focus, true
		}
		return textinput.Model{}, "", false
	}
	if m.form == "runtime-config" {
		input := m.profileDialogs.runtimeConfig.input
		return input, runtimeSearchID, input.Focused()
	}
	if c := &m.profileDialogs.customization; m.form == customizationForm && c.page.name == "rules" && c.page.focus == incrementalFilter {
		input := c.incremental.filter
		return input, incrementalFilter, input.Focused()
	}
	if m.form != "" {
		if m.profileFieldsForm() {
			if input := m.profileCreateActive(); input != nil && input.Focused() {
				return *input, profileCreateFieldID(m.profileDialogs.fields.field), true
			}
		} else if m.form != "tun-confirm" && m.form != "website-list" && m.input.Focused() {
			return m.input, "import-input", true
		}
		return textinput.Model{}, "", false
	}
	if m.providersOpen {
		input, editing := m.providers.Input()
		return input, "providers.search", editing && m.focus == "providers.search"
	}
	if m.inlineInputActive() {
		return *m.inlineField(m.focus), m.focus, true
	}
	switch m.page {
	case "proxies":
		return m.proxies.Search, "proxies.search", m.proxies.Editing && m.focus == "proxies.search"
	case "profiles":
		return m.profilesUI.URL, "profiles.url", m.profilesUI.Editing && m.focus == "profiles.url"
	case "connections":
		return m.connections.search, "conn.search", m.connections.editing && m.focus == "conn.search"
	case "rules":
		return m.rules.Search, "rules.search", m.rules.Editing && m.focus == "rules.search"
	case "logs":
		return m.logs.Input(), "logs.search", m.logs.Editing() && m.focus == "logs.search"
	}
	return textinput.Model{}, "", false
}

func (m *Model) inputCursor() *tea.Cursor {
	input, id, editing := m.activeInputField()
	if !editing {
		return nil
	}
	for _, field := range m.targets {
		if field.ID != id || field.H != 1 && field.H != 3 || field.InputWidth <= 0 {
			continue
		}
		input = components.PrepareInput(input, field.InputWidth, theme.Background, false)
		input.Focus()
		cursor := input.Cursor()
		column, ok := searchCursorColumn(input)
		if cursor == nil || !ok || column > field.InputWidth {
			return nil
		}
		textRow := 0
		if field.H == 3 {
			textRow = 1
		}
		cursor.Position.X, cursor.Position.Y = field.X+2+column, field.Y+textRow
		if cursor.Position.X < 0 || cursor.Position.X >= m.width || cursor.Position.Y < 0 || cursor.Position.Y >= m.height ||
			layout.Overlap(m.tooltip.bounds, layout.Region{X: cursor.Position.X, Y: cursor.Position.Y, W: 1, H: 1}) {
			return nil
		}
		return cursor
	}
	return nil
}
