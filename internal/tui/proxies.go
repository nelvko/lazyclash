package tui

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	overview "github.com/nelvko/lazyclash/internal/tui/pages/overview"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const proxyLocatePrefix = "proxies.locate."

// The adaptive grouped list uses the shell's scrolling and hit regions rather
// than a second viewport.
type proxiesState struct {
	search                    textinput.Model
	editing                   bool
	searchReturn              *proxySearchReturn
	searchCollapsed           map[string]bool
	expanded                  map[string]bool
	rootOpenScroll            map[string]proxyScrollPosition
	activeGroup               string
	sorts                     map[string]string
	order                     map[string][]string
	history                   []proxyLocation
	directReturn              *proxyDirectReturn
	directoryReturn           *pageViewState
	source                    string
	mode                      string
	latency                   proxyLatencyState
	pendingGroup, pendingNode string
}

type proxyLocation struct {
	group, focus   string
	ruleLinkReturn bool
	expanded       map[string]bool
	rootOpenScroll map[string]proxyScrollPosition
	identity       pageViewState
	proxyScrollPosition
	search          *proxySearchReturn
	searchValue     string
	searchCollapsed map[string]bool
}
type proxyScrollPosition struct {
	scroll, focusRow, targetHeight, viewportHeight int
}

type proxyDirectReturn struct {
	location    proxyLocation
	mode, scope string
}

func newProxiesState() proxiesState {
	search := components.NewSearchInput("", 512, theme.InputBackground)
	return proxiesState{search: search, expanded: make(map[string]bool), sorts: make(map[string]string), order: make(map[string][]string)}
}

func (m *Model) proxiesReady() bool {
	state, _ := m.corePageState()
	return m.proxies.directoryReturn == nil && state == "" && m.snapshotReady && m.snapshot.Installed && m.snapshot.Service.Active && m.snapshot.ServiceError == "" && m.snapshot.APIError == ""
}
func (m *Model) proxyMembersNeedRetry() bool {
	mode := m.snapshot.Mode.Actual
	return m.snapshot.ProxyMembersDiagnostic != nil && (mode == "rule" || mode == "global") &&
		m.proxiesReady() && m.proxyGroupsForMode() > 0
}
func (m *Model) proxiesDirect() bool { return m.snapshot.Mode.Actual == "direct" }
func (m *Model) proxiesNarrow() bool { return m.width < sidebarMinWidth }
func (m *Model) proxyGroupExpanded(name string) bool {
	if name == "" {
		return false
	}
	if group := m.proxySearchGroup(); group != "" {
		return group == name
	}
	if m.proxiesNarrow() {
		return m.proxies.activeGroup == name
	}
	if m.proxySearchQuery() != "" {
		return !m.proxies.searchCollapsed[name]
	}
	return m.proxies.expanded[name]
}
func (m *Model) expandProxyGroup(name string) {
	if m.proxiesDirect() {
		return
	}
	if m.proxies.expanded == nil {
		m.proxies.expanded = make(map[string]bool)
	}
	if !m.proxiesNarrow() && m.proxySearchQuery() != "" {
		delete(m.proxies.searchCollapsed, name)
	} else {
		m.proxies.expanded[name] = true
	}
	m.proxies.activeGroup = name
}
func (m *Model) hasExpandedProxyGroups() bool {
	if m.proxySearchGroup() != "" {
		return true
	}
	if len(m.proxies.history) > 0 || m.proxiesNarrow() {
		return m.proxies.activeGroup != ""
	}
	if m.proxySearchQuery() != "" {
		for _, index := range m.visibleProxyGroups() {
			if !m.proxies.searchCollapsed[m.snapshot.Groups[index].Name] {
				return true
			}
		}
		return false
	}
	return len(m.proxies.expanded) > 0
}
func (m *Model) proxySort(group string) string {
	if order := m.proxies.sorts[group]; order != "" {
		return order
	}
	return "default"
}
func (m *Model) proxySortable(g controller.Group) bool {
	query := m.proxySearchQuery()
	if m.proxySearchIncludesGroup(query, g) {
		return len(g.All) > 1
	}
	found := false
	for _, node := range g.All {
		if m.proxySearchMatchesNode(query, g.Name, node) {
			if found {
				return true
			}
			found = true
		}
	}
	return false
}
func cloneProxyExpansion(expanded map[string]bool) map[string]bool {
	copy := make(map[string]bool, len(expanded))
	for group, open := range expanded {
		if open {
			copy[group] = true
		}
	}
	return copy
}
func (m *Model) proxyGroup(name string) (int, controller.Group, bool) {
	for i, g := range m.snapshot.Groups {
		if g.Name == name {
			return i, g, true
		}
	}
	return 0, controller.Group{}, false
}

