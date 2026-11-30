package tui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

const proxyLocatePrefix = "proxies.locate."

// The adaptive grouped list uses the shell's scrolling and hit regions rather
// than a second viewport.
type proxiesState struct {
	search                     textinput.Model
	editing                    bool
	searchReturn               *proxySearchReturn
	searchCollapsed            map[string]bool
	expanded                   map[string]bool
	rootOpenScroll             map[string]int
	activeGroup                string
	sortMenu                   bool
	sorts                      map[string]string
	order                      map[string][]string
	history                    []proxyLocation
	sortReturn                 proxyLocation
	directReturn               *proxyDirectReturn
	source                     string
	mode                       string
	results                    map[string]proxyMeasurement
	generation                 uint64
	testing                    bool
	cancel                     context.CancelFunc
	testCtx                    context.Context
	queue                      []proxyTestTarget
	inflight                   map[string]bool
	inflightPaths              map[string]string
	nodeTests                  proxyNodeTests
	completed, total           int
	passed, timeouts, failures int
	testGroup                  string
	canceledVisible            bool
	pendingGroup, pendingNode  string
}

type proxyLocation struct {
	group, focus    string
	expanded        map[string]bool
	rootOpenScroll  map[string]int
	identity        pageViewState
	scroll          int
	search          *proxySearchReturn
	searchValue     string
	searchCollapsed map[string]bool
}
type proxyDirectReturn struct {
	location    proxyLocation
	mode, scope string
}
type proxyTestTarget struct{ group, node, path string }
type proxyMeasurement struct {
	result mihomo.ProxyDelay
	path   string
}
type proxyDelayMsg struct {
	generation uint64
	target     proxyTestTarget
	result     mihomo.ProxyDelay
	err        error
}
type proxyTestCanceledExpiredMsg struct{ generation uint64 }
type proxyDelayBackend interface {
	TestProxyDelay(context.Context, string, string) (mihomo.ProxyDelay, error)
}

func newProxiesState() proxiesState {
	search := textinput.New()
	search.CharLimit = 512
	search.SetVirtualCursor(false)
	styleInput(&search, inputBackground, false)
	return proxiesState{search: search, expanded: make(map[string]bool), sorts: make(map[string]string), order: make(map[string][]string), results: make(map[string]proxyMeasurement)}
}

