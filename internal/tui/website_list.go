package tui

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/layout"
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
	if !m.pageSelectionMenuAvailable("overview") || len(m.overview.websites) <= websiteCapacity(m.websiteCardInnerWidth()) {
		return
	}
	m.overview.websiteList = &websiteListState{viewport: viewport.New()}
	m.form, m.focus, m.hover = "website-list", "website.back", ""
	m.tooltip.dismiss()
}

func (m *Model) normalizeWebsiteCardFocus() {
	capacity := websiteCapacity(m.websiteCardInnerWidth())
	if m.overviewWebsiteIndex(m.focus) >= capacity {
		m.focus = "website.viewAll"
	} else if m.focus == "website.viewAll" && len(m.overview.websites) <= capacity {
		m.focus = "website.add"
	}
}

func (m *Model) websiteListAction(id string) tea.Cmd {
	if m.busy || m.quitting {
		return nil
	}
	if id == "website.back" {
		m.overview.websiteList = nil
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
		ids := make([]string, 0, len(m.overview.websites)+2)
		for _, site := range m.overview.websites {
			ids = append(ids, websiteActionID(site))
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
		m.overview.websiteList.reveal = true
	case "left", "right", "up", "down", "home", "end", "pgup", "pgdown":
		if len(m.overview.websites) == 0 {
			return nil
		}
		i := m.overviewWebsiteIndex(m.focus)
		cols := websiteColumns(m.websiteListInnerWidth())
		rowHeight := 2
		if m.navigationOptions().websiteProxyAvailable() {
			rowHeight++
		}
		page := max(1, m.overview.websiteList.viewport.Height()/rowHeight) * cols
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
			i = len(m.overview.websites) - 1
		}
		m.focusWebsiteAt(max(0, i))
	}
	return nil
}

func hasWebsiteTarget(targets []layout.Region, id string) bool {
	return slices.ContainsFunc(targets, func(hit layout.Region) bool { return hit.ID == id })
}

func (m *Model) websiteListWheel(w tea.MouseWheelMsg) {
	list := m.overview.websiteList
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
	if m.overview.websiteDrag.active() {
		m.overview.websiteDrag.neighbor, m.overview.websiteDrag.direction = preferences.Website{}, ""
	}
}

func (m *Model) websiteListInnerWidth() int { return min(82, m.width) - 2*modalPaddingX }

func (m *Model) renderWebsiteList(base string) (string, []layout.Region) {
	if m.width < 24 || m.modalHeight() < 10 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	inner := m.websiteListInnerWidth()
	o := m.navigationOptions()
	o.Dim = false
	body := o.websiteGrid(m.overview.websites, inner, modalBackground)
	if m.overview.websiteDrag.direction != "" {
		for i, line := range body.Lines {
			body.Lines[i] = layout.Pad(line, inner)
		}
		o.paintWebsiteDropArrow(&body, inner, modalBackground)
	}
	allID := ""
	if o.websiteTestsAvailable() && (m.overview.websiteTests.canTestAll(m.overview.websites) || (m.overview.websiteTests.batch && m.focus == "website.all")) {
		allID = "website.all"
	}
	footer := m.profileFooter(inner,
		profilepage.Button{ID: "website.back", Label: m.tr("dashboard.website.back")},
		profilepage.Button{ID: allID, Label: iconTestAll + " " + m.tr("dashboard.website.all"), Primary: true},
	)
	height := min(len(body.Lines)+6+len(footer.Lines), m.modalHeight())
	surface := m.newModalSurface(inner+2*modalPaddingX, height)
	surface.accessHeader(m.tr("dashboard.website.listTitle"), m.tr("dashboard.website.count", len(m.overview.websites)), modalPaddingX)
	list := m.overview.websiteList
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
	list.gridBounds = surface.screen(layout.Region{X: modalPaddingX, Y: top, W: inner, H: v.Height()})
	for i, line := range strings.Split(v.View(), "\n") {
		surface.put(modalPaddingX, top+i, layout.Crop(line, inner))
	}
	var hits []layout.Region
	for _, hit := range body.Targets {
		if clipped, ok := layout.Clip(hit, 0, v.YOffset(), inner, v.Height()); ok {
			clipped.X += modalPaddingX
			clipped.Y += top - v.YOffset()
			hits = append(hits, surface.screen(clipped))
		}
	}
	footerY := height - 1 - len(footer.Lines)
	surface.divider(footerY - 1)
	hits = append(hits, surface.putBlock(modalPaddingX, footerY, footer)...)
	if !v.AtBottom() || !v.AtTop() {
		marker := "↕"
		if v.AtBottom() {
			marker = "↑"
		} else if v.AtTop() {
			marker = "↓"
		}
		surface.put(inner+modalPaddingX-ansi.StringWidth(marker), footerY-1, theme.Render(marker, theme.Muted, modalBackground, false))
	}
	return surface.render(base), hits
}