// Keep the original scroll when the focus still occupies the same rows. This
// also preserves a viewport the user scrolled independently of keyboard focus.
func (m *Model) proxyScrollPosition(id string) proxyScrollPosition {
	position := proxyScrollPosition{scroll: m.scroll}
	if m.page != "proxies" || !isProxyGroupFocus(id) || m.proxiesDirect() {
		return position
	}
	g := dashboardGeometry(m.dashboardOptions())
	target := proxyListFocus(id)
	for _, hit := range m.proxyTargets(g.width, true) {
		if hit.ID == target {
			position.focusRow, position.targetHeight, position.viewportHeight = hit.Y, hit.H, g.height
			break
		}
	}
	return position
}

func (m *Model) restoreProxyScroll(position proxyScrollPosition) {
	m.scroll = position.scroll
	if position.viewportHeight > 0 && m.proxyScrollPosition(m.focus) != position {
		m.revealContentFocus()
	}
}

func (m *Model) proxyLocation() proxyLocation {
	loc := proxyLocation{
		group: m.proxies.activeGroup, focus: m.focus, identity: m.proxyFocusIdentity(),
		expanded: cloneProxyExpansion(m.proxies.expanded), rootOpenScroll: maps.Clone(m.proxies.rootOpenScroll),
		proxyScrollPosition: m.proxyScrollPosition(m.focus),
	}
	if m.proxyGroupExpanded(loc.identity.group) {
		loc.group = loc.identity.group
	}
	return loc
}

func (m *Model) proxyFocusIdentity() pageViewState {
	if isProxyGroupFocus(m.focus) {
		if _, group, node, ok := m.proxyFocusedGroup(); ok {
			return pageViewState{group: group.Name, node: node, focus: m.focus}
		}
	}
	return pageViewState{}
}

func (m *Model) restoreProxyLocation(loc proxyLocation) {
	m.proxies.activeGroup = loc.group
	m.proxies.expanded = cloneProxyExpansion(loc.expanded)
	m.proxies.rootOpenScroll = maps.Clone(loc.rootOpenScroll)
	if m.proxies.directoryReturn != nil {
		// Leaving search may restore its parent while the inventory is still unavailable.
		view := loc.identity
		view.focus, view.scroll = loc.focus, loc.scroll
		m.proxies.directoryReturn = &view
		return
	}
	m.pruneProxyExpansion()
	if _, _, exists := m.proxyGroup(loc.group); !exists {
		m.proxies.activeGroup = ""
	}
	m.focus = loc.focus
	if loc.identity.group != "" {
		if restored := m.restoredContentFocus(loc.identity); restored != "" {
			m.focus = restored
		} else {
			m.focus = "content"
		}
	}
	m.restoreProxyScroll(loc.proxyScrollPosition)
	m.rememberPageView()
}
func (m *Model) proxyAtFocus() (int, controller.Group, string, bool) {
	if m.proxiesDirect() {
		return 0, controller.Group{}, "", false
	}
	return m.proxyFocusedGroup()
}

// Locations retain their identity while Direct temporarily hides the groups.
func (m *Model) proxyFocusedGroup() (int, controller.Group, string, bool) {
	var gi, ni int
	nodeFocus := proxyCardFocus(m.focus)
	if _, err := fmt.Sscanf(nodeFocus, "node.%d.%d", &gi, &ni); err == nil && gi >= 0 && gi < len(m.snapshot.Groups) {
		g := m.snapshot.Groups[gi]
		if ni >= 0 && ni < len(g.All) {
			return gi, g, g.All[ni], true
		}
	}
	if index, ok := strings.CutPrefix(m.focus, cmp.Or(proxyGroupActionPrefix(m.focus), "group.")); ok {
		gi, err := strconv.Atoi(index)
		if err == nil && gi >= 0 && gi < len(m.snapshot.Groups) {
			return gi, m.snapshot.Groups[gi], "", true
		}
	}
	gi, g, ok := m.proxyGroup(m.proxies.activeGroup)
	return gi, g, "", ok
}

func proxyGroupActionPrefix(id string) string {
	for _, prefix := range []string{proxyLocatePrefix, "proxies.sort.", "proxies.test."} {
		if strings.HasPrefix(id, prefix) {
			return prefix
		}
	}
	return ""
}

func isProxyGroupFocus(id string) bool {
	return strings.HasPrefix(id, "group.") || strings.HasPrefix(id, "node.") || proxyCardFocus(id) != id || proxyGroupActionPrefix(id) != ""
}

