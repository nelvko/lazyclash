package tui

import (
	"sort"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func listTarget(id string) bool {
	if strings.HasPrefix(id, "profile.") {
		_, err := strconv.Atoi(strings.TrimPrefix(id, "profile."))
		return err == nil
	}
	for _, prefix := range []string{"provider.row.", "connection.", "rule.", "group.", "node."} {
		if strings.HasPrefix(id, prefix) {
			return true
		}
	}
	return false
}

// Navigation and the active list each form one Tab stop; arrows move inside
// those groups. All other controls retain their visual reading order.
func (m *Model) focusTargets() []layout.Region {
	if m.providers.open {
		return m.providers.controls
	}
	if m.sidebarOpen {
		return []layout.Region{{ID: "nav." + m.page}}
	}
	var controls, list []layout.Region
	g := dashboardGeometry(m.dashboardOptions())
	if g.sidebar {
		controls = append(controls, layout.Region{ID: "nav." + m.page})
	} else {
		controls = append(controls, layout.Region{ID: "menu"})
	}
	for _, target := range m.targets {
		if !target.TooltipOnly() && target.ID != "menu" && target.ID != "logo" && !strings.HasPrefix(target.ID, "nav.") && (target.Y < g.y || strings.HasPrefix(target.ID, "notification.")) {
			controls = append(controls, target)
		}
	}
	body := m.contentTargets()
	var groupedCards []layout.Region
	var settingsStrip layout.Region
	for _, target := range body {
		target.X += g.x
		target.Y += g.y
		if strings.HasPrefix(target.ID, "settings.tab.") {
			settingsStrip = target
		}
		switch target.ID {
		case "overview.card.dashboard.control.core", "overview.card.dashboard.overview.network":
			groupedCards = append(groupedCards, target)
		}
		if listTarget(target.ID) || strings.HasPrefix(target.ID, "proxies.delay.") || strings.HasPrefix(target.ID, "overview.card.") || target.ID == "logs.list" {
			list = append(list, target)
		} else {
			controls = append(controls, target)
		}
	}
	// The install form, empty profile library and proxy search already have
	// actionable controls. Skip the synthetic list stop when no rows remain.
	controlsOnly := m.page == "overview" && m.inlineInstallVisible() && m.inlineInstallState().step != stepInstalling ||
		m.page == "profiles" && m.snapshotReady ||
		m.page == "proxies" && m.proxySearchVisible()
	if len(list) == 0 && !controlsOnly || m.focus == "content" {
		list = append([]layout.Region{{ID: "content", X: g.x, Y: g.y, W: g.width, H: 1}}, list...)
	}
	if len(list) > 0 {
		chosen := list[0]
		for _, target := range list {
			if target.ID == m.focus {
				chosen = target
				break
			}
		}
		controls = append(controls, chosen)
	} else if len(body) == 0 {
		controls = append(controls, layout.Region{ID: "content", X: g.x, Y: g.y, W: g.width, H: 1})
	}
	tabPosition := func(r layout.Region) (int, int) {
		// Keep this tab and the controls in its pane together in reading order,
		// even when the neighboring column has controls at the same height.
		if settingsStrip.W > 0 && (r.ID == "runtime-settings" || strings.HasPrefix(r.ID, "settings.") && r.ID != "settings.language" && r.ID != "settings.startPage" && r.ID != "settings.theme") {
			return settingsStrip.Y, settingsStrip.X
		}
		// Visit each core or network card's controls in renderer order, before
		// moving to the neighboring column.
		if !strings.HasPrefix(r.ID, "notification.") {
			for _, card := range groupedCards {
				if r.ID != card.ID && layout.Overlap(r, card) {
					return card.Y + 1, card.X
				}
			}
		}
		// Read framed searches at their text row, alongside scope controls,
		// rather than placing the frame's top before controls to its left.
		if r.H == 3 && searchClearID(r.ID) != "" {
			r.Y++
		}
		return r.Y, r.X
	}
	sort.SliceStable(controls[1:], func(i, j int) bool {
		ay, ax := tabPosition(controls[i+1])
		by, bx := tabPosition(controls[j+1])
		if ay == by {
			return ax < bx
		}
		return ay < by
	})
	return controls
}

func (m *Model) navigationKey(k tea.KeyPressMsg) bool {
	if m.focus == "menu" {
		switch k.String() {
		case "up", "k", "down", "j":
			m.sidebarOpen = true
			m.focus = "nav." + m.page
			m.sidebar.reveal = true
			return true
		}
	}
	if !strings.HasPrefix(m.focus, "nav.") {
		return false
	}
	if k.String() == "right" || k.String() == "l" {
		m.enterContent()
		return true
	}
	pages := navPages()
	index := 0
	for i, page := range pages {
		if page == m.page {
			index = i
			break
		}
	}
	switch k.String() {
	case "up", "k":
		index = max(0, index-1)
	case "down", "j":
		index = min(len(pages)-1, index+1)
	case "home":
		index = 0
	case "end":
		index = len(pages) - 1
	default:
		return false
	}
	m.browsePage(pages[index])
	return true
}

func (m *Model) bodyListKey(k tea.KeyPressMsg) bool {
	if m.page != "proxies" || strings.HasPrefix(m.focus, "nav.") {
		return false
	}
	switch k.String() {
	case "up", "k", "down", "j":
		return m.proxyListKey(k)
	default:
		return false
	}
}

func (m *Model) revealBodyTarget(hit layout.Region) {
	g := dashboardGeometry(m.dashboardOptions())
	height := max(1, g.height)
	inset := 0
	if m.page == "proxies" && !m.proxiesNarrow() && m.scroll > 0 {
		if strings.HasPrefix(proxyCardFocus(hit.ID), "node.") {
			// Leave room for the group heading when moving up through its grid.
			inset = min(1+2*m.proxyHeaderPadding(), max(0, height-hit.H))
		} else if hit.Y < m.scroll {
			layout := m.layoutProxiesBody(g.width)
			start := min(m.scroll, max(0, layout.total-height))
			for _, action := range layout.pinnedHeader(start, height).Targets {
				if action.ID == hit.ID && action.H == hit.H {
					return
				}
			}
		}
	}
	if hit.Y-inset < m.scroll {
		m.scroll = max(0, hit.Y-inset)
	}
	if hit.Y+hit.H > m.scroll+height {
		m.scroll = max(0, hit.Y+hit.H-height)
	}
}

func (m *Model) contextHelp() string {
	if m.form == "website-list" && !m.menu.IsOpen() {
		if m.overview.websiteDrag.active() || m.overviewWebsiteIndex(m.hover) >= 0 || m.hover == "" && m.overviewWebsiteIndex(m.focus) >= 0 {
			return m.overviewWebsiteHelp()
		}
		return m.tr("dashboard.website.listKeys")
	}
	if m.form == "website-editor" {
		if m.busy {
			if m.opCtx.Err() != nil {
				return m.tr("model.canceling")
			}
			return m.tr("websiteEditor.cancelSave")
		}
		return m.tr("websiteEditor.keys")
	}
	if m.settings.number.id != "" {
		if m.settings.number.invalid {
			return m.tr("settings.numberInvalid")
		}
		return m.tr("settings.saveKeys")
	}
	if m.notification.panel.open {
		return m.tr("notification.hints.detail")
	}
	if m.profileFieldsForm() {
		if m.importingProfile() {
			return m.tr("profiles.import_cancel_keys")
		}
		if strings.HasPrefix(m.focus, "notification.") {
			return m.notificationContextHelp()
		}
		if m.busy || m.quitting {
			return m.tr("navigation.hints.busy")
		}
		hint := m.tr("profiles.create_footer")
		if m.profilesUI.fields.field == profileCreateSource {
			if _, ok := m.paths.selectedPath(); ok {
				hint = m.tr("profiles.create_path_keys")
			} else if m.form == "profile-create" && strings.TrimSpace(m.profilesUI.fields.source.Value()) != "" {
				hint = m.tr("profiles.create_source_keys")
			}
		} else {
			for _, action := range m.profileFormActions() {
				if m.profilesUI.fields.field == action.field {
					hint = m.tr("navigation.hints.form", m.tr(action.label))
					break
				}
			}
		}
		if m.profilesUI.fields.scrollable {
			hint += " · " + m.tr("profiles.form_scroll")
		}
		return hint
	}
	if m.providers.open {
		return m.providersContextHelp()
	}
	if m.menu.IsOpen() {
		if m.profilesUI.menuProfile != "" && m.menu.SelectedIndex() >= 0 && m.menu.SelectedItem().ID == "edit-config" && m.profileInfo(m.profilesUI.menuProfile).Kind == "remote" {
			return m.tr("profile_editor.replaced")
		}
		if m.menu.SelectedIndex() < 0 {
			return m.tr("navigation.hints.menuClose")
		}
		return m.tr("navigation.actionMenu")
	}
	switch m.form {
	case "editor-preference", "source":
		return m.singleInputHelp()
	case "runtime-config":
		if m.profilesUI.runtimeConfig.input.Focused() {
			return m.tr("profiles.runtime_search_keys")
		}
		return m.tr("profiles.runtime_keys")
	case "profile-delete":
		return m.profileDeleteContextHelp()
	case "profile-document":
		if m.busy {
			if m.job == "profile.document.edit" {
				return m.tr("navigation.hints.quit")
			}
			return m.tr("websiteEditor.cancelSave")
		}
		close := m.profileEditorAction(editorRecoveryClose)
		action := m.profileEditorAction(m.profilesUI.editor.action)
		return m.tr("navigation.hints.recovery", m.tr(action.labelKey), m.tr(close.labelKey))
	case "tun-confirm":
		label := "wizard.cancel"
		if m.overview.tunFocus == "tun.confirm" {
			label = "tun.enable"
		}
		return m.tr("navigation.hints.form", m.tr(label))
	}
	if m.wizard.open || m.wizard.networkOpen {
		switch {
		case m.job == "save-network":
			return m.tr("navigation.hints.quit")
		case m.wizard.networkOpen:
			return m.tr("wizard.network.help")
		case m.busy:
			return m.tr("wizard.busy_help")
		default:
			return m.tr("wizard.help")
		}
	}
	if m.ports.open {
		return m.portsContextHelp()
	}
	if m.page == "connections" && (m.connections.detail != nil || m.connections.confirming) {
		return m.connectionsContextHelp()
	}
	if m.inlineInstallFocused() {
		return m.inlineInstallHint()
	}
	// Editors own Enter, Escape and printable shortcut keys before page actions.
	switch {
	case m.page == "profiles" && m.focus == "profiles.url" && !m.busy && !m.quitting && !m.sidebarOpen:
		return m.profilesContextHelp()
	case m.page == "connections" && m.connections.editing:
		return m.connectionsContextHelp()
	case m.page == "proxies" && m.proxies.editing:
		return m.proxiesContextHelp()
	case m.page == "rules" && m.rules.editing:
		return m.rulesContextHelp()
	case m.page == "logs" && m.logs.Editing():
		return m.logs.Help(m.locale, m.focus, m.coreListIdle(), m.logStreamAvailable())
	}
	if m.sidebarOpen {
		return m.tr("navigation.drawer")
	}
	if strings.HasPrefix(m.focus, "notification.") {
		return m.notificationContextHelp()
	}
	if hint := m.profileDragHelp(); hint != "" {
		return hint
	}
	if strings.HasPrefix(m.focus, "nav.") || m.focus == "menu" {
		hint := m.tr("navigation.sidebar")
		if m.focus == "menu" {
			hint = m.tr("navigation.menu")
		}
		if m.page == "proxies" && m.canFocusProxySearch() {
			hint += " · " + m.tr("navigation.proxies.searchKey")
		}
		return hint
	}
	if m.importingProfile() && m.page == "profiles" {
		return m.tr("profiles.import_cancel_keys")
	}
	if m.busy {
		return m.tr("navigation.hints.busy")
	}
	if m.focus == "core.start" || m.focus == "core.install" || m.focus == "snapshot.retry" {
		return m.tr("navigation.default")
	}
	if m.page == "proxies" || m.page == "rules" {
		if header := m.pageHeader(); header.owns(m.focus) {
			if !header.enabled(m.focus) {
				return m.tr("navigation.hints.browse")
			}
			switch m.focus {
			case "mode.rule", "mode.global", "mode.direct":
				return m.tr("providers.mode_hint")
			case "rules.providers", "proxies.providers":
				return m.tr("providers.open_hint")
			}
		}
	}
	switch m.page {
	case "connections":
		return m.connectionsContextHelp()
	case "rules":
		return m.rulesContextHelp()
	case "logs":
		return m.logs.Help(m.locale, m.focus, m.coreListIdle(), m.logStreamAvailable())
	case "profiles":
		return m.profilesContextHelp()
	case "proxies":
		return m.proxiesContextHelp()
	case "overview":
		return m.overviewContextHelp()
	case "settings":
		return m.settingsContextHelp()
	default:
		return m.tr("navigation.default")
	}
}

func (m *Model) rulesContextHelp() string {
	if m.rules.editing {
		return m.tr("navigation.rules.searching")
	}
	if m.focus == "rules.empty.clear" {
		return m.tr("empty.rules.clear_hint")
	}
	list := m.rulesList()
	base := m.tr("navigation.rules")
	if len(list.rows) == 0 {
		base = m.tr("navigation.rules.empty")
		if m.focus == "rules.retry" {
			return "Enter " + m.tr("rules.retry_label") + " · " + base
		}
	}
	index, found := list.positions[m.focus]
	if !found {
		return base
	}
	rule := list.rows[index]
	if _, linked := m.ruleProxyGroup(rule.Proxy); linked {
		base = m.tr("navigation.rules.open_proxy") + " · " + base
	}
	if m.rules.expanded == ruleIdentity(rule) {
		return m.tr("navigation.rules.collapse") + " · " + base
	}
	if m.ruleCanExpand(rule) {
		return m.tr("navigation.rules.expand") + " · " + base
	}
	return base
}
