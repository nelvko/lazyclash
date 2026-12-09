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
	return c.draft.View.Rules
}

func (c *customizationEditor) outbounds() []mihomo.OutboundRow {
	if c.category() == "groups" {
		return c.draft.View.Groups
	}
	return c.draft.View.Proxies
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
	case "find":
		return m.findCustomizationRow(text)
	case "prepend", "append", "before", "after", "replace":
		rows := textLines(text)
		if len(rows) == 0 || c.operation == "replace" && len(rows) != 1 {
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
	case "add-outbound", "edit-outbound":
		field := "proxies"
		if c.category() == "groups" {
			field = "proxy-groups"
		}
		add := c.operation == "add-outbound"
		values, err := parseOutboundInput(text, field, add)
		if err != nil {
			m.failure = m.tr("customization.outbound_input_error")
			return nil
		}
		return m.editCustomizationOutbounds(values, add)
	case "add-member":
		values := strings.Split(strings.TrimRight(text, "\n"), "\n")
		values = slices.DeleteFunc(values, func(value string) bool { return strings.TrimSpace(value) == "" })
		if len(values) == 0 {
			m.failure = m.tr("customization.member_input_error")
			return nil
		}
		for _, value := range values {
			if !slices.Contains(c.possibleGroupMembers(), value) || c.groupListField() != "use" && value == c.currentGroup().Name {
				m.failure = m.tr("customization.unknown_member")
				return nil
			}
		}
		return m.editCustomizationMembers("add", values)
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

func findRuleChange(changes []mihomo.RuleChange, target mihomo.RuleKey) int {
	return slices.IndexFunc(changes, func(change mihomo.RuleChange) bool { return change.Target == target })
}

func copyRuleEdits(draft mihomo.RuleEdits) mihomo.RuleEdits {
	draft.Prepend, draft.Append = slices.Clone(draft.Prepend), slices.Clone(draft.Append)
	draft.Remove = slices.Clone(draft.Remove)
	draft.Changes = slices.Clone(draft.Changes)
	for i := range draft.Changes {
		draft.Changes[i].Before = slices.Clone(draft.Changes[i].Before)
		draft.Changes[i].After = slices.Clone(draft.Changes[i].After)
	}
	return draft
}

func (m *Model) editCustomizationRules(operation string, values []string) tea.Cmd {
	c := &m.profileDialogs.customization
	edits := c.draft.Edits
	draft := copyRuleEdits(edits.Rules)
	if operation == "restore" {
		i := slices.Index(draft.Remove, c.rule.Text)
		if i < 0 {
			return nil
		}
		draft.Remove = slices.Delete(draft.Remove, i, i+1)
	} else if operation == "prepend" {
		draft.Prepend = append(slices.Clone(values), draft.Prepend...)
	} else if operation == "append" {
		draft.Append = append(draft.Append, values...)
	} else if c.rule.Source == mihomo.EditSourceCustom {
		slot := customRuleSlot(&draft, c.rule)
		if slot == nil || c.rule.Index < 0 || c.rule.Index >= len(*slot) {
			return nil
		}
		i := c.rule.Index
		switch operation {
		case "replace":
			(*slot)[i] = values[0]
		case "remove":
			*slot = slices.Delete(*slot, i, i+1)
		case "relocate":
			value := (*slot)[i]
			switch c.rule.Position {
			case mihomo.RulePrepend:
				draft.Prepend = slices.Delete(draft.Prepend, i, i+1)
				draft.Append = append(draft.Append, value)
			case mihomo.RuleAppend:
				draft.Append = slices.Delete(draft.Append, i, i+1)
				draft.Prepend = append([]string{value}, draft.Prepend...)
			default:
				return nil
			}
		case "up":
			if i != 0 {
				(*slot)[i], (*slot)[i-1] = (*slot)[i-1], (*slot)[i]
			}
		case "down":
			if i+1 < len(*slot) {
				(*slot)[i], (*slot)[i+1] = (*slot)[i+1], (*slot)[i]
			}
		}
	} else if operation == "remove" {
		if slices.Contains(draft.Remove, c.rule.Text) {
			return nil
		}
		draft.Remove = append(draft.Remove, c.rule.Text)
	} else {
		i := findRuleChange(draft.Changes, c.rule.Target)
		if i < 0 {
			i = len(draft.Changes)
			draft.Changes = append(draft.Changes, mihomo.RuleChange{Target: c.rule.Target})
		}
		change := &draft.Changes[i]
		switch operation {
		case "replace":
			change.Replacement = &values[0]
		case "before":
			change.Before = append(change.Before, values...)
		case "after":
			change.After = append(change.After, values...)
		}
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
	}
	i := findRuleChange(draft.Changes, row.Target)
	if i < 0 {
		return nil
	}
	if row.Position == mihomo.RuleBefore {
		return &draft.Changes[i].Before
	}
	if row.Position == mihomo.RuleAfter {
		return &draft.Changes[i].After
	}
	return nil
}

func (m *Model) restoreCustomizationRule() tea.Cmd {
	c := &m.profileDialogs.customization
	edits := c.draft.Edits
	if c.change < 0 || c.change >= len(edits.Rules.Changes)+len(edits.Rules.Remove) {
		return nil
	}
	if count := len(edits.Rules.Changes); c.change < count {
		edits.Rules.Changes = slices.Delete(slices.Clone(edits.Rules.Changes), c.change, c.change+1)
	} else {
		i := c.change - count
		edits.Rules.Remove = slices.Delete(slices.Clone(edits.Rules.Remove), i, i+1)
	}
	return m.updateCustomizationEdits(edits)
}

var invalidOutboundInput = errors.New("expected a Mihomo mapping or list")

func parseOutboundInput(text, field string, batch bool) ([]map[string]any, error) {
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
		if list, wrapped := value[field]; batch && wrapped && len(value) == 1 {
			document = list
		} else {
			return []map[string]any{value}, nil
		}
	}
	if list, ok := document.([]any); ok && batch && len(list) > 0 {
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

func (m *Model) editCustomizationOutbounds(values []map[string]any, add bool) tea.Cmd {
	c := &m.profileDialogs.customization
	edits := slices.Clone(c.outboundEdits())
	if add {
		names := make(map[string]bool, len(values))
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
			edits = append(edits, mihomo.OutboundEdit{Name: name, Action: mihomo.OutboundAdd, Fields: fields})
		}
	} else {
		i := findOutboundEdit(edits, c.outbound.Target)
		if i < 0 {
			i = len(edits)
			edits = append(edits, mihomo.OutboundEdit{Name: c.outbound.Target, Action: mihomo.OutboundUpdate})
		}
		fields := values[0]
		if name, exists := fields["name"]; exists {
			value, ok := name.(string)
			if !ok || !validOutboundName(value) || slices.ContainsFunc(c.outbounds(), func(row mihomo.OutboundRow) bool {
				return row.Target != c.outbound.Target && row.Name == value
			}) {
				m.failure = m.tr("customization.outbound_name_error")
				return nil
			}
			if edits[i].Action == mihomo.OutboundAdd {
				if other := findOutboundEdit(edits, value); other >= 0 && other != i {
					m.failure = m.tr("customization.outbound_name_error")
					return nil
				}
				edits[i].Name = value
			}
		}
		if kind, exists := fields["type"]; exists || edits[i].Action == mihomo.OutboundAdd {
			if value, _ := kind.(string); strings.TrimSpace(value) == "" {
				m.failure = m.tr("customization.outbound_type_error")
				return nil
			}
		}
		edits[i].Fields = fields
		edits = dropEmptyOutboundEdit(edits, i)
	}
	return m.applyCustomizationOutbounds(edits)
}

func dropEmptyOutboundEdit(edits []mihomo.OutboundEdit, index int) []mihomo.OutboundEdit {
	edit := edits[index]
	if edit.Action == mihomo.OutboundUpdate && len(edit.Fields) == 0 && listEditsEmpty(edit.Members) && listEditsEmpty(edit.Providers) {
		return slices.Delete(edits, index, index+1)
	}
	return edits
}

func listEditsEmpty(edits mihomo.ListEdits) bool {
	return len(edits.Add)+len(edits.Remove)+len(edits.Order) == 0
}

func validOutboundName(name string) bool {
	return strings.TrimSpace(name) != "" && strings.IndexFunc(name, unicode.IsControl) == -1
}

func findOutboundEdit(edits []mihomo.OutboundEdit, name string) int {
	return slices.IndexFunc(edits, func(edit mihomo.OutboundEdit) bool { return edit.Name == name })
}

func (m *Model) changeCustomizationOutbound(operation string) tea.Cmd {
	c := &m.profileDialogs.customization
	edits := slices.Clone(c.outboundEdits())
	i := findOutboundEdit(edits, c.outbound.Target)
	switch operation {
	case "restore-outbound":
		if c.change < 0 || c.change >= len(edits) {
			return nil
		}
		edits = slices.Delete(edits, c.change, c.change+1)
	case "remove":
		if i < 0 {
			edits = append(edits, mihomo.OutboundEdit{Name: c.outbound.Target, Action: mihomo.OutboundRemove})
		} else if edits[i].Action == mihomo.OutboundAdd {
			edits = slices.Delete(edits, i, i+1)
		} else {
			edits[i] = mihomo.OutboundEdit{Name: c.outbound.Target, Action: mihomo.OutboundRemove}
		}
	case "up", "down":
		other := adjacentCustomOutbound(edits, i, operation == "up")
		if other < 0 {
			return nil
		}
		edits[i], edits[other] = edits[other], edits[i]
	}
	return m.applyCustomizationOutbounds(edits)
}

func adjacentCustomOutbound(edits []mihomo.OutboundEdit, index int, up bool) int {
	if index < 0 {
		return -1
	}
	delta := 1
	if up {
		delta = -1
	}
	for i := index + delta; i >= 0 && i < len(edits); i += delta {
		if edits[i].Action == mihomo.OutboundAdd {
			return i
		}
	}
	return -1
}

func (c *customizationEditor) groupListField() string {
	if c.page.name == "providers" || c.inside("providers") {
		return "use"
	}
	return "proxies"
}

func (c *customizationEditor) currentGroup() mihomo.OutboundRow {
	i := slices.IndexFunc(c.draft.View.Groups, func(group mihomo.OutboundRow) bool { return group.Target == c.group.Target })
	if i >= 0 {
		return c.draft.View.Groups[i]
	}
	return c.group
}

func (c *customizationEditor) hasGroupListEdits() bool {
	edits := c.draft.Edits.Groups
	i := findOutboundEdit(edits, c.group.Target)
	if i == -1 {
		return false
	}
	if c.groupListField() == "use" {
		return !listEditsEmpty(edits[i].Providers)
	}
	return !listEditsEmpty(edits[i].Members)
}

func (c *customizationEditor) possibleGroupMembers() []string {
	if c.groupListField() == "use" {
		return c.draft.View.ProxyProviders
	}
	return c.draft.View.GroupMemberNames
}

func (c *customizationEditor) groupList() []string {
	field := c.currentGroup().Fields[c.groupListField()]
	if names, ok := field.([]string); ok {
		return slices.Clone(names)
	}
	var names []string
	values, _ := field.([]any)
	for _, value := range values {
		if name, ok := value.(string); ok {
			names = append(names, name)
		}
	}
	return names
}

func (c *customizationEditor) inside(name string) bool {
	return slices.ContainsFunc(c.history, func(page customizationPage) bool { return page.name == name })
}

func (m *Model) editCustomizationMembers(operation string, values []string) tea.Cmd {
	c := &m.profileDialogs.customization
	edits := slices.Clone(c.draft.Edits.Groups)
	i := findOutboundEdit(edits, c.group.Target)
	if i < 0 {
		i = len(edits)
		edits = append(edits, mihomo.OutboundEdit{Name: c.group.Target, Action: mihomo.OutboundUpdate})
	}
	edit := &edits[i].Members
	if c.groupListField() == "use" {
		edit = &edits[i].Providers
	}
	edit.Add, edit.Remove, edit.Order = slices.Clone(edit.Add), slices.Clone(edit.Remove), slices.Clone(edit.Order)
	erase := func(list []string, name string) []string {
		return slices.DeleteFunc(list, func(item string) bool { return item == name })
	}
	selected := c.page.selected
	if c.page.name == "actions" && len(c.history) != 0 {
		selected = c.history[len(c.history)-1].selected
	}
	current := c.groupList()
	switch operation {
	case "add":
		for _, value := range values {
			edit.Remove = erase(edit.Remove, value)
			if !slices.Contains(edit.Add, value) && !slices.Contains(current, value) {
				edit.Add = append(edit.Add, value)
			}
		}
	case "remove":
		if selected >= len(current) {
			return nil
		}
		value := current[selected]
		if slices.Contains(edit.Add, value) {
			edit.Add = erase(edit.Add, value)
		} else if !slices.Contains(edit.Remove, value) {
			edit.Remove = append(edit.Remove, value)
		}
		edit.Order = erase(edit.Order, value)
	case "up", "down":
		delta := 1
		if operation == "up" {
			delta = -1
		}
		next := selected + delta
		if selected >= len(current) || next < 0 || next >= len(current) {
			return nil
		}
		current[selected], current[next] = current[next], current[selected]
		edit.Order = nil
		for _, name := range current {
			if !slices.Contains(edit.Order, name) {
				edit.Order = append(edit.Order, name)
			}
		}
	case "reset":
		*edit = mihomo.ListEdits{}
	}
	all := c.draft.Edits
	all.Groups = dropEmptyOutboundEdit(edits, i)
	return m.updateCustomizationEdits(all)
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