func proxyListFocus(id string) string {
	if prefix := proxyGroupActionPrefix(id); prefix != "" {
		return "group." + strings.TrimPrefix(id, prefix)
	}
	return proxyCardFocus(id)
}

func proxyCardFocus(id string) string {
	for _, prefix := range []string{"proxies.reference.", "proxies.delay."} {
		if index, ok := strings.CutPrefix(id, prefix); ok {
			return "node." + index
		}
	}
	return id
}
func (m *Model) proxyMember(group, node string) (controller.ProxyMember, bool) {
	return m.snapshot.ProxyMembers.Lookup(m.snapshot.Proxies, group, node)
}

func (m *Model) proxyReference(group, node string) (controller.Group, bool) {
	if _, overriding := m.snapshot.ProxyMembers[group][node]; overriding {
		member, exists := m.proxyMember(group, node)
		if !exists || member.Provider != "" || !member.Proxy.IsGroup() {
			return controller.Group{}, false
		}
	}
	_, reference, exists := m.proxyGroup(node)
	return reference, exists
}

func (m *Model) proxyReferenceInPath(group, node string) bool {
	return group == node || slices.ContainsFunc(m.proxies.history, func(loc proxyLocation) bool {
		return !loc.ruleLinkReturn && loc.group == node
	})
}

func (m *Model) canBrowseProxyReference(group, node string) bool {
	_, exists := m.proxyReference(group, node)
	return exists && !m.proxyReferenceInPath(group, node)
}

type proxyRoute struct {
	names    []string
	provider string
	testable bool
	cycle    bool
}

func (r proxyRoute) key() string {
	return strings.Join(r.names, "\x00") + "\x00" + r.provider
}

func (m *Model) proxyRoute(group, node string) proxyRoute {
	var route proxyRoute
	seen := make(map[string]bool)
	valid := true
	for node != "" {
		route.names = append(route.names, node)
		g, reference := m.proxyReference(group, node)
		if !reference {
			member, exists := m.proxyMember(group, node)
			route.provider = member.Provider
			route.testable = valid && exists && !member.Proxy.IsGroup() && controller.ProxyTypeSupportsDelay(member.Proxy.Type)
			break
		}
		if seen[node] {
			route.cycle = true
			break
		}
		seen[node] = true
		if !controller.ProxyTypeSupportsDelay(g.Type) {
			break
		}
		valid = valid && slices.Contains(g.All, g.Now)
		group, node = g.Name, g.Now
	}
	return route
}
func (m *Model) proxyPathKey(group, node string) string {
	return m.proxyRoute(group, node).key()
}
func (m *Model) proxyGroupSummary(g controller.Group) (summary string, isMember bool) {
	if g.Type == "LoadBalance" || g.Type == "Relay" {
		return m.tr("proxies.distributed"), false
	}
	route := m.proxyRoute(g.Name, g.Now)
	if route.cycle {
		return m.tr("proxies.cycle"), false
	}
	if len(route.names) == 0 {
		return m.tr("proxies.no_selection"), false
	}
	return route.names[len(route.names)-1], true
}
func (m *Model) proxyNodeMeta(group, node string) (metadata, currentMember string) {
	if g, ok := m.proxyReference(group, node); ok {
		prefix := m.proxyGroupTypeLabel(g.Type) + " · "
		summary, isMember := m.proxyGroupSummary(g)
		if isMember {
			return prefix, summary
		}
		return prefix + summary, ""
	}
	member, ok := m.proxyMember(group, node)
	if !ok {
		if _, overriding := m.snapshot.ProxyMembers[group][node]; !overriding {
			switch node {
			case "DIRECT":
				return "Direct", ""
			case "REJECT", "REJECT-DROP":
				return "Reject", ""
			}
		}
		return m.tr("proxies.unknown_type"), ""
	}
	meta := member.Proxy.Type
	if member.Proxy.UDP {
		meta += " · UDP"
	}
	return meta, ""
}
func (m *Model) proxyGroupInMode(name string) bool {
	return (m.snapshot.Mode.Actual == "global") == (name == "GLOBAL")
}

func (m *Model) visibleProxyGroups() []int {
	return m.proxyGroups(m.proxySearchQuery())
}

