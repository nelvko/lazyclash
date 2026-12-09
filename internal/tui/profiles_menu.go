package tui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	profilepage "github.com/nelvko/lazyclash/internal/tui/pages/profiles"
)

func (m *Model) profileMenuAvailable() bool {
	return m.page == "profiles" && m.snapshotReady && !m.busy && !m.quitting &&
		!m.sidebarOpen && !m.ports.open && !m.wizard.open && !m.wizard.networkOpen && m.form == ""
}

func (m *Model) profileMenuItems(id string) []components.MenuItem {
	info := profileview.Info(&m.snapshot, id)
	var items []components.MenuItem
	current := id == m.snapshot.Applied
	if !current {
		apply := components.MenuItem{ID: "apply", Label: m.tr("profile_menu.use")}
		if !m.snapshot.Installed {
			apply.DisabledReason = m.tr("profile_menu.install_first")
		}
		items = append(items, apply)
	}
	if !info.Validated && !m.profilesNeedCore() {
		items = append(items, components.MenuItem{ID: "validate", Label: m.tr("profiles.retry_validation")})
	}
	items = append(items,
		components.MenuItem{ID: "edit-config", Label: m.tr("profile_menu.edit_config")},
		components.MenuItem{ID: "edit-config-external", Label: m.tr("profile_menu.edit_config_external")},
		components.MenuItem{ID: "edit-rules", Label: m.tr("profile_menu.edit_rules")},
		components.MenuItem{ID: "edit-proxies", Label: m.tr("profile_menu.edit_nodes")},
		components.MenuItem{ID: "edit-groups", Label: m.tr("profile_menu.edit_groups")},
		components.MenuItem{ID: "customize", Label: m.tr("customization.menu")},
	)
	refresh := components.MenuItem{ID: "refresh", Label: m.tr("profile_menu.update")}
	if m.profilesNeedCore() {
		refresh.DisabledReason = m.tr("profiles.install_required")
	}
	items = append(items, refresh)
	return append(items,
		components.MenuItem{ID: "settings", Label: m.tr("profile_menu.settings")},
		components.MenuItem{ID: "delete", Label: m.tr("profile_menu.delete"), Danger: true},
	)
}

func (m *Model) openProfileMenu(index, x, y int) {
	if !m.profileMenuAvailable() || index < 0 || index >= len(profileview.IDs(m.snapshot.Profiles)) {
		return
	}
	id := profileview.IDs(m.snapshot.Profiles)[index]
	m.profilesUI.Blur()
	m.profileDialogs.menuProfile = id
	m.focus, m.hover = fmt.Sprintf("profile.%d", index), ""
	m.menu.Show(m.profileMenuItems(id), x, y)
}

func (m *Model) openProfileMenuAt(x, y int) {
	if !m.profileMenuAvailable() || m.notification.covers(x, y) {
		return
	}
	for _, hit := range m.profileMenuCardRegions() {
		if x < hit.X || x >= hit.X+hit.W || y < hit.Y || y >= hit.Y+hit.H {
			continue
		}
		if index, ok := profilepage.ActionIndex(hit.ID, "profile.", len(profileview.IDs(m.snapshot.Profiles))); ok {
			m.openProfileMenu(index, x, y)
		}
		return
	}
}

// Use visible card geometry so a toast covering one corner does not disable
// the rest of the card. The toast's own cells remain excluded above.
func (m *Model) profileMenuCardRegions() []layout.Region {
	g := dashboardGeometry(m.dashboardOptions())
	var regions []layout.Region
	for _, hit := range m.profileView().Grid(dashboardBodyWidth(m.dashboardOptions())).Cards() {
		hit.X += g.x
		hit.Y += g.y - m.scroll
		if visible, ok := layout.Clip(hit, g.x, g.y, g.width, g.height); ok {
			regions = append(regions, visible)
		}
	}
	return regions
}

func (m *Model) openProfileMenuForCard(index int) {
	if !m.profileMenuAvailable() || index < 0 || index >= len(profileview.IDs(m.snapshot.Profiles)) {
		return
	}
	cardID := fmt.Sprintf("profile.%d", index)
	m.focusProfileControl(cardID)
	m.layout()
	for _, hit := range m.profileMenuCardRegions() {
		if hit.ID == cardID {
			m.openProfileMenu(index, hit.X+hit.W-1, hit.Y+1)
			return
		}
	}
}

func (m *Model) profileMenuKey(k tea.KeyPressMsg) bool {
	if !m.profileMenuAvailable() || m.profilesUI.Editing {
		return false
	}
	switch k.String() {
	case "m", "shift+f10", "menu":
		for _, prefix := range []string{"profile.", "profiles.menu.", "profiles.refresh.", "profiles.validate."} {
			if index, ok := profilepage.ActionIndex(m.focus, prefix, len(profileview.IDs(m.snapshot.Profiles))); ok {
				m.openProfileMenuForCard(index)
				return true
			}
		}
	}
	return false
}

func (m *Model) dismissProfileMenu() {
	id := m.profileDialogs.menuProfile
	m.menu.Dismiss()
	m.profileDialogs.menuProfile, m.hover = "", ""
	if id == "" || m.page != "profiles" {
		return
	}
	for index, profile := range profileview.IDs(m.snapshot.Profiles) {
		if profile == id {
			m.focusProfileControl(fmt.Sprintf("profile.%d", index))
			return
		}
	}
	m.enterContent()
}

func (m *Model) reconcileProfileMenu() {
	if !m.menu.IsOpen() {
		return
	}
	if !m.profileMenuAvailable() {
		m.dismissProfileMenu()
		return
	}
	for index, id := range profileview.IDs(m.snapshot.Profiles) {
		if id != m.profileDialogs.menuProfile {
			continue
		}
		m.focus = fmt.Sprintf("profile.%d", index)
		// Keep actions current without changing the identity under an open menu.
		m.menu.SetItems(m.profileMenuItems(id))
		return
	}
	m.dismissProfileMenu()
}

func (m *Model) profileMenuResult(result components.MenuResult) tea.Cmd {
	if !result.Closed {
		return nil
	}
	id := m.profileDialogs.menuProfile
	m.dismissProfileMenu()
	if result.Action == "" || !m.profileMenuAvailable() {
		return nil
	}
	for _, item := range m.profileMenuItems(id) {
		if item.ID != result.Action || item.DisabledReason != "" {
			continue
		}
		for index, profile := range profileview.IDs(m.snapshot.Profiles) {
			if profile != id {
				continue
			}
			switch result.Action {
			case "edit-config":
				return m.openInlineProfileEditor(id)
			case "edit-config-external":
				return m.openProfileEditor(id, app.ProfileConfiguration)
			case "customize":
				return m.openProfileCustomization(id, "profile-card")
			case "edit-rules", "edit-proxies", "edit-groups":
				return m.openProfileCustomizationPage(id, "profile-card", result.Action[len("edit-"):])
			}
			prefix := map[string]string{
				"validate": "profiles.validate.", "apply": "profiles.apply.", "refresh": "profiles.update.",
				"settings": "profile.", "delete": "profiles.delete.",
			}[result.Action]
			_, cmd := m.profileAction(fmt.Sprintf("%s%d", prefix, index))
			return cmd
		}
	}
	return nil
}
