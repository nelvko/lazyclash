package tui

import (
	"bytes"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/mihomo"
)

func (c *customizationEditor) hasUnstagedYAML() bool {
	return c.incrementalPage() && c.incremental.mode == incrementalYAMLMode && c.incremental.yamlDirty
}

func (c *customizationEditor) decodeIncrementalYAML() (mihomo.ConfigEdits, error) {
	raw := []byte(c.incremental.yaml.Value())
	edits := c.draft.Edits
	if c.page.name == "rules" {
		rules, err := mihomo.DecodeRuleEditorYAML(raw)
		if err != nil {
			return mihomo.ConfigEdits{}, err
		}
		edits.Rules = rules
		return edits, nil
	}
	outbounds, err := mihomo.DecodeOutboundEditorYAML(raw)
	if err != nil {
		return mihomo.ConfigEdits{}, err
	}

	// A comment or formatting change must not reorder an otherwise unchanged
	// aggregate patch or introduce its redundant definition name.
	currentYAML, oldErr := mihomo.EncodeOutboundEditorYAML(c.outboundEdits())
	nextYAML, newErr := mihomo.EncodeOutboundEditorYAML(outbounds)
	if newErr != nil {
		return mihomo.ConfigEdits{}, newErr
	}
	if oldErr == nil && bytes.Equal(currentYAML, nextYAML) {
		return edits, nil
	}
	if c.page.name == "groups" {
		edits.Groups = outbounds
	} else {
		edits.Proxies = outbounds
	}
	return edits, nil
}

func (m *Model) setIncrementalMode(mode incrementalEditMode) tea.Cmd {
	c := &m.profileDialogs.customization
	e := &c.incremental
	if mode == incrementalYAMLMode {
		var raw []byte
		var err error
		if c.page.name == "rules" {
			raw, err = mihomo.EncodeRuleEditorYAML(c.draft.Edits.Rules)
		} else {
			raw, err = mihomo.EncodeOutboundEditorYAML(c.outboundEdits())
		}
		if err != nil {
			m.failure = m.localizeError(err)
			return nil
		}
		value := string(raw)
		e.yaml.SetValue(value)
		if e.yaml.Value() != value {
			m.failure = m.incrementalLabel("yaml_load_error")
			return nil
		}
		e.yaml.MoveToBegin()
		e.yamlOriginal = value
	}
	e.mode, e.picking, e.scroll = mode, false, 0
	e.blockedDelete = nil
	e.yamlDirty = false
	m.failure = ""
	return m.focusIncremental(m.incrementalBodyControls()[0])
}

func (m *Model) leaveIncrementalYAML() tea.Cmd {
	c := &m.profileDialogs.customization
	e := &c.incremental
	if !e.yamlDirty {
		return m.setIncrementalMode(incrementalFormMode)
	}
	edits, err := c.decodeIncrementalYAML()
	if err != nil {
		m.failure = m.localizeError(err)
		return m.focusIncremental(incrementalYAMLText)
	}
	e.returnToVisual = true
	return m.updateCustomizationEdits(edits)
}
