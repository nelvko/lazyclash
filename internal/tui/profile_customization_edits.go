package tui

import (
	"bytes"
	"errors"
	"io"
	"slices"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"gopkg.in/yaml.v3"

	"github.com/nelvko/lazyclash/internal/mihomo"
)

func (c *customizationEditor) rules() []mihomo.RuleRow {
	return c.draft.View.RuleEditorRows
}

func (c *customizationEditor) outbounds() []mihomo.OutboundRow {
	if c.category() == "groups" {
		return c.draft.View.GroupEditorRows
	}
	return c.draft.View.ProxyEditorRows
}

func (c *customizationEditor) outboundEdits() []mihomo.OutboundEdit {
	if c.category() == "groups" {
		return c.draft.Edits.Groups
	}
	return c.draft.Edits.Proxies
}

func (m *Model) applyCustomizationOutbounds(outbounds []mihomo.OutboundEdit) tea.Cmd {
	c := &m.profileDialogs.customization
	edits := c.draft.Edits
	if c.category() == "groups" {
		edits.Groups = outbounds
	} else {
		edits.Proxies = outbounds
	}
	return m.updateCustomizationEdits(edits)
}

func (m *Model) openCustomizationInput(operation, value, placeholder string) tea.Cmd {
	c := &m.profileDialogs.customization
	c.open("input")
	c.page.focus = customText
	c.operation = operation
	c.text = *newAccessTextarea(cleanMultiline(value), placeholder, 4)
	m.failure = ""
	return c.text.Focus()
}

func (m *Model) customizationTextInput(msg tea.Msg) tea.Cmd {
	c := &m.profileDialogs.customization
	if c.incrementalPage() {
		return m.incrementalTextInput(msg)
	}
	if c.page.name != "input" || c.page.focus != customText || m.busy || m.quitting {
		return nil
	}
	previous := c.text.Value()
	var cmd tea.Cmd
	c.text, cmd = c.text.Update(msg)
	if previous != c.text.Value() {
		m.failure = ""
	}
	return cmd
}

func (m *Model) submitCustomizationText() tea.Cmd {
	c := &m.profileDialogs.customization
	text := c.text.Value()
	switch c.operation {
	case "prepend", "append":
		rows := textLines(text)
		if len(rows) == 0 {
			m.failure = m.tr("customization.rule_input_error")
			return nil
		}
		for _, rule := range rows {
			if strings.IndexFunc(rule, unicode.IsControl) >= 0 {
				m.failure = m.tr("customization.rule_input_error")
				return nil
			}
		}
		return m.editCustomizationRules(c.operation, rows)
	case "add-outbound":
		field := "proxies"
		if c.category() == "groups" {
			field = "proxy-groups"
		}
		values, err := parseOutboundInput(text, field)
		if err != nil {
			m.failure = m.tr("customization.outbound_input_error")
			return nil
		}
		return m.addCustomizationOutbounds(values, false)
	}
	return nil
}

func textLines(text string) []string {
	var rows []string
	for line := range strings.SplitSeq(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			rows = append(rows, line)
		}
	}
	return rows
}

func (m *Model) editCustomizationRules(operation string, values []string) tea.Cmd {
	c := &m.profileDialogs.customization
	edits := c.draft.Edits
	draft := edits.Rules
	draft.Prepend, draft.Append, draft.Remove = slices.Clone(draft.Prepend), slices.Clone(draft.Append), slices.Clone(draft.Remove)
	switch operation {
	case "restore":
		i := slices.Index(draft.Remove, c.rule.Text)
		if i < 0 {
			return nil
		}
		draft.Remove = slices.Delete(draft.Remove, i, i+1)
	case "prepend":
		draft.Prepend = append(slices.Clone(values), draft.Prepend...)
	case "append":
		draft.Append = append(draft.Append, values...)
	case "remove":
		if c.rule.Source != mihomo.EditSourceCustom {
			if slices.Contains(draft.Remove, c.rule.Text) {
				return nil
			}
			draft.Remove = append(draft.Remove, c.rule.Text)
			break
		}
		slot := customRuleSlot(&draft, c.rule)
		i := c.rule.Index
		if slot == nil || i < 0 || i >= len(*slot) {
			return nil
		}
		*slot = slices.Delete(*slot, i, i+1)
	case "relocate":
		slot := customRuleSlot(&draft, c.rule)
		i := c.rule.Index
		if slot == nil || i < 0 || i >= len(*slot) {
			return nil
		}
		value := (*slot)[i]
		*slot = slices.Delete(*slot, i, i+1)
		if c.rule.Position == mihomo.RulePrepend {
			draft.Append = append(draft.Append, value)
		} else {
			draft.Prepend = append([]string{value}, draft.Prepend...)
		}
	default:
		return nil
	}
	edits.Rules = draft
	return m.updateCustomizationEdits(edits)
}

