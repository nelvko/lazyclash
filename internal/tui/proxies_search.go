package tui

import (
	"fmt"
	"maps"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type proxySearchReturn struct {
	location proxyLocation
	history  []proxyLocation
	group    string
}

func (m *Model) proxySearchQuery() string {
	return strings.ToLower(strings.TrimSpace(m.proxies.search.Value()))
}

func (m *Model) proxySearchMatchesGroup(query string, group controller.Group) bool {
	if query == "" || strings.Contains(strings.ToLower(group.Name), query) || strings.Contains(strings.ToLower(group.Type), query) {
		return true
	}
	kind := proxyGroupConfigType(group.Type)
	return kind != "" && (strings.Contains(kind, query) || strings.Contains(strings.ToLower(m.tr("proxies.search_type."+kind)), query))
}

func (m *Model) proxySearchMatchesNode(query, group, node string) bool {
	if strings.Contains(strings.ToLower(node), query) {
		return true
	}
	if reference, ok := m.proxyReference(group, node); ok {
		// A group's current route is an observation, not the reference's name.
		return m.proxySearchMatchesGroup(query, reference)
	}
	member, _ := m.proxyMember(group, node)
	proxy := member.Proxy
	protocol := proxy.Type
	if proxy.UDP {
		protocol += " · UDP"
	}
	return strings.Contains(strings.ToLower(protocol), query)
}

func (m *Model) proxyGroupMatches(query string, group controller.Group) bool {
	if m.proxySearchMatchesGroup(query, group) {
		return true
	}
	for _, node := range group.All {
		if m.proxySearchMatchesNode(query, group.Name, node) {
			return true
		}
	}
	return false
}

func (m *Model) proxySearchGroup() string {
	if m.proxies.searchReturn != nil {
		return m.proxies.searchReturn.group
	}
	return ""
}

func (m *Model) proxyMemberGroup() string {
	if group := m.proxySearchGroup(); group != "" {
		return group
	}
	if m.proxiesNarrow() || len(m.proxies.history) > 0 {
		return m.proxies.activeGroup
	}
	return ""
}

func (m *Model) proxySearchIncludesGroup(query string, group controller.Group) bool {
	return query == "" || m.proxySearchGroup() == "" && m.proxySearchMatchesGroup(query, group)
}

func (m *Model) proxySearchVisible() bool {
	return m.proxies.searchReturn != nil && m.proxiesReady() && !m.proxiesDirect()
}

func (m *Model) canFocusProxySearch() bool {
	return !m.busy && !m.quitting && m.proxiesReady() && !m.proxiesDirect()
}

func (m *Model) proxyNarrowGroupLabelVisible() bool {
	if !m.proxiesNarrow() || !m.proxiesReady() || m.proxiesDirect() || m.proxies.activeGroup == "" {
		return false
	}
	_, _, exists := m.proxyGroup(m.proxies.activeGroup)
	return exists
}

func (m *Model) focusProxySearch() tea.Cmd {
	if !m.canFocusProxySearch() {
		return nil
	}
	group := m.proxyMemberGroup()
	if m.proxies.searchReturn == nil || group != "" && m.proxySearchGroup() == "" {
		location := m.proxyLocation()
		location.group = m.proxies.activeGroup
		m.suspendProxySearch(&location)
		m.proxies.searchReturn = &proxySearchReturn{location: location, history: append([]proxyLocation(nil), m.proxies.history...), group: group}
	}
	return m.editProxySearch()
}

func (m *Model) editProxySearch() tea.Cmd {
	m.proxies.editing = true
	m.focus, m.scroll = "proxies.search", 0
	return m.proxies.search.Focus()
}

func (m *Model) suspendProxySearch(location *proxyLocation) {
	if m.proxies.searchReturn == nil {
		return
	}
	location.search = m.proxies.searchReturn
	location.searchValue = m.proxies.search.Value()
	location.searchCollapsed = m.proxies.searchCollapsed
	m.restoreProxySearch(proxyLocation{})
}

func (m *Model) restoreProxySearch(location proxyLocation) {
	m.proxies.searchReturn = location.search
	m.proxies.editing = false
	m.proxies.search.Blur()
	m.proxies.search.Reset()
	m.proxies.search.SetValue(location.searchValue)
	m.proxies.searchCollapsed = maps.Clone(location.searchCollapsed)
}

func (m *Model) closeProxySearch() bool {
	saved := m.proxies.searchReturn
	if saved == nil {
		return false
	}
	m.restoreProxySearch(saved.location)
	m.proxies.history = saved.history
	m.hover = ""
	m.restoreProxyLocation(saved.location)
	return true
}

func (m *Model) closeAllProxySearches() *proxySearchReturn {
	var saved *proxySearchReturn
	for m.proxies.searchReturn != nil {
		saved = m.proxies.searchReturn
		m.closeProxySearch()
	}
	return saved
}

func (m *Model) proxySearchKey(key tea.KeyPressMsg) tea.Cmd {
	switch key.String() {
	case "tab", "shift+tab":
		m.proxies.editing = false
		m.proxies.search.Blur()
		if key.String() == "tab" {
			m.cycleFocus(1)
		} else {
			m.cycleFocus(-1)
		}
		return nil
	case "esc":
		m.closeProxySearch()
		return nil
	case "enter":
		query := m.proxySearchQuery()
		if query == "" {
			m.closeProxySearch()
			return nil
		}
		m.proxies.editing = false
		m.proxies.search.Blur()
		m.focus = "proxies.search"
		var first layout.Region
		for _, hit := range m.contentTargets() {
			if !listTarget(hit.ID) || hit.ID == first.ID || m.proxySearchGroup() != "" && !strings.HasPrefix(hit.ID, "node.") {
				continue
			}
			if first.ID != "" && strings.HasPrefix(hit.ID, "group.") {
				break
			}
			if first.ID == "" {
				first = hit
			}
			if strings.HasPrefix(hit.ID, "node.") {
				first = hit
				break
			}
			var index int
			if _, err := fmt.Sscanf(hit.ID, "group.%d", &index); err == nil &&
				(m.proxySearchMatchesGroup(query, m.snapshot.Groups[index]) || !m.proxyGroupExpanded(m.snapshot.Groups[index].Name)) {
				break
			}
		}
		if first.ID != "" {
			m.focus = first.ID
			m.revealBodyTarget(first)
		}
		return nil
	}
	var cmd tea.Cmd
	before := m.proxies.search.Value()
	m.proxies.search, cmd = m.proxies.search.Update(key)
	if before != m.proxies.search.Value() {
		m.proxySearchChanged()
	}
	return cmd
}

func (m *Model) proxySearchChanged() {
	m.proxies.searchCollapsed = nil
	m.scroll = 0
	if m.proxies.searchReturn != nil && m.proxySearchGroup() == "" && m.proxySearchQuery() != "" {
		m.proxies.activeGroup = ""
		m.proxies.history = nil
	}
}

// Opening a group reveals its observed selection without selecting a node.
func (m *Model) focusProxyGroupMember(index int) {
	group := m.snapshot.Groups[index]
	m.focus = fmt.Sprintf("group.%d", index)
	members := m.proxyMembers(group)
	if len(members) > 0 {
		member := members[0]
		for _, candidate := range members {
			if group.All[candidate] == group.Now {
				member = candidate
				break
			}
		}
		m.focus = fmt.Sprintf("node.%d.%d", index, member)
	}
	m.revealContentFocus()
}

func (m *Model) proxySearchBlock(width int) layout.Block {
	key := "proxies.search_placeholder"
	if m.proxySearchGroup() != "" {
		key = "proxies.search_group_placeholder"
	}
	return m.searchField("proxies.search", m.tr(key), m.proxies.search, width, false)
}

func (m *Model) proxySearchRows() int {
	if m.height <= proxyCompactMaxHeight {
		return 1
	}
	return 3
}

func (m *Model) proxyModeRows(width int) int {
	if m.width >= proxyModeHeaderMinWidth {
		return 0
	}
	return m.proxyModeControl().Rows(width)
}

func (m *Model) proxyFixedRows(o dashboardOptions) int {
	g := dashboardGeometry(o)
	modeRows := m.proxyModeRows(g.width)
	rows, groupRows := 0, 0
	if m.proxySearchVisible() {
		rows = m.proxySearchRows()
	}
	if m.proxyNarrowGroupLabelVisible() {
		groupRows = 1
	}
	height := g.height - modeRows
	if height >= rows+groupRows+2 {
		return modeRows + rows + groupRows
	}
	if height >= 3 {
		return modeRows + groupRows
	}
	return modeRows
}

func (m *Model) proxySearchFixed(o dashboardOptions) bool {
	rows := m.proxyModeRows(dashboardBodyWidth(o))
	if m.proxyNarrowGroupLabelVisible() {
		rows++
	}
	return m.proxySearchVisible() && o.BodyTopRows > rows
}

func (m *Model) proxiesFixedToolbar(o dashboardOptions) layout.Block {
	width := dashboardBodyWidth(o)
	bar := m.proxiesToolbar(width)
	if m.proxySearchFixed(o) {
		bar.Append(m.proxySearchBlock(width))
	}
	if o.BodyTopRows > len(bar.Lines) && m.proxyNarrowGroupLabelVisible() {
		bar.Lines = append(bar.Lines, theme.Render(layout.Pad(m.tr("proxies.search_group", layout.Clean(m.proxies.activeGroup)), width), theme.Accent, theme.Background, false))
	}
	return bar
}
