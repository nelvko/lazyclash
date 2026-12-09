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
	items := m.customizationItems
	switch c.page.name {
	case "hub":
		return m.customizationRail()
	case "profile", inheritedGlobalPage:
		return nil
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
	if c.incrementalPage() {
		c.page.selected = index
		return m.focusIncremental(customList)
	}
	c.page.selected, c.page.focus = index, customList
	if c.page.name == "hub" {
		c.page.focus = customizationAction(index)
	}
	m.failure = ""
	action := rows[index].action
	switch action {
	case "rules", "proxies", "groups":
		c.open(action)
		return m.beginIncrementalEditor()
	case "profile", "global":
		c.open(action)
		c.page.focus = customBack
	case "prepend", "append":
		return m.openCustomizationInput(action, "", m.tr("customization.rule_placeholder"))
	}
	return nil
}

func (m *Model) customizationConfirm() tea.Cmd {
	c := &m.profileDialogs.customization
	switch c.confirmation {
	case "discard":
		if len(c.history) > 0 && isIncrementalPage(c.history[len(c.history)-1].name) {
			c.back()
			m.closeIncrementalEditor()
		} else {
			m.closeCustomization()
		}
	case "delete":
		return m.changeCustomizationOverride(true)
	}
	return nil
}

func (m *Model) customizationClick(id string) tea.Cmd {
	c := &m.profileDialogs.customization
	if m.busy || m.quitting {
		return nil
	}
	if handled, cmd := m.incrementalClick(id); handled {
		return cmd
	}
	if raw, ok := strings.CutPrefix(id, customizationRailPrefix); ok {
		if index, err := strconv.Atoi(raw); err == nil && c.railVisible(m.width >= customizationWideWidth) && len(c.history) == 1 {
			c.back()
			return m.activateCustomizationRow(index)
		}
		return nil
	}
	if row, ok := strings.CutPrefix(id, "customization.row."); ok {
		i, err := strconv.Atoi(row)
		if err == nil {
			return m.activateCustomizationRow(i)
		}
		return nil
	}
	if tab, ok := strings.CutPrefix(id, customizationPreviewPrefix); ok && c.page.name == "hub" {
		c.previewTab, c.page.focus = tab, id
		return nil
	}
	switch id {
	case customDocument:
		c.page.focus = customDocument
	case customOpenDocument:
		c.page.focus = customOpenDocument
		return m.openWorkspaceDocument()
	case customManageGlobal:
		if c.page.name == inheritedGlobalPage {
			if c.dirty {
				m.failure = m.tr("customization.finish_draft")
				return nil
			}
			return m.openGlobalOverride()
		}
	case customOverrideToggle:
		if _, editable := c.editableOverrideID(); !editable {
			return nil
		}
		c.page.focus = customOverrideToggle
		return m.changeCustomizationOverride(false)
	case customOverrideDelete:
		if _, editable := c.editableOverrideID(); !editable {
			return nil
		}
		if c.dirty {
			m.failure = m.tr("customization.finish_draft")
			return nil
		}
		c.page.focus = customOverrideDelete
		c.confirmation = "delete"
		c.open("confirm")
		c.page.focus = customBack
	case customOverrideEdit:
		return m.editCustomizationOverride()
	case customText:
		c.page.focus = customText
		return c.text.Focus()
	case incrementalReferences:
		m.openIncrementalReferences()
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
		}
	}
	return nil
}

func (m *Model) customizationKey(key tea.KeyPressMsg) tea.Cmd {
	c := &m.profileDialogs.customization
	if c.incrementalPage() && !m.busy && !m.quitting {
		if handled, cmd := m.incrementalKey(key); handled {
			return cmd
		}
	}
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
	if c.page.focus == customDocument {
		switch key.String() {
		case "up", "down", "left", "right", "h", "j", "k", "l", "pgup", "pgdown", "home", "end":
			return c.inline.scroll(key)
		}
	}
	if c.page.name == "hub" {
		if handled := m.customizationHomeDirection(key.String()); handled {
			return nil
		}
	}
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
		if c.page.name == "hub" {
			c.syncRailFocus()
		}
		if c.page.focus == customText {
			return c.text.Focus()
		}
		if c.page.name == "input" {
			c.text.Blur()
		}
	case "up", "k", "down", "j", "pgup", "pgdown", "home", "end":
		m.moveCustomizationRow(key.String(), len(rows))
	case "enter", "space":
		if c.page.focus == customDocument {
			return m.openWorkspaceDocument()
		}
		if c.page.focus == customList {
			return m.activateCustomizationRow(c.page.selected)
		}
		return m.customizationClick(c.page.focus)
	case "a":
		return m.customizationClick(customAdd)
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
