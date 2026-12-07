package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/components"
)

type overviewWebsiteDragState struct {
	source, neighbor preferences.Website
	after            bool
	direction        string
}

func (d overviewWebsiteDragState) active() bool { return d.source.URL != "" }

func (m *Model) cancelOverviewWebsiteDrag() { m.overview.websiteDrag = overviewWebsiteDragState{} }

func (m *Model) overviewWebsiteDragMouse(event tea.MouseMsg) (bool, tea.Cmd) {
	d := &m.overview.websiteDrag
	p := event.Mouse()
	if _, wheel := event.(tea.MouseWheelMsg); wheel && m.form == "website-list" {
		return false, nil
	}
	_, press := event.(tea.MouseClickMsg)
	if press || p.Button != tea.MouseLeft {
		// A new press or a free-moving pointer recovers a lost release.
		m.cancelOverviewWebsiteDrag()
	}
	if p.Button != tea.MouseLeft || !press && !d.active() {
		return false, nil
	}
	if !m.websiteInteractionsAvailable() || m.menu.IsOpen() {
		m.cancelOverviewWebsiteDrag()
		return false, nil
	}
	hit := m.dragHit(p.X, p.Y)
	_, release := event.(tea.MouseReleaseMsg)
	if press {
		if strings.HasPrefix(hit.ID, overviewWebsiteDropPrefix) {
			// Ignore a fresh press on the previous gesture's transient arrow.
			return true, nil
		}
		if !strings.HasPrefix(hit.ID, overviewWebsiteDragPrefix) {
			return false, nil
		}
		i := m.overviewWebsiteIndex(hit.ID)
		if i < 0 {
			return false, nil
		}
		site := m.overview.websites[i]
		m.tooltip.dismiss()
		m.hover, m.focus = "", websiteActionID(site)
		if len(m.overview.websites) > 1 {
			d.source, d.neighbor = site, site
		}
		return true, nil
	}
	if release {
		defer m.cancelOverviewWebsiteDrag()
	}
	if release {
		m.hover = hit.ID
	}
	d.direction = ""
	to := m.overviewWebsiteIndex(hit.ID)
	d.neighbor, d.after = preferences.Website{}, false
	if to < 0 {
		return true, nil
	}
	d.neighbor = m.overview.websites[to]
	from := slices.Index(m.overview.websites, d.source)
	if from < 0 {
		m.cancelOverviewWebsiteDrag()
		return true, nil
	}
	d.after = to > from
	d.direction = m.websiteDragDirection(from, to)
	if release && to != from {
		// Saving changes which site will be under the pointer.
		m.hover = ""
		return true, m.relocateWebsite(d.source, d.neighbor, d.after)
	}
	return true, nil
}

func (m *Model) websiteDragDirection(from, to int) string {
	width := m.websiteCardInnerWidth()
	if m.form == "website-list" {
		width = m.websiteListInnerWidth()
	}
	return components.GridDragDirection(from, to, websiteColumns(width))
}

func (m *Model) overviewWebsiteIndex(id string) int {
	for _, prefix := range []string{overviewWebsiteDragPrefix, overviewWebsiteDropPrefix, "website.site."} {
		if url, ok := strings.CutPrefix(id, prefix); ok {
			return slices.IndexFunc(m.overview.websites, func(site preferences.Website) bool { return site.URL == url })
		}
	}
	return -1
}
