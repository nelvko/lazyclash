package tui

import (
	"strings"
	"time"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/tui/internal/connections"
)

// Only the inspector handles input while it is open. Its viewport scrolls
// independently of the list, which continues to receive runtime observations.
func (m *Model) connectionDetailKey(k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "esc", "left", "h", "q":
		return m.connectionActivate("conn.back")
	case "enter", "space", " ":
		return m.connectionActivate(m.focus)
	case "tab", "shift+tab":
		if m.focus == "conn.back" && m.connectionActionVisible("conn.close") {
			m.focus = "conn.close"
		} else {
			m.focus = "conn.back"
		}
	case "up", "down", "j", "k", "home", "end", "pgup", "pgdown":
		v := m.connections.detailViewport
		if v != nil {
			switch k.String() {
			case "home":
				v.GotoTop()
			case "end":
				v.GotoBottom()
			default:
				*v, _ = v.Update(k)
			}
		}
	}
	return nil
}

func (m *Model) connectionDialogMouse(event tea.MouseMsg) tea.Cmd {
	point := event.Mouse()
	inside := func(h hitRegion) bool {
		return point.X >= h.X && point.X < h.X+h.W && point.Y >= h.Y && point.Y < h.Y+h.H
	}
	_, clicked := event.(tea.MouseClickMsg)
	m.hover = ""
	if m.connections.detail != nil && !inside(m.connections.detailBounds) {
		if clicked && point.Button == tea.MouseLeft {
			return m.connectionActivate("conn.back")
		}
		return nil
	}
	if _, wheel := event.(tea.MouseWheelMsg); wheel {
		if v := m.connections.detailViewport; m.connections.detail != nil && v != nil {
			*v, _ = v.Update(event)
		}
		return nil
	}
	for _, hit := range m.targets {
		if inside(hit) {
			m.hover = hit.ID
			if clicked && point.Button == tea.MouseLeft {
				m.focus = hit.ID
				return m.connectionActivate(hit.ID)
			}
			break
		}
	}
	return nil
}

func (m *Model) connectionDetailLines(width int, active bool) []string {
	c := *m.connections.detail
	tr := m.tr
	status, statusColor := tr("connections.inactive_detail"), muted
	rate := connections.Rate{Upload: -1, Download: -1}
	now := m.connectionObservedAt()
	if m.connections.detailHistorical {
		status = tr("connections.archived")
		now = m.connections.detailClosedAt
	} else if active {
		status, statusColor = tr("connections.active"), success
		rate = m.connections.rates.For(c.ID)
		if request, ok := m.connections.closeRequests[c.ID]; ok && request.start.Equal(c.Start) {
			status, statusColor = tr("connections.close_requested"), muted
		}
	}
	lines := strings.Split(wrapText(connectionDestination(c), width), "\n")
	lines = append(lines, strings.Split(wrapText(themed(status, statusColor, inspectorBackground, false), width), "\n")...)
	if m.failure != "" && m.notification.operation.Key == notificationKey("connection.close", c.ID) {
		lines = append(lines, strings.Split(wrapText(themed(clean(m.failure), errorColor, inspectorBackground, false), width), "\n")...)
	}
	lines = append(lines, "")
	labelWidth := max(ansi.StringWidth(tr("connections.network_inbound")), ansi.StringWidth(tr("connections.closed_observed")))
	field := func(key, value string) {
		if width-labelWidth < 10 {
			lines = append(lines, strings.Split(wrapText(themed(tr(key), muted, inspectorBackground, false), width), "\n")...)
			lines = append(lines, strings.Split(wrapText(connectionValue(value), width), "\n")...)
			return
		}
		label := cellPad(tr(key), labelWidth)
		for i, part := range strings.Split(wrapText(connectionValue(value), width-labelWidth-2), "\n") {
			if i != 0 {
				label = strings.Repeat(" ", labelWidth)
			}
			lines = append(lines, themed(label, muted, inspectorBackground, false)+"  "+part)
		}
	}
	md := c.Metadata
	field("connections.chain", connectionChain(c))
	field("connections.rule", connectionRule(c))
	field("connections.network_inbound", md.Network+" / "+md.Type)
	field("connections.process", md.Process)
	field("connections.source", joinAddress(md.SourceIP, md.SourcePort))
	field("connections.resolved_ip", md.DestinationIP)
	lines = append(lines, "")
	field("connections.download_speed", connectionSpeed(rate.Download))
	field("connections.upload_speed", connectionSpeed(rate.Upload))
	field("connections.download_total", formatBytes(c.Download))
	field("connections.upload_total", formatBytes(c.Upload))
	if m.connections.detailHistorical {
		lines = append(lines, strings.Split(wrapText(themed(tr("connections.archived_hint"), muted, inspectorBackground, false), width), "\n")...)
	}
	lines = append(lines, "")
	field("connections.duration", connectionDuration(c, now))
	started := ""
	if !c.Start.IsZero() {
		started = c.Start.Local().Format(time.RFC3339)
	}
	field("connections.started", started)
	if !m.connections.detailClosedAt.IsZero() {
		field("connections.closed_observed", m.connections.detailClosedAt.Local().Format(time.RFC3339))
	}
	field("connections.process_path", md.ProcessPath)
	field("connections.id", c.ID)
	return lines
}

