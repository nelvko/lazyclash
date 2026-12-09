package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/mihomo"
)

func (c *customizationEditor) hasUnstagedYAML() bool {
	return c.incrementalPage() && c.incremental.mode == incrementalYAMLMode && c.incremental.yamlDirty
}

func (e *incrementalEditor) decodeYAML() (mihomo.ConfigEdits, error) {
	value := e.yaml.Value()
	if strings.TrimSpace(value) == "" {
		return mihomo.ConfigEdits{}, nil
	}
	return mihomo.DecodeConfigEdits([]byte(value))
}

func (m *Model) setIncrementalMode(mode incrementalEditMode) tea.Cmd {
	c := &m.profileDialogs.customization
	e := &c.incremental
	if mode == incrementalYAMLMode {
		raw, err := mihomo.EncodeConfigEdits(c.draft.Edits)
		if err != nil {
			m.failure = m.localizeError(err)
			return nil
		}
		value := string(raw)
		if value == "" {
			value = c.page.name + ": []\n"
			if c.page.name == "rules" {
				value = "prepend: []\nappend: []\n"
			}
		}
		e.yaml.SetValue(value)
		if e.yaml.Value() != value {
			m.failure = m.incrementalLabel("yaml_load_error")
			return nil
		}
		e.yaml.MoveToBegin()
		e.yamlOriginal = value
	}
	e.mode, e.picking, e.scroll = mode, false, 0
	e.yamlDirty = false
	m.failure = ""
	return m.focusIncremental(m.incrementalBodyControls()[0])
}

func (m *Model) leaveIncrementalYAML() tea.Cmd {
	e := &m.profileDialogs.customization.incremental
	if !e.yamlDirty {
		return m.setIncrementalMode(incrementalFormMode)
	}
	edits, err := e.decodeYAML()
	if err != nil {
		m.failure = m.localizeError(err)
		return m.focusIncremental(incrementalYAMLText)
	}
	e.returnToVisual = true
	return m.updateCustomizationEdits(edits)
}
