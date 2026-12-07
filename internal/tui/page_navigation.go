package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type pageViewState struct {
	scroll               int
	focus                string
	profile, group, node string
}

func (m *Model) rememberPageView() {
	// Inspector controls have their own focus. Remember the underlying list.
	if m.page == "connections" && (m.connections.detail != nil || m.connections.confirming) {
		return
	}
	// Search results are temporary. Keep the underlying navigation position
	// available when search is closed while the sidebar owns focus.
	if m.page == "proxies" && m.proxies.searchReturn != nil {
		return
	}
	if m.pageViews == nil {
		m.pageViews = make(map[string]pageViewState)
	}
	state := m.pageViews[m.page]
	state.scroll = m.scroll
	if m.focus != "menu" && !strings.HasPrefix(m.focus, "nav.") && !strings.HasPrefix(m.focus, "notification.") {
		state.focus = m.focus
		state.profile, state.group, state.node = "", "", ""
		if index, ok := profileActionIndex(m.focus, "profile.", len(m.profiles())); ok {
			state.profile = m.profiles()[index]
		}
		if m.page == "proxies" && !m.proxiesDirect() {
			identity := m.proxyFocusIdentity()
			state.group, state.node = identity.group, identity.node
		}
	}
	m.pageViews[m.page] = state
}

// Browsing changes the page while retaining ownership of the navigation keys.
func (m *Model) browsePage(page string) {
	m.settings.shortcut = ""
	if m.providers.open {
		m.providersActivate("providers.back")
	}
	m.providers.editing = false
	m.providers.search.Blur()
	m.sidebar.reveal = true
	if page != m.page {
		m.stopProxyTests()
		if m.page == "proxies" {
			m.closeAllProxySearches()
		}
		m.rememberPageView()
		m.blurInlineInput()
		m.dismissMenu()
		m.blurPageEditors()
		m.stopRules()
		m.page = page
		m.scroll = m.pageViews[page].scroll
		m.hover = ""
	}
	m.focus = "nav." + page
}

func (m *Model) returnToNavigation() {
	if m.providers.open {
		m.providersActivate("providers.back")
	}
	m.providers.editing = false
	m.providers.search.Blur()
	m.rememberPageView()
	m.blurInlineInput()
	m.blurPageEditors()
	m.sidebar.reveal = true
	if dashboardGeometry(m.dashboardOptions()).sidebar {
		m.focus = "nav." + m.page
	} else {
		m.focus = "menu"
		m.sidebarOpen = false
	}
}

func (m *Model) navigationOptions() dashboardOptions {
	o := m.dashboardOptions()
	o.Snapshot, o.Focus, o.Hover = m.snapshot, m.focus, m.hover
	o.StateUnavailable = !m.snapshotReady || m.snapshotStale
	if !m.snapshotReady && (m.page == "overview" || m.page == "settings") {
		o.initialSnapshot = m.initialSnapshotState()
		if o.initialSnapshot.Error {
			o.initialSnapshot.Title = m.tr("dashboard.snapshot.failed")
			o.initialSnapshot.InlineAction = true
		}
	}
	o.Runtime, o.RuntimeReceived, o.RuntimePending = m.runtime.snapshot, m.runtime.received, m.runtime.pending
	return o
}

// Keyboard targets include controls outside the visible viewport. Mouse targets
// remain clipped by renderDashboard and never include the logical containers.
func (m *Model) contentTargets() []layout.Region {
	o := m.navigationOptions()
	width := dashboardBodyWidth(o)
	switch m.page {
	case "overview":
		if m.inlineInstallVisible() {
			_, targets := m.inlineInstallBody(width)
			return targets
		}
		body := overviewLayout(o, width)
		return overviewFocusRegions(body.cards, body.Targets)
	case "settings":
		_, targets := settingsContent(o, width)
		return o.settingsKeyboardTargets(targets)
	case "rules":
		return m.rulesTargets(width)
	case "profiles":
		return m.profilesTargets(width)
	case "proxies":
		return m.proxyTargets(width, false)
	default:
		_, targets := m.pageBody(width)
		return targets
	}
}

