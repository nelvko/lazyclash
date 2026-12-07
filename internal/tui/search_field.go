package tui

import (
	"charm.land/bubbles/v2/textinput"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func searchClearID(id string) string {
	switch id {
	case "proxies.search":
		return "proxies.clear"
	case "conn.search":
		return "conn.clear"
	case "rules.search":
		return "rules.clear"
	case "logs.search":
		return "logs.reset-search"
	case "providers.search":
		return "providers.clear"
	}
	return ""
}

func (m *Model) searchField(id, placeholder string, input textinput.Model, width int, invalid bool) layout.Block {
	return m.searchToolbar(id, placeholder, input, layout.Block{}, width, invalid)
}

// Search fields use the same surface as their containing page or dialog. Their
// outline and trailing controls own a single bounded region, capped at 60 cells.
func (m *Model) searchToolbar(id, placeholder string, input textinput.Model, controls layout.Block, width int, invalid bool) layout.Block {
	surface := theme.Background
	if id == "providers.search" {
		surface = modalBackground
	}
	input.Placeholder = placeholder
	clearID := searchClearID(id)
	return components.InputField(input, components.InputFieldOptions{
		ID: id, ClearID: clearID, Surface: surface, Width: min(components.MaxInputWidth, max(1, width)),
		Focused: m.focus == id, Hovered: m.hover == id, Invalid: invalid,
		Disabled:     m.busy || m.quitting,
		Compact:      id == "proxies.search" && m.proxySearchRows() == 1,
		ClearFocused: m.focus == clearID, ClearHovered: m.hover == clearID, Trailing: controls,
	})
}

func (m *Model) searchControlOptions(id string) components.ButtonOptions {
	return m.searchControls().Button(id)
}

func (m *Model) filterToolbarRows(width int) int {
	if m.page == "logs" {
		return m.logs.ToolbarRows(width, m.logControls())
	}
	return m.ruleFrame(width, 0, 0).ToolbarRows(width)
}

func (m *Model) searchControls() components.ControlState {
	return components.ControlState{Focus: m.focus, Hover: m.hover, Plain: m.buttonPlain(), Dim: m.dashboardDimmed(), Disabled: m.busy || m.quitting}
}
