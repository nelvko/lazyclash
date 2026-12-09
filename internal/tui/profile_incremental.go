package tui

import (
	"image"
	"slices"
	"strings"
	"unicode"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/components"
)

const (
	incrementalMode        = "customization.editor.mode"
	incrementalRuleType    = "customization.editor.rule-type"
	incrementalRuleContent = "customization.editor.rule-content"
	incrementalPolicy      = "customization.editor.policy"
	incrementalFilter      = "customization.editor.filter"
	incrementalPrepend     = "customization.editor.prepend"
	incrementalAppend      = "customization.editor.append"
	incrementalYAMLText    = "customization.editor.yaml"
)

var incrementalRuleTypes = []string{"DOMAIN", "DOMAIN-SUFFIX", "DOMAIN-KEYWORD", "IP-CIDR", "IP-CIDR6", "GEOIP", "GEOSITE", "RULE-SET"}

type incrementalEditMode uint8

const (
	incrementalFormMode incrementalEditMode = iota + 1
	incrementalYAMLMode
)

type incrementalEditor struct {
	rule, filter                textinput.Model
	yaml                        yamlEditor
	ruleSearch                  incrementalRuleSearch
	ruleType, target            string
	mode                        incrementalEditMode
	returnToVisual              bool
	yamlOriginal                string
	yamlDirty                   bool
	areaOrigin                  image.Point
	scroll, scrollMax, pageSize int
	followFocus                 bool
	addCount                    int
	addPrepend                  bool
}

const incrementalPasteLimit = profile.MaxDocumentSize

func (c customizationEditor) incrementalPage() bool { return c.page.name == "rules" }

func (m *Model) beginIncrementalEditor() tea.Cmd {
	c := &m.profileDialogs.customization
	if !c.incrementalPage() {
		return nil
	}
	input := func(placeholder string) textinput.Model {
		v := components.NewSearchInput(placeholder, 0, modalBackground)
		v.Prompt = ""
		v.SetVirtualCursor(true)
		return v
	}
	c.incremental = incrementalEditor{
		rule: input("example.com"), filter: components.NewSearchInput(m.tr("rules.search_placeholder"), 0, modalBackground),
		ruleType: incrementalRuleTypes[0], target: "DIRECT", yaml: newYAMLEditor(""), mode: incrementalFormMode,
	}
	return m.focusIncremental(m.incrementalBodyControls()[0])
}

func (m *Model) incrementalLabel(key string, args ...any) string {
	return m.tr("customization.editor."+key, args...)
}

func (m *Model) incrementalBodyControls() []string {
	if m.profileDialogs.customization.incremental.mode == incrementalYAMLMode {
		return []string{incrementalYAMLText}
	}
	return []string{incrementalRuleType, incrementalRuleContent, incrementalPolicy, incrementalPrepend, incrementalAppend, incrementalFilter, customList}
}

func (m *Model) incrementalFocusOrder() []string {
	c := &m.profileDialogs.customization
	ids := []string{incrementalMode}
	for _, id := range m.incrementalBodyControls() {
		ids = append(ids, id)
		if id == incrementalFilter && c.page.name == "rules" {
			if c.incremental.filter.Value() != "" {
				ids = append(ids, incrementalFilterClear)
			}
			ids = append(ids, incrementalFilterCase, incrementalFilterWord, incrementalFilterRegex)
		}
	}
	ids = m.incrementalRuleFocusOrder(ids)
	for _, button := range m.incrementalFooterButtons() {
		if !button.Options.Disabled {
			ids = append(ids, button.ID)
		}
	}
	return ids
}

func (e *incrementalEditor) input(id string) *textinput.Model {
	switch id {
	case incrementalRuleContent:
		return &e.rule
	case incrementalFilter:
		return &e.filter
	}
	return nil
}

func (e *incrementalEditor) area(id string) *textarea.Model {
	if id == incrementalYAMLText {
		return e.yaml.Model
	}
	return nil
}

func (m *Model) focusIncremental(id string) tea.Cmd {
	c := &m.profileDialogs.customization
	e := &c.incremental
	if previous := e.input(c.page.focus); previous != nil {
		previous.Blur()
	}
	if previous := e.area(c.page.focus); previous != nil {
		m.endProfileTextareaSelection()
		previous.Blur()
	}
	c.page.focus = id
	e.followFocus = true
	if next := e.input(id); next != nil {
		return next.Focus()
	}
	if next := e.area(id); next != nil {
		return next.Focus()
	}
	return nil
}