func (m *Model) fixedContentTargets() []layout.Region {
	o := m.dashboardOptions()
	if o.BodyTopRows == 0 {
		return nil
	}
	g := dashboardGeometry(o)
	var b layout.Block
	if m.page == "proxies" {
		b = m.proxiesFixedToolbar(o)
	} else {
		b = m.rulesToolbar(g.width, o.BodyTopRows)
	}
	if m.page == "connections" {
		b = m.connectionsToolbar(g.width, o.BodyTopRows)
	}
	if m.page == "logs" {
		b = m.logsToolbar(g.width, o.BodyTopRows)
	}
	for i := range b.Targets {
		b.Targets[i].X += g.x
		b.Targets[i].Y += g.contentY
	}
	return b.Targets
}

func (m *Model) restoredContentFocus(state pageViewState) string {
	if state.profile != "" {
		for index, name := range m.profiles() {
			if name == state.profile {
				return "profile." + strconv.Itoa(index)
			}
		}
		return ""
	}
	if state.group != "" {
		if m.proxiesDirect() {
			return ""
		}
		for gi, group := range m.snapshot.Groups {
			if group.Name != state.group {
				continue
			}
			if state.node == "" {
				if prefix := proxyGroupActionPrefix(state.focus); prefix != "" {
					return prefix + strconv.Itoa(gi)
				}
				return fmt.Sprintf("group.%d", gi)
			}
			for ni, node := range group.All {
				if node == state.node {
					if strings.HasPrefix(state.focus, "proxies.delay.") {
						if _, supported := m.backend.(proxyDelayBackend); supported && m.proxyTestable(group.Name, node) && m.proxiesReady() && !m.busy && !m.quitting {
							return fmt.Sprintf("proxies.delay.%d.%d", gi, ni)
						}
					}
					return fmt.Sprintf("node.%d.%d", gi, ni)
				}
			}
			return fmt.Sprintf("group.%d", gi)
		}
		return ""
	}
	return state.focus
}