func (m *Model) proxyGroups(query string) []int {
	if m.proxiesDirect() {
		return nil
	}
	if group := m.proxyMemberGroup(); group != "" {
		if index, _, ok := m.proxyGroup(group); ok {
			return []int{index}
		}
		return nil
	}
	var out []int
	for i, g := range m.snapshot.Groups {
		if m.proxyGroupInMode(g.Name) && m.proxyGroupMatches(query, g) {
			out = append(out, i)
		}
	}
	return out
}
func (m *Model) proxyMembers(g controller.Group) []int {
	indices := make([]int, 0, len(g.All))
	query := m.proxySearchQuery()
	all := m.proxySearchIncludesGroup(query, g)
	for i, node := range g.All {
		if all || m.proxySearchMatchesNode(query, g.Name, node) {
			indices = append(indices, i)
		}
	}
	switch m.proxySort(g.Name) {
	case "name":
		sort.SliceStable(indices, func(i, j int) bool { return g.All[indices[i]] < g.All[indices[j]] })
	case "delay":
		// Freeze the order on an explicit sort action. Incoming samples never move
		// a row under the cursor; newly discovered members append in core order.
		ranks := make(map[string]int)
		for i, name := range m.proxies.order[g.Name] {
			ranks[name] = i + 1
		}
		sort.SliceStable(indices, func(i, j int) bool {
			a, b := ranks[g.All[indices[i]]], ranks[g.All[indices[j]]]
			return a > 0 && (b == 0 || a < b)
		})
	}
	return indices
}
func (m *Model) sortProxies(order string) {
	_, g, _, ok := m.proxyAtFocus()
	if !ok {
		return
	}
	if m.proxies.sorts == nil {
		m.proxies.sorts = make(map[string]string)
	}
	m.proxies.sorts[g.Name] = order
	delete(m.proxies.order, g.Name)
	if order == "delay" {
		names := append([]string(nil), g.All...)
		type latencyOrder struct{ source, delay int }
		values := make(map[string]latencyOrder, len(names))
		for _, name := range names {
			result := m.proxyDelay(g.Name, name).result
			if result.State != "success" {
				values[name] = latencyOrder{source: 2}
				continue
			}
			// The controller's generic history does not identify the test URL.
			// Keep comparable manual observations ahead of historical samples.
			source := 1
			if target, ok := m.proxyDelayTarget(g.Name, name); ok {
				if _, measured := m.proxies.latency.samples[target.Key()]; measured {
					source = 0
				}
			}
			values[name] = latencyOrder{source: source, delay: result.Delay}
		}
		sort.SliceStable(names, func(i, j int) bool {
			a, b := values[names[i]], values[names[j]]
			return a.source < b.source || a.source == b.source && a.delay < b.delay
		})
		m.proxies.order[g.Name] = names
	}
	m.revealContentFocus()
}
func (m *Model) cycleProxySort() {
	if !m.proxiesReady() || m.menu.IsOpen() || m.busy || m.quitting {
		return
	}
	_, g, _, ok := m.proxyAtFocus()
	if !ok || !m.proxySortable(g) {
		return
	}
	switch m.proxySort(g.Name) {
	case "name":
		m.sortProxies("delay")
	case "delay":
		m.sortProxies("default")
	default:
		m.sortProxies("name")
	}
}
func (m *Model) browseProxyReference(name string) {
	if m.proxiesDirect() {
		return
	}
	gi, _, ok := m.proxyGroup(name)
	loc := m.proxyLocation()
	if !ok || m.proxyReferenceInPath(loc.group, name) {
		return
	}
	m.suspendProxySearch(&loc)
	m.proxies.history = append(m.proxies.history, loc)
	m.locateProxyGroup(gi)
}

func (m *Model) locateProxyGroup(index int) {
	m.expandProxyGroup(m.snapshot.Groups[index].Name)
	m.scroll = 0
	m.focusProxyGroupMember(index)
	m.rememberPageView()
}

func (m *Model) visibleCurrentProxyMember(group controller.Group) int {
	if group.Now == "" || group.Type == "LoadBalance" || group.Type == "Relay" {
		return -1
	}
	query := m.proxySearchQuery()
	if !m.proxySearchIncludesGroup(query, group) && !m.proxySearchMatchesNode(query, group.Name, group.Now) {
		return -1
	}
	return indexOf(group.All, group.Now)
}

func (m *Model) locateCurrentProxyMember(index int, group controller.Group) bool {
	if !m.proxiesReady() || m.busy || m.quitting {
		return false
	}
	member := m.visibleCurrentProxyMember(group)
	if member < 0 {
		return false
	}
	if !m.proxyGroupExpanded(group.Name) {
		m.openRootProxyGroup(index)
	}
	m.proxies.activeGroup = group.Name
	m.focus = fmt.Sprintf("node.%d.%d", index, member)
	m.hover = ""
	m.revealContentFocus()
	m.rememberPageView()
	return true
}

