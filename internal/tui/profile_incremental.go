package tui

import (
	"crypto/sha256"
	"image"
	"slices"
	"strings"
	"unicode"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/components"
)

const (
	incrementalFormTab     = "customization.editor.form-tab"
	incrementalYAMLTab     = "customization.editor.yaml-tab"
	incrementalRuleType    = "customization.editor.rule-type"
	incrementalRuleContent = "customization.editor.rule-content"
	incrementalPolicy      = "customization.editor.policy"
	incrementalLinks       = "customization.editor.links"
	incrementalGroupType   = "customization.editor.group-type"
	incrementalGroupName   = "customization.editor.group-name"
	incrementalMembers     = "customization.editor.members"
	incrementalMemberQuery = "customization.editor.member-query"
	incrementalMemberRows  = "customization.editor.member-rows"
	incrementalMemberDone  = "customization.editor.member-done"
	incrementalFilter      = "customization.editor.filter"
	incrementalPrepend     = "customization.editor.prepend"
	incrementalAppend      = "customization.editor.append"
	incrementalYAMLText    = "customization.editor.yaml"
)

const incrementalMemberPrefix = "customization.editor.member."

var incrementalRuleTypes = []string{"DOMAIN", "DOMAIN-SUFFIX", "DOMAIN-KEYWORD", "IP-CIDR", "IP-CIDR6", "GEOIP", "GEOSITE", "RULE-SET"}
var incrementalGroupTypes = []string{"select", "url-test", "fallback", "load-balance", "relay"}

type incrementalEditMode uint8

const (
	incrementalFormMode incrementalEditMode = iota + 1
	incrementalYAMLMode
)

type incrementalCheckpoint struct {
	draft app.ProfileCustomization
	hash  *[sha256.Size]byte
	dirty bool
}

type incrementalEditor struct {
	rule, name, filter, memberFilter         textinput.Model
	links                                    textarea.Model
	yaml                                     yamlEditor
	ruleSearch                               incrementalRuleSearch
	ruleType, target, groupType              string
	mode                                     incrementalEditMode
	returnToVisual                           bool
	yamlOriginal                             string
	yamlDirty, yamlZoomed, yamlCRLF, picking bool
	areaOrigin                               image.Point
	picked                                   []string
	memberIndex, memberTop                   int
	scroll, scrollMax, pageSize              int
	followFocus                              bool
	addCount                                 int
	addPrepend                               bool
	outboundSelection                        string
	blockedDelete                            *incrementalDeleteBlock
	checkpoint                               *incrementalCheckpoint
}

func (c customizationEditor) incrementalPage() bool {
	return isIncrementalPage(c.page.name)
}

func isIncrementalPage(name string) bool {
	switch name {
	case "rules", "proxies", "groups":
		return true
	}
	return false
}

func (c *customizationEditor) incrementalChanged() bool {
	if c.hasUnstagedYAML() {
		return true
	}
	start := c.incremental.checkpoint
	if start == nil {
		return c.dirty
	}
	if c.draft.Documents != start.draft.Documents {
		return true
	}
	if c.draftEdits == start.hash {
		return false
	}
	return c.draftEdits == nil || start.hash == nil || *c.draftEdits != *start.hash
}

func (m *Model) closeIncrementalEditor() {
	c := &m.profileDialogs.customization
	if start := c.incremental.checkpoint; start != nil {
		c.draft, c.draftEdits, c.dirty = start.draft, start.hash, start.dirty
		c.back()
		c.incremental = incrementalEditor{}
		m.failure, m.message = "", ""
		return
	}
	m.closeCustomization()
}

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
		rule: input("example.com"), name: input(""), filter: input(m.incrementalLabel("filter_hint")),
		memberFilter: input(m.incrementalLabel("filter_hint")),
		ruleType:     incrementalRuleTypes[0], target: "DIRECT", groupType: incrementalGroupTypes[0],
		links: *newAccessTextarea("", "socks5://host:1080#Name", 3),
		yaml:  newYAMLEditor(""),
		mode:  incrementalFormMode,
	}
	c.incremental.filter.Placeholder = m.incrementalLabel("outbound_filter_hint")
	if c.page.name == "rules" {
		c.incremental.filter.Placeholder = m.tr("rules.search_placeholder")
	}
	c.incremental.filter.SetVirtualCursor(false)
	if !c.direct && len(c.history) > 0 {
		c.incremental.checkpoint = &incrementalCheckpoint{draft: c.draft, hash: c.draftEdits, dirty: c.dirty}
	}
	return m.focusIncremental(m.incrementalBodyControls()[0])
}

