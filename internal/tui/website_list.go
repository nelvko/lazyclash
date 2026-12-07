package tui

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	overview "github.com/nelvko/lazyclash/internal/tui/pages/overview"
	profilepage "github.com/nelvko/lazyclash/internal/tui/pages/profiles"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type websiteListState struct {
	viewport   viewport.Model
	gridBounds layout.Region
	reveal     bool
}

func (m *Model) websiteInteractionsAvailable() bool {
	if m.form == "website-list" {
		return m.page == "overview" && !m.busy && !m.quitting
	}
	return m.pageSelectionMenuAvailable("overview")
}

func (m *Model) openWebsiteList() {
	if !m.pageSelectionMenuAvailable("overview") || len(m.overview.Sites()) <= overview.WebsiteCapacity(m.websiteCardInnerWidth()) {
		return
	}
	m.websiteList = &websiteListState{viewport: viewport.New()}
	m.form, m.focus, m.hover = "website-list", "website.back", ""
	m.tooltip.dismiss()
}

func (m *Model) normalizeWebsiteCardFocus() {
	capacity := overview.WebsiteCapacity(m.websiteCardInnerWidth())
	if m.overview.WebsiteIndex(m.focus) >= capacity {
		m.focus = "website.viewAll"
	} else if m.focus == "website.viewAll" && len(m.overview.Sites()) <= capacity {
		m.focus = "website.add"
	}
}

func (m *Model) websiteListAction(id string) tea.Cmd {
	if m.busy || m.quitting {
		return nil
	}
	if id == "website.back" {
		m.websiteList = nil
		m.form, m.focus, m.hover = "", "website.viewAll", ""
		m.normalizeWebsiteCardFocus()
		m.revealContentFocus()
		return nil
	}
	m.focus = id
	return m.activateWebsite(id)
}

func (m *Model) websiteListKey(key string) tea.Cmd {
	if key == "esc" {
		return m.websiteListAction("website.back")
	}
	if m.busy || m.quitting || m.websiteMenuKey(key) {
		return nil
	}
	switch key {
	case "enter", " ":
		// Wheel scrolling may have taken the focused result out of view.
		if hasWebsiteTarget(m.targets, m.focus) {
			return m.websiteListAction(m.focus)
		}
	case "tab", "shift+tab":
		ids := make([]string, 0, len(m.overview.Sites())+2)
		for _, site := range m.overview.Sites() {
			ids = append(ids, overview.WebsiteActionID(site))
		}
		ids = append(ids, "website.back")
		if hasWebsiteTarget(m.targets, "website.all") {
			ids = append(ids, "website.all")
		}
		i := slices.Index(ids, m.focus)
		if key == "shift+tab" {
			i += len(ids) - 1
		} else {
			i++
		}
		m.focus = ids[(i+len(ids))%len(ids)]
		m.websiteList.reveal = true
	case "left", "right", "up", "down", "home", "end", "pgup", "pgdown":
		if len(m.overview.Sites()) == 0 {
			return nil
		}
		i := m.overview.WebsiteIndex(m.focus)
		cols := overview.WebsiteColumns(m.websiteListInnerWidth())
		rowHeight := 2
		if m.overviewFrame().WebsiteProxyAvailable() {
			rowHeight++
		}
		page := max(1, m.websiteList.viewport.Height()/rowHeight) * cols
		switch key {
		case "left":
			i--
		case "right":
			i++
		case "up":
			i -= cols
		case "down":
			i += cols
		case "pgup":
			i -= page
		case "pgdown":
			i += page
		case "home":
			i = 0
		case "end":
			i = len(m.overview.Sites()) - 1
		}
		m.focusWebsiteAt(max(0, i))
	}
	return nil
}

func hasWebsiteTarget(targets []layout.Region, id string) bool {
	return slices.ContainsFunc(targets, func(hit layout.Region) bool { return hit.ID == id })
}

func (m *Model) websiteListWheel(w tea.MouseWheelMsg) {
	list := m.websiteList
	if !layout.Overlap(list.gridBounds, layout.Region{X: w.X, Y: w.Y, W: 1, H: 1}) {
		return
	}
	step := 3
	switch w.Button {
	case tea.MouseWheelUp:
		step = -step
	case tea.MouseWheelDown:
	default:
		return
	}
	list.viewport.SetYOffset(list.viewport.YOffset() + step)
	m.hover = ""
	if m.overview.Dragging() {
		m.overview.ClearDrop()
	}
}

func (m *Model) websiteListInnerWidth() int { return min(82, m.width) - 2*components.DialogPadding }

func (m *Model) renderWebsiteList(base string) (string, []layout.Region) {
	if m.width < 24 || m.modalHeight() < 10 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	inner := m.websiteListInnerWidth()
	o := m.navigationOptions()
	o.Dim = false
	body := o.overviewView(dashboardGeometry(o)).WebsiteList(inner, modalBackground)
	allID := ""
	if o.overviewView(dashboardGeometry(o)).ShowTestAll() {
		allID = "website.all"
	}
	footer := m.profileFooter(inner,
		profilepage.Button{ID: "website.back", Label: m.tr("dashboard.website.back")},
		profilepage.Button{ID: allID, Label: components.IconTest + " " + m.tr("dashboard.website.all"), Primary: true},
	)
	height := min(len(body.Lines)+6+len(footer.Lines), m.modalHeight())
	surface := m.newModalSurface(inner+2*components.DialogPadding, height)
	accessHeader(surface, m.tr("dashboard.website.listTitle"), m.tr("dashboard.website.count", len(m.overview.Sites())), components.DialogPadding)
	list := m.websiteList
	v := &list.viewport
	v.SetWidth(inner)
	v.SetHeight(height - 6 - len(footer.Lines))
	v.SetContentLines(body.Lines)
	if list.reveal {
		for _, hit := range body.Targets {
			if hit.ID == m.focus {
				if hit.Y-1 < v.YOffset() {
					v.SetYOffset(hit.Y - 1)
				}
				if hit.Y >= v.YOffset()+v.Height() {
					v.SetYOffset(hit.Y - v.Height() + 1)
				}
				break
			}
		}
		list.reveal = false
	}
	const top = 4
	list.gridBounds = surface.Screen(layout.Region{X: components.DialogPadding, Y: top, W: inner, H: v.Height()})
	for i, line := range strings.Split(v.View(), "\n") {
		surface.Put(components.DialogPadding, top+i, layout.Crop(line, inner))
	}
	var hits []layout.Region
	for _, hit := range body.Targets {
		if clipped, ok := layout.Clip(hit, 0, v.YOffset(), inner, v.Height()); ok {
			clipped.X += components.DialogPadding
			clipped.Y += top - v.YOffset()
			hits = append(hits, surface.Screen(clipped))
		}
	}
	footerY := height - 1 - len(footer.Lines)
	surface.Divider(footerY - 1)
	hits = append(hits, surface.PutBlock(components.DialogPadding, footerY, footer)...)
	if !v.AtBottom() || !v.AtTop() {
		marker := "↕"
		if v.AtBottom() {
			marker = "↑"
		} else if v.AtTop() {
			marker = "↓"
		}
		surface.Put(inner+components.DialogPadding-ansi.StringWidth(marker), footerY-1, theme.Render(marker, theme.Muted, modalBackground, false))
	}
	return surface.Render(base), hits
}