func (m *Model) proxyBack() bool {
	if m.proxiesDirect() {
		return false
	}
	for n := len(m.proxies.history); n > 0; n = len(m.proxies.history) {
		loc := m.proxies.history[n-1]
		m.proxies.history = m.proxies.history[:n-1]
		// A provider refresh may remove a group while one of its descendants is open.
		if _, _, exists := m.proxyGroup(loc.group); n > 1 && !exists {
			continue
		}
		if loc.search != nil || m.proxies.searchReturn != nil {
			m.restoreProxySearch(loc)
		}
		m.restoreProxyLocation(loc)
		return true
	}
	if group := m.proxySearchGroup(); group != "" {
		m.closeProxySearch()
		if index, _, found := m.proxyGroup(group); found {
			m.collapseRootProxyGroup(index)
		}
		return true
	}
	if !m.proxyEscapeClosesGroup() {
		return false
	}
	gi, _, _, ok := m.proxyAtFocus()
	if m.proxiesNarrow() {
		gi, _, ok = m.proxyGroup(m.proxies.activeGroup)
	}
	if !ok {
		return false
	}
	m.collapseRootProxyGroup(gi)
	return true
}

func (m *Model) proxyEscapeClosesGroup() bool {
	if m.proxiesDirect() {
		return false
	}
	if m.proxyMemberGroup() != "" {
		return true
	}
	if identity := m.proxyFocusIdentity(); identity.group != "" {
		return m.proxyGroupExpanded(identity.group)
	}
	return false
}

func (m *Model) proxyKey(k tea.KeyPressMsg) (bool, tea.Cmd) {
	if m.page != "proxies" || strings.HasPrefix(m.focus, "nav.") || m.focus == "menu" || m.sidebarOpen {
		return false, nil
	}
	if m.proxiesDirect() || !m.proxiesReady() {
		switch k.String() {
		case "o", "f", "s", "t", "T", "shift+t", "right", "l", "left", "h":
			return true, nil
		default:
			return false, nil
		}
	}
	switch k.String() {
	case "f":
		if gi, group, _, ok := m.proxyAtFocus(); ok && isProxyGroupFocus(m.focus) {
			m.locateCurrentProxyMember(gi, group)
		}
		return true, nil
	case "s":
		m.cycleProxySort()
		return true, nil
	case "t":
		if _, group, node, ok := m.proxyAtFocus(); ok && node != "" {
			return true, m.testProxyNode(group.Name, node)
		}
		return true, nil
	case "T", "shift+t":
		if isProxyGroupFocus(m.focus) && !k.IsRepeat {
			return true, m.testProxyGroup()
		}
		return true, nil
	case "o":
		gi, g, n, ok := m.proxyAtFocus()
		if ok && n != "" && strings.HasPrefix(m.focus, "node.") && m.canBrowseProxyReference(g.Name, n) {
			m.browseProxyReference(n)
		} else if ok && m.focus == fmt.Sprintf("group.%d", gi) && !m.proxyGroupExpanded(g.Name) {
			m.openRootProxyGroup(gi)
		}
		return true, nil
	case "right", "l":
		m.proxyHorizontal(1)
		return true, nil
	case "left", "h":
		m.proxyHorizontal(-1)
		return true, nil
	case "esc":
		return m.proxyBack(), nil
	case "enter":
		if len(m.proxies.history) > 0 && strings.HasPrefix(m.focus, "group.") {
			return true, nil
		}
	}
	return m.proxyListKey(k), nil
}
func (m *Model) proxyHorizontal(delta int) bool {
	if m.page != "proxies" || m.proxiesDirect() {
		return false
	}
	hits := m.proxyTargets(dashboardBodyWidth(m.dashboardOptions()), true)
	var current layout.Region
	currentID := proxyCardFocus(m.focus)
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
	m.focus = nearest.ID
	if _, g, _, ok := m.proxyAtFocus(); ok {
		m.proxies.activeGroup = g.Name
	}
	m.revealBodyTarget(nearest)
	return true
}
func (m *Model) proxyListKey(k tea.KeyPressMsg) bool {
	key := k.String()
	if m.proxiesDirect() {
		return false
	}
	if key != "up" && key != "down" && key != "j" && key != "k" && key != "home" && key != "end" {
		return false
	}
	hits := m.proxyTargets(dashboardBodyWidth(m.dashboardOptions()), true)
	var list []layout.Region
	index := -1
	listFocus := proxyListFocus(m.focus)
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
		m.scroll = min(m.scroll, list[0].Y)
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
	m.focus = list[next].ID
	if _, g, _, ok := m.proxyAtFocus(); ok && m.proxyGroupExpanded(g.Name) {
		m.proxies.activeGroup = g.Name
	}
	m.revealBodyTarget(list[next])
	return true
}