func (m *Model) enterContent() {
	m.sidebarOpen = false
	targets := m.contentTargets()
	remembered := m.restoredContentFocus(m.pageViews[m.page])
	if m.page == "overview" && remembered == "network.configure" && !m.navigationOptions().networkConfigAvailable() {
		remembered = "overview.card.dashboard.overview.network"
	}
	if m.page == "overview" && m.inlineInstallVisible() {
		if m.completedInstall != nil {
			remembered = m.installResultFocus()
		} else if m.wizard.step == stepConfirm && m.wizard.focus == "back" {
			// Preflight may have discovered an existing core while the user was away.
			remembered = "setup.back"
		} else if m.wizard.step == stepVersion && m.wizard.err != "" && remembered == "setup.install" {
			remembered = "setup.resolve"
		}
	}
	chosen := ""
	if remembered == "content" {
		chosen = remembered
	}
	for _, target := range targets {
		if target.ID == remembered {
			chosen = remembered
			break
		}
	}
	for _, target := range m.fixedContentTargets() {
		if target.ID == remembered {
			chosen = remembered
			break
		}
	}
	if chosen == "" {
		switch m.page {
		case "overview":
			if !m.snapshotReady {
				if m.initialSnapshotState().Error {
					chosen = "snapshot.retry"
				}
				break
			}
			if m.inlineInstallVisible() {
				chosen = "setup.install"
				if m.wizard.step == stepVersion && m.installPlatformUnavailable() {
					chosen = "content"
				} else if m.wizard.step == stepInstalling {
					chosen, m.scroll = "content", 0
				} else if m.wizard.step == stepResult {
					chosen = m.installResultFocus()
					if m.wizard.err != "" {
						chosen = "setup.retry"
					}
				} else if m.wizard.step == stepConfirm && m.wizard.plan.BlockedReason != "" {
					chosen = "setup.back"
				} else if m.wizard.step == stepVersion && m.wizard.err != "" {
					chosen = "setup.resolve"
				}
				break
			}
			if overviewSetupVisible(m.navigationOptions()) {
				chosen = "core.install"
				break
			}
			for _, target := range targets {
				if strings.HasPrefix(target.ID, "overview.card.") {
					chosen = target.ID
					break
				}
			}
		case "logs":
			chosen = "logs.list"
		case "profiles":
			profiles := m.profiles()
			if len(profiles) == 0 && m.snapshotReady {
				chosen = "profiles.create"
				if m.profilesNeedCore() {
					chosen = m.profileInstallFocus()
				}
				break
			}
			for i, name := range profiles {
				if name == m.snapshot.Applied {
					chosen = "profile." + strconv.Itoa(i)
					break
				}
			}
			if chosen == "" {
				for _, target := range targets {
					if listTarget(target.ID) {
						chosen = target.ID
						break
					}
				}
			}
		case "connections":
			if m.connections.selected != "" {
				chosen = "connection." + m.connections.selected
			}
		case "rules":
			list := m.rulesList()
			if index, ok := list.identityPosition(m.rules.selected); ok {
				chosen = ruleID(list.rows[index])
			}
		case "proxies":
			for _, target := range targets {
				if listTarget(target.ID) {
					chosen = target.ID
					break
				}
			}
		case "settings":
			for _, target := range targets {
				if target.ID == "settings.language" || target.ID == "key-hints.toggle" {
					chosen = target.ID
					break
				}
			}
		}
	}
	if chosen == "" {
		chosen = "content"
	}
	m.focus = chosen
	if chosen == "profiles.url" {
		m.profilesUI.editing = true
		m.profilesUI.url.Focus()
	}
	for _, target := range targets {
		if target.ID == chosen {
			if chosen == remembered && strings.HasPrefix(chosen, "rule.") {
				height := dashboardGeometry(m.dashboardOptions()).height
				if target.Y < m.scroll+height && target.Y+target.H > m.scroll {
					// A partly visible expanded rule still marks the saved position.
					break
				}
			}
			m.revealBodyTarget(target)
			break
		}
	}
	m.rememberPageView()
}

func (m *Model) revealContentFocus() {
	if m.providers.open || m.form != "" || m.wizard.open || m.wizard.networkOpen || m.ports.open || m.notification.panel.open || m.sidebarOpen {
		return
	}
	if m.menu.IsOpen() && !m.menu.DropdownOpen(overviewRouteGroupTarget) {
		return
	}
	for _, target := range m.contentTargets() {
		if target.ID == m.focus {
			m.revealBodyTarget(target)
			return
		}
	}
}

func (m *Model) segmentNavigation(key string) bool {
	if m.sidebarOpen || m.busy || m.quitting {
		return false
	}
	var step int
	switch key {
	case "left", "h":
		step = -1
	case "right", "l":
		step = 1
	default:
		return false
	}
	var control components.SegmentedControl
	switch {
	case m.page == "overview" && (strings.HasPrefix(m.focus, "mode.") || m.focus == overviewReapplyMode):
		control, _ = m.navigationOptions().overviewModeControl()
	case m.page == "proxies" && strings.HasPrefix(m.focus, "mode."):
		control = m.proxyModeControl()
	case m.page == "connections" && (m.focus == "conn.active" || m.focus == "conn.closed"):
		control = m.connectionViewControl()
	default:
		return false
	}
	next := control.NextFocus(step)
	if next == "" {
		return false
	}
	m.focus, m.hover = next, ""
	if !slices.ContainsFunc(m.targets, func(hit layout.Region) bool { return hit.ID == next }) {
		m.revealContentFocus()
	}
	return true
}

