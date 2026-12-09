package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

type customizationItem struct {
	action string
	label  string
	note   string
}

func (m *Model) customizationItem(action string) customizationItem {
	return customizationItem{action: action, label: m.tr("customization." + action)}
}

func (m *Model) customizationItems(actions ...string) []customizationItem {
	items := make([]customizationItem, 0, len(actions))
	for _, action := range actions {
		items = append(items, m.customizationItem(action))
	}
	return items
}

func (m *Model) customizationRows() []customizationItem {
	c := &m.profileDialogs.customization
	item, items := m.customizationItem, m.customizationItems
	switch c.page.name {
	case "hub":
		if c.draft.Token == "" {
			return nil
		}
		rows := items("profile", "global", "rules", "proxies", "groups", "source")
		if c.id == "default" {
			rows[0].label = m.tr("customization.default_override")
		}
		rows[0].note = m.customizationOverrideStatus(c.draft.HasProfileOverride, c.draft.ProfileOverrideEnabled)
		rows[1].note = m.customizationOverrideStatus(c.draft.HasGlobalOverride, c.draft.GlobalOverrideEnabled)
		if len(c.draft.Effective) != 0 {
			rows = append(rows, items("effective", "diff")...)
		}
		if len(c.draft.View.Notices) != 0 || len(c.draft.View.Managed) != 0 || c.draft.BuildError != nil {
			rows = append(rows, item("diagnostics"))
		}
		return rows
	case "profile", "global":
		has, enabled := c.draft.HasProfileOverride, c.draft.ProfileOverrideEnabled
		if c.page.name == "global" {
			has, enabled = c.draft.HasGlobalOverride, c.draft.GlobalOverrideEnabled
		}
		if !has {
			return items("create-override")
		}
		toggle := "enable-override"
		if enabled {
			toggle = "disable-override"
		}
		return items("edit-override", toggle, "delete-override")
	case "rules":
		rows := make([]customizationItem, 0, len(c.rules()))
		for i, rule := range c.rules() {
			rows = append(rows, customizationItem{"rule-row", fmt.Sprintf("%d  %s", i+1, layout.Clean(rule.Text)), m.customizationSource(rule.Source)})
		}
		return rows
	case "proxies", "groups":
		rows := make([]customizationItem, 0, len(c.outbounds()))
		for _, row := range c.outbounds() {
			kind, _ := row.Fields["type"].(string)
			rows = append(rows, customizationItem{"outbound-row", layout.Clean(row.Name), strings.TrimSpace(layout.Clean(kind) + " · " + m.customizationSource(row.Source))})
		}
		return rows
	case "rule-placement":
		return items("prepend", "append")
	case "members", "providers":
		names := c.groupList()
		rows := make([]customizationItem, 0, len(names))
		for _, name := range names {
			rows = append(rows, customizationItem{"member-row", layout.Clean(name), ""})
		}
		return rows
	case "choose-member":
		current := c.groupList()
		var rows []customizationItem
		for _, name := range c.possibleGroupMembers() {
			// Use the display name only for presentation. The action carries
			// the original stable identity, including whitespace.
			if name != c.currentGroup().Name && !slices.Contains(current, name) {
				rows = append(rows, customizationItem{"choose:" + name, layout.Clean(name), ""})
			}
		}
		return rows
	case "actions":
		return m.customizationActionRows()
	case "more":
		switch c.category() {
		case "rules", "proxies", "groups":
			return items("find", "changes")
		}
	case "changes":
		if c.category() == "rules" {
			changes := c.draft.Edits.Rules.Changes
			rows := make([]customizationItem, 0, len(changes))
			for _, change := range changes {
				label := fmt.Sprintf("%s #%d", layout.Clean(change.Target.Text), change.Target.Occurrence)
				rows = append(rows, customizationItem{"restore-rule", label, m.tr("customization.restore")})
			}
			for _, rule := range c.draft.Edits.Rules.Remove {
				rows = append(rows, customizationItem{"restore-rule", layout.Clean(rule), m.tr("customization.restore")})
			}
			return rows
		}
		edits := c.outboundEdits()
		rows := make([]customizationItem, 0, len(edits))
		for _, edit := range edits {
			rows = append(rows, customizationItem{"restore-outbound", layout.Clean(edit.Name), m.tr("customization.restore")})
		}
		return rows
	}
	return nil
}