func (m *Model) openRootProxyGroup(gi int) {
	if !m.proxiesReady() {
		return
	}
	group := m.snapshot.Groups[gi].Name
	if m.proxies.rootOpenScroll == nil {
		m.proxies.rootOpenScroll = make(map[string]proxyScrollPosition)
	}
	m.proxies.rootOpenScroll[group] = m.proxyScrollPosition(fmt.Sprintf("group.%d", gi))
	m.expandProxyGroup(group)
	if m.proxiesNarrow() {
		m.focusProxyGroupMember(gi)
		return
	}
	m.focus = fmt.Sprintf("group.%d", gi)
	// Keep the heading in place unless the member-range footer clips its name.
	view := dashboardGeometry(m.dashboardOptions())
	nameOffset := m.proxyHeaderPadding()
	for _, hit := range m.targets {
		if hit.ID == m.focus {
			m.scroll += max(0, hit.Y+nameOffset+1-view.y-view.height)
			return
		}
	}
	m.revealContentFocus()
}

func (m *Model) collapseRootProxyGroup(gi int) {
	if gi < 0 || gi >= len(m.snapshot.Groups) {
		return
	}
	name := m.snapshot.Groups[gi].Name
	if !m.proxiesNarrow() {
		if m.proxySearchQuery() != "" {
			if m.proxies.searchCollapsed == nil {
				m.proxies.searchCollapsed = make(map[string]bool)
			}
			m.proxies.searchCollapsed[name] = true
		} else {
			delete(m.proxies.expanded, name)
		}
	}
	if m.proxies.activeGroup == name {
		m.proxies.activeGroup = ""
		if !m.proxiesNarrow() && m.proxySearchQuery() == "" {
			for _, group := range m.snapshot.Groups {
				if m.proxies.expanded[group.Name] {
					m.proxies.activeGroup = group.Name
					break
				}
			}
		}
	}
	m.focus = fmt.Sprintf("group.%d", gi)
	if position, saved := m.proxies.rootOpenScroll[name]; saved {
		m.restoreProxyScroll(position)
		delete(m.proxies.rootOpenScroll, name)
	} else {
		m.revealContentFocus()
	}
}

func (m *Model) selectProxyMember(group controller.Group, node string) tea.Cmd {
	if !proxyGroupSelectable(group) || group.Now == node || m.busy || m.quitting || !m.proxiesReady() || !m.proxyGroupExpanded(group.Name) {
		return nil
	}
	cmd := m.begin(m.tr("model.switching_node"), m.tr("model.node_selected"), func(ctx context.Context) error {
		return m.backend.Select(ctx, group.Name, node)
	}, notificationOperation{Key: notificationKey("node.select", group.Name+"\x00"+node), Context: layout.Clean(group.Name) + " / " + layout.Clean(node)})
	m.proxies.pendingGroup, m.proxies.pendingNode = group.Name, node
	return cmd
}

