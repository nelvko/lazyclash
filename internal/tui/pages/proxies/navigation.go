package proxies

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

// Keep the original scroll when the focus still occupies the same rows. This
// also preserves a viewport the user scrolled independently of keyboard focus.
func (m *Frame) scrollPosition(id string) ScrollPosition {
	position := ScrollPosition{Scroll: m.Scroll}
	if m.Page != "proxies" || !IsGroupFocus(id) || m.Direct() {
		return position
	}
	height, _ := m.viewport()
	target := listFocus(id)
	for _, hit := range m.Targets(m.BodyWidth, true) {
		if hit.ID == target {
			position.FocusRow, position.TargetHeight, position.ViewportHeight = hit.Y, hit.H, height
			break
		}
	}
	return position
}

func (m *Frame) restoreScroll(position ScrollPosition) {
	m.Scroll = position.Scroll
	if position.ViewportHeight > 0 && m.scrollPosition(m.Focus) != position {
		m.revealFocus()
	}
}

func (m *Frame) Location() Location {
	loc := Location{
		Group: m.Model.ActiveGroup, Focus: m.Focus, Identity: m.FocusIdentity(),
		Expanded: cloneProxyExpansion(m.Model.Expanded), RootOpenScroll: maps.Clone(m.Model.RootOpenScroll),
		ScrollPosition: m.scrollPosition(m.Focus),
	}
	if m.ExpandedGroup(loc.Identity.Group) {
		loc.Group = loc.Identity.Group
	}
	return loc
}

func (m *Frame) FocusIdentity() Bookmark {
	if IsGroupFocus(m.Focus) {
		if _, group, node, ok := m.focusedGroup(); ok {
			return Bookmark{Group: group.Name, Node: node, Focus: m.Focus}
		}
	}
	return Bookmark{}
}

func (m *Frame) restoreLocation(loc Location) {
	m.Model.ActiveGroup = loc.Group
	m.Model.Expanded = cloneProxyExpansion(loc.Expanded)
	m.Model.RootOpenScroll = maps.Clone(loc.RootOpenScroll)
	if m.Model.DirectoryReturn != nil {
		// Leaving search may restore its parent while the inventory is still unavailable.
		view := loc.Identity
		view.Focus, view.Scroll = loc.Focus, loc.Scroll
		m.Model.DirectoryReturn = &view
		return
	}
	m.pruneExpansion()
	if _, _, exists := m.Group(loc.Group); !exists {
		m.Model.ActiveGroup = ""
	}
	m.Focus = loc.Focus
	if loc.Identity.Group != "" {
		if restored := m.RestoreFocus(loc.Identity); restored != "" {
			m.Focus = restored
		} else {
			m.Focus = "content"
		}
	}
	m.restoreScroll(loc.ScrollPosition)
	m.remember()
}
func (m *Frame) BrowseReference(name string) {
	if m.Direct() {
		return
	}
	gi, _, ok := m.Group(name)
	loc := m.Location()
	if !ok || m.ReferenceInPath(loc.Group, name) {
		return
	}
	m.suspendSearch(&loc)
	m.Model.History = append(m.Model.History, loc)
	m.LocateGroup(gi)
}

func (m *Frame) LocateGroup(index int) {
	m.ExpandGroup(m.Snapshot.Groups[index].Name)
	m.Scroll = 0
	m.FocusGroupMember(index)
	m.remember()
}

func (m *Frame) visibleCurrentMember(group controller.Group) int {
	if group.Now == "" || group.Type == "LoadBalance" || group.Type == "Relay" {
		return -1
	}
	query := m.Query()
	if !m.searchIncludesGroup(query, group) && !m.SearchMatchesNode(query, group.Name, group.Now) {
		return -1
	}
	return slices.Index(group.All, group.Now)
}

func (m *Frame) locateCurrentMember(index int, group controller.Group) bool {
	if !m.Ready() || m.Busy || m.Quitting {
		return false
	}
	member := m.visibleCurrentMember(group)
	if member < 0 {
		return false
	}
	if !m.ExpandedGroup(group.Name) {
		m.OpenGroup(index)
	}
	m.Model.ActiveGroup = group.Name
	m.Focus = fmt.Sprintf("node.%d.%d", index, member)
	m.Hover = ""
	m.revealFocus()
	m.remember()
	return true
}