func (m *Model) customizationActionRows() []customizationItem {
	c := &m.profileDialogs.customization
	if len(c.history) == 0 {
		return nil
	}
	parent := c.history[len(c.history)-1]
	switch parent.name {
	case "rules":
		rows := m.customizationItems("replace")
		if c.rule.Source == mihomo.EditSourceCustom {
			slot := customRuleSlot(&c.draft.Edits.Rules, c.rule)
			if c.rule.Index > 0 {
				rows = append(rows, m.customizationItem("up"))
			}
			if slot != nil && c.rule.Index+1 < len(*slot) {
				rows = append(rows, m.customizationItem("down"))
			}
		} else {
			rows = append(rows, m.customizationItems("before", "after")...)
		}
		return append(rows, m.customizationItem("remove"))
	case "proxies", "groups":
		rows := m.customizationItems("inspect", "edit-outbound")
		if parent.name == "groups" {
			rows = append(rows, m.customizationItems("members", "providers")...)
		}
		if c.outbound.Source == mihomo.EditSourceCustom {
			edits := c.outboundEdits()
			i := findOutboundEdit(edits, c.outbound.Target)
			if adjacentCustomOutbound(edits, i, true) >= 0 {
				rows = append(rows, m.customizationItem("up"))
			}
			if adjacentCustomOutbound(edits, i, false) >= 0 {
				rows = append(rows, m.customizationItem("down"))
			}
		}
		return append(rows, m.customizationItem("remove"))
	case "members", "providers":
		var rows []customizationItem
		if parent.selected > 0 {
			rows = append(rows, m.customizationItem("up"))
		}
		if parent.selected+1 < len(c.groupList()) {
			rows = append(rows, m.customizationItem("down"))
		}
		return append(rows, m.customizationItem("remove"))
	}
	return nil
}

func (m *Model) customizationSource(source mihomo.EditSource) string {
	key := "base"
	switch source {
	case mihomo.EditSourceOverlay:
		key = "profile"
	case mihomo.EditSourceGlobalOverlay:
		key = "global"
	case mihomo.EditSourceCustom:
		key = "custom"
	case mihomo.EditSourceModified:
		key = "modified"
	}
	return m.tr("customization.origin." + key)
}

func (m *Model) customizationOverrideStatus(present, enabled bool) string {
	if !present {
		return m.tr("customization.absent")
	}
	if enabled {
		return m.tr("customization.enabled")
	}
	return m.tr("customization.disabled")
}

func (m *Model) activateCustomizationRow(index int) tea.Cmd {
	c := &m.profileDialogs.customization
	rows := m.customizationRows()
	if index < 0 || index >= len(rows) {
		return nil
	}
	c.page.selected, c.page.focus = index, customList
	m.failure = ""
	action := rows[index].action
	if name, ok := strings.CutPrefix(action, "choose:"); ok {
		c.back()
		return m.editCustomizationMembers("add", []string{name})
	}
	switch action {
	case "rules", "proxies", "groups", "profile", "global", "changes":
		c.open(action)
	case "members", "providers":
		c.group = c.outbound
		// Member edits return directly to the group list when finished.
		c.back()
		c.open(action)
	case "effective", "source":
		content := c.draft.Effective
		if action == "source" {
			content = c.draft.Source
		}
		return m.openCustomizationPreview(action, content)
	case "diff":
		return m.openCustomizationPreview("diff", nil)
	case "diagnostics":
		return m.openCustomizationPreview("diagnostics", []byte(m.customizationDiagnostics()))
	case "inspect":
		return m.openCustomizationPreview("inspect", []byte(yamlDocument(c.outbound.Fields)))
	case "create-override", "edit-override":
		return m.editCustomizationOverride()
	case "enable-override", "disable-override":
		return m.changeCustomizationOverride(false)
	case "delete-override":
		c.confirmation = "delete"
		c.open("confirm")
		c.page.focus = customBack
	case "rule-row":
		c.rule = c.rules()[index]
		c.open("actions")
	case "outbound-row":
		c.outbound = c.outbounds()[index]
		c.open("actions")
	case "member-row":
		c.open("actions")
	case "prepend", "append", "before", "after":
		return m.openCustomizationInput(action, "", m.tr("customization.rule_placeholder"))
	case "replace":
		return m.openCustomizationInput(action, c.rule.Text, m.tr("customization.rule_placeholder"))
	case "edit-outbound":
		i := findOutboundEdit(c.outboundEdits(), c.outbound.Target)
		var initial string
		if i >= 0 {
			initial = yamlDocument(c.outboundEdits()[i].Fields)
		}
		if initial == "" || initial == "{}" || initial == "null" {
			initial = ""
		}
		placeholder := "port: 1080"
		if c.category() == "groups" {
			placeholder = "type: select"
		}
		return m.openCustomizationInput(action, initial, placeholder)
	case "up", "down", "remove":
		switch c.history[len(c.history)-1].name {
		case "members", "providers":
			return m.editCustomizationMembers(action, nil)
		case "rules":
			return m.editCustomizationRules(action, nil)
		case "proxies", "groups":
			return m.changeCustomizationOutbound(action)
		}
	case "restore-rule", "restore-outbound":
		c.change, c.confirmation = index, action
		c.open("confirm")
		c.page.focus = customBack
	case "find":
		return m.openCustomizationInput("find", "", m.tr("customization.find_placeholder"))
	}
	return nil
}

