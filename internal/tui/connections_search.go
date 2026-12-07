package tui

import (
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/connections"
)

func (m *Model) connectionFilter() connections.Filter {
	return connections.Filter{Query: m.connections.search.Value(), CaseSensitive: m.connections.caseSensitive, WholeWord: m.connections.wholeWord, Regex: m.connections.regex}
}

func (m *Model) connectionFilterButtons() layout.Block {
	return components.MatchingButtons(m.searchControls(), "conn", m.connections.caseSensitive, m.connections.wholeWord, m.connections.regex)
}

func (m *Model) toggleConnectionFilter(id string) {
	switch id {
	case "conn.case":
		m.connections.caseSensitive = !m.connections.caseSensitive
	case "conn.word":
		m.connections.wholeWord = !m.connections.wholeWord
	case "conn.regex":
		m.connections.regex = !m.connections.regex
	}
	m.scroll = 0
	m.reconcileConnections()
}
