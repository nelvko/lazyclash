package rules

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

const ProxyActionPrefix = "rules.proxy."

// Action describes what the shell must do after the page handles input.
type Action struct {
	Cmd                    tea.Cmd
	Focus, ProxyRule       string
	Cycle                  int
	Reveal, Top, Reconcile bool
	Retry, Providers       bool
}

func (m View) Key(key tea.KeyPressMsg) (Action, bool) {
	switch key.String() {
	case "/":
		return m.startSearch(), true
	case "right":
		if strings.HasPrefix(m.Controls.Focus, "rule.") && !m.Busy {
			return Action{ProxyRule: m.Controls.Focus}, true
		}
	case "esc":
		if m.Expanded != "" {
			m.Expanded = ""
			return Action{}, true
		}
	case "g", "ctrl+r":
		return Action{Retry: true}, true
	case "up", "k", "down", "j":
		list := m.List(m.Idle)
		if len(list.Rows) == 0 {
			return Action{}, true
		}
		index, _ := list.Position(m.Selected)
		delta := 1
		if key.String() == "up" || key.String() == "k" {
			delta = -1
		}
		rule := m.setSelection(list, max(0, min(len(list.Rows)-1, index+delta)))
		return Action{Focus: ID(rule), Reveal: true}, true
	}
	return Action{}, false
}

func (m View) SearchKey(key tea.KeyPressMsg) Action {
	switch key.String() {
	case "tab", "shift+tab":
		m.Blur()
		if key.String() == "tab" {
			return Action{Cycle: 1}
		}
		return Action{Cycle: -1}
	case "enter", "esc":
		m.Blur()
		if id, _ := m.Reconcile(m.Idle); id != "" {
			return Action{Focus: id, Reveal: true}
		}
		return Action{Focus: "rules.search"}
	}
	return Action{Cmd: m.UpdateInput(key), Top: true, Reconcile: true}
}

func (m View) startSearch() Action {
	return Action{Cmd: m.FocusSearch(), Focus: "rules.search", Top: true}
}

func (m View) Activate(id string) Action {
	if id == "rules.providers" {
		return Action{Providers: true}
	}
	if index, ok := strings.CutPrefix(id, ProxyActionPrefix); ok {
		return Action{ProxyRule: "rule." + index}
	}
	if id != "rules.search" {
		m.Blur()
	}
	switch {
	case id == "rules.search":
		return m.startSearch()
	case id == "rules.clear" || id == "rules.empty.clear":
		m.Search.Reset()
		m.SelectedIndex = 0
		m.Reconcile(m.Idle)
		return m.startSearch()
	case id == "rules.case" || id == "rules.word" || id == "rules.regex":
		switch id {
		case "rules.case":
			m.CaseSensitive = !m.CaseSensitive
		case "rules.word":
			m.WholeWord = !m.WholeWord
		case "rules.regex":
			m.Regex = !m.Regex
		}
		return Action{Top: true, Reconcile: true}
	case id == "rules.retry":
		return Action{Retry: true}
	case strings.HasPrefix(id, "rule."):
		if rule, ok := m.Select(id, m.Idle); ok {
			identity := Identity(rule)
			if m.Expanded == identity {
				m.Expanded = ""
			} else if m.CanExpand(rule) {
				m.Expanded = identity
			} else {
				return Action{Focus: ID(rule)}
			}
			return Action{Focus: ID(rule), Reveal: true}
		}
	}
	return Action{}
}