func (m *Model) renderConnectionDetail(base string) (string, []hitRegion) {
	if m.connections.detailViewport == nil {
		v := viewport.New()
		m.connections.detailViewport = &v
	}
	v := m.connections.detailViewport
	active := m.detailActive()
	if m.focus == "conn.close" && !m.canCloseDetail() {
		m.focus = "conn.back"
	}
	w := min(66, max(1, m.width-2))
	x := (m.width - w) / 2
	wide := m.width >= 100
	if wide {
		w = min(w, m.width/2)
		x = m.width - w - 2
	}
	if w < 18 || m.height < 9 {
		m.focus = "conn.back"
		surface := m.newInspectorSurface(hitRegion{X: x, Y: m.height / 2, W: w, H: 1})
		m.connections.detailBounds = surface.bounds
		surface.put(0, 0, "×")
		return surface.render(base), []hitRegion{surface.screen(hitRegion{ID: "conn.back", W: w, H: 1}.iconHelp("tooltip.closeDetail"))}
	}
	inner := w - 2*modalPaddingX
	document := m.connectionDetailLines(inner, active)
	// Six rows frame the scrolling fields: borders, title, separator,
	// and a fixed action row with one row of breathing room.
	h := min(len(document)+6, m.height-2)
	y := (m.height - h) / 2
	if wide {
		y = m.height - h - 2
	}
	surface := m.newInspectorSurface(hitRegion{X: x, Y: y, W: w, H: h})
	m.connections.detailBounds = surface.bounds
	v.SetWidth(inner)
	v.SetHeight(h - 6)
	v.SetContentLines(document)
	button := func(id, label string, kind buttonKind) footerButton {
		return footerButton{id, label, buttonOptions{Kind: kind, Surface: inspectorBackground, Compact: true,
			Focused: m.focus == id, Hovered: m.hover == id, Plain: m.buttonPlain()}}
	}
	back := button("conn.back", "×", buttonIcon)
	closeButton := renderButton(back.label, back.options)
	closeWidth := ansi.StringWidth(closeButton)
	heading := cellPad(m.tr("connections.details"), inner-closeWidth) + closeButton
	surface.put(modalPaddingX, 1, heading)
	surface.divider(2)
	for i, line := range strings.Split(v.View(), "\n") {
		surface.put(modalPaddingX, 3+i, cellCrop(line, inner))
	}
	hits := []hitRegion{surface.screen(hitRegion{ID: "conn.back", X: w - modalPaddingX - closeWidth, Y: 1, W: closeWidth, H: 1}.iconHelp("tooltip.closeDetail"))}
	arrow := ""
	if !v.AtTop() || !v.AtBottom() {
		arrow = "↓"
		if v.AtBottom() {
			arrow = "↑"
		} else if !v.AtTop() {
			arrow = "↕"
		}
	}
	if m.canCloseDetail() {
		footer := renderFooterButtons(inner, button("conn.close", m.tr("connections.close"), buttonDanger))
		hits = append(hits, surface.putBlock(modalPaddingX, h-2, footer)...)
	}
	if arrow != "" {
		surface.put(w-modalPaddingX-1, h-3, themed(arrow, muted, inspectorBackground, false))
	}
	return surface.render(base), hits
}