func (m *Model) proxyActivate(id string) tea.Cmd {
	if id == "proxies.profiles" {
		if m.page == "proxies" && m.proxiesReady() && !m.snapshotStale && !m.proxiesDirect() &&
			len(m.visibleProxyGroups()) == 0 && m.proxyEmptyDirectory().ActionID == id {
			return m.openProfileLibrary()
		}
		return nil
	}
	if id == "proxies.retry" {
		state, _ := m.corePageState()
		if m.snapshotReady && state == "" && !m.busy && !m.quitting &&
			(!m.proxiesReady() || m.proxyMembersNeedRetry()) {
			return m.refresh()
		}
		return nil
	}
	if id == "proxies.providers" {
		return m.openProviders(providerProxies)
	}
	if m.proxiesDirect() {
		return nil
	}
	if id != "proxies.search" && id != "proxies.clear" {
		m.proxies.editing = false
		m.proxies.search.Blur()
	}
	switch id {
	case "proxies.search":
		return m.focusProxySearch()
	case "proxies.clear":
		m.proxies.search.Reset()
		m.proxies.searchCollapsed = nil
		if m.proxies.searchReturn == nil {
			return m.focusProxySearch()
		}
		return m.editProxySearch()
	case "proxies.collapse_all":
		if m.proxyMemberGroup() != "" {
			return nil
		}
		m.proxies.rootOpenScroll = nil
		if m.proxySearchQuery() != "" {
			m.proxies.searchCollapsed = make(map[string]bool)
			for _, index := range m.visibleProxyGroups() {
				m.proxies.searchCollapsed[m.snapshot.Groups[index].Name] = true
			}
			m.focus, m.scroll = "content", 0
			break
		}
		m.proxies.expanded = make(map[string]bool)
		m.proxies.activeGroup = ""
		m.focus, m.scroll = "content", 0
	case "proxies.back":
		m.proxyBack()
	case "proxies.directory":
		m.proxyBack()
	default:
		previous := m.focus
		m.focus = id
		gi, g, node, ok := m.proxyAtFocus()
		if !ok {
			m.focus = previous
			return nil
		}
		if strings.HasPrefix(id, proxyLocatePrefix) {
			if !m.locateCurrentProxyMember(gi, g) {
				m.focus = previous
			}
			return nil
		}
		if !strings.HasPrefix(id, "group.") && m.proxyGroupExpanded(g.Name) {
			m.proxies.activeGroup = g.Name
		}
		switch {
		case strings.HasPrefix(id, "proxies.delay.") && node != "":
			return m.testProxyNode(g.Name, node)
		case strings.HasPrefix(id, "proxies.sort."):
			m.cycleProxySort()
		case strings.HasPrefix(id, "proxies.test."):
			return m.testProxyGroup()
		case strings.HasPrefix(id, "proxies.reference.") && node != "":
			if m.canBrowseProxyReference(g.Name, node) {
				m.focus = proxyCardFocus(id)
				m.browseProxyReference(node)
			} else {
				m.focus = previous
			}
		case strings.HasPrefix(id, "group."):
			if m.proxyMemberGroup() != "" {
				m.proxyBack()
			} else if m.proxyGroupExpanded(g.Name) {
				m.collapseRootProxyGroup(gi)
			} else {
				m.openRootProxyGroup(gi)
			}
		case strings.HasPrefix(id, "node.") && node != "":
			return m.selectProxyMember(g, node)
		}
	}
	return nil
}
func indexOf(values []string, value string) int {
	for i, v := range values {
		if v == value {
			return i
		}
	}
	return -1
}

func proxyDirectorySource(snapshot *app.Snapshot) (source, scope string) {
	process := snapshot.Service
	scope = fmt.Sprintf("%s\x00%d\x00%d\x00%s", snapshot.Applied, process.PID, process.StartTimestampMonotonic, snapshot.RunningVersion)
	return snapshot.Generation + "\x00" + scope, scope
}

// Remember the list before the error page takes its focus and clamps its scroll.
// Only a full directory read can resolve the remembered names again.
func (m *Model) observeProxyDirectory(snapshot *app.Snapshot) *pageViewState {
	if snapshot.Installed && snapshot.Service.Active && snapshot.ServiceError == "" && snapshot.APIError != "" && snapshot.Proxies == nil {
		if m.proxiesReady() {
			view := m.pageViews["proxies"]
			if m.page == "proxies" && (isProxyGroupFocus(m.focus) || m.focus == "proxies.search") {
				view = m.proxyFocusIdentity()
				view.focus, view.scroll = m.focus, m.scroll
			}
			m.proxies.directoryReturn = &view
		}
		return nil
	}
	view := m.proxies.directoryReturn
	m.proxies.directoryReturn = nil
	if view != nil && snapshot.Service.Active && snapshot.APIError == "" && snapshot.ServiceError == "" && snapshot.Mode.Actual == m.proxies.mode {
		if source, _ := proxyDirectorySource(snapshot); source == m.proxies.source {
			return view
		}
	}
	return nil
}

