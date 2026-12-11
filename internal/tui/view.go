package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	overview "github.com/nelvko/lazyclash/internal/tui/pages/overview"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func (m *Model) resize(v tea.WindowSizeMsg) {
	m.overview.CancelDrag()
	m.cancelProfileDrag()
	if m.page == "settings" || m.tooltip.pointer.ID != "" || strings.HasPrefix(m.hover, overview.WebsiteDragPrefix) {
		m.hover = ""
	}
	if m.page == "proxies" {
		m.proxyFrame().PrepareResize(max(1, v.Width))
	}
	if m.logoIntro.sized && (m.width != max(1, v.Width) || m.height != max(1, v.Height)) {
		m.stopLogoIntro()
	}
	m.logoIntro.sized = true
	m.sidebar.reveal = true
	wasWide := m.customizationWide()
	m.width, m.height = max(1, v.Width), max(1, v.Height)
	m.keepWorkspacePreviewOnResize(wasWide)
	if m.form == "website-list" {
		m.websiteList.reveal = true
	} else if m.page == "overview" && m.form == "" {
		m.normalizeWebsiteCardFocus()
	}
	if m.page == "connections" {
		m.resizeConnectionSortFocus()
	}
	m.wizard.reveal = true
	m.ports.reveal = true
	if m.page == "connections" && m.connections.detail == nil && strings.HasPrefix(m.focus, "connection.") {
		m.revealConnection(0)
	}
	if m.page == "rules" && strings.HasPrefix(m.focus, "rule.") {
		m.revealRule()
	}
	if m.page == "profiles" && !m.sidebarOpen {
		m.focusProfileControl(m.focus)
	}
	m.revealContentFocus()
}

func (m *Model) pageBody(width int) (string, []layout.Region) {
	if m.page == "overview" && m.inlineInstallVisible() {
		return m.inlineInstallBody(width)
	}
	if m.page == "connections" {
		return m.connectionsBody(width)
	}
	if m.page == "rules" {
		return m.rulesView().Full(width)
	}
	if m.page == "logs" {
		return m.logsBody(width)
	}
	if m.page == "profiles" {
		return m.profileView().Body(width)
	}
	if m.page == "proxies" {
		return m.proxyFrame().Body(width)
	}
	return "", nil
}

func (m *Model) populatePageBody(o *dashboardOptions) {
	g := dashboardGeometry(*o)
	if o.InlineInstall {
		card := m.inlineInstallCard(*o, g.width)
		o.Body, o.BodyTargets = strings.Join(card.Lines, "\n"), card.Targets
		o.installClock = card.clock
		if m.inlineInstallState().step == stepVersion && !m.inlineInstallCompact(g.width) {
			// The padded card places its status on the second row. Keep a
			// title badge when the user scrolls that row out of the viewport.
			scroll := min(o.Scroll, max(0, len(card.Lines)-g.height))
			o.Header.coreStatusInBody = scroll <= 1
		}
		return
	}
	if m.page == "logs" && o.BodyTopRows > 0 {
		o.BodyTop = m.logs.Toolbar(g.width, o.BodyTopRows, m.logControls())
	}
	if m.page == "rules" {
		if o.BodyTopRows > 0 {
			o.BodyTop = m.ruleFrame(g.width, g.height, o.BodyTopRows).Toolbar(g.width, o.BodyTopRows)
		}
		body := m.ruleFrame(g.width, g.height, o.BodyTopRows).Window(g.width, m.scroll, g.height)
		o.Body, o.BodyTargets = strings.Join(body.Lines, "\n"), body.Targets
		o.BodyStart, o.BodyTotal = body.Start, body.Total
		return
	}
	if m.page == "profiles" {
		layout := m.profileView().Grid(g.width)
		start := max(0, min(m.scroll, layout.Total-g.height))
		body := m.profileView().Paint(layout, start, min(layout.Total, start+g.height))
		o.Body, o.BodyTargets = strings.Join(body.Lines, "\n"), body.Targets
		o.BodyStart, o.BodyTotal = start, layout.Total
		return
	}
	if m.page == "proxies" {
		frame := m.proxyFrameFor(*o)
		if o.BodyTopRows > 0 {
			o.BodyTop = frame.FixedToolbar()
		}
		window := frame.Window()
		o.Body, o.BodyTargets = strings.Join(window.Lines, "\n"), window.Targets
		o.BodyPinned, o.BodyStart, o.BodyTotal = window.Pinned, window.Start, window.Total
		o.ProxyRangeLabel = window.RangeLabel
		return
	}
	o.Body, o.BodyTargets = m.pageBody(g.width)
}

