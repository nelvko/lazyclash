package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const (
	incrementalFilterClear = incrementalFilter + ".clear"
	incrementalFilterCase  = incrementalFilter + ".case"
	incrementalFilterWord  = incrementalFilter + ".word"
	incrementalFilterRegex = incrementalFilter + ".regex"
)

type incrementalRuleSearch struct {
	caseSensitive, wholeWord, regex bool
}

func (m *Model) incrementalMatches() ([]int, error) {
	c := &m.profileDialogs.customization
	search := c.incremental.ruleSearch
	query := strings.TrimSpace(c.incremental.filter.Value())
	match, err := components.SearchMatcher(query, search.caseSensitive, search.wholeWord, search.regex)
	if err != nil {
		return nil, err
	}
	var filtered []int
	if query == "" {
		total := len(c.outbounds())
		if c.page.name == "rules" {
			total = len(c.rules())
		}
		filtered = make([]int, total)
		for i := range filtered {
			filtered[i] = i
		}
		return filtered, nil
	}
	if c.page.name == "rules" {
		for i, row := range c.rules() {
			kind, payload, target := mihomo.RuleFields(layout.Clean(row.Text))
			if components.MatchRuleFields(match, kind, payload, target, i) {
				filtered = append(filtered, i)
			}
		}
	} else {
		for i, row := range c.outbounds() {
			kind, _ := row.Fields["type"].(string)
			if components.MatchRuleFields(match, layout.Clean(kind), layout.Clean(row.Name), "", i) {
				filtered = append(filtered, i)
			}
		}
	}
	return filtered, nil
}

func (m *Model) incrementalFilterEdited() {
	c := &m.profileDialogs.customization
	c.page.top = 0
	if rows := m.filteredIncrementalRows(); len(rows) > 0 {
		c.page.selected = rows[0]
	}
}

func (m *Model) incrementalFilterClick(id string) (bool, tea.Cmd) {
	c := &m.profileDialogs.customization
	if !c.incrementalPage() {
		return false, nil
	}
	e := &c.incremental
	switch id {
	case incrementalFilterClear:
		e.filter.Reset()
		id = incrementalFilter
	case incrementalFilterCase:
		e.ruleSearch.caseSensitive = !e.ruleSearch.caseSensitive
	case incrementalFilterWord:
		e.ruleSearch.wholeWord = !e.ruleSearch.wholeWord
	case incrementalFilterRegex:
		e.ruleSearch.regex = !e.ruleSearch.regex
	default:
		return false, nil
	}
	m.failure = ""
	m.incrementalFilterEdited()
	return true, m.focusIncremental(id)
}

func (m *Model) incrementalSearchBar(width, count, total int, matchErr error) layout.Block {
	c := &m.profileDialogs.customization
	state := components.ControlState{
		Focus: c.page.focus, Hover: m.hover, Surface: modalBackground,
		Plain: m.buttonPlain(), Disabled: m.busy || m.quitting,
	}
	e := &c.incremental
	search := e.ruleSearch
	buttons := components.MatchingButtons(state, incrementalFilter, search.caseSensitive, search.wholeWord, search.regex)
	bar := components.SearchToolbar{
		CountWidth:    2 + ansi.StringWidth(m.tr("rules.filtered_count", total, total)),
		MatchingWidth: components.SearchControlWidth(buttons), Surface: modalBackground, CountID: customList,
	}
	fieldWidth, _ := bar.SearchGeometry(width)
	components.ResizeInput(&e.filter, components.InputFieldTextWidth(fieldWidth, bar.MatchingWidth, true))
	field := components.InputField(e.filter, components.InputFieldOptions{
		ID: incrementalFilter, ClearID: incrementalFilterClear, Surface: modalBackground, Width: fieldWidth,
		Focused: state.Focus == incrementalFilter, Hovered: state.Hover == incrementalFilter,
		Invalid: matchErr != nil, Disabled: state.Disabled,
		ClearFocused: state.Focus == incrementalFilterClear, ClearHovered: state.Hover == incrementalFilterClear,
		Trailing: buttons,
	})
	prefix := "  "
	if c.page.focus == customList {
		prefix = theme.Render(components.IconFocus+" ", theme.Focus, modalBackground, false)
	}
	countLabel := m.tr("rules.count", total)
	if strings.TrimSpace(e.filter.Value()) != "" {
		countLabel = m.tr("rules.filtered_count", count, total)
	}
	block := bar.Render(field, width, prefix+countLabel)
	if matchErr != nil {
		block.Lines = append(block.Lines, theme.Render(layout.Crop(m.tr("rules.invalid_regex"), width), theme.Error, modalBackground, false))
	}
	return block
}
