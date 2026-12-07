package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	overview "github.com/nelvko/lazyclash/internal/tui/pages/overview"
)

func (m *Model) activateWebsite(id string) tea.Cmd {
	if m.overview.WebsiteIndex(id) >= 0 && !m.overviewFrame().WebsiteProxyAvailable() {
		m.focus = id
		m.websiteMenuKey("m")
		return nil
	}
	return m.testWebsites(id)
}

func (m *Model) openWebsiteMenuAt(x, y int) {
	if m.notification.covers(x, y) {
		return
	}
	for _, target := range m.targets {
		if strings.HasPrefix(target.ID, overview.WebsiteDragPrefix) &&
			layout.Overlap(target, layout.Region{X: x, Y: y, W: 1, H: 1}) {
			m.openWebsiteMenu(target)
			return
		}
	}
}

func (m *Model) websiteMenuKey(key string) bool {
	if key != "m" && key != "menu" && key != "shift+f10" || !m.websiteInteractionsAvailable() {
		return false
	}
	i := m.overview.WebsiteIndex(m.focus)
	if i < 0 {
		return false
	}
	for _, target := range m.targets {
		if target.ID == overview.WebsiteDragID(m.overview.Sites()[i]) || target.ID == overview.WebsiteActionID(m.overview.Sites()[i]) {
			m.openWebsiteMenu(target)
			return true
		}
	}
	return false
}

func (m *Model) openWebsiteMenu(anchor layout.Region) {
	i := m.overview.WebsiteIndex(anchor.ID)
	if i < 0 || m.menu.IsOpen() || !m.websiteInteractionsAvailable() {
		return
	}
	m.websiteMenu = m.overview.Sites()[i]
	m.focus, m.hover = overview.WebsiteActionID(m.websiteMenu), ""
	options := components.Dropdown{ShowCursor: true, Items: []components.MenuItem{
		{ID: "edit", Label: m.tr("dashboard.website.edit")},
		{ID: "remove", Label: m.tr("dashboard.website.remove"), Danger: true},
	}}
	options.Show(&m.menu, anchor)
}

func (m *Model) dismissWebsiteMenu() {
	m.menu.Dismiss()
	m.websiteMenu, m.hover = preferences.Website{}, ""
}

func (m *Model) websiteMenuResult(result components.MenuResult) tea.Cmd {
	if !result.Closed {
		return nil
	}
	site := m.websiteMenu
	m.dismissWebsiteMenu()
	if !slices.Contains(m.overview.Sites(), site) || !m.websiteInteractionsAvailable() {
		return nil
	}
	switch result.Action {
	case "edit":
		return m.beginWebsiteEdit(site)
	case "remove":
		return m.removeWebsite(site)
	}
	return nil
}

func (m *Model) focusWebsiteAt(index int) {
	if len(m.overview.Sites()) == 0 || index < 0 {
		m.focus = "website.add"
		if m.form == "website-list" {
			m.focus = "website.back"
		}
	} else {
		index = min(index, len(m.overview.Sites())-1)
		if m.form == "" && index >= overview.WebsiteCapacity(m.websiteCardInnerWidth()) {
			m.openWebsiteList()
		}
		m.focus = overview.WebsiteActionID(m.overview.Sites()[index])
	}
	if m.form == "website-list" {
		m.websiteList.reveal = true
	} else {
		m.revealContentFocus()
	}
}

type websiteChangeMsg struct {
	id    uint64
	site  preferences.Website
	sites []preferences.Website
	err   error
}

func (m *Model) removeWebsite(site preferences.Website) tea.Cmd {
	ctx := m.newJob("website-remove")
	backend, request := m.backend, m.id
	return func() tea.Msg {
		sites, err := backend.RemoveWebsite(ctx, site)
		return websiteChangeMsg{id: request, site: site, sites: sites, err: err}
	}
}

func (m *Model) relocateWebsite(site, neighbor preferences.Website, after bool) tea.Cmd {
	if site == neighbor || !m.websiteInteractionsAvailable() {
		return nil
	}
	backend := m.backend
	ctx := m.newJob("website-move")
	request := m.id
	return func() tea.Msg {
		sites, err := backend.RelocateWebsite(ctx, site, neighbor, after)
		return websiteChangeMsg{id: request, site: site, sites: sites, err: err}
	}
}

func (m *Model) acceptWebsiteChange(msg websiteChangeMsg) tea.Cmd {
	job := m.job
	if m.id != msg.id || (job != "website-move" && job != "website-remove") {
		return nil
	}
	m.abortLookup()
	if msg.sites != nil {
		index := slices.IndexFunc(msg.sites, func(s preferences.Website) bool { return s.URL == msg.site.URL })
		if job == "website-remove" && index < 0 {
			index = slices.Index(m.overview.Sites(), msg.site)
		}
		m.overview.SetSites(msg.sites)
		if m.websiteInteractionsAvailable() {
			m.focusWebsiteAt(index)
		}
	}
	if msg.err != nil {
		m.prepareNotification(job, m.tr("dashboard.website.title"))
		m.message, m.notification.warning = m.localizeError(msg.err), true
	}
	if m.quitting && !m.keyHints.pending {
		return tea.Quit
	}
	return nil
}