func (m *Model) incrementalTextInput(msg tea.Msg) tea.Cmd {
	c := &m.profileDialogs.customization
	e := &c.incremental
	if m.busy || m.quitting {
		return nil
	}
	if paste, ok := msg.(tea.PasteMsg); ok && len(paste.Content) > incrementalPasteLimit {
		m.failure = m.incrementalLabel("paste_limit")
		return nil
	}
	if input := e.input(c.page.focus); input != nil {
		before := input.Value()
		var cmd tea.Cmd
		*input, cmd = input.Update(msg)
		if before != input.Value() {
			m.failure = ""
			if c.page.focus == incrementalFilter {
				m.incrementalFilterEdited()
			}
		}
		return cmd
	}
	if c.page.focus != incrementalYAMLText {
		return nil
	}
	before := e.yaml.Value()
	cmd, failure := e.yaml.update(msg, before)
	if failure != "" {
		m.failure = m.tr(failure)
		return nil
	}
	if value := e.yaml.Value(); value != before {
		m.failure = ""
		e.yamlDirty = value != e.yamlOriginal
	}
	return cmd
}

func (m *Model) filteredIncrementalRows() []int { rows, _ := m.incrementalRuleMatches(); return rows }

func (c *customizationEditor) incrementalChoice(id string) (*string, []string) {
	e := &c.incremental
	if e.mode != incrementalFormMode {
		return nil, nil
	}
	switch {
	case c.page.name == "rules" && id == incrementalRuleType:
		return &e.ruleType, incrementalRuleTypes
	case c.page.name == "rules" && id == incrementalPolicy:
		return &e.target, c.draft.View.GroupMemberNames
	}
	return nil, nil
}

func (m *Model) ownsIncrementalMenu() bool {
	switch m.menu.Anchor().ID {
	case incrementalRuleType, incrementalPolicy:
		return true
	}
	return false
}

func (m *Model) openIncrementalMenu(id, value string, choices []string) {
	if len(choices) == 0 {
		return
	}
	m.focusIncremental(id)
	m.hover = ""
	m.layout()
	for _, target := range m.targets {
		if target.ID != id {
			continue
		}
		items := make([]components.MenuItem, 0, len(choices))
		for _, choice := range choices {
			items = append(items, components.MenuItem{ID: choice, Label: choice})
		}
		dropdown := components.Dropdown{Items: items, Value: value, FieldFace: true, ShowCursor: true, MatchFieldWidth: true}
		dropdown.Show(&m.menu, target)
		return
	}
}

func (m *Model) applyIncrementalChoice(result components.MenuResult) {
	if !result.Closed {
		return
	}
	m.hover = ""
	if result.Action != "" && m.form == customizationForm && !m.busy && !m.quitting {
		value, choices := m.profileDialogs.customization.incrementalChoice(m.menu.Anchor().ID)
		if value != nil && slices.Contains(choices, result.Action) {
			*value = result.Action
		}
	}
}

