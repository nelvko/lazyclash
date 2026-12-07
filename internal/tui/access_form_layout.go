package tui

import (
	"cmp"
	"errors"
	"strings"

	"charm.land/bubbles/v2/textarea"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func (m *Model) accessInputBlock(id string, width int, compact bool) layout.Block {
	p := &m.ports
	input := p.field(id)
	if p.focus == id {
		input.Focus()
	} else {
		input.Blur()
	}
	options := components.InputFieldOptions{
		ID: id, ClearID: id + ".clear", Width: width, Compact: compact, Surface: modalBackground,
		Focused: p.focus == id, Invalid: input.Err != nil, ClearFocused: p.focus == id+".clear",
	}
	if p.kind == "proxy" {
		options.ClearGlyph = "×"
	}
	trailingWidth := 0
	if id == bindAddressID && len(p.access.bindMenu.items) > 0 {
		arrow := "▾"
		if p.access.bindMenu.open {
			arrow = "▴"
		}
		trigger := components.Button(arrow, components.ButtonOptions{Kind: components.ButtonIcon, Compact: true, Focused: p.focus == bindMenuID, Surface: modalBackground, Plain: m.buttonPlain()})
		trailingWidth = ansi.StringWidth(trigger)
		options.Trailing = layout.Block{
			Lines:   []string{trigger},
			Targets: []layout.Region{layout.Region{ID: bindMenuID, W: trailingWidth, H: 1}.WithTooltip("access.bindChoose")},
		}
	}
	*input = components.PrepareInput(*input, components.InputFieldTextWidth(width, trailingWidth, true), modalBackground, input.Err != nil)
	return components.InputField(*input, options)
}

func (m *Model) accessFieldBlock(id, label string, width int) layout.Block {
	field := m.accessFieldLabel(id, label, width)
	field.Append(m.accessInputBlock(id, width, false))
	return field
}

var controllerYAMLKeys = map[string]string{
	"ports.address": "external-controller", "ports.secret": "secret", "ports.https": "external-controller-tls",
	"ports.cert": "tls.certificate", "ports.key": "tls.private-key",
	"ports.origins": "external-controller-cors.allow-origins", "ports.private": "external-controller-cors.allow-private-network",
	"ports.mark": "external-controller-routing-mark", "ports.doh": "external-doh-server",
}

func (m *Model) accessFieldLabel(id, label string, width int) layout.Block {
	help := controllerYAMLKeys[id]
	if id == controlEnabledID {
		help = m.tr("access.controlEnabled.tooltip")
	}
	if id == allowLANID {
		help = m.tr("settings.allowLAN.tooltip")
	}
	if help == "" {
		return layout.Block{Lines: strings.Split(layout.Wrap(theme.Render(label, theme.Foreground, modalBackground, false), width), "\n")}
	}
	tip := layout.Tooltip{Owner: id, Text: help}
	return tooltipLabel(tip, label, dashboardOptions{tooltips: &m.tooltip}, modalBackground, width)
}

func appendAccessFields(d *wizardDocument, gap int, fields ...layout.Block) {
	row := components.Join(gap, fields...)
	for _, hit := range row.Targets {
		hit.Y += len(d.lines)
		d.targets = append(d.targets, hit)
	}
	d.lines = append(d.lines, row.Lines...)
}

func (m *Model) accessEdit(d *wizardDocument) {
	switch m.ports.kind {
	case "lan", "rules":
		m.drawNetworkAccess(d)
	case "auth":
		m.proxyAuthEdit(d)
	case "proxy":
		d.line(theme.Render(m.tr("access.proxyHint"), theme.Muted, modalBackground, false))
		d.space()
		fields := m.ports.visibleProxyFields()
		framed := d.width >= 48 && m.height >= 36
		m.accessPortGroup(d, m.tr("access.standard"), fields[:3], framed)
		if len(fields) > 3 {
			d.space()
			if framed {
				d.space()
			}
			m.accessPortGroup(d, m.tr("access.transparent"), fields[3:], framed)
		}
		if m.height >= 22 {
			d.space()
		}
	case "control":
		m.accessControlFields(d)
	}
}

// Disclosure headings and fixed groups share the same rule. The whole
// disclosure row, including its rule, is a mouse target.
func (m *Model) accessSection(d *wizardDocument, title, id string) bool {
	expanded := m.ports.access.sections[id]
	color := theme.Accent
	if id != "" {
		marker := "▸ "
		if expanded {
			marker = "▾ "
		}
		title = marker + title
		if m.ports.focus == id {
			title = "› " + title
			color = theme.Focus
		} else {
			title = "  " + title
		}
		d.targets = append(d.targets, layout.Region{ID: id, Y: len(d.lines), W: d.width, H: 1})
	}
	line := theme.Render(lipgloss.NewStyle().Bold(true).Render(title), color, modalBackground, false)
	if n := d.width - ansi.StringWidth(title); n > 2 {
		line += theme.Render("  "+strings.Repeat("─", n-2), theme.Divider, modalBackground, false)
	}
	d.lines = append(d.lines, layout.Crop(line, d.width))
	return expanded
}

func (m *Model) proxyPortTooltip(id string) layout.Tooltip {
	key := accessKey(id) + ".tooltip"
	switch id {
	case "ports.mixed", "ports.socks":
	case "ports.redir", "ports.tproxy":
		if !m.ports.proxyPortPlatformKnown() {
			key += ".unknownPlatform"
		}
	default:
		return layout.Tooltip{}
	}
	return layout.Tooltip{Owner: id, Text: m.tr(key)}
}

func (m *Model) accessPortGroup(d *wizardDocument, title string, ids []string, framed bool) {
	m.accessSection(d, title, "")
	if m.height >= 22 {
		d.space()
	}
	const gap = 1
	inputWidth := min(15, d.width/2-1)
	if framed {
		inputWidth = 18
	}
	captionWidth := d.width - inputWidth - gap
	original := accessValues(m.ports.current)
	for i, id := range ids {
		label := m.tr(accessKey(id))
		if framed {
			label = "  " + label
		}
		var caption layout.Block
		if tip := m.proxyPortTooltip(id); tip.Text != "" {
			caption = tooltipLabel(tip, label, dashboardOptions{tooltips: &m.tooltip}, modalBackground, captionWidth)
		} else {
			caption.Lines = strings.Split(layout.Wrap(label, captionWidth), "\n")
		}
		caption.Lines[0] = layout.Pad(caption.Lines[0], captionWidth)
		var aligned layout.Block
		if framed {
			aligned.Blank() // Align the label and tooltip with the value inside the frame.
		}
		aligned.Append(caption)
		appendAccessFields(d, gap, aligned, m.accessInputBlock(id, inputWidth, !framed))
		if message := m.ports.proxyFieldError(id); message != "" {
			d.lines = append(d.lines, strings.Split(lipgloss.NewStyle().Width(d.width).Align(lipgloss.Right).Foreground(lipgloss.Color(theme.Error)).Render(message), "\n")...)
		} else if next := strings.TrimSpace(m.ports.field(id).Value()); next != original[id] {
			showPort := func(port string) string {
				if port == "" || port == "0" {
					return m.tr("access.disabled")
				}
				return port
			}
			if from, to := showPort(original[id]), showPort(next); from != to {
				d.line(theme.Render(from+" → "+to, theme.Muted, modalBackground, false))
			}
		}
		if id == strings.TrimSuffix(m.ports.focus, ".clear") {
			d.focusedRowEnd = len(d.lines)
		}
		if !framed && m.height >= 26 && i+1 < len(ids) {
			d.space()
		}
	}
}

func (m *Model) accessControlSwitch(d *wizardDocument, id, label string, on bool) {
	face := (components.Switch{On: on}).View(components.SwitchOptions{Surface: modalBackground, Focused: m.ports.focus == id, Plain: m.buttonPlain()})
	width := d.width - ansi.StringWidth(face) - 1
	caption := m.accessFieldLabel(id, label, width)
	y := len(d.lines)
	if len(caption.Lines) == 1 {
		caption.Lines[0] = layout.Pad(caption.Lines[0], width) + " " + face
	} else {
		caption = m.accessFieldLabel(id, label, d.width)
		caption.Lines = append(caption.Lines, face)
	}
	appendAccessFields(d, 0, caption)
	d.targets = append(d.targets, layout.Region{ID: id, Y: y, W: d.width, H: len(d.lines) - y})
}

func (m *Model) accessControlFields(d *wizardDocument) {
	p := &m.ports
	d.disabled = func(id string) bool {
		return id == "ports.save" && !p.controlDraftChanged()
	}
	private := p.access.private
	var saved map[string]string
	if !p.access.controlEnabled {
		saved = accessValues(p.current)
		saved["ports.secret"] = p.access.savedSecret
		private = p.current.AllowPrivateNetwork
		saved["ports.private"] = m.tr("dashboard.control.off")
		if private {
			saved["ports.private"] = m.tr("dashboard.control.on")
		}
	}
	value := func(id string) string {
		if input := p.field(id); input != nil {
			return input.Value()
		}
		if area := p.textarea(id); area != nil {
			return area.Value()
		}
		return saved[id]
	}
	field := func(id string, width int) layout.Block {
		label := m.tr(accessKey(id))
		if p.access.controlEnabled {
			return m.accessFieldBlock(id, label, width)
		}
		block := m.accessFieldLabel(id, label, width)
		display := cmp.Or(saved[id], m.tr("access.unset"))
		for line := range strings.SplitSeq(display, "\n") {
			block.Lines = append(block.Lines, strings.Split(layout.Wrap(theme.Render(layout.Clean(line), theme.Muted, modalBackground, false), width), "\n")...)
		}
		return block
	}
	copyField := func(id, copyID string) {
		if p.access.controlEnabled {
			m.accessControlCopyField(d, id, copyID)
			return
		}
		appendAccessFields(d, 0, field(id, d.width))
		if p.canCopyAccessValue(copyID) {
			appendAccessFields(d, 0, m.accessCopyButton(copyID))
		}
	}
	pair := func(left, right string) {
		const gap = 2
		if d.width >= 58 {
			width := (d.width - gap) / 2
			appendAccessFields(d, gap, field(left, width), field(right, d.width-width-gap))
		} else {
			appendAccessFields(d, 0, field(left, d.width))
			appendAccessFields(d, 0, field(right, d.width))
		}
	}
	section := func(id, summary string) bool {
		d.space()
		title := m.tr(accessKey(id))
		if p.access.sections[id] {
			return m.accessSection(d, title, id)
		}
		summary = layout.Clean(summary)
		if ansi.StringWidth(title+" · "+summary)+4 <= d.width {
			return m.accessSection(d, title+" · "+summary, id)
		}
		m.accessSection(d, title, id)
		d.line(theme.Render(summary, theme.Muted, modalBackground, false))
		d.targets[len(d.targets)-1].H = len(d.lines) - d.targets[len(d.targets)-1].Y
		return false
	}
	m.accessControlSwitch(d, controlEnabledID, m.tr(accessKey(controlEnabledID)), p.access.controlEnabled)
	if !p.access.controlEnabled {
		d.line(theme.Render(m.tr("access.controlReadOnly"), theme.Muted, modalBackground, false))
	}
	d.space()
	copyField("ports.address", "ports.copyHTTPControl")
	copyField("ports.secret", "ports.copyControlSecret")
	if section("ports.tlsSection", cmp.Or(strings.TrimSpace(value("ports.https")), m.tr("access.unset"))) {
		copyField("ports.https", "ports.copyHTTPSControl")
		appendAccessFields(d, 0, field("ports.cert", d.width))
		appendAccessFields(d, 0, field("ports.key", d.width))
	}
	origins := 0
	allOrigins := false
	for line := range strings.SplitSeq(value("ports.origins"), "\n") {
		if origin := strings.TrimSpace(line); origin != "" {
			origins++
			allOrigins = allOrigins || origin == "*"
		}
	}
	cors := m.tr("access.originCount", origins)
	if allOrigins {
		cors = "*"
	} else if origins == 1 {
		cors = m.tr("access.oneOrigin")
	}
	if private {
		cors += " · " + m.tr("access.private")
	}
	if section("ports.corsSection", cors) {
		if p.access.controlEnabled {
			appendAccessFields(d, 0, m.accessFieldLabel("ports.origins", m.tr("access.origins"), d.width))
			m.accessTextarea(d, "ports.origins", false)
			m.accessControlSwitch(d, "ports.private", m.tr("access.private"), p.access.private)
		} else {
			appendAccessFields(d, 0, field("ports.origins", d.width))
			appendAccessFields(d, 0, field("ports.private", d.width))
		}
	}
	var advanced []string
	if mark := strings.TrimSpace(value("ports.mark")); mark != "" && mark != "0" {
		advanced = append(advanced, m.tr("access.markSummary", mark))
	}
	if path := strings.TrimSpace(value("ports.doh")); path != "" {
		advanced = append(advanced, "DoH "+path)
	}
	if section("ports.advancedSection", cmp.Or(strings.Join(advanced, " · "), m.tr("access.unset"))) {
		pair("ports.mark", "ports.doh")
		d.line(theme.Render(m.tr("access.localHint"), theme.Muted, modalBackground, false))
	}
}

func (m *Model) accessControlCopyField(d *wizardDocument, fieldID, copyID string) {
	appendAccessFields(d, 0, m.accessFieldLabel(fieldID, m.tr(accessKey(fieldID)), d.width))
	action := m.accessCopyButton(copyID)
	const gap = 1
	var keyWidth int
	if fieldID == "ports.secret" {
		keyWidth = ansi.StringWidth(m.ports.field(fieldID).Value())
		random := m.accessTextAction(randomSecretID, m.tr("access.random"), theme.Accent, !m.busy)
		action = components.Join(gap, random, action)
	}
	inputWidth := d.width - gap - ansi.StringWidth(action.Lines[0])
	// Keep the actions below the key if they would clip its current value.
	if inputWidth >= 24 && components.InputFieldTextWidth(inputWidth, 0, true) >= keyWidth {
		var centered layout.Block
		centered.Blank()
		centered.Append(action)
		appendAccessFields(d, gap, m.accessInputBlock(fieldID, inputWidth, false), centered)
	} else {
		appendAccessFields(d, 0, m.accessInputBlock(fieldID, d.width, false))
		appendAccessFields(d, 0, action)
	}
}

func (m *Model) accessCopyButton(id string) layout.Block {
	return m.accessTextAction(id, m.tr("access.copyAddress"), theme.Accent, !m.busy && m.ports.canCopyAccessValue(id))
}

func (m *Model) accessTextAction(id, label, color string, enabled bool) layout.Block {
	button := components.Button(label, components.ButtonOptions{
		Kind: components.ButtonText, TextColor: color, Surface: modalBackground, Compact: true, Plain: m.buttonPlain(),
		Focused: m.ports.focus == id, Disabled: !enabled,
	})
	action := layout.Block{Lines: []string{button}}
	if enabled {
		action.Targets = []layout.Region{{ID: id, W: ansi.StringWidth(button), H: 1}}
	}
	return action
}

func newAccessTextarea(value, placeholder string, height int) *textarea.Model {
	v := textarea.New()
	v.ShowLineNumbers, v.Prompt, v.MaxHeight, v.MaxWidth = false, "", 0, 0
	v.CharLimit = 0
	v.EndOfBufferCharacter, v.Placeholder = ' ', placeholder
	v.SetHeight(height)
	v.SetValue(value)
	if v.Value() != value {
		v.Err = errors.New("textarea could not load the full list")
	}
	v.SetVirtualCursor(true)
	return &v
}

func (p *portsState) textarea(id string) *textarea.Model {
	if p.kind == "control" && !p.access.controlEnabled {
		return nil
	}
	if id == proxyAuthPrefixes && !p.access.auth.hasValidAccount() {
		return nil
	}
	return p.access.areas[id]
}

func (m *Model) accessTextarea(d *wizardDocument, id string, invalid bool) {
	p := &m.ports
	v := p.textarea(id)
	edge := theme.Border
	if p.focus == id {
		v.Focus()
		edge = theme.Accent
	} else {
		v.Blur()
	}
	if invalid {
		edge = theme.Error
	}
	base := lipgloss.NewStyle().Foreground(lipgloss.Color(theme.Foreground)).Background(lipgloss.Color(modalBackground))
	state := textarea.StyleState{Base: base, Text: base, CursorLine: base, Placeholder: base.Foreground(lipgloss.Color(theme.Muted))}
	v.SetStyles(textarea.Styles{Focused: state, Blurred: state, Cursor: textarea.CursorStyle{Color: lipgloss.Color(theme.Focus)}})
	v.SetWidth(d.width - 4)
	lines := components.InputFrame(strings.Split(v.View(), "\n"), d.width, edge, modalBackground)
	d.targets = append(d.targets, layout.Region{ID: id, Y: len(d.lines), W: d.width, H: len(lines)})
	d.lines = append(d.lines, lines...)
}