func (m *Model) contentNavigationKey(k tea.KeyPressMsg) bool {
	if m.overviewScrollKey(k) {
		return true
	}
	if m.page == "overview" && m.focus == overviewRouteGroupTarget && !m.busy && (k.String() == "up" || k.String() == "down") {
		m.activate(overviewRouteGroupTarget)
		return true
	}
	if strings.HasPrefix(m.focus, "overview.card.") {
		cards := overviewCardRegionsFromModel(*m)
		current := 0
		for i, card := range cards {
			if card.ID == m.focus {
				current = i
				break
			}
		}
		next := current
		switch k.String() {
		case "down", "j":
			next = min(len(cards)-1, current+1)
		case "up", "k":
			next = max(0, current-1)
		case "home":
			next = 0
		case "end":
			next = len(cards) - 1
		case "enter", "space", " ":
			m.enterOverviewCard()
			return true
		default:
			return false
		}
		if len(cards) > 0 {
			m.focus = cards[next].ID
			m.revealBodyTarget(cards[next])
		}
		return true
	}
	if m.focus == "content" {
		switch k.String() {
		case "enter", "space", " ":
			return true
		case "down", "j":
			for _, target := range m.contentTargets() {
				if listTarget(target.ID) {
					m.focus = target.ID
					if strings.HasPrefix(target.ID, "connection.") {
						m.connections.selected = strings.TrimPrefix(target.ID, "connection.")
					}
					if strings.HasPrefix(target.ID, "rule.") {
						list := m.rulesList()
						if index, found := list.positions[target.ID]; found {
							m.focusRule(list, index)
						}
					}
					m.revealBodyTarget(target)
					return true
				}
			}
		}
	}
	return false
}

// Keyboard navigation visits the open pane once. Left and Right switch panes from that stop.
func (o dashboardOptions) settingsKeyboardTargets(targets []layout.Region) []layout.Region {
	return slices.DeleteFunc(targets, func(hit layout.Region) bool {
		return strings.HasPrefix(hit.ID, "settings.tab.") && hit.ID != coreSettingsTabs[o.settingsTab]
	})
}

func (m *Model) settingsDirectionKey(key string) bool {
	if m.page != "settings" || m.sidebarOpen || m.focus == "menu" || m.focus == "nav.settings" {
		return false
	}
	var dx, dy int
	switch key {
	case "left", "h":
		dx = -1
	case "right", "l":
		dx = 1
	case "up", "k":
		dy = -1
	case "down", "j":
		dy = 1
	default:
		return false
	}
	o := m.navigationOptions()
	width := dashboardBodyWidth(o)
	left, right, leftWidth := settingsColumns(o, width)
	if dx != 0 && leftWidth == width {
		return false
	}
	columns := [...][]layout.Region{o.settingsKeyboardTargets(left.Targets), o.settingsKeyboardTargets(right.Targets)}
	origins := columns
	if dx != 0 && o.Busy {
		// A save can temporarily disable the focused control. Locate its row
		// in the idle layout, while keeping destinations limited to enabled controls.
		o.Busy = false
		left, right, _ := settingsColumns(o, width)
		origins = [2][]layout.Region{o.settingsKeyboardTargets(left.Targets), o.settingsKeyboardTargets(right.Targets)}
	}
	for c, column := range origins {
		for i, target := range column {
			if target.ID != m.focus {
				continue
			}
			switch {
			case dy != 0:
				for j := i + dy; j >= 0 && j < len(column); j += dy {
					if column[j].Y != target.Y {
						target = column[j]
						break
					}
				}
			case c+dx < 0:
				m.returnToNavigation()
				return true
			case c+dx < len(columns):
				target = nearestSettingsRow(target, columns[c+dx])
			}
			m.focus = target.ID
			m.revealBodyTarget(target)
			return true
		}
	}
	return false
}

func nearestSettingsRow(source layout.Region, candidates []layout.Region) layout.Region {
	nearest, bestDistance := source, 0
	for i, target := range candidates {
		// Overlapping rows have distance zero. Visual order breaks ties upwards.
		distance := max(0, target.Y-(source.Y+source.H-1), source.Y-(target.Y+target.H-1))
		if i == 0 || distance < bestDistance {
			nearest, bestDistance = target, distance
		}
	}
	return nearest
}