func (m *Frame) Back() bool {
	if m.Direct() {
		return false
	}
	for n := len(m.Model.History); n > 0; n = len(m.Model.History) {
		loc := m.Model.History[n-1]
		m.Model.History = m.Model.History[:n-1]
		// A provider refresh may remove a group while one of its descendants is open.
		if _, _, exists := m.Group(loc.Group); n > 1 && !exists {
			continue
		}
		if loc.Search != nil || m.Model.SearchReturn != nil {
			m.restoreSearch(loc)
		}
		m.restoreLocation(loc)
		return true
	}
	if group := m.SearchGroup(); group != "" {
		m.CloseSearch()
		if index, _, found := m.Group(group); found {
			m.CollapseGroup(index)
		}
		return true
	}
	if !m.escapeClosesGroup() {
		return false
	}
	gi, _, _, ok := m.AtFocus()
	if m.Narrow() {
		gi, _, ok = m.Group(m.Model.ActiveGroup)
	}
	if !ok {
		return false
	}
	m.CollapseGroup(gi)
	return true
}

func (m *Frame) escapeClosesGroup() bool {
	if m.Direct() {
		return false
	}
	if m.MemberGroup() != "" {
		return true
	}
	if identity := m.FocusIdentity(); identity.Group != "" {
		return m.ExpandedGroup(identity.Group)
	}
	return false
}

func (m *Frame) Key(k tea.KeyPressMsg) (bool, tea.Cmd) {
	if m.Page != "proxies" || strings.HasPrefix(m.Focus, "nav.") || m.Focus == "menu" || m.SidebarOpen {
		return false, nil
	}
	if m.Direct() || !m.Ready() {
		switch k.String() {
		case "o", "f", "s", "t", "T", "shift+t", "right", "l", "left", "h":
			return true, nil
		default:
			return false, nil
		}
	}
	switch k.String() {
	case "f":
		if gi, group, _, ok := m.AtFocus(); ok && IsGroupFocus(m.Focus) {
			m.locateCurrentMember(gi, group)
		}
		return true, nil
	case "s":
		m.CycleSort()
		return true, nil
	case "t":
		if _, group, node, ok := m.AtFocus(); ok && node != "" {
			return true, m.TestNode(group.Name, node)
		}
		return true, nil
	case "T", "shift+t":
		if IsGroupFocus(m.Focus) && !k.IsRepeat {
			return true, m.TestGroup()
		}
		return true, nil
	case "o":
		gi, g, n, ok := m.AtFocus()
		if ok && n != "" && strings.HasPrefix(m.Focus, "node.") && m.canBrowseReference(g.Name, n) {
			m.BrowseReference(n)
		} else if ok && m.Focus == fmt.Sprintf("group.%d", gi) && !m.ExpandedGroup(g.Name) {
			m.OpenGroup(gi)
		}
		return true, nil
	case "right", "l":
		m.Horizontal(1)
		return true, nil
	case "left", "h":
		m.Horizontal(-1)
		return true, nil
	case "esc":
		return m.Back(), nil
	case "enter":
		if len(m.Model.History) > 0 && strings.HasPrefix(m.Focus, "group.") {
			return true, nil
		}
	}
	return m.ListKey(k), nil
}
func (m *Frame) Horizontal(delta int) bool {
	if m.Page != "proxies" || m.Direct() {
		return false
	}
	hits := m.Targets(m.BodyWidth, true)
	var current layout.Region
	currentID := CardFocus(m.Focus)
	for _, h := range hits {
		if h.ID == currentID && strings.HasPrefix(h.ID, "node.") {
			current = h
			break
		}
	}
	if current.ID == "" {
		return false
	}
	var nearest layout.Region
	seen := make(map[string]bool)
	for _, h := range hits {
		if !strings.HasPrefix(h.ID, "node.") || seen[h.ID] {
			continue
		}
		seen[h.ID] = true
		if h.ID != current.ID && h.Y == current.Y && (delta > 0 && h.X > current.X || delta < 0 && h.X < current.X) {
			if nearest.ID == "" || delta > 0 && h.X < nearest.X || delta < 0 && h.X > nearest.X {
				nearest = h
			}
		}
	}
	if nearest.ID == "" {
		return false
	}
	m.Focus = nearest.ID
	if _, g, _, ok := m.AtFocus(); ok {
		m.Model.ActiveGroup = g.Name
	}
	m.Reveal(nearest)
	return true
}
func (m *Frame) ListKey(k tea.KeyPressMsg) bool {
	key := k.String()
	if m.Direct() {
		return false
	}
	if key != "up" && key != "down" && key != "j" && key != "k" && key != "home" && key != "end" {
		return false
	}
	hits := m.Targets(m.BodyWidth, true)
	var list []layout.Region
	index := -1
	listFocus := listFocus(m.Focus)
	seen := make(map[string]bool)
	for _, hit := range hits {
		if listTarget(hit.ID) && !seen[hit.ID] {
			seen[hit.ID] = true
			if hit.ID == listFocus {
				index = len(list)
			}
			list = append(list, hit)
		}
	}
	if len(list) == 0 {
		return true
	}
	// Move to the nearest column in the next visual row, including partial rows.
	distance := func(a, b int) int { return max(a-b, b-a) }
	next := max(0, index)
	if key == "home" {
		m.Scroll = min(m.Scroll, list[0].Y)
		next = 0
	} else if key == "end" {
		next = len(list) - 1
	} else {
		delta := 1
		if key == "up" || key == "k" {
			delta = -1
		}
		next = min(len(list)-1, max(0, index+delta))
		if index >= 0 {
			next = index
			row := -1
			for i := index + delta; i >= 0 && i < len(list); i += delta {
				if list[i].Y == list[index].Y {
					continue
				}
				if row >= 0 && list[i].Y != row {
					break
				}
				if row < 0 || distance(list[i].X, list[index].X) < distance(list[next].X, list[index].X) {
					next = i
				}
				row = list[i].Y
			}
		}
	}
	m.Focus = list[next].ID
	if _, g, _, ok := m.AtFocus(); ok && m.ExpandedGroup(g.Name) {
		m.Model.ActiveGroup = g.Name
	}
	m.Reveal(list[next])
	return true
}

