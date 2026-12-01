package tui

import (
	"strings"
	"time"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const sidebarInset = 2

type sidebarState struct {
	viewport    viewport.Model
	initialized bool
	reveal      bool
	bounds      hitRegion
	focus, page string
	popup       bool
}

type sidebarLayout struct {
	width, menuY, end, height, itemHeight, footerHeight int
}

func sidebarGeometry(o dashboardOptions, popup bool) sidebarLayout {
	g := dashboardGeometry(o)
	s := sidebarLayout{width: min(sidebarWidth, o.Width), menuY: g.headerHeight, end: dashboardContentBottom(o), itemHeight: 3}
	if popup {
		s.menuY = g.contentY + 1
	}
	available := max(0, s.end-s.menuY)
	if !popup {
		// Give a complete compact menu priority over the two traffic rows.
		footerRows := 1
		if available >= len(navPages())+3 {
			footerRows = 3
		}
		available = max(0, available-footerRows)
	}
	// Keep all seven destinations visible before spending rows on padding.
	if available < len(navPages())*s.itemHeight {
		s.itemHeight = 1
	}
	total := len(navPages()) * s.itemHeight
	if total > available {
		available = max(0, available-1)
	}
	s.height = min(total, available/s.itemHeight*s.itemHeight)
	if g.sidebar && !popup {
		s.footerHeight = s.end - s.menuY - s.height
		if s.height < total {
			s.footerHeight-- // The scroll indicator owns the row below the menu.
		}
	}
	return s
}

func (s *sidebarState) prepare(o dashboardOptions, g sidebarLayout, popup bool, lines []string) {
	bounds := hitRegion{Y: g.menuY, W: g.width, H: g.height}
	reveal := s.reveal || !s.initialized || s.bounds != bounds || s.popup != popup || s.page != o.Page || (strings.HasPrefix(o.Focus, "nav.") && s.focus != o.Focus)
	if !s.initialized {
		s.viewport = viewport.New()
		s.viewport.SoftWrap = false
		s.initialized = true
	}
	s.viewport.SetWidth(g.width)
	s.viewport.SetHeight(g.height)
	s.viewport.MouseWheelDelta = g.itemHeight
	s.viewport.SetContentLines(lines)
	// Keep whole items visible, including when resizing out of tiny mode.
	s.viewport.SetYOffset(s.viewport.YOffset() / g.itemHeight * g.itemHeight)
	if reveal {
		selected := o.Page
		if strings.HasPrefix(o.Focus, "nav.") {
			selected = strings.TrimPrefix(o.Focus, "nav.")
		}
		for index, page := range navPages() {
			if page != selected {
				continue
			}
			top, bottom := index*g.itemHeight, (index+1)*g.itemHeight
			if top < s.viewport.YOffset() {
				s.viewport.SetYOffset(top)
			} else if bottom > s.viewport.YOffset()+g.height {
				s.viewport.SetYOffset(bottom - g.height)
			}
			break
		}
	}
	s.bounds, s.focus, s.page, s.popup = bounds, o.Focus, o.Page, popup
	s.reveal = false
}

func drawSidebar(rows []string, o dashboardOptions, popup bool) []hitRegion {
	g := sidebarGeometry(o, popup)
	if g.width < 4 || g.end < 4 || g.height == 0 {
		return nil
	}
	header := dashboardGeometry(o)
	var targets []hitRegion
	var logoTarget *hitRegion
	start := 0
	if popup {
		start = header.contentY
	}
	for y := start; y < g.end; y++ {
		putRows(rows, 0, y, themed(strings.Repeat(" ", g.width), text, sidebarBackground, o.Dim), o.Width)
		if popup {
			putRows(rows, g.width-1, y, themed("│", divider, sidebarBackground, o.Dim), o.Width)
		}
	}
	if !popup {
		wordmark := logoTextFrame(o.LogoFrame, o.LogoIntroFrame, sidebarBackground, o.Dim)
		// Let a wide center glyph borrow a cell on the left, keeping yClash still.
		logoX := sidebarInset + len(logo) - ansi.StringWidth(wordmark)
		putRows(rows, logoX, header.headerY, wordmark, o.Width)
		frame := logoFrameAt(o.LogoFrame)
		if header.headerY > 0 && frame.bubble != "" {
			column := len(logoPrefix) + frame.offset
			x := logoX + column
			color := logoGradientColor(column, 0)
			if frame.dim {
				color = disabled
			}
			putRows(rows, x, header.headerY-1, themed(frame.bubble, color, sidebarBackground, o.Dim), o.Width)
		}
		hit := hitRegion{ID: "logo", X: 0, Y: header.headerY, W: g.width, H: 1}
		logoTarget = &hit
	}
	pages := navPages()
	lines := make([]string, len(pages)*g.itemHeight)
	for index, page := range pages {
		id := "nav." + page
		label := pageTitle(page, o.Locale)
		labelStyle := lipgloss.NewStyle()
		current := ""
		background, foreground := sidebarBackground, muted
		if page == o.Page {
			background, foreground = bg, selectionForeground
			if popup {
				background = selectionBackground
			}
			labelStyle = labelStyle.Bold(true)
			if o.PlainButtons {
				current = " •"
			}
		}
		if o.Hover == id && page != o.Page {
			foreground = text
			if popup {
				background = hoverBackground
			}
		}
		marker := "  "
		if o.Focus == id {
			marker = "› "
		}
		label = cellCrop(labelStyle.Render(label), max(1, g.width-6))
		x, padding := 0, sidebarInset
		if popup {
			// The centered drawer has its own inset and right border.
			x, padding = 1, (g.width-2-ansi.StringWidth(label))/2
		}
		value := strings.Repeat(" ", max(0, padding-2)) + themed(ansi.Cut(marker, max(0, 2-padding), 2), focus, background, o.Dim) + label + current
		value = cellPad(value, g.width-2)
		for row := 0; row < g.itemHeight; row++ {
			y := index*g.itemHeight + row
			lines[y] = themed(strings.Repeat(" ", g.width), foreground, background, o.Dim)
			if popup {
				lines[y] = themed(" "+strings.Repeat(" ", g.width-2)+"│", divider, sidebarBackground, o.Dim)
			}
			line := strings.Repeat(" ", g.width-2)
			if row == g.itemHeight/2 {
				line = value
			}
			putRows(lines, x, y, themed(line, foreground, background, o.Dim), g.width)
		}
		width := g.width
		if popup {
			x, width = 1, g.width-2
		}
		targets = append(targets, hitRegion{ID: id, X: x, Y: index * g.itemHeight, W: width, H: g.itemHeight})
	}
	s := o.Sidebar
	if s == nil {
		s = &sidebarState{}
	}
	s.prepare(o, g, popup, lines)
	for row, line := range strings.Split(s.viewport.View(), "\n") {
		if row >= g.height {
			break
		}
		putRows(rows, 0, g.menuY+row, line, o.Width)
	}
	visible := targets[:0]
	for _, target := range targets {
		target.Y += g.menuY - s.viewport.YOffset()
		if target, ok := clipRegion(target, 0, g.menuY, g.width, g.height); ok {
			visible = append(visible, target)
		}
	}
	if logoTarget != nil {
		visible = append([]hitRegion{*logoTarget}, visible...)
	}
	if !s.viewport.AtTop() {
		putRows(rows, g.width-2, g.menuY-1, themed("↑", muted, sidebarBackground, o.Dim), o.Width)
	}
	if !s.viewport.AtBottom() {
		putRows(rows, g.width-2, g.menuY+g.height, themed("↓", muted, sidebarBackground, o.Dim), o.Width)
	}
	if !popup {
		footer := g.footer(o)
		footerY := g.end - len(footer)
		for row, line := range footer {
			putRows(rows, sidebarInset, footerY+row, cellCrop(line, g.width-sidebarInset), o.Width)
		}
	}
	return visible
}

func (g sidebarLayout) footer(o dashboardOptions) []string {
	control, state := o.coreStatus()
	control.OnLabel, control.OffLabel = o.Locale.T("sidebar.core.running"), o.Locale.T("sidebar.core.stopped")
	full, color := control.statusFace()
	if state == "OFF" {
		full = "○ " + control.OffLabel
	}
	footer := []string{themed(full, color, sidebarBackground, o.Dim)}
	if state == "ON" && g.footerHeight >= 3 {
		up, down := sidebarRates(o)
		width := g.width - 2*sidebarInset
		row := func(arrow, value, color string) string {
			return themed(arrow, color, sidebarBackground, o.Dim) +
				themed(strings.Repeat(" ", max(1, width-1-ansi.StringWidth(value)))+value, text, sidebarBackground, o.Dim)
		}
		footer = append(footer, row("↑", up, trafficUploadColor), row("↓", down, trafficDownloadColor))
	}
	if o.Snapshot.Capabilities.Scope == "system" && g.footerHeight > len(footer) && g.footerHeight >= 3 {
		footer = append([]string{themed(o.Locale.T("settings.systemService"), muted, sidebarBackground, o.Dim)}, footer...)
	}
	if g.footerHeight > len(footer) {
		footer = append(footer, "")
	}
	return footer
}

func sidebarRates(o dashboardOptions) (up, down string) {
	r := o.Runtime
	if !o.RuntimeReceived || r.State != "ready" || r.Error != "" || r.TrafficError != "" || r.Traffic == nil || len(o.TrafficHistory) == 0 {
		return "—", "—"
	}
	// A foreground refresh can identify a new service before the stream does.
	s := o.Snapshot.Service
	if r.Service.PID != s.PID || r.Service.StartTimestampMonotonic != s.StartTimestampMonotonic {
		return "—", "—"
	}
	now := o.Now
	if now.IsZero() {
		now = time.Now()
	}
	last := o.TrafficHistory[len(o.TrafficHistory)-1]
	if !last.Valid || last.At.After(now) || now.Sub(last.At) > trafficHistoryMaxGap {
		return "—", "—"
	}
	return connectionSpeed(last.Up), connectionSpeed(last.Down)
}

func (m *Model) sidebarWheel(msg tea.MouseWheelMsg) bool {
	if m.wizard.open || m.wizard.networkOpen || m.form != "" {
		return false
	}
	o := m.dashboardOptions()
	if !dashboardGeometry(o).sidebar && !m.sidebarOpen {
		return false
	}
	point := msg.Mouse()
	inside := point.X >= 0 && point.X < min(sidebarWidth, m.width)
	if inside && m.sidebar.initialized && point.Y >= m.sidebar.bounds.Y && point.Y < m.sidebar.bounds.Y+m.sidebar.bounds.H {
		m.sidebar.viewport, _ = m.sidebar.viewport.Update(msg)
		m.hover = ""
	}
	// Neither the sidebar's fixed chrome nor a popup's backdrop scrolls the body.
	return inside || m.sidebarOpen
}