func (m *Model) syncProxies() tea.Cmd {
	if m.providers.open {
		// A catalog refresh may restore the page underneath the panel.
		// The panel keeps its own keyboard focus until it closes.
		panelFocus := m.focus
		defer func() { m.focus = panelFocus }()
	}
	if m.proxies.editing && (m.page != "proxies" || m.focus != "proxies.search" || m.proxiesDirect() || !m.proxiesReady()) {
		m.proxies.editing = false
		m.proxies.search.Blur()
	}
	if m.proxies.directoryReturn != nil {
		if m.snapshot.Installed && m.snapshot.Service.Active {
			m.stopProxyTests()
			return nil
		}
		m.proxies.directoryReturn = nil
	}
	source, scope := proxyDirectorySource(&m.snapshot)
	modeChanged := m.snapshot.Mode.Actual != m.proxies.mode
	sourceChanged := source != m.proxies.source
	_, previousScope, _ := strings.Cut(m.proxies.source, "\x00")
	sameScope := m.proxies.source != "" && scope == previousScope
	if !sameScope {
		m.overview.Group = ""
		if m.menu.DropdownOpen(overview.RouteGroupID) {
			m.menu.Dismiss()
		}
	} else if m.overview.Group != "" && m.snapshot.Mode.Actual == "rule" && m.proxiesReady() && m.snapshot.Mode.Error == "" {
		if _, _, present := m.proxyGroup(m.overview.Group); !present {
			m.overview.Group = ""
		}
	}
	var searchReturn *proxySearchReturn
	if modeChanged || sourceChanged && m.proxies.source != "" {
		searchReturn = m.closeAllProxySearches()
	}
	preserve := false
	var restore *proxyDirectReturn
	if modeChanged {
		m.stopProxyTests()
		// SetMode writes a new generation. Keep browsing only for a Direct
		// round trip within the same profile and running core.
		switch {
		case m.proxiesDirect() && m.proxies.mode != "" && sameScope:
			location := m.proxyLocation()
			if searchReturn != nil && !strings.HasPrefix(m.focus, "nav.") && m.focus != "menu" {
				location = searchReturn.location
			} else if m.page != "proxies" || strings.HasPrefix(m.focus, "nav.") || m.focus == "menu" {
				state := m.pageViews["proxies"]
				location.focus, location.scroll, location.identity = state.focus, state.scroll, state
			}
			m.proxies.directReturn = &proxyDirectReturn{location: location, mode: m.proxies.mode, scope: scope}
			preserve = true
		case m.proxies.mode == "direct" && m.proxies.directReturn != nil &&
			m.snapshot.Mode.Actual == m.proxies.directReturn.mode && scope == m.proxies.directReturn.scope && sameScope:
			restore, preserve = m.proxies.directReturn, true
			m.proxies.directReturn = nil
		}
		m.proxies.mode = m.snapshot.Mode.Actual
		if m.page == "proxies" && !strings.HasPrefix(m.focus, "nav.") {
			m.focus, m.scroll = "content", 0
		}
	}
	if !preserve && (modeChanged || sourceChanged && m.proxies.source != "") {
		m.proxies.directReturn = nil
		m.proxies.history = nil
		m.proxies.activeGroup = ""
		m.proxies.expanded = make(map[string]bool)
		m.proxies.rootOpenScroll = nil
		m.proxies.sorts = make(map[string]string)
		m.proxies.order = make(map[string][]string)
	}
	if m.page != "proxies" || m.proxiesDirect() || m.quitting || !m.proxiesReady() {
		m.stopProxyTests()
	}
	if sourceChanged {
		m.stopProxyTests()
		m.proxies.latency.directory = nil
		m.proxies.latency.samples = nil
		m.proxies.source = source
	}
	m.pruneProxyGroups()
	if restore != nil {
		if m.page == "proxies" && !strings.HasPrefix(m.focus, "nav.") {
			m.restoreProxyLocation(restore.location)
		} else {
			state := restore.location.identity
			state.focus, state.scroll = restore.location.focus, restore.location.scroll
			if m.pageViews == nil {
				m.pageViews = make(map[string]pageViewState)
			}
			m.pageViews["proxies"] = state
			if m.page == "proxies" {
				m.scroll = state.scroll
			}
		}
	}
	return m.syncProxyDelayDirectory()
}
func (m *Model) pruneProxyGroups() {
	m.pruneProxyExpansion()
	if m.proxies.activeGroup != "" {
		if _, _, ok := m.proxyGroup(m.proxies.activeGroup); !ok {
			if m.page != "proxies" || m.sidebarOpen || strings.HasPrefix(m.focus, "nav.") || len(m.proxies.history) == 0 || !m.proxyBack() {
				if m.proxySearchGroup() == m.proxies.activeGroup {
					m.closeProxySearch()
				}
				m.proxies.activeGroup = ""
				m.proxies.history = nil
			}
		}
	}
	for name := range m.proxies.sorts {
		if _, _, ok := m.proxyGroup(name); !ok {
			delete(m.proxies.sorts, name)
			delete(m.proxies.order, name)
		}
	}
}

func (m *Model) pruneProxyExpansion() {
	for name := range m.proxies.expanded {
		if _, _, ok := m.proxyGroup(name); !ok {
			delete(m.proxies.expanded, name)
		}
	}
	for name := range m.proxies.rootOpenScroll {
		if _, _, ok := m.proxyGroup(name); !ok {
			delete(m.proxies.rootOpenScroll, name)
		}
	}
}