func (m *Model) layout() {
	m.repairPageFocus()
	m.renderLayout()
}

func (m *Model) renderLayout() {
	if !m.logoVisible() {
		m.stopLogoPulse()
	}
	if !m.logoIntroVisible() {
		m.stopLogoIntro()
	}
	if dashboardGeometry(m.dashboardOptions()).sidebar {
		m.sidebarOpen = false
		if m.focus == "menu" {
			m.focus = "nav." + m.page
		}
	} else if !m.sidebarOpen && strings.HasPrefix(m.focus, "nav.") {
		// Folding navigation leaves content visible; only an explicit menu
		// action opens the compact drawer.
		m.focus = "menu"
	}
	o := m.navigationOptions()
	o.tooltips = &m.tooltip
	o.Sidebar = &m.sidebar
	o.settingsPointerFocus = m.settings.PointerFocus
	// Lay out the expanded controls before deriving their keyboard hints.
	p := &m.notification.panel
	var expanded string
	if p.open {
		expanded, _ = p.render(m.notification.items, m.width, m.height, m.locale, m.buttonPlain())
	}
	o.Scroll = m.scroll
	if !o.Dim {
		o.Help = m.contextHelp()
	}
	_, _, o.EditingInput = m.activeInputField()
	o.OverlayOwnsKeys = o.Dim || p.open || m.menu.IsOpen() || m.connections.detail != nil
	g := dashboardGeometry(o)
	o.Header = m.pageHeader()
	components.ResizeInput(&m.connections.search, m.connectionSearchWidth(g.width))
	components.ResizeInput(&m.proxies.Search, components.SearchInputWidth(g.width))
	components.ResizeInput(&m.rules.Search, m.rulesView().SearchWidth(g.width))
	m.logs.ResizeInput(g.width, m.logControls())
	m.populatePageBody(&o)
	if m.page == "connections" && o.BodyTopRows > 0 {
		o.BodyTop = m.connectionsToolbar(g.width, o.BodyTopRows)
	}
	hoveredIcon := m.tooltip.pointer.ID
	modalTips := o.OverlayOwnsKeys
	if modalTips {
		// The active dialog owns the anchors. Paint its backdrop independently.
		o.tooltips = nil
		m.tooltip.anchors, m.tooltip.offscreen = m.tooltip.anchors[:0], layout.Region{}
	}
	base, hits, total, notifications := drawDashboard(o)
	m.notification.layoutWidth, m.notification.layoutHeight, m.notification.layoutPage = m.width, m.height, m.page
	if o.Dim {
		base = theme.Backdrop(base)
	}
	m.total = total
	m.scroll = min(m.scroll, max(0, total-g.height))
	m.screen, m.targets = base, hits
	if !o.Dim && !m.sidebarOpen && !m.menu.IsOpen() {
		m.decorateContentFocus(g, notifications)
		m.rememberPageView()
	}
	if strings.HasPrefix(m.focus, "notification.") && !m.notification.panel.open && !o.Dim && !m.sidebarOpen {
		available := false
		for _, target := range hits {
			available = available || target.ID == m.focus
		}
		if !available {
			m.restoreNotificationFocus()
			m.layout()
			return
		}
	}
	if m.ports.open {
		m.screen, m.targets = m.renderPorts(base)
		notifications = m.renderDialogCopyNotification(o)
		if strings.HasPrefix(m.ports.focus, "notification.close.") && !m.hasNotificationControl(m.ports.focus) && len(m.ports.controls) > 0 {
			m.ports.focus, m.ports.reveal = m.ports.controls[0], true
			if slices.Contains(m.ports.controls, m.ports.copyAction) {
				m.ports.focus = m.ports.copyAction
			}
			m.renderLayout()
			return
		}
	} else if m.wizard.open || m.wizard.networkOpen {
		m.screen, m.targets = m.renderWizard(base)
	} else if p.open {
		m.screen = layout.Overlay(m.screen, expanded, p.bounds.X, p.bounds.Y, m.width, m.height)
		m.targets = p.targets
	} else if m.form == "website-list" {
		m.screen, m.targets = m.renderWebsiteList(base)
		if m.menu.IsOpen() {
			m.reanchorMenu(m.targets)
			m.screen = m.renderMenu(m.screen, m.modalHeight())
		}
	} else if m.form == "website-editor" {
		m.screen, m.targets = m.renderWebsiteEditor(base)
	} else if m.form == clientUpdateForm {
		m.screen, m.targets = m.renderClientUpdate(base)
	} else if m.form == "tun-confirm" {
		m.screen, m.targets = m.renderTUNConfirmation(base)
	} else if m.form != "" {
		m.screen, m.targets = m.renderProfileForm(base)
		if m.form == customizationForm {
			notifications = m.renderWorkspaceSaveNotice(o)
		}
		if m.form == "profile-delete" && m.menu.IsOpen() {
			m.renderReplacementMenu()
		}
		if m.ownsIncrementalMenu() && m.menu.IsOpen() && len(m.targets) == 0 {
			m.dismissMenu()
		}
	} else if m.providersOpen {
		m.screen, m.targets = m.renderProviders(base)
	} else if m.page == "connections" && m.connections.detail != nil {
		m.screen, m.targets = m.renderConnectionDetail(base)
	} else if m.page == "connections" && m.connections.confirming {
		m.screen, m.targets = m.renderConnectionsCloseAll(base)
	} else if m.menu.IsOpen() {
		m.reanchorMenu(hits)
		m.screen = m.renderMenu(base, dashboardContentBottom(o))
	}
	m.notification.overlays = notifications
	if modalTips {
		targets := m.targets
		if m.menu.IsOpen() {
			targets = nil
		}
		m.tooltip.sync(targets, m.tooltipFocus(), m.hover, m.locale)
	}
	if o.Dim && m.modalHeight() < m.height {
		// Modal layout can change focus or the available actions on this frame.
		o.Help, o.Dim, o.tooltips = m.contextHelp(), false, nil
		if !m.busy && len(m.targets) == 0 {
			o.Help = m.tr("navigation.hints.dialogBack")
			if m.form == "profile-document" {
				o.Help = m.tr("navigation.hints.quit")
			}
		}
		if modalTips {
			o.tooltips, o.Focus = &m.tooltip, m.tooltipFocus()
			o.EditingInput = o.EditingInput || m.ports.open && m.ports.editingText()
		}
		footer, _ := dashboardKeyHints(o)
		line := theme.Render(layout.Pad("  "+footer, o.Width), theme.Foreground, theme.ShellBackground, false)
		m.screen = m.screen[:strings.LastIndexByte(m.screen, '\n')+1] + line
	}
	if hoveredIcon != "" && m.hover == hoveredIcon && m.tooltip.pointer.ID == "" {
		// A layout change moved the icon out from beneath a stationary pointer.
		m.hover = ""
		m.renderLayout()
		return
	}
	if hit := tooltipAnchor(m.tooltip.anchors, m.tooltip.open); hit.ID != "" {
		area := layout.Region{X: g.x, Y: g.y, W: g.width, H: g.height}
		if m.ports.hasFieldTooltips() && hit.TooltipOnly() {
			area = m.ports.bodyBounds
		} else if modalTips || hit.Y < g.y || strings.HasPrefix(hit.ID, "notification.") {
			area = layout.Region{W: m.width, H: dashboardContentBottom(o)}
		} else if !hit.Tooltip.TextAnchor.Empty() {
			// Full node names align to their first cell up to the terminal edge.
			pinned := len(o.BodyPinned.Lines)
			area = layout.Region{Y: g.y + pinned, W: m.width, H: g.height - pinned}
		}
		m.screen, m.tooltip.bounds = m.renderTooltip(hit.Tooltip.Text, hit, area, notifications)
	}
}

func (m Model) View() tea.View {
	profile := m.colorProfile
	if m.noColor {
		profile = colorprofile.ASCII
	}
	// Style the canvas cells only. View's foreground/background properties emit
	// OSC 10/11 and change the terminal's default palette, which we do not own.
	light := m.effectiveTheme() == preferences.ThemeLight
	screen, noticeY := m.ctrlCNotice(m.screen)
	view := tea.NewView(theme.Adapt(theme.Render(screen, theme.Foreground, m.canvasBackground(), false), profile, light))
	view.KeyboardEnhancements.ReportEventTypes = true
	view.ReportFocus = true // Blurring disarms a pending Ctrl+C confirmation.
	view.AltScreen = true
	view.MouseMode = tea.MouseModeAllMotion
	view.Cursor = m.inputCursor()
	if view.Cursor != nil {
		if view.Cursor.Position.Y >= noticeY {
			view.Cursor = nil
		} else {
			view.Cursor.Color = theme.ForegroundForProfile(view.Cursor.Color, profile, light)
		}
	}
	return view
}
