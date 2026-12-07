package tui

import (
	"strings"
	"time"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/termtext"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/connections"
	"github.com/nelvko/lazyclash/internal/tui/theme"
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
	inside := func(h layout.Region) bool {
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
	status, statusColor := tr("connections.inactive_detail"), theme.Muted
	rate := connections.Rate{Upload: -1, Download: -1}
	now := m.connectionObservedAt()
	if m.connections.detailHistorical {
		status = tr("connections.archived")
		now = m.connections.detailClosedAt
	} else if active {
		status, statusColor = tr("connections.active"), theme.Success
		rate = m.connections.capture.LiveRate(c.ID)
		if request, ok := m.connections.closeRequests[c.ID]; ok && request.start.Equal(c.Start) {
			status, statusColor = tr("connections.close_requested"), theme.Muted
		}
	}
	lines := strings.Split(layout.Wrap(connections.Destination(c), width), "\n")
	lines = append(lines, strings.Split(layout.Wrap(theme.Render(status, statusColor, inspectorBackground, false), width), "\n")...)
	if m.failure != "" && m.notification.operation.Key == notificationKey("connection.close", c.ID) {
		lines = append(lines, strings.Split(layout.Wrap(theme.Render(layout.Clean(m.failure), theme.Error, inspectorBackground, false), width), "\n")...)
	}
	lines = append(lines, "")
	labelWidth := max(ansi.StringWidth(tr("connections.network_inbound")), ansi.StringWidth(tr("connections.closed_observed")))
	field := func(key, value string) {
		if width-labelWidth < 10 {
			lines = append(lines, strings.Split(layout.Wrap(theme.Render(tr(key), theme.Muted, inspectorBackground, false), width), "\n")...)
			lines = append(lines, strings.Split(layout.Wrap(connections.Text(value), width), "\n")...)
			return
		}
		label := layout.Pad(tr(key), labelWidth)
		for i, part := range strings.Split(layout.Wrap(connections.Text(value), width-labelWidth-2), "\n") {
			if i != 0 {
				label = strings.Repeat(" ", labelWidth)
			}
			lines = append(lines, theme.Render(label, theme.Muted, inspectorBackground, false)+"  "+part)
		}
	}
	md := c.Metadata
	field("connections.chain", connections.Chain(c))
	field("connections.rule", connections.Rule(c))
	field("connections.network_inbound", md.Network+" / "+md.Type)
	field("connections.process", md.Process)
	field("connections.source", connections.Address(md.SourceIP, md.SourcePort))
	field("connections.resolved_ip", md.DestinationIP)
	lines = append(lines, "")
	field("connections.download_speed", termtext.Rate(rate.Download))
	field("connections.upload_speed", termtext.Rate(rate.Upload))
	field("connections.download_total", termtext.Bytes(c.Download))
	field("connections.upload_total", termtext.Bytes(c.Upload))
	if m.connections.detailHistorical {
		lines = append(lines, strings.Split(layout.Wrap(theme.Render(tr("connections.archived_hint"), theme.Muted, inspectorBackground, false), width), "\n")...)
	}
	lines = append(lines, "")
	field("connections.duration", connections.Duration(c, now))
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

func (m *Model) renderConnectionDetail(base string) (string, []layout.Region) {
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
		surface := m.newInspectorSurface(layout.Region{X: x, Y: m.height / 2, W: w, H: 1})
		m.connections.detailBounds = surface.Bounds
		surface.Put(0, 0, "×")
		return surface.Render(base), []layout.Region{surface.Screen(layout.Region{ID: "conn.back", W: w, H: 1}.WithTooltip("tooltip.closeDetail"))}
	}
	inner := w - 2*components.DialogPadding
	document := m.connectionDetailLines(inner, active)
	// Six rows frame the scrolling fields: borders, title, separator,
	// and a fixed action row with one row of breathing room.
	h := min(len(document)+6, m.height-2)
	y := (m.height - h) / 2
	if wide {
		y = m.height - h - 2
	}
	surface := m.newInspectorSurface(layout.Region{X: x, Y: y, W: w, H: h})
	m.connections.detailBounds = surface.Bounds
	v.SetWidth(inner)
	v.SetHeight(h - 6)
	v.SetContentLines(document)
	button := func(id, label string, kind components.ButtonKind) components.FooterButton {
		return components.FooterButton{ID: id, Label: label, Options: components.ButtonOptions{Kind: kind, Surface: inspectorBackground, Compact: true,
			Focused: m.focus == id, Hovered: m.hover == id, Plain: m.buttonPlain()}}
	}
	back := button("conn.back", "×", components.ButtonIcon)
	closeButton := components.Button(back.Label, back.Options)
	closeWidth := ansi.StringWidth(closeButton)
	heading := layout.Pad(m.tr("connections.details"), inner-closeWidth) + closeButton
	surface.Put(components.DialogPadding, 1, heading)
	surface.Divider(2)
	for i, line := range strings.Split(v.View(), "\n") {
		surface.Put(components.DialogPadding, 3+i, layout.Crop(line, inner))
	}
	hits := []layout.Region{surface.Screen(layout.Region{ID: "conn.back", X: w - components.DialogPadding - closeWidth, Y: 1, W: closeWidth, H: 1}.WithTooltip("tooltip.closeDetail"))}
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
		footer := components.FooterButtons(inner, button("conn.close", m.tr("connections.close"), components.ButtonDanger))
		hits = append(hits, surface.PutBlock(components.DialogPadding, h-2, footer)...)
	}
	if arrow != "" {
		surface.Put(w-components.DialogPadding-1, h-3, theme.Render(arrow, theme.Muted, inspectorBackground, false))
	}
	return surface.Render(base), hits
}