func (m *Model) incrementalKey(key tea.KeyPressMsg) (bool, tea.Cmd) {
	c := &m.profileDialogs.customization
	e := &c.incremental
	focus := c.page.focus
	name := key.String()
	switch name {
	case "esc":
		if e.mode == incrementalYAMLMode {
			return true, m.leaveIncrementalYAML()
		}
	case "tab", "shift+tab":
		ids := m.incrementalFocusOrder()
		delta := 1
		if name == "shift+tab" {
			delta = -1
		}
		return true, m.focusIncremental(ids[(max(0, slices.Index(ids, focus))+delta+len(ids))%len(ids)])
	case "ctrl+s":
		if e.mode == incrementalYAMLMode {
			return true, m.saveCustomization()
		}
	}
	if e.input(focus) != nil {
		if name == "enter" {
			if focus == incrementalFilter && c.page.name == "rules" {
				return true, m.focusIncremental(customList)
			}
			return m.incrementalKey(tea.KeyPressMsg{Code: tea.KeyTab})
		}
		if name != "esc" {
			return true, m.incrementalTextInput(key)
		}
	}
	if e.area(focus) != nil && name != "esc" && (focus == incrementalYAMLText || name != "pgup" && name != "pgdown") {
		return true, m.incrementalTextInput(key)
	}
	switch name {
	case "up", "down", "pgup", "pgdown", "home", "end":
		delta := 1
		if name == "up" || name == "pgup" || name == "home" {
			delta = -1
		}
		if name == "up" || name == "down" {
			if value, choices := c.incrementalChoice(focus); value != nil {
				m.openIncrementalMenu(focus, *value, choices)
				return true, nil
			}
		}
		if focus == customList {
			m.moveIncrementalSelection(name, delta)
			return true, nil
		}
		if name == "pgup" || name == "pgdown" {
			m.scrollIncremental(delta * max(1, e.pageSize-1))
			return true, nil
		}
	case "enter", "space":
		if focus == customList {
			return true, nil
		}
		return true, m.customizationClick(focus)
	case "/":
		if e.mode == incrementalYAMLMode {
			return true, nil
		}
		return true, m.focusIncremental(incrementalFilter)
	}
	return false, nil
}

func (m *Model) moveIncrementalSelection(key string, delta int) {
	c := &m.profileDialogs.customization
	e := &c.incremental
	if key == "pgup" || key == "pgdown" {
		delta *= 5
	}
	move := func(index, count int) int {
		switch key {
		case "home":
			return 0
		case "end":
			return count - 1
		}
		return min(max(0, index+delta), count-1)
	}
	if rows := m.filteredIncrementalRows(); len(rows) > 0 {
		c.page.selected = rows[move(slices.Index(rows, c.page.selected), len(rows))]
	}
	e.followFocus = true
}

func (m *Model) scrollIncremental(delta int) {
	e := &m.profileDialogs.customization.incremental
	e.followFocus = false
	e.scroll = min(max(0, e.scroll+delta), e.scrollMax)
}

func (m *Model) incrementalClick(id string) (bool, tea.Cmd) {
	c := &m.profileDialogs.customization
	e := &c.incremental
	if !c.incrementalPage() {
		return false, nil
	}
	if action, index, ok := parseIncrementalRuleActionID(id); ok {
		return true, m.applyIncrementalRuleAction(action, index)
	}
	if handled, cmd := m.incrementalFilterClick(id); handled {
		return true, cmd
	}
	if e.input(id) != nil || e.area(id) != nil {
		return true, m.focusIncremental(id)
	}
	if value, choices := c.incrementalChoice(id); value != nil {
		m.openIncrementalMenu(id, *value, choices)
		return true, nil
	}
	switch id {
	case customList:
		return true, m.focusIncremental(customList)
	case incrementalMode:
		if e.mode == incrementalYAMLMode {
			return true, m.leaveIncrementalYAML()
		}
		return true, m.setIncrementalMode(incrementalYAMLMode)
	case incrementalPrepend, incrementalAppend:
		m.focusIncremental(id)
		return true, m.addIncremental(id == incrementalPrepend)
	}
	return false, nil
}

func (m *Model) addIncremental(prepend bool) tea.Cmd {
	c := &m.profileDialogs.customization
	e := &c.incremental
	if c.draft.Token == "" || e.mode != incrementalFormMode {
		return nil
	}
	content := strings.TrimSpace(e.rule.Value())
	if content == "" || strings.ContainsRune(content, ',') || strings.ContainsFunc(content, unicode.IsControl) {
		m.failure = m.tr("customization.rule_input_error")
		return m.focusIncremental(incrementalRuleContent)
	}
	operation := "append"
	if prepend {
		operation = "prepend"
	}
	m.failure = ""
	cmd := m.editCustomizationRules(operation, []string{e.ruleType + "," + content + "," + e.target})
	if cmd != nil {
		e.addCount, e.addPrepend = 1, prepend
	}
	return cmd
}

func (m *Model) finishIncrementalAdd() {
	c := &m.profileDialogs.customization
	e := &c.incremental
	if e.addCount == 0 {
		return
	}
	row := 0
	if !e.addPrepend {
		row = max(0, len(c.rules())-e.addCount)
	}
	c.page.selected, c.page.top = row, row
	e.addCount = 0
}
