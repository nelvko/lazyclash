package settings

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

type NumberEditor struct {
	ID      string
	Input   textinput.Model
	Invalid bool
}

func NumberSetting(id string, s mihomo.GeneralSettings) (key, value string, enabled bool) {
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

func (e *NumberEditor) row(label string, width int, surface string, dim bool) layout.Block {
	fieldWidth := min(15, width)
	field := components.InputField(e.Input, components.InputFieldOptions{ID: e.ID, Width: fieldWidth, Surface: surface, Compact: true, Focused: true, Invalid: e.Invalid})
	var b layout.Block
	lines := strings.Split(layout.Wrap(label, width), "\n")
	for _, line := range lines {
		b.Lines = append(b.Lines, theme.Render(line, theme.Foreground, surface, dim))
	}
	last := len(b.Lines) - 1
	gap := width - fieldWidth - ansi.StringWidth(b.Lines[last])
	if gap < 1 {
		b.Blank()
		last++
		gap = width - fieldWidth
	}
	b.Lines[last] += theme.Render(strings.Repeat(" ", gap), theme.Foreground, surface, dim) + field.Lines[0]
	for _, hit := range field.Targets {
		hit.X += width - fieldWidth
		hit.Y += last
		b.Targets = append(b.Targets, hit)
	}
	return b
}

func (e *NumberEditor) Open(id, value string) tea.Cmd {
	input := textinput.New()
	input.Prompt = ""
	input.SetValue(value)
	input.CursorEnd()
	*e = NumberEditor{ID: id, Input: input}
	return e.Input.Focus()
}

type NumberChange struct{ ID, Key, Previous, Value string }

func (e *NumberEditor) Update(msg tea.Msg, current mihomo.GeneralSettings, installed bool) (NumberChange, tea.Cmd) {
	if key, ok := msg.(tea.KeyPressMsg); ok {
		switch key.String() {
		case "esc":
			*e = NumberEditor{}
			return NumberChange{}, nil
		case "enter", "tab":
			key, previous, enabled := NumberSetting(e.ID, current)
			draft := strings.TrimSpace(e.Input.Value())
			if !enabled || !installed || draft == "" && (key == "keep-alive-idle" || key == "keep-alive-interval") {
				*e = NumberEditor{}
				return NumberChange{}, nil
			}
			next, err := current.With(key, draft)
			if err != nil {
				e.Invalid = true
				return NumberChange{}, nil
			}
			_, value, _ := NumberSetting(e.ID, next)
			change := NumberChange{ID: e.ID, Key: key, Previous: previous, Value: value}
			*e = NumberEditor{}
			return change, nil
		}
	}
	var cmd tea.Cmd
	before := e.Input.Value()
	e.Input, cmd = e.Input.Update(msg)
	if e.Input.Value() != before {
		e.Invalid = false
	}
	return NumberChange{}, cmd
}