func (m *Model) proxiesReady() bool {
	state, _ := m.corePageState()
	return state == "" && m.snapshotReady && m.snapshot.Installed && m.snapshot.Service.Active && m.snapshot.ServiceError == "" && m.snapshot.APIError == ""
}
func (m *Model) proxiesDirect() bool { return m.snapshot.Mode.Actual == "direct" }
func (m *Model) proxiesNarrow() bool { return m.width < sidebarMinWidth }
func (m *Model) proxyGroupExpanded(name string) bool {
	if name == "" {
		return false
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
	if len(m.proxies.history) > 0 {
		return m.proxies.activeGroup != ""
	}
	if m.proxiesNarrow() {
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
func (m *Model) proxySortable(g mihomo.Group) bool {
	query := m.proxySearchQuery()
	if m.proxySearchMatchesGroup(query, g) {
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
func (m *Model) proxyGroup(name string) (int, mihomo.Group, bool) {
	for i, g := range m.snapshot.Groups {
		if g.Name == name {
			return i, g, true
		}
	}
	return 0, mihomo.Group{}, false
}
func (m *Model) proxyLocation() proxyLocation {
	loc := proxyLocation{group: m.proxies.activeGroup, expanded: cloneProxyExpansion(m.proxies.expanded), rootOpenScroll: maps.Clone(m.proxies.rootOpenScroll), focus: m.focus, scroll: m.scroll}
	loc.identity = m.proxyFocusIdentity()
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
	m.pruneProxyExpansion()
	if _, _, exists := m.proxyGroup(loc.group); !exists {
		m.proxies.activeGroup = ""
	}
	m.focus, m.scroll = loc.focus, loc.scroll
	if loc.identity.group != "" {
		if restored := m.restoredContentFocus(loc.identity); restored != "" {
			m.focus = restored
		} else {
			m.focus = "content"
		}
	}
	m.rememberPageView()
}
func (m *Model) proxyAtFocus() (int, mihomo.Group, string, bool) {
	if m.proxiesDirect() {
		return 0, mihomo.Group{}, "", false
	}
	return m.proxyFocusedGroup()
}

// Locations retain their identity while Direct temporarily hides the groups.
func (m *Model) proxyFocusedGroup() (int, mihomo.Group, string, bool) {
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

func proxyCardFocus(id string) string {
	for _, prefix := range []string{"proxies.reference.", "proxies.delay."} {
		if index, ok := strings.CutPrefix(id, prefix); ok {
			return "node." + index
		}
	}
	return id
}
func (m *Model) proxyMember(group, node string) (mihomo.ProxyMember, bool) {
	return m.snapshot.ProxyMembers.Lookup(m.snapshot.Proxies, group, node)
}

func (m *Model) proxyReference(group, node string) (mihomo.Group, bool) {
	if _, overriding := m.snapshot.ProxyMembers[group][node]; overriding {
		member, exists := m.proxyMember(group, node)
		if !exists || member.Provider != "" || !member.Proxy.IsGroup() {
			return mihomo.Group{}, false
		}
	}
	_, reference, exists := m.proxyGroup(node)
	return reference, exists
}

func (m *Model) proxyReferenceInPath(group, node string) bool {
	return group == node || slices.ContainsFunc(m.proxies.history, func(loc proxyLocation) bool { return loc.group == node })
}

func (m *Model) canBrowseProxyReference(group, node string) bool {
	_, exists := m.proxyReference(group, node)
	return exists && !m.proxyReferenceInPath(group, node)
}

type proxyRoute struct {
	names    []string
	provider string
	testable bool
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
			route.testable = valid && exists && !member.Proxy.IsGroup() && mihomo.ProxyTypeSupportsDelay(member.Proxy.Type)
			break
		}
		if seen[node] {
			route.names = append(route.names, m.tr("proxies.cycle"))
			break
		}
		seen[node] = true
		if !mihomo.ProxyTypeSupportsDelay(g.Type) {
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
func (m *Model) proxyGroupSummary(g mihomo.Group) string {
	if g.Type == "LoadBalance" || g.Type == "Relay" {
		return m.tr("proxies.distributed")
	}
	path := m.proxyRoute(g.Name, g.Now).names
	if len(path) == 0 {
		return m.tr("proxies.no_selection")
	}
	return path[len(path)-1]
}
func (m *Model) proxyNodeMeta(group, node string) string {
	if g, ok := m.proxyReference(group, node); ok {
		return m.proxyGroupTypeLabel(g.Type) + " · " + m.proxyGroupSummary(g)
	}
	member, ok := m.proxyMember(group, node)
	if !ok {
		if _, overriding := m.snapshot.ProxyMembers[group][node]; !overriding {
			switch node {
			case "DIRECT":
				return "Direct"
			case "REJECT", "REJECT-DROP":
				return "Reject"
			}
		}
		return m.tr("proxies.unknown_type")
	}
	meta := member.Proxy.Type
	if member.Proxy.UDP {
		meta += " · UDP"
	}
	return meta
}
func (m *Model) proxyTestable(group, node string) bool {
	return m.proxyRoute(group, node).testable
}
func proxyResultKey(group, node string) string { return group + "\x00" + node }
func (m *Model) proxyDelay(group, node string) proxyMeasurement {
	if r, ok := m.proxies.results[proxyResultKey(group, node)]; ok && r.path == m.proxyPathKey(group, node) {
		return r
	}
	member, _ := m.proxyMember(group, node)
	p := member.Proxy
	// Core history does not identify the selected route at measurement time.
	// A group's old observation cannot describe its newly selected outbound.
	if p.IsGroup() {
		return proxyMeasurement{}
	}
	if len(p.History) > 0 {
		last := p.History[len(p.History)-1]
		state := "success"
		if last.Delay == 0 {
			state = "failed"
		}
		return proxyMeasurement{result: mihomo.ProxyDelay{State: state, Delay: last.Delay}}
	}
	return proxyMeasurement{}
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
	var out []int
	for i, g := range m.snapshot.Groups {
		if len(m.proxies.history) > 0 || m.proxiesNarrow() && m.proxies.activeGroup != "" {
			if g.Name != m.proxies.activeGroup {
				continue
			}
		} else if !m.proxyGroupInMode(g.Name) {
			continue
		}
		if query == "" || m.proxiesNarrow() && g.Name == m.proxies.activeGroup || m.proxyGroupMatches(query, g) {
			out = append(out, i)
		}
	}
	return out
}
func (m *Model) proxyMembers(g mihomo.Group) []int {
	indices := make([]int, 0, len(g.All))
	query := m.proxySearchQuery()
	all := m.proxySearchMatchesGroup(query, g)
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
		value := func(n string) int {
			r := m.proxyDelay(g.Name, n).result
			if r.State == "success" {
				return r.Delay
			}
			return int(^uint(0) >> 1)
		}
		sort.SliceStable(names, func(i, j int) bool { return value(names[i]) < value(names[j]) })
		m.proxies.order[g.Name] = names
	}
	m.revealContentFocus()
}
func (m *Model) openProxySort() {
	if !m.proxiesReady() || m.menu.open || m.busy || m.quitting {
		return
	}
	gi, g, _, ok := m.proxyAtFocus()
	if !ok || !m.proxySortable(g) {
		return
	}
	m.proxies.sortReturn = m.proxyLocation()
	m.focus = fmt.Sprintf("group.%d", gi)
	if m.proxyGroupExpanded(g.Name) {
		m.focus = fmt.Sprintf("proxies.sort.%d", gi)
	}
	m.hover = ""
	m.revealContentFocus()
	m.layout()
	if anchor, ok := m.proxySortMenuAnchor(m.targets); ok {
		m.proxies.sortMenu = true
		m.proxySortDropdown(g.Name).show(&m.menu, anchor)
	} else {
		m.restoreProxyLocation(m.proxies.sortReturn)
		m.proxies.sortReturn = proxyLocation{}
	}
}

func (m *Model) proxySortDropdown(group string) dropdown {
	return dropdown{Value: m.proxySort(group), Items: []menuItem{
		{ID: "default", Label: m.tr("proxies.sort.default")},
		{ID: "delay", Label: m.tr("proxies.sort.delay")},
		{ID: "name", Label: m.tr("proxies.sort.name")},
	}}
}

func (m *Model) proxySortMenuAnchor(targets []hitRegion) (hitRegion, bool) {
	location := m.proxies.sortReturn
	index, group, ok := m.proxyGroup(cmp.Or(location.identity.group, location.group))
	if !ok || !m.proxySortable(group) {
		return hitRegion{}, false
	}
	expanded := m.proxyGroupExpanded(group.Name)
	id := fmt.Sprintf("group.%d", index)
	if expanded {
		id = fmt.Sprintf("proxies.sort.%d", index)
	}
	for _, hit := range targets {
		if hit.ID == id {
			if !expanded {
				// The keyboard shortcut also works on a folded group heading.
				// Anchor at its name, even when its folding target fills the row.
				hit.W = min(hit.W, dropdownGutter+m.proxySortDropdown(group.Name).width())
			}
			return hit, true
		}
	}
	return hitRegion{}, false
}
func (m *Model) proxyMenuResult(result menuResult) tea.Cmd {
	if !result.Closed || !m.proxies.sortMenu {
		return nil
	}
	m.menu.dismiss()
	m.proxies.sortMenu = false
	if m.proxiesDirect() {
		m.proxies.sortReturn = proxyLocation{}
		return nil
	}
	location := m.proxies.sortReturn
	m.proxies.sortReturn = proxyLocation{}
	m.restoreProxyLocation(location)
	if result.Action != "" && m.page == "proxies" {
		if _, group, _, ok := m.proxyAtFocus(); ok && group.Name == cmp.Or(location.identity.group, location.group) {
			m.sortProxies(result.Action)
		}
	}
	m.revealContentFocus()
	return nil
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
	if m.proxies.searchReturn != nil {
		loc.search = m.proxies.searchReturn
		loc.searchValue = m.proxies.search.Value()
		loc.searchCollapsed = m.proxies.searchCollapsed
		m.proxies.searchReturn = nil
		m.proxies.search.Reset()
		m.proxies.searchCollapsed = nil
	}
	m.proxies.history = append(m.proxies.history, loc)
	m.locateProxyGroup(gi)
}

func (m *Model) locateProxyGroup(index int) {
	m.expandProxyGroup(m.snapshot.Groups[index].Name)
	m.scroll = 0
	m.focusProxyGroupMember(index)
	m.rememberPageView()
}

func (m *Model) visibleCurrentProxyMember(group mihomo.Group) int {
	if group.Now == "" || group.Type == "LoadBalance" || group.Type == "Relay" {
		return -1
	}
	query := m.proxySearchQuery()
	if !m.proxySearchMatchesGroup(query, group) && !m.proxySearchMatchesNode(query, group.Name, group.Now) {
		return -1
	}
	return indexOf(group.All, group.Now)
}

func (m *Model) locateCurrentProxyMember(index int, group mihomo.Group) bool {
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
			m.proxies.searchReturn = loc.search
			m.proxies.editing = false
			m.proxies.search.Blur()
			m.proxies.search.Reset()
			m.proxies.search.SetValue(loc.searchValue)
			m.proxies.searchCollapsed = maps.Clone(loc.searchCollapsed)
		}
		m.restoreProxyLocation(loc)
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
	if len(m.proxies.history) > 0 || m.proxiesNarrow() && m.proxies.activeGroup != "" {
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
	if m.proxiesDirect() {
		switch k.String() {
		case "f", "s", "t", "right", "l", "left", "h":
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
		m.openProxySort()
		return true, nil
	case "t":
		return true, m.testProxyGroup()
	case "o":
		gi, g, n, ok := m.proxyAtFocus()
		if ok && n != "" && (strings.HasPrefix(m.focus, "node.") || strings.HasPrefix(m.focus, "proxies.reference.")) && m.canBrowseProxyReference(g.Name, n) {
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
		if strings.HasPrefix(m.focus, "proxies.reference.") {
			if _, group, node, ok := m.proxyAtFocus(); ok && node != "" {
				return true, m.selectProxyMember(group, node)
			}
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
	var current hitRegion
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
	var nearest hitRegion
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
	var list []hitRegion
	index := -1
	listFocus := proxyCardFocus(m.focus)
	if prefix := proxyGroupActionPrefix(listFocus); prefix != "" {
		listFocus = "group." + strings.TrimPrefix(listFocus, prefix)
	}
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
		m.proxies.rootOpenScroll = make(map[string]int)
	}
	m.proxies.rootOpenScroll[group] = m.scroll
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
	if scroll, saved := m.proxies.rootOpenScroll[name]; saved {
		m.scroll = scroll
		delete(m.proxies.rootOpenScroll, name)
	} else {
		m.revealContentFocus()
	}
}

func (m *Model) selectProxyMember(group mihomo.Group, node string) tea.Cmd {
	if !proxyGroupSelectable(group) || group.Now == node || m.busy || m.quitting || !m.proxiesReady() || !m.proxyGroupExpanded(group.Name) {
		return nil
	}
	cmd := m.begin(m.tr("model.switching_node"), m.tr("model.node_selected"), func(ctx context.Context) error {
		return m.backend.Select(ctx, group.Name, node)
	}, notificationOperation{Key: notificationKey("node.select", group.Name+"\x00"+node), Context: clean(group.Name) + " / " + clean(node)})
	m.proxies.pendingGroup, m.proxies.pendingNode = group.Name, node
	return cmd
}

func (m *Model) proxyActivate(id string) tea.Cmd {
	if id == "proxies.providers" {
		return m.openProviders(providerProxies)
	}
	if m.proxiesDirect() {
		return nil
	}
	if id != "proxies.search" && id != "proxies.clear" && id != "proxies.empty.clear" {
		m.proxies.editing = false
		m.proxies.search.Blur()
	}
	switch id {
	case "proxies.search":
		return m.focusProxySearch()
	case "proxies.clear", "proxies.empty.clear":
		m.proxies.search.Reset()
		m.proxies.searchCollapsed = nil
		return m.focusProxySearch()
	case "proxies.collapse_all":
		if len(m.proxies.history) > 0 {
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
			m.openProxySort()
		case strings.HasPrefix(id, "proxies.test."):
			return m.testProxyGroup()
		case strings.HasPrefix(id, "proxies.reference.") && node != "":
			if m.canBrowseProxyReference(g.Name, node) {
				m.browseProxyReference(node)
			} else {
				m.focus = previous
			}
		case strings.HasPrefix(id, "group."):
			if len(m.proxies.history) > 0 {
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

func (m *Model) stopProxyTests() {
	m.stopProxyGroupTests()
	m.stopProxyNodeTests("")
}

func (m *Model) stopProxyGroupTests() {
	m.proxies.canceledVisible = false
	if m.proxies.cancel != nil {
		m.proxies.cancel()
		m.proxies.cancel = nil
	}
	if m.proxies.testing {
		m.proxies.generation++
	}
	m.proxies.testing = false
	m.proxies.queue = nil
	m.proxies.inflight = nil
	m.proxies.inflightPaths = nil
}
func (m *Model) syncProxies() tea.Cmd {
	if m.proxies.editing && (m.page != "proxies" || m.focus != "proxies.search" || m.proxiesDirect() || !m.proxiesReady()) {
		m.proxies.editing = false
		m.proxies.search.Blur()
	}
	process := m.snapshot.Service
	scope := fmt.Sprintf("%s\x00%d\x00%d\x00%s", m.snapshot.Applied, process.PID, process.StartTimestampMonotonic, m.snapshot.RunningVersion)
	source := m.snapshot.Generation + "\x00" + scope
	modeChanged := m.snapshot.Mode.Actual != m.proxies.mode
	sourceChanged := source != m.proxies.source
	_, previousScope, _ := strings.Cut(m.proxies.source, "\x00")
	sameScope := m.proxies.source != "" && scope == previousScope
	if !sameScope {
		m.overviewGroup = ""
		if m.menu.dropdownOpen(overviewRouteGroupTarget) {
			m.menu.dismiss()
		}
	} else if m.overviewGroup != "" && m.snapshot.Mode.Actual == "rule" && m.proxiesReady() && m.snapshot.Mode.Error == "" {
		if _, _, present := m.proxyGroup(m.overviewGroup); !present {
			m.overviewGroup = ""
		}
	}
	var searchReturn *proxySearchReturn
	if modeChanged || sourceChanged && m.proxies.source != "" {
		searchReturn = m.proxies.searchReturn
		m.closeProxySearch()
	}
	var menuReturn *proxyLocation
	if m.proxies.sortMenu && (modeChanged || sourceChanged) {
		location := m.proxies.sortReturn
		menuReturn = &location
		m.menu.dismiss()
		m.proxies.sortMenu = false
		m.proxies.sortReturn = proxyLocation{}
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
			} else if menuReturn != nil && searchReturn == nil {
				location = *menuReturn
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
	if m.page != "proxies" || m.proxiesDirect() || m.busy || m.quitting || !m.proxiesReady() {
		m.stopProxyTests()
	}
	if sourceChanged {
		m.stopProxyTests()
		m.proxies.results = make(map[string]proxyMeasurement)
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
	for key, r := range m.proxies.results {
		parts := strings.SplitN(key, "\x00", 2)
		_, g, ok := m.proxyGroup(parts[0])
		if !ok || len(parts) != 2 || indexOf(g.All, parts[1]) < 0 || r.path != m.proxyPathKey(g.Name, parts[1]) {
			delete(m.proxies.results, key)
		}
	}
	m.pruneProxyNodeTests()
	return m.nextProxyNodeTests()
}
func (m *Model) pruneProxyGroups() {
	m.pruneProxyExpansion()
	if m.proxies.activeGroup != "" {
		if _, _, ok := m.proxyGroup(m.proxies.activeGroup); !ok {
			if m.page != "proxies" || m.sidebarOpen || strings.HasPrefix(m.focus, "nav.") || len(m.proxies.history) == 0 || !m.proxyBack() {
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
func (m *Model) testProxyGroup() tea.Cmd {
	if m.proxiesDirect() {
		m.stopProxyTests()
		return nil
	}
	gi, g, _, ok := m.proxyAtFocus()
	if !ok {
		return nil
	}
	if m.proxies.testing && m.proxies.testGroup == g.Name {
		m.stopProxyGroupTests()
		return m.showProxyTestCanceled()
	}
	backend, ok := m.backend.(proxyDelayBackend)
	if !ok || !m.proxiesReady() || m.busy || m.quitting {
		return nil
	}
	var targets []proxyTestTarget
	seen := make(map[string]bool)
	for _, node := range g.All {
		if seen[node] {
			continue
		}
		seen[node] = true
		if route := m.proxyRoute(g.Name, node); route.testable {
			targets = append(targets, proxyTestTarget{g.Name, node, route.key()})
		}
	}
	if len(targets) == 0 {
		return nil
	}
	if !m.proxyGroupExpanded(g.Name) {
		m.openRootProxyGroup(gi)
	}
	m.stopProxyGroupTests()
	m.stopProxyNodeTests(g.Name)
	m.proxies.generation++
	m.proxies.testCtx, m.proxies.cancel = context.WithCancel(m.ctx)
	m.proxies.queue = targets
	m.proxies.inflight = make(map[string]bool)
	m.proxies.inflightPaths = make(map[string]string)
	m.proxies.total, m.proxies.completed = len(m.proxies.queue), 0
	m.proxies.passed, m.proxies.timeouts, m.proxies.failures = 0, 0, 0
	m.proxies.testGroup = g.Name
	m.proxies.testing = true
	var commands []tea.Cmd
	for range min(4, len(m.proxies.queue)) {
		commands = append(commands, m.nextProxyTest(backend))
	}
	return tea.Batch(append(commands, m.nextProxyNodeTests())...)
}
func (m *Model) nextProxyTest(backend proxyDelayBackend) tea.Cmd {
	if m.proxiesDirect() {
		m.stopProxyTests()
		return nil
	}
	for len(m.proxies.queue) > 0 {
		target := m.proxies.queue[0]
		m.proxies.queue = m.proxies.queue[1:]
		if !m.proxyTestTargetValid(target) {
			m.proxies.total--
			continue
		}
		key := proxyResultKey(target.group, target.node)
		m.proxies.inflight[key] = true
		m.proxies.inflightPaths[key] = target.path
		ctx, id := m.proxies.testCtx, m.proxies.generation
		return func() tea.Msg {
			result, err := backend.TestProxyDelay(ctx, target.group, target.node)
			return proxyDelayMsg{id, target, result, err}
		}
	}
	return nil
}
func (m *Model) acceptProxyDelay(msg proxyDelayMsg) tea.Cmd {
	if m.proxiesDirect() {
		m.stopProxyTests()
		return nil
	}
	if !m.proxies.testing || msg.generation != m.proxies.generation || m.page != "proxies" {
		return nil
	}
	key := proxyResultKey(msg.target.group, msg.target.node)
	if !m.proxies.inflight[key] {
		return nil
	}
	delete(m.proxies.inflight, key)
	delete(m.proxies.inflightPaths, key)
	if !errors.Is(msg.err, context.Canceled) && m.proxyTestTargetValid(msg.target) {
		if msg.err != nil {
			msg.result = mihomo.ProxyDelay{State: "failed"}
		}
		m.proxies.results[key] = proxyMeasurement{result: msg.result, path: msg.target.path}
		switch msg.result.State {
		case "success":
			m.proxies.passed++
		case "timeout":
			m.proxies.timeouts++
		case "failed":
			m.proxies.failures++
		}
	}
	m.proxies.completed++
	if len(m.proxies.queue) > 0 {
		if next := m.nextProxyTest(m.backend.(proxyDelayBackend)); next != nil {
			return next
		}
	}
	if len(m.proxies.inflight) == 0 {
		m.proxies.testing = false
		if m.proxies.cancel != nil {
			m.proxies.cancel()
			m.proxies.cancel = nil
		}
		m.recordProxyTestSummary()
	}
	return nil
}

func (m *Model) recordProxyTestSummary() {
	p := &m.proxies
	group := clean(p.testGroup)
	summary := m.tr("proxies.test.summary", group, p.passed, p.timeouts, p.failures)
	toast := ""
	if p.total > 0 && p.timeouts+p.failures == p.total {
		var issues []string
		if p.timeouts > 0 {
			issues = append(issues, m.tr("proxies.test.timeouts", p.timeouts))
		}
		if p.failures > 0 {
			issues = append(issues, m.tr("proxies.test.failures", p.failures))
		}
		toast = m.tr("proxies.test.no_latency", group) + "\n" + strings.Join(issues, " · ")
	}
	key := notificationKey("proxy.group-test", m.snapshot.Applied+"\x00"+p.testGroup)
	m.notification.recordLatestSummary(key, "proxies", summary, toast)
}

func (m *Model) showProxyTestCanceled() tea.Cmd {
	if m.proxiesDirect() || m.proxies.total == 0 {
		return nil
	}
	m.proxies.canceledVisible = true
	generation := m.proxies.generation
	return tea.Tick(2*time.Second, func(time.Time) tea.Msg {
		return proxyTestCanceledExpiredMsg{generation: generation}
	})
}