func (m *Frame) OpenGroup(gi int) {
	if !m.Ready() {
		return
	}
	group := m.Snapshot.Groups[gi].Name
	if m.Model.RootOpenScroll == nil {
		m.Model.RootOpenScroll = make(map[string]ScrollPosition)
	}
	m.Model.RootOpenScroll[group] = m.scrollPosition(fmt.Sprintf("group.%d", gi))
	m.ExpandGroup(group)
	if m.Narrow() {
		m.FocusGroupMember(gi)
		return
	}
	m.Focus = fmt.Sprintf("group.%d", gi)
	// Keep the heading in place unless the member-range footer clips its name.
	height, y := m.viewport()
	nameOffset := m.HeaderPadding()
	for _, hit := range m.Visible {
		if hit.ID == m.Focus {
			m.Scroll += max(0, hit.Y+nameOffset+1-y-height)
			return
		}
	}
	m.revealFocus()
}

func (m *Frame) CollapseGroup(gi int) {
	if gi < 0 || gi >= len(m.Snapshot.Groups) {
		return
	}
	name := m.Snapshot.Groups[gi].Name
	if !m.Narrow() {
		if m.Query() != "" {
			if m.Model.SearchCollapsed == nil {
				m.Model.SearchCollapsed = make(map[string]bool)
			}
			m.Model.SearchCollapsed[name] = true
		} else {
			delete(m.Model.Expanded, name)
		}
	}
	if m.Model.ActiveGroup == name {
		m.Model.ActiveGroup = ""
		if !m.Narrow() && m.Query() == "" {
			for _, group := range m.Snapshot.Groups {
				if m.Model.Expanded[group.Name] {
					m.Model.ActiveGroup = group.Name
					break
				}
			}
		}
	}
	m.Focus = fmt.Sprintf("group.%d", gi)
	if position, saved := m.Model.RootOpenScroll[name]; saved {
		m.restoreScroll(position)
		delete(m.Model.RootOpenScroll, name)
	} else {
		m.revealFocus()
	}
}