func overviewCardRegionsFromModel(m Model) []layout.Region {
	if m.inlineInstallVisible() {
		return nil
	}
	o := m.navigationOptions()
	if overviewSetupVisible(o) {
		return nil
	}
	return overviewLayout(o, dashboardBodyWidth(o)).cards
}

func (m *Model) enterOverviewCard() {
	for _, card := range overviewCardRegionsFromModel(*m) {
		if card.ID != m.focus {
			continue
		}
		for _, target := range m.contentTargets() {
			if strings.HasPrefix(target.ID, "overview.card.") {
				continue
			}
			if target.X >= card.X && target.X < card.X+card.W && target.Y >= card.Y && target.Y < card.Y+card.H {
				m.focus = target.ID
				m.revealBodyTarget(target)
				return
			}
		}
	}
}

func (m *Model) decorateContentFocus(g dashboardLayout, overlays []notificationOverlay) {
	covered := func(x, y int) bool {
		for _, overlay := range overlays {
			b := overlay.Bounds
			if x >= b.X && x < b.X+b.W && y >= b.Y && y < b.Y+b.H {
				return true
			}
		}
		return false
	}
	if m.focus == "content" {
		if g.x == 0 || m.page == "proxies" || m.page == "rules" || m.page == "connections" {
			return
		}
		rows := strings.Split(m.screen, "\n")
		x := g.x - 1
		if !covered(x, g.y) {
			layout.PutRows(rows, x, g.y, theme.Render("›", theme.Focus, theme.Background, false), m.width)
		}
		m.screen = strings.Join(rows, "\n")
		return
	}
	if !strings.HasPrefix(m.focus, "overview.card.") {
		return
	}
	rows := strings.Split(m.screen, "\n")
	outline := func(x, y int, value string) {
		width := ansi.StringWidth(value)
		for offset := 0; offset < width; {
			if covered(x+offset, y) {
				offset++
				continue
			}
			start := offset
			for offset < width && !covered(x+offset, y) {
				offset++
			}
			part := ansi.Cut(value, start, offset)
			layout.PutRows(rows, x+start, y, theme.Render(part, theme.Focus, theme.Panel, false), m.width)
		}
	}
	for _, card := range overviewCardRegionsFromModel(*m) {
		if card.ID != m.focus {
			continue
		}
		for row := 0; row < card.H; row++ {
			y := g.y + card.Y + row - m.scroll
			if y < g.y || y >= g.y+g.height {
				continue
			}
			x := g.x + card.X
			if row == 0 {
				outline(x, y, "┌"+strings.Repeat("─", card.W-2)+"┐")
			} else if row == card.H-1 {
				outline(x, y, "└"+strings.Repeat("─", card.W-2)+"┘")
			} else {
				outline(x, y, "│")
				outline(x+card.W-1, y, "│")
			}
		}
	}
	m.screen = strings.Join(rows, "\n")
}

func (m *Model) requestQuit() tea.Cmd {
	m.stopInlineVersionCheck()
	m.dismissMenu()
	m.overview.ipInfo.stop()
	m.overview.websiteTests.clear()
	m.stopProviders()
	m.closeProxyTests()
	m.stopRuntime()
	m.stopRules()
	m.stopCoreStatus()
	m.quitting = true
	if m.busy {
		m.cancelTask(true)
		return nil
	}
	if m.keyHints.pending {
		return nil
	}
	return tea.Quit
}