func (m *Model) incrementalLabel(key string, args ...any) string {
	return m.tr("customization.editor."+key, args...)
}

func (m *Model) incrementalBodyControls() []string {
	c := &m.profileDialogs.customization
	e := &c.incremental
	if e.mode == incrementalYAMLMode {
		return []string{incrementalYAMLText}
	}
	var ids []string
	switch c.page.name {
	case "rules":
		ids = []string{incrementalRuleType, incrementalRuleContent, incrementalPolicy}
	case "proxies":
		ids = []string{incrementalLinks}
	case "groups":
		ids = []string{incrementalGroupType, incrementalGroupName, incrementalMembers}
		if e.picking {
			return append(ids, incrementalMemberQuery, incrementalMemberRows, incrementalMemberDone, incrementalFilter, customList)
		}
	}
	if m.canAddIncremental() {
		ids = append(ids, incrementalPrepend, incrementalAppend)
	}
	return append(ids, incrementalFilter, customList)
}

func (m *Model) incrementalFocusOrder() []string {
	c := &m.profileDialogs.customization
	ids := []string{incrementalFormTab, incrementalYAMLTab}
	for _, id := range m.incrementalBodyControls() {
		ids = append(ids, id)
		if id == incrementalFilter {
			if c.incremental.filter.Value() != "" {
				ids = append(ids, incrementalFilterClear)
			}
			ids = append(ids, incrementalFilterCase, incrementalFilterWord, incrementalFilterRegex)
		}
	}
	ids = m.incrementalRuleFocusOrder(ids)
	ids = m.incrementalOutboundFocusOrder(ids)
	if c.incremental.mode == incrementalYAMLMode {
		ids = m.appendYAMLToolFocus(ids)
	}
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
	case incrementalGroupName:
		return &e.name
	case incrementalFilter:
		return &e.filter
	case incrementalMemberQuery:
		return &e.memberFilter
	}
	return nil
}

func (e *incrementalEditor) area(id string) *textarea.Model {
	switch id {
	case incrementalLinks:
		return &e.links
	case incrementalYAMLText:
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
	var cmd tea.Cmd
	if input := e.input(c.page.focus); input != nil {
		before := input.Value()
		*input, cmd = input.Update(msg)
		if before != input.Value() {
			m.failure = ""
			switch c.page.focus {
			case incrementalFilter:
				m.incrementalFilterEdited()
			case incrementalMemberQuery:
				e.memberTop, e.memberIndex = 0, 0
			}
		}
	}
	if area := e.area(c.page.focus); area != nil {
		before := area.Value()
		if c.page.focus == incrementalYAMLText {
			var failure string
			cmd, failure = e.yaml.update(msg, before)
			if failure != "" {
				m.failure = m.tr(failure)
				return nil
			}
		} else {
			*area, cmd = area.Update(msg)
		}
		if value := area.Value(); value != before {
			m.failure = ""
			if c.page.focus == incrementalYAMLText {
				e.yamlDirty = value != e.yamlOriginal
			}
		}
	}
	return cmd
}

func incrementalMatch(value, query string) bool {
	return strings.Contains(strings.ToLower(value), strings.ToLower(strings.TrimSpace(query)))
}

func (m *Model) filteredIncrementalRows() []int {
	rows, _ := m.incrementalMatches()
	return rows
}

func (c customizationEditor) incrementalCandidates() []string {
	return slices.DeleteFunc(slices.Clone(c.draft.View.GroupMemberNames), func(name string) bool {
		return name == c.incremental.name.Value() || !incrementalMatch(name, c.incremental.memberFilter.Value())
	})
}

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
	case c.page.name == "groups" && id == incrementalGroupType:
		return &e.groupType, incrementalGroupTypes
	}
	return nil, nil
}