func customRuleSlot(draft *mihomo.RuleEdits, row mihomo.RuleRow) *[]string {
	switch row.Position {
	case mihomo.RulePrepend:
		return &draft.Prepend
	case mihomo.RuleAppend:
		return &draft.Append
	default:
		return nil
	}
}

var invalidOutboundInput = errors.New("expected a Mihomo mapping or list")

func parseOutboundInput(text, field string) ([]map[string]any, error) {
	decoder := yaml.NewDecoder(strings.NewReader(text))
	var document any
	if err := decoder.Decode(&document); err != nil {
		return nil, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, invalidOutboundInput
	}
	if value, ok := document.(map[string]any); ok {
		if list, wrapped := value[field]; wrapped && len(value) == 1 {
			document = list
		} else {
			return []map[string]any{value}, nil
		}
	}
	if list, ok := document.([]any); ok && len(list) > 0 {
		values := make([]map[string]any, 0, len(list))
		for _, item := range list {
			entry, ok := item.(map[string]any)
			name, _ := entry["name"].(string)
			if !ok || strings.TrimSpace(name) == "" {
				return nil, invalidOutboundInput
			}
			values = append(values, entry)
		}
		return values, nil
	}
	return nil, invalidOutboundInput
}

func (m *Model) addCustomizationOutbounds(values []map[string]any, prepend bool) tea.Cmd {
	c := &m.profileDialogs.customization
	edits := slices.Clone(c.outboundEdits())
	names := make(map[string]bool, len(values))
	additions := make([]mihomo.OutboundEdit, 0, len(values))
	for _, fields := range values {
		name, _ := fields["name"].(string)
		if !validOutboundName(name) || names[name] || findOutboundEdit(edits, name) >= 0 ||
			slices.ContainsFunc(c.outbounds(), func(row mihomo.OutboundRow) bool { return row.Name == name }) {
			m.failure = m.tr("customization.outbound_name_error")
			return nil
		}
		if kind, _ := fields["type"].(string); strings.TrimSpace(kind) == "" {
			m.failure = m.tr("customization.outbound_type_error")
			return nil
		}
		names[name] = true
		additions = append(additions, mihomo.OutboundEdit{Name: name, Action: mihomo.OutboundAdd, Prepend: prepend, Fields: fields})
	}
	if len(additions) == 0 {
		return nil
	}
	if prepend {
		edits = append(additions, edits...)
	} else {
		edits = append(edits, additions...)
	}
	cmd := m.applyCustomizationOutbounds(edits)
	if cmd != nil {
		c.incremental.outboundSelection = additions[0].Name
	}
	return cmd
}

func validOutboundName(name string) bool {
	return strings.TrimSpace(name) != "" && strings.IndexFunc(name, unicode.IsControl) == -1
}

func findOutboundEdit(edits []mihomo.OutboundEdit, name string) int {
	return slices.IndexFunc(edits, func(edit mihomo.OutboundEdit) bool { return edit.Name == name })
}

func (m *Model) changeCustomizationOutbound(operation, target string) tea.Cmd {
	c := &m.profileDialogs.customization
	edits := slices.Clone(c.outboundEdits())
	i := findOutboundEdit(edits, target)
	switch operation {
	case "remove":
		if i < 0 {
			edits = append(edits, mihomo.OutboundEdit{Name: target, Action: mihomo.OutboundRemove})
		} else if edits[i].Action == mihomo.OutboundAdd {
			edits = slices.Delete(edits, i, i+1)
		} else {
			return nil
		}
	case "restore":
		if i < 0 || edits[i].Action != mihomo.OutboundRemove {
			return nil
		}
		edits = slices.Delete(edits, i, i+1)
	case "relocate":
		if i < 0 || edits[i].Action != mihomo.OutboundAdd {
			return nil
		}
		edit := edits[i]
		edit.Prepend = !edit.Prepend
		edits = slices.Delete(edits, i, i+1)
		if edit.Prepend {
			edits = slices.Insert(edits, 0, edit)
		} else {
			edits = append(edits, edit)
		}
	default:
		return nil
	}
	return m.applyCustomizationOutbounds(edits)
}

func yamlDocument(value any) string {
	var buf bytes.Buffer
	encoder := yaml.NewEncoder(&buf)
	encoder.SetIndent(2)
	if err := encoder.Encode(value); err != nil {
		return ""
	}
	return strings.TrimSuffix(buf.String(), "\n")
}
