package tui

import (
	"sort"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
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
	if m.providersOpen {
		return m.providers.Controls()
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
	var settingsStrip, appStrip layout.Region
	for _, target := range body {
		target.X += g.x
		target.Y += g.y
		if strings.HasPrefix(target.ID, "settings.tab.") {
			settingsStrip = target
		} else if settingspage.IsTabID(target.ID) {
			appStrip = target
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
		m.page == "proxies" && m.proxyFrame().SearchVisible()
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
		if settingspage.AppCardTarget(r.ID) && appStrip.W > 0 {
			return appStrip.Y, appStrip.X
		}
		if settingsStrip.W > 0 && (r.ID == "runtime-settings" || strings.HasPrefix(r.ID, "settings.") && !settingspage.AppCardTarget(r.ID)) {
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
		frame := m.proxyFrame()
		handled := frame.ListKey(k)
		m.applyProxyFrame(frame)
		return handled
	default:
		return false
	}
}

func (m *Model) revealBodyTarget(hit layout.Region) {
	if m.page == "proxies" {
		frame := m.proxyFrame()
		frame.Reveal(hit)
		m.scroll = frame.Scroll
		return
	}
	g := dashboardGeometry(m.dashboardOptions())
	m.scroll = layout.RevealScroll(m.scroll, max(1, g.height), 0, hit)
}

func (m *Model) contextHelp() string {
	if m.form == "website-list" && !m.menu.IsOpen() {
		if m.overview.Dragging() || m.overview.WebsiteIndex(m.hover) >= 0 || m.hover == "" && m.overview.WebsiteIndex(m.focus) >= 0 {
			return m.overviewFrame().WebsiteHelp()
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
	if m.settings.Number.ID != "" {
		if m.settings.Number.Invalid {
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
		if m.profileDialogs.fields.field == profileCreateSource {
			if _, ok := m.paths.selectedPath(); ok {
				hint = m.tr("profiles.create_path_keys")
			} else if m.form == "profile-create" && strings.TrimSpace(m.profileDialogs.fields.source.Value()) != "" {
				hint = m.tr("profiles.create_source_keys")
			}
		} else {
			for _, action := range m.profileFormActions() {
				if m.profileDialogs.fields.field == action.field {
					hint = m.tr("navigation.hints.form", m.tr(action.label))
					break
				}
			}
		}
		if m.profileDialogs.fields.scrollable {
			hint += " · " + m.tr("profiles.form_scroll")
		}
		return hint
	}
	if m.providersOpen {
		return m.providerFrame().ContextHelp()
	}
	if m.menu.IsOpen() {
		if m.profileDialogs.menuProfile != "" && m.menu.SelectedIndex() >= 0 && profileview.Info(&m.snapshot, m.profileDialogs.menuProfile).Kind == "remote" {
			switch m.menu.SelectedItem().ID {
			case "edit-config", "edit-config-external":
				return m.tr("profile_editor.replaced")
			}
		}
		if m.menu.SelectedIndex() < 0 {
			return m.tr("navigation.hints.menuClose")
		}
		return m.tr("navigation.actionMenu")
	}
	switch m.form {
	case clientUpdateForm:
		return m.tr("client_update.keys")
	case "editor-preference", "source", clientPreferenceForm:
		return m.singleInputHelp()
	case customizationForm:
		return m.customizationHelp()
	case "runtime-config":
		if m.profileDialogs.runtimeConfig.input.Focused() {
			return m.tr("profiles.runtime_search_keys")
		}
		if m.profileDialogs.runtimeConfig.diff != nil {
			return m.tr("customization.workspace.expanded_diff_keys")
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
		if inline := m.profileDialogs.editor.inline; inline != nil {
			if inline.discardPrompt() {
				return m.tr("customization.keys")
			}
			if inline.area != nil {
				return m.tr("customization.editor.yaml_keys")
			}
			return m.tr("navigation.hints.dialogBack")
		}
		close := m.profileEditorAction(editorRecoveryClose)
		action := m.profileEditorAction(m.profileDialogs.editor.action)
		return m.tr("navigation.hints.recovery", m.tr(action.labelKey), m.tr(close.labelKey))
	case "tun-confirm":
		label := "wizard.cancel"
		if m.tunFocus == "tun.confirm" {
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
			return m.tr("wizard.help") + " · " + m.tr("navigation.hints.quit")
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
	case m.page == "proxies" && m.proxies.Editing:
		return m.proxyFrame().Help()
	case m.page == "rules" && m.rules.Editing:
		return m.rulesView().Help()
	case m.page == "logs" && m.logs.Editing():
		return m.logs.Help(m.locale, m.focus, m.coreListIdle(), m.logStreamAvailable())
	}
	if m.sidebarOpen {
		return m.tr("navigation.drawer")
	}
	if strings.HasPrefix(m.focus, "notification.") {
		return m.notificationContextHelp()
	}
	if hint := m.profileView().DragHelp(); hint != "" {
		return hint
	}
	if strings.HasPrefix(m.focus, "nav.") || m.focus == "menu" {
		hint := m.tr("navigation.sidebar")
		if m.focus == "menu" {
			hint = m.tr("navigation.menu")
		}
		if m.page == "proxies" && m.proxyFrame().CanFocusSearch() {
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
		return m.rulesView().Help()
	case "logs":
		return m.logs.Help(m.locale, m.focus, m.coreListIdle(), m.logStreamAvailable())
	case "profiles":
		return m.profilesContextHelp()
	case "proxies":
		return m.proxyFrame().Help()
	case "overview":
		return m.overviewContextHelp()
	case "settings":
		return m.settingsContextHelp()
	default:
		return m.tr("navigation.default")
	}
}