func (m *Model) ownsIncrementalMenu() bool {
	switch m.menu.Anchor().ID {
	case incrementalRuleType, incrementalPolicy, incrementalGroupType:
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
		selector := components.Select{Items: items, Value: value, FieldFace: true, ShowCursor: true, MatchFieldWidth: true}
		selector.Show(&m.menu, target)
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
	case "left", "right":
		step := 1
		if name == "left" {
			step = -1
		}
		if next := m.incrementalModeTabs().NextFocus(step); next != "" {
			return true, m.focusIncremental(next)
		}
	case "esc":
		return true, m.customizationBack()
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
			if focus == incrementalFilter {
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
		if focus == customList || focus == incrementalMemberRows {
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
		if focus == incrementalMemberRows {
			names := c.incrementalCandidates()
			if e.memberIndex < len(names) {
				e.toggleMember(names[e.memberIndex])
			}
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
	if c.page.focus == incrementalMemberRows {
		if count := len(c.incrementalCandidates()); count > 0 {
			e.memberIndex = move(e.memberIndex, count)
		}
	} else if rows := m.filteredIncrementalRows(); len(rows) > 0 {
		c.page.selected = rows[move(slices.Index(rows, c.page.selected), len(rows))]
	}
	e.followFocus = true
}

func (m *Model) scrollIncremental(delta int) {
	e := &m.profileDialogs.customization.incremental
	e.followFocus = false
	e.scroll = min(max(0, e.scroll+delta), e.scrollMax)
}

func (e *incrementalEditor) toggleMember(name string) {
	if index := slices.Index(e.picked, name); index >= 0 {
		e.picked = slices.Delete(slices.Clone(e.picked), index, index+1)
	} else {
		e.picked = append(slices.Clone(e.picked), name)
	}
}

func (m *Model) incrementalClick(id string) (bool, tea.Cmd) {
	c := &m.profileDialogs.customization
	e := &c.incremental
	if !c.incrementalPage() {
		return false, nil
	}
	if isYAMLTool(id) {
		if m.busy || m.quitting || e.mode != incrementalYAMLMode || c.draft.Token == "" || !m.workspaceTargetVisible(id) {
			return true, nil
		}
		switch id {
		case yamlToolZoom:
			e.yamlZoomed = !e.yamlZoomed
			m.hover = ""
			if !e.yamlZoomed && !m.incrementalYAMLCanZoom() && c.page.focus == id {
				return true, m.focusIncremental(incrementalYAMLText)
			}
		case yamlToolPaste:
			focus := m.focusIncremental(incrementalYAMLText)
			return true, tea.Batch(focus, m.requestYAMLClipboard(&e.yaml))
		case yamlToolFormat:
			if m.formatEditableYAML(&e.yaml) {
				e.yamlDirty = e.yaml.Value() != e.yamlOriginal
			}
		}
		return true, nil
	}
	if action, index, ok := parseIncrementalRuleActionID(id); ok {
		return true, m.applyIncrementalRuleAction(action, index)
	}
	if action, index, ok := parseIncrementalOutboundActionID(id); ok {
		return true, m.applyIncrementalOutboundAction(action, index)
	}
	if handled, cmd := m.incrementalFilterClick(id); handled {
		return true, cmd
	}
	if name, ok := strings.CutPrefix(id, incrementalMemberPrefix); ok && e.picking {
		if names := c.incrementalCandidates(); slices.Contains(names, name) {
			e.memberIndex = slices.Index(names, name)
			e.toggleMember(name)
			return true, m.focusIncremental(incrementalMemberRows)
		}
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
	case incrementalFormTab:
		if e.mode == incrementalYAMLMode {
			return true, m.leaveIncrementalYAML()
		}
		return true, m.focusIncremental(id)
	case incrementalYAMLTab:
		if e.mode == incrementalFormMode {
			return true, m.setIncrementalMode(incrementalYAMLMode)
		}
		return true, m.focusIncremental(id)
	case incrementalMembers:
		e.picking = !e.picking
		e.memberIndex, e.memberTop = 0, 0
		e.memberFilter.Reset()
		if e.picking {
			return true, m.focusIncremental(incrementalMemberQuery)
		}
		return true, m.focusIncremental(incrementalMembers)
	case incrementalMemberDone:
		e.picking = false
		return true, m.focusIncremental(incrementalMembers)
	case incrementalPrepend, incrementalAppend:
		return true, m.addIncremental(id == incrementalPrepend)
	}
	return false, nil
}

func (m *Model) canAddIncremental() bool {
	c := &m.profileDialogs.customization
	e := &c.incremental
	if m.form != customizationForm || m.busy || m.quitting || c.draft.Token == "" || e.mode != incrementalFormMode ||
		e.picking || m.menu.IsOpen() && m.ownsIncrementalMenu() {
		return false
	}
	switch c.page.name {
	case "rules":
		return slices.Contains(incrementalRuleTypes, e.ruleType) && slices.Contains(c.draft.View.GroupMemberNames, e.target) &&
			strings.TrimSpace(e.rule.Value()) != ""
	case "proxies":
		return strings.TrimSpace(e.links.Value()) != ""
	case "groups":
		return slices.Contains(incrementalGroupTypes, e.groupType) && strings.TrimSpace(e.name.Value()) != "" && len(e.picked) != 0
	}
	return false
}

func (m *Model) addIncremental(prepend bool) tea.Cmd {
	if !m.canAddIncremental() {
		return nil
	}
	c := &m.profileDialogs.customization
	e := &c.incremental
	id := incrementalAppend
	if prepend {
		id = incrementalPrepend
	}
	m.focusIncremental(id)
	var rules []string
	var outbounds []map[string]any
	switch c.page.name {
	case "rules":
		content := strings.TrimSpace(e.rule.Value())
		if strings.ContainsRune(content, ',') || strings.ContainsFunc(content, unicode.IsControl) {
			m.failure = m.tr("customization.rule_input_error")
			return m.focusIncremental(incrementalRuleContent)
		}
		rules = []string{e.ruleType + "," + content + "," + e.target}
	case "proxies":
		nodes, err := parseIncrementalLinks(e.links.Value())
		if err != nil {
			m.failure = m.localizeError(err)
			return m.focusIncremental(incrementalLinks)
		}
		outbounds = nodes
	case "groups":
		name := strings.TrimSpace(e.name.Value())
		if !validOutboundName(name) {
			m.failure = m.tr("customization.outbound_name_error")
			return m.focusIncremental(incrementalGroupName)
		}
		outbounds = []map[string]any{{"name": name, "type": e.groupType, "proxies": slices.Clone(e.picked)}}
	default:
		return nil
	}
	m.failure = ""
	var cmd tea.Cmd
	if len(rules) > 0 {
		operation := "append"
		if prepend {
			operation = "prepend"
		}
		cmd = m.editCustomizationRules(operation, rules)
	} else {
		cmd = m.addCustomizationOutbounds(outbounds, prepend)
	}
	if cmd != nil {
		e.addCount, e.addPrepend = len(rules)+len(outbounds), prepend
	}
	return cmd
}

func (m *Model) finishIncrementalAdd() tea.Cmd {
	c := &m.profileDialogs.customization
	e := &c.incremental
	if target := e.outboundSelection; target != "" {
		e.outboundSelection = ""
		if i := slices.IndexFunc(c.outbounds(), func(row mihomo.OutboundRow) bool { return row.Name == target }); i >= 0 {
			c.page.selected = i
			if e.addCount > 0 {
				c.page.top = i
			}
		}
	}
	if e.addCount == 0 {
		return nil
	}
	if c.page.name == "rules" {
		row := 0
		if !e.addPrepend {
			row = max(0, len(c.rules())-e.addCount)
		}
		c.page.selected, c.page.top = row, row
	} else if c.page.name == "proxies" {
		e.links.Reset()
	}
	e.addCount = 0
	return m.focusIncremental(customList)
}
