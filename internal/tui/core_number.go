package tui

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type coreNumberEditor struct {
	id      string
	input   textinput.Model
	invalid bool
}

func coreNumberSetting(id string, s mihomo.GeneralSettings) (key, value string, enabled bool) {
	switch id {
	case "settings.keepAliveIdle":
		return "keep-alive-idle", s.KeepAliveIdle, s.DisableKeepAlive == "off"
	case "settings.keepAliveInterval":
		return "keep-alive-interval", s.KeepAliveInterval, s.DisableKeepAlive == "off"
	case "settings.geoUpdateInterval":
		return "geo-update-interval", s.GeoUpdateInterval, s.GeoAutoUpdate == "on"
	}
	return "", "", false
}

func (m *Model) openCoreNumber(id string) tea.Cmd {
	_, value, enabled := coreNumberSetting(id, m.snapshot.CoreSettings)
	if !enabled || !m.snapshot.Installed || !m.pageSelectionMenuAvailable("settings") {
		return nil
	}
	input := textinput.New()
	input.Prompt = ""
	input.SetValue(value)
	input.CursorEnd()
	m.settings.number = coreNumberEditor{id: id, input: input}
	m.focus = id
	return m.settings.number.input.Focus()
}

func (m *Model) saveCoreNumber() tea.Cmd {
	e := &m.settings.number
	key, current, enabled := coreNumberSetting(e.id, m.snapshot.CoreSettings)
	if !enabled || !m.snapshot.Installed {
		m.settings.number = coreNumberEditor{}
		return nil
	}
	draft := strings.TrimSpace(e.input.Value())
	if draft == "" && (key == "keep-alive-idle" || key == "keep-alive-interval") {
		// Leaving an empty keepalive field preserves the saved duration.
		m.settings.number = coreNumberEditor{}
		return nil
	}
	next, err := m.snapshot.CoreSettings.With(key, draft)
	if err != nil {
		e.invalid = true
		return nil
	}
	id := e.id
	m.settings.number = coreNumberEditor{}
	_, value, _ := coreNumberSetting(id, next)
	return m.saveCoreSetting(id, key, current, value)
}

func (m *Model) updateCoreNumber(msg tea.Msg) tea.Cmd {
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch k.String() {
		case "enter", "tab":
			return m.saveCoreNumber()
		case "esc":
			m.settings.number = coreNumberEditor{}
			return nil
		}
	}
	var cmd tea.Cmd
	before := m.settings.number.input.Value()
	m.settings.number.input, cmd = m.settings.number.input.Update(msg)
	if m.settings.number.input.Value() != before {
		m.settings.number.invalid = false
	}
	return cmd
}

func (e *coreNumberEditor) row(o dashboardOptions, label string, width int, surface string) layout.Block {
	fieldWidth := min(15, width)
	field := components.InputField(e.input, components.InputFieldOptions{ID: e.id, Width: fieldWidth, Surface: surface, Compact: true, Focused: true, Invalid: e.invalid})
	var b layout.Block
	lines := strings.Split(layout.Wrap(label, width), "\n")
	for _, line := range lines {
		b.Lines = append(b.Lines, theme.Render(line, theme.Foreground, surface, o.Dim))
	}
	last := len(b.Lines) - 1
	gap := width - fieldWidth - ansi.StringWidth(b.Lines[last])
	if gap < 1 {
		b.Blank()
		last++
		gap = width - fieldWidth
	}
	b.Lines[last] += theme.Render(strings.Repeat(" ", gap), theme.Foreground, surface, o.Dim) + field.Lines[0]
	for _, hit := range field.Targets {
		hit.X += width - fieldWidth
		hit.Y += last
		b.Targets = append(b.Targets, hit)
	}
	return b
}
