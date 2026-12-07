package tui

import (
	"strings"
	"time"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/termtext"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/internal/traffic"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type sidebarState struct {
	viewport    viewport.Model
	initialized bool
	reveal      bool
	bounds      layout.Region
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
		// Preserve a complete compact menu and leave room for the footer.
		footerRows := 1
		if available >= len(navPages())+2 {
			footerRows++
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
	bounds := layout.Region{Y: g.menuY, W: g.width, H: g.height}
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

func drawSidebar(rows []string, o dashboardOptions, popup bool) []layout.Region {
	g := sidebarGeometry(o, popup)
	if g.width < 4 || g.end < 4 || g.height == 0 {
		return nil
	}
	header := dashboardGeometry(o)
	var targets []layout.Region
	var logoTarget *layout.Region
	start := 0
	if popup {
		start = header.contentY
	}
	for y := start; y < g.end; y++ {
		layout.PutRows(rows, 0, y, theme.Render(strings.Repeat(" ", g.width), theme.Foreground, theme.SidebarBackground, o.Dim), o.Width)
		if popup {
			layout.PutRows(rows, g.width-1, y, theme.Render("│", theme.Divider, theme.SidebarBackground, o.Dim), o.Width)
		}
	}
	if !popup {
		wordmark := logoTextFrame(o.LogoFrame, o.LogoIntroFrame, theme.SidebarBackground, o.Dim)
		// Round right for the nine-cell wordmark so yClash stays put in wider frames.
		logoX := (g.width - ansi.StringWidth(wordmark) + 1) / 2
		layout.PutRows(rows, logoX, header.headerY, wordmark, o.Width)
		frame := logoFrameAt(o.LogoFrame)
		if header.headerY > 0 && frame.bubble != "" {
			column := len(theme.WordmarkPrefix) + frame.offset
			x := logoX + column
			color := theme.WordmarkColor(column, 0)
			if frame.dim {
				color = theme.Disabled
			}
			layout.PutRows(rows, x, header.headerY-1, theme.Render(frame.bubble, color, theme.SidebarBackground, o.Dim), o.Width)
		}
		hit := layout.Region{ID: "logo", X: 0, Y: header.headerY, W: g.width, H: 1}
		logoTarget = &hit
	}
	pages := navPages()
	lines := make([]string, len(pages)*g.itemHeight)
	for index, page := range pages {
		id := "nav." + page
		label := pageTitle(page, o.Locale)
		labelStyle := lipgloss.NewStyle()
		current := ""
		background, foreground := theme.SidebarBackground, theme.Muted
		if page == o.Page {
			background, foreground = theme.Background, theme.SelectionForeground
			if popup {
				background = theme.SelectionBackground
			}
			labelStyle = labelStyle.Bold(true)
			if o.PlainButtons {
				current = " •"
			}
		}
		if o.Hover == id && page != o.Page {
			foreground = theme.Foreground
			if popup {
				background = theme.HoverBackground
			}
		}
		marker := "  "
		if o.Focus == id {
			marker = "› "
		}
		// Center only the label; tiny popups clip decorations inside the menu.
		label = layout.Crop(labelStyle.Render(label), max(1, g.width-6))
		padding := (g.width - 2 - ansi.StringWidth(label)) / 2
		value := strings.Repeat(" ", max(0, padding-2)) + theme.Render(ansi.Cut(marker, max(0, 2-padding), 2), theme.Focus, background, o.Dim) + label + current
		value = layout.Pad(value, g.width-2)
		for row := 0; row < g.itemHeight; row++ {
			y := index*g.itemHeight + row
			lines[y] = theme.Render(strings.Repeat(" ", g.width), foreground, background, o.Dim)
			if popup {
				lines[y] = theme.Render(" "+strings.Repeat(" ", g.width-2)+"│", theme.Divider, theme.SidebarBackground, o.Dim)
			}
			line := strings.Repeat(" ", g.width-2)
			if row == g.itemHeight/2 {
				line = value
			}
			layout.PutRows(lines, 1, y, theme.Render(line, foreground, background, o.Dim), g.width)
		}
		x, width := 0, g.width
		if popup {
			x, width = 1, g.width-2
		}
		targets = append(targets, layout.Region{ID: id, X: x, Y: index * g.itemHeight, W: width, H: g.itemHeight})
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
		layout.PutRows(rows, 0, g.menuY+row, line, o.Width)
	}
	visible := targets[:0]
	for _, target := range targets {
		target.Y += g.menuY - s.viewport.YOffset()
		if target, ok := layout.Clip(target, 0, g.menuY, g.width, g.height); ok {
			visible = append(visible, target)
		}
	}
	if logoTarget != nil {
		visible = append([]layout.Region{*logoTarget}, visible...)
	}
	if !s.viewport.AtTop() {
		layout.PutRows(rows, g.width-2, g.menuY-1, theme.Render("↑", theme.Muted, theme.SidebarBackground, o.Dim), o.Width)
	}
	if !s.viewport.AtBottom() {
		layout.PutRows(rows, g.width-2, g.menuY+g.height, theme.Render("↓", theme.Muted, theme.SidebarBackground, o.Dim), o.Width)
	}
	if !popup {
		footer := g.footer(o)
		footerY := g.end - len(footer)
		for row, line := range footer {
			line = layout.Crop(line, g.width)
			x := (g.width - ansi.StringWidth(line) + 1) / 2
			layout.PutRows(rows, x, footerY+row, line, o.Width)
		}
	}
	return visible
}

func (g sidebarLayout) footer(o dashboardOptions) []string {
	control, state := corestatus.Switch(o.Snapshot, o.Locale, o.CoreAction, o.Busy, o.StateUnavailable)
	full, color := control.StatusFace()
	symbol, label, _ := strings.Cut(full, " ")
	status := theme.Render(symbol, color, theme.SidebarBackground, o.Dim) + theme.Render(" "+label, theme.Foreground, theme.SidebarBackground, o.Dim)
	footer := []string{status}
	if state == "ON" && g.footerHeight >= 3 {
		up, down := sidebarRates(o)
		// Reserve six cells for a rounded value such as 1024.0 and five for KiB/s.
		const numberWidth, unitWidth = 6, 5
		idleRate := termtext.Rate(0)
		row := func(arrow, value, color string) string {
			number, unit, _ := strings.Cut(value, " ")
			pad := strings.Repeat(" ", 2+numberWidth-ansi.StringWidth(number))
			columns := pad + number + "  " + layout.Pad(unit, unitWidth)
			valueColor := theme.Foreground
			if value == idleRate {
				valueColor = theme.Muted
			}
			return theme.Render(arrow, color, theme.SidebarBackground, o.Dim) + theme.Render(columns, valueColor, theme.SidebarBackground, o.Dim)
		}
		footer = append(footer, row("↑", up, theme.TrafficUploadColor), row("↓", down, theme.TrafficDownloadColor))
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
	if !last.Valid || last.At.After(now) || now.Sub(last.At) > traffic.MaxGap {
		return "—", "—"
	}
	return termtext.Rate(last.Up), termtext.Rate(last.Down)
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
