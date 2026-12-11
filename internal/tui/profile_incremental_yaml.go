package tui

import (
	"bytes"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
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

func (c *customizationEditor) incrementalYAMLSubmission() (app.ProfileCustomization, error) {
	edits, err := c.decodeIncrementalYAML()
	if err != nil {
		return app.ProfileCustomization{}, err
	}
	draft := c.draft
	draft.Edits = edits
	draft.YAMLKind = c.page.name
	draft.YAMLText = c.incremental.yaml.Value()
	if c.incremental.yamlCRLF {
		draft.YAMLText = strings.ReplaceAll(draft.YAMLText, "\n", "\r\n")
	}
	return draft, nil
}

func (c *customizationEditor) incrementalYAMLValue() (string, error) {
	var stored string
	switch c.page.name {
	case "rules":
		stored = c.draft.Documents.Rules
	case "proxies":
		stored = c.draft.Documents.Proxies
	case "groups":
		stored = c.draft.Documents.Groups
	}
	if stored != "" {
		return stored, nil
	}
	var raw []byte
	var err error
	if c.page.name == "rules" {
		raw, err = mihomo.EncodeRuleEditorYAML(c.draft.Edits.Rules)
	} else {
		raw, err = mihomo.EncodeOutboundEditorYAML(c.outboundEdits())
	}
	return string(raw), err
}

func (m *Model) setIncrementalMode(mode incrementalEditMode) tea.Cmd {
	c := &m.profileDialogs.customization
	e := &c.incremental
	if mode == incrementalYAMLMode {
		value, err := c.incrementalYAMLValue()
		if err != nil {
			m.failure = m.localizeError(err)
			return nil
		}
		// The textarea displays LF. Keep the original CRLF convention on
		// an edited document, just like the full subscription editor.
		e.yamlCRLF = strings.Contains(value, "\r\n") && strings.Count(value, "\r\n") == strings.Count(value, "\n")
		if e.yamlCRLF {
			value = strings.ReplaceAll(value, "\r\n", "\n")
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
	e.blockedDelete = nil
	e.yamlDirty, e.yamlZoomed = false, false
	m.failure = ""
	return m.focusIncremental(m.incrementalBodyControls()[0])
}

func (m *Model) leaveIncrementalYAML() tea.Cmd {
	c := &m.profileDialogs.customization
	e := &c.incremental
	if !e.yamlDirty {
		return m.setIncrementalMode(incrementalFormMode)
	}
	draft, err := c.incrementalYAMLSubmission()
	if err != nil {
		m.failure = m.localizeError(err)
		return m.focusIncremental(incrementalYAMLText)
	}
	e.returnToVisual = true
	return m.previewCustomization(draft)
}