func (m *Model) repairPageFocus() {
	if m.page == "connections" && (m.connections.detail != nil || m.connections.confirming) || m.providers.open || m.form != "" || m.wizard.open || m.wizard.networkOpen || m.ports.open || m.notification.panel.open || m.menu.IsOpen() {
		return
	}
	if m.page == "connections" && !m.canSortConnections() {
		m.resizeConnectionSortFocus()
	}
	state := m.pageViews[m.page]
	if !m.busy && m.focus != "content" && m.focus != "menu" && !strings.HasPrefix(m.focus, "nav.") && !strings.HasPrefix(m.focus, "notification.") {
		// A preference save disables activation while the originating control keeps focus.
		valid := m.pageHeader().enabled(m.focus) || m.page == "settings" && m.focus == "key-hints.toggle" && m.keyHints.pending
		if m.page == "overview" && m.focus == "setup.install" && m.inlineVersionCtx != nil {
			valid = true
		}
		switch {
		case m.page == "proxies" && listTarget(m.focus):
			valid = m.proxyListFocusValid()
		case m.page == "rules":
			valid = valid || m.rulesFocusValid()
		default:
			for _, target := range append(m.contentTargets(), m.fixedContentTargets()...) {
				if target.ID == m.focus {
					valid = true
					break
				}
			}
		}
		if !valid {
			if m.page == "overview" && (m.focus == overviewRouteGroupTarget || m.focus == overviewReapplyMode) {
				m.focus = "overview.card.dashboard.control.routingMode"
				m.revealContentFocus()
				return
			}
			m.enterContent()
			return
		}
	}
	if state.focus != m.focus || (state.profile == "" && state.group == "") {
		return
	}
	restored := m.restoredContentFocus(state)
	if restored != "" {
		m.focus = restored
		return
	}
	// The focused object was removed; prefer the nearest surviving list item.
	list := []layout.Region{}
	for _, target := range m.contentTargets() {
		if listTarget(target.ID) {
			list = append(list, target)
		}
	}
	index := 0
	if state.profile != "" {
		index, _ = strconv.Atoi(strings.TrimPrefix(state.focus, "profile."))
	}
	if state.group != "" {
		fmt.Sscanf(state.focus, "group.%d", &index)
	}
	m.focus = "content"
	if len(list) > 0 {
		m.focus = list[min(max(0, index), len(list)-1)].ID
	}
}

func (m *Model) navigate(page string) {
	m.browsePage(page)
	m.enterContent()
}

func (m *Model) cycleFocus(delta int) {
	if m.providers.open {
		m.cycleProvidersFocus(delta)
		return
	}
	targets := m.focusTargets()
	if len(targets) == 0 {
		return
	}
	current := -1
	for i, r := range targets {
		if r.ID == m.focus {
			current = i
			break
		}
	}
	current = (current + delta + len(targets)) % len(targets)
	previous := m.focus
	m.focus = targets[current].ID
	if !m.inlineInputActive() {
		m.blurInlineInput()
	}
	if strings.HasPrefix(m.focus, "nav.") {
		m.sidebar.reveal = true
	}
	if strings.HasPrefix(m.focus, "notification.") && !strings.HasPrefix(previous, "notification.") {
		m.notification.restoreFocus = previous
	}
	if m.page == "profiles" {
		m.focusProfileControl(m.focus)
	}
	if m.focus == "profiles.url" {
		m.profilesUI.editing = true
		m.profilesUI.url.Focus()
	} else {
		m.profilesUI.editing = false
		m.profilesUI.url.Blur()
	}
	if strings.HasPrefix(m.focus, "connection.") {
		m.connections.selected = strings.TrimPrefix(m.focus, "connection.")
		m.reconcileConnections()
	}
	if strings.HasPrefix(m.focus, "provider.row.") {
		m.providersActivate(m.focus)
	}
	if m.focus != "menu" && !strings.HasPrefix(m.focus, "nav.") {
		for _, target := range m.contentTargets() {
			if target.ID == m.focus {
				m.revealBodyTarget(target)
				break
			}
		}
	}
	if strings.HasPrefix(m.focus, "rule.") {
		list := m.rulesList()
		if index, found := list.positions[m.focus]; found {
			m.focusRule(list, index)
		}
	}
}

func (m *Model) blurPageEditors() {
	m.profilesUI.editing = false
	m.profilesUI.url.Blur()
	m.connections.editing = false
	m.connections.search.Blur()
	m.proxies.editing = false
	m.proxies.search.Blur()
	m.rules.editing = false
	m.rules.search.Blur()
	m.logs.editing = false
	m.logs.search.Blur()
}