func (m *Model) customizationConfirm() tea.Cmd {
	c := &m.profileDialogs.customization
	switch c.confirmation {
	case "discard":
		m.closeCustomization()
	case "delete":
		return m.changeCustomizationOverride(true)
	case "reset-members":
		c.back()
		return m.editCustomizationMembers("reset", nil)
	case "restore-rule":
		c.back()
		return m.restoreCustomizationRule()
	case "restore-outbound":
		c.back()
		return m.changeCustomizationOutbound("restore-outbound")
	}
	return nil
}

func (m *Model) customizationClick(id string) tea.Cmd {
	c := &m.profileDialogs.customization
	if m.busy || m.quitting {
		return nil
	}
	if row, ok := strings.CutPrefix(id, "customization.row."); ok {
		i, err := strconv.Atoi(row)
		if err == nil {
			return m.activateCustomizationRow(i)
		}
		return nil
	}
	switch id {
	case customText:
		c.page.focus = customText
		return c.text.Focus()
	case customBack:
		return m.customizationBack()
	case customSave:
		switch c.page.name {
		case "confirm":
			return m.customizationConfirm()
		case "input":
			return m.submitCustomizationText()
		}
		return m.saveCustomization()
	case customMore:
		if c.page.name == "members" || c.page.name == "providers" {
			c.confirmation = "reset-members"
			c.open("confirm")
			c.page.focus = customBack
		} else {
			c.open("more")
		}
	case customAdd:
		switch c.page.name {
		case "rules":
			c.open("rule-placement")
		case "proxies", "groups":
			key := "proxy_placeholder"
			if c.page.name == "groups" {
				key = "group_placeholder"
			}
			return m.openCustomizationInput("add-outbound", "", m.tr("customization."+key))
		case "members", "providers":
			c.open("choose-member")
		case "choose-member":
			return m.openCustomizationInput("add-member", "", m.tr("customization.member_placeholder"))
		}
	}
	return nil
}

func (m *Model) customizationKey(key tea.KeyPressMsg) tea.Cmd {
	c := &m.profileDialogs.customization
	if key.String() == "esc" {
		return m.customizationBack()
	}
	if m.busy || m.quitting {
		return nil
	}
	if key.String() == "ctrl+s" && c.page.name == "input" {
		return m.submitCustomizationText()
	}
	if c.page.focus == customText && key.String() != "tab" && key.String() != "shift+tab" {
		return m.customizationTextInput(key)
	}
	rows := m.customizationRows()
	switch key.String() {
	case "tab", "shift+tab":
		focus := m.customizationFocusOrder(len(rows) != 0)
		i := slices.Index(focus, c.page.focus)
		delta := 1
		if key.String() == "shift+tab" {
			delta = -1
			if i == -1 {
				i = 0
			}
		}
		c.page.focus = focus[(i+delta+len(focus))%len(focus)]
		if c.page.focus == customText {
			return c.text.Focus()
		}
		if c.page.name == "input" {
			c.text.Blur()
		}
	case "up", "k", "down", "j", "pgup", "pgdown", "home", "end":
		m.moveCustomizationRow(key.String(), len(rows))
	case "enter", "space":
		if c.page.focus == customList {
			return m.activateCustomizationRow(c.page.selected)
		}
		return m.customizationClick(c.page.focus)
	case "a":
		return m.customizationClick(customAdd)
	case "/":
		switch c.page.name {
		case "rules", "proxies", "groups":
			return m.openCustomizationInput("find", "", m.tr("customization.find_placeholder"))
		}
	}
	return nil
}

func (m *Model) moveCustomizationRow(key string, count int) {
	c := &m.profileDialogs.customization
	if count == 0 {
		return
	}
	switch key {
	case "up", "k":
		c.page.selected--
	case "down", "j":
		c.page.selected++
	case "pgup":
		c.page.selected -= 8
	case "pgdown":
		c.page.selected += 8
	case "home":
		c.page.selected = 0
	case "end":
		c.page.selected = count - 1
	}
	c.page.selected = min(max(c.page.selected, 0), count-1)
	c.page.focus = customList
}

func (m *Model) findCustomizationRow(needle string) tea.Cmd {
	c := &m.profileDialogs.customization
	c.backToList()
	if c.page.name == "more" {
		c.back()
	}
	rows := m.customizationRows()
	needle = strings.ToLower(strings.TrimSpace(needle))
	for offset := 1; needle != "" && offset <= len(rows); offset++ {
		i := (c.page.selected + offset) % len(rows)
		if strings.Contains(strings.ToLower(rows[i].label), needle) {
			c.page.selected, c.page.focus = i, customList
			return nil
		}
	}
	m.failure = m.tr("customization.find_empty")
	return nil
}