func (m *Frame) Activate(id string) tea.Cmd {
	if m.Direct() {
		return nil
	}
	if id != "proxies.search" && id != "proxies.clear" {
		m.Model.Editing = false
		m.Model.Search.Blur()
	}
	switch id {
	case "proxies.search":
		return m.FocusSearch()
	case "proxies.clear":
		m.Model.Search.Reset()
		m.Model.SearchCollapsed = nil
		if m.Model.SearchReturn == nil {
			return m.FocusSearch()
		}
		return m.editSearch()
	case "proxies.collapse_all":
		if m.MemberGroup() != "" {
			return nil
		}
		m.Model.RootOpenScroll = nil
		if m.Query() != "" {
			m.Model.SearchCollapsed = make(map[string]bool)
			for _, index := range m.VisibleGroups() {
				m.Model.SearchCollapsed[m.Snapshot.Groups[index].Name] = true
			}
			m.Focus, m.Scroll = "content", 0
			break
		}
		m.Model.Expanded = make(map[string]bool)
		m.Model.ActiveGroup = ""
		m.Focus, m.Scroll = "content", 0
	case "proxies.back":
		m.Back()
	case "proxies.directory":
		m.Back()
	default:
		previous := m.Focus
		m.Focus = id
		gi, g, node, ok := m.AtFocus()
		if !ok {
			m.Focus = previous
			return nil
		}
		if strings.HasPrefix(id, LocatePrefix) {
			if !m.locateCurrentMember(gi, g) {
				m.Focus = previous
			}
			return nil
		}
		if !strings.HasPrefix(id, "group.") && m.ExpandedGroup(g.Name) {
			m.Model.ActiveGroup = g.Name
		}
		switch {
		case strings.HasPrefix(id, "proxies.delay.") && node != "":
			return m.TestNode(g.Name, node)
		case strings.HasPrefix(id, "proxies.sort."):
			m.CycleSort()
		case strings.HasPrefix(id, "proxies.test."):
			return m.TestGroup()
		case strings.HasPrefix(id, "proxies.reference.") && node != "":
			if m.canBrowseReference(g.Name, node) {
				m.Focus = CardFocus(id)
				m.BrowseReference(node)
			} else {
				m.Focus = previous
			}
		case strings.HasPrefix(id, "group."):
			if m.MemberGroup() != "" {
				m.Back()
			} else if m.ExpandedGroup(g.Name) {
				m.CollapseGroup(gi)
			} else {
				m.OpenGroup(gi)
			}
		case strings.HasPrefix(id, "node.") && node != "":
			m.Selection = Selection{Group: g, Node: node}
		}
	}
	return nil
}

func (m *Frame) OpenLink(index int, fromRule bool) {
	m.CloseSearches()
	if fromRule && !m.GroupInMode(m.Snapshot.Groups[index].Name) {
		// A rule link starts its own reference path. Esc returns to the
		// directory in this mode, even if a different child was open before.
		directory := m.Location()
		if len(m.Model.History) > 0 {
			directory = m.Model.History[0]
		} else if state := m.Bookmark; state.Focus != "" {
			directory.Focus, directory.Identity, directory.Scroll = state.Focus, state, state.Scroll
		}
		directory.RuleLinkReturn = true
		m.Model.History = []Location{directory}
	} else {
		m.Model.History = nil
	}
	m.LocateGroup(index)
}

func (m *Frame) RestoreFocus(state Bookmark) string {
	if state.Group == "" {
		return state.Focus
	}
	if m.Direct() {
		return ""
	}
	for gi, group := range m.Snapshot.Groups {
		if group.Name != state.Group {
			continue
		}
		if state.Node == "" {
			if prefix := GroupActionPrefix(state.Focus); prefix != "" {
				return prefix + strconv.Itoa(gi)
			}
			return fmt.Sprintf("group.%d", gi)
		}
		for ni, node := range group.All {
			if node == state.Node {
				if strings.HasPrefix(state.Focus, "proxies.delay.") && m.DelayBackend != nil &&
					m.Testable(group.Name, node) && m.Ready() && !m.Busy && !m.Quitting {
					return fmt.Sprintf("proxies.delay.%d.%d", gi, ni)
				}
				return fmt.Sprintf("node.%d.%d", gi, ni)
			}
		}
		return fmt.Sprintf("group.%d", gi)
	}
	return ""
}

func (m *Frame) PrepareResize(width int) {
	if !m.Narrow() && width < m.WideWidth {
		if _, group, _, ok := m.AtFocus(); ok && m.ExpandedGroup(group.Name) {
			m.Model.ActiveGroup = group.Name
		}
	}
}

func (m *Frame) CanCollapseAll() bool {
	return m.Ready() && !m.Direct() && !m.Narrow() && m.MemberGroup() == "" && m.HasExpandedGroups()
}

func (m *Frame) CanOpenProfiles() bool {
	return m.Page == "proxies" && m.Ready() && !m.SnapshotStale && !m.Direct() &&
		len(m.VisibleGroups()) == 0 && m.EmptyDirectory().ActionID == "proxies.profiles"
}
