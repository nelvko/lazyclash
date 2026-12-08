package proxies

import (
	"fmt"
	"image"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func (m *Frame) DelayLabel(group, node string) (label, foreground string, alignToIcon bool) {
	if !m.Testable(group, node) {
		return "—", theme.Muted, false
	}
	sample := m.Delay(group, node)
	switch state := m.NodeTestState(group, node); state {
	case "testing", "queued":
		label, foreground := IconDelayQueued, theme.Muted
		if state == "testing" {
			label, foreground = m.Spinner, theme.ProxyNodeEmphasizedBlue
		}
		if sample.Last.Delay > 0 {
			label += " " + strconv.Itoa(sample.Last.Delay)
		}
		return label, foreground, true
	}
	r := sample.Result
	switch r.State {
	case "success":
		color := theme.Success
		if r.Delay >= 150 {
			color = theme.Warning
		}
		return strconv.Itoa(r.Delay), color, true
	case "timeout":
		return m.tr("proxies.timeout"), theme.Error, false
	case "failed":
		return m.tr("proxies.test_failed"), theme.Error, false
	case "error":
		return m.tr("proxies.test_error"), theme.Warning, false
	default:
		return components.IconTest, theme.Muted, false
	}
}

func proxyNodeForeground(foreground string, emphasized bool) string {
	if emphasized {
		switch foreground {
		case theme.Muted:
			return theme.ProxyNodeEmphasizedMeta
		case theme.ProxyCurrentMember:
			return theme.Foreground
		case theme.Accent:
			return theme.ProxyNodeEmphasizedBlue
		case theme.Error:
			return theme.ProxyNodeEmphasizedError
		case theme.Success:
			return theme.ProxyNodeEmphasizedFast
		case theme.Warning:
			return theme.ProxyNodeEmphasizedSlow
		}
	}
	return foreground
}

type nodeLayout struct {
	card, delay, reference         layout.Region
	value, color                   string
	nameWidth, metaWidth           int
	delayEnabled, referenceEnabled bool
}

const NodeInset = 2 // The rail and keyboard focus marker occupy the left inset.

func (m *Frame) layoutNode(gi, ni, width, padding int) nodeLayout {
	const gap = 1
	group := m.Snapshot.Groups[gi]
	node := group.All[ni]
	rightPad := min(NodeInset, max(0, width-NodeInset))
	right := width - rightPad
	contentWidth := max(0, right-NodeInset)
	nodeLayout := nodeLayout{
		card:      layout.Region{ID: fmt.Sprintf("node.%d.%d", gi, ni), W: width, H: CardHeight(padding)},
		nameWidth: contentWidth, metaWidth: contentWidth,
	}
	if contentWidth < 2 {
		return nodeLayout
	}

	// Keep room for the name on narrow screens. The actual value takes only
	// the cells it displays, and the summary has its own width budget.
	testable := m.Testable(group.Name, node)
	value, color, alignToIcon := m.DelayLabel(group.Name, node)
	if m.Busy && m.Model.PendingGroup == group.Name && m.Model.PendingNode == node {
		value, color, alignToIcon = m.tr("proxies.switching"), theme.Accent, false
	}
	// The spinner and the final digit share the arrow's column.
	// Their trailing padding belongs to the card's hit region.
	iconWidth := min(ansi.StringWidth(components.IconTest), contentWidth/2)
	nodeLayout.value, nodeLayout.color = layout.Crop(value, contentWidth/2), color
	valueWidth := ansi.StringWidth(nodeLayout.value)
	delayWidth := valueWidth
	if alignToIcon {
		delayWidth += iconWidth - 1
	}
	nodeLayout.delay = layout.Region{ID: fmt.Sprintf("proxies.delay.%d.%d", gi, ni), X: right - delayWidth, Y: padding, W: valueWidth, H: 1}
	if nodeLayout.value == components.IconTest {
		nodeLayout.delay = nodeLayout.delay.WithTooltip("tooltip.testLatency")
		nodeLayout.delay.Tooltip.Owner = nodeLayout.card.ID
	}
	nodeLayout.nameWidth = contentWidth - delayWidth - gap
	nodeLayout.card.W = nodeLayout.delay.X

	ready := m.Ready() && !m.Busy && !m.Quitting
	delaySupported := m.DelayBackend != nil
	nodeLayout.delayEnabled = ready && delaySupported && testable
	if m.canBrowseReference(group.Name, node) {
		arrowWidth := ansi.StringWidth(IconEnterGroup)
		referenceWidth := max(arrowWidth, iconWidth)
		nodeLayout.reference = layout.Region{ID: fmt.Sprintf("proxies.reference.%d.%d", gi, ni), X: right - referenceWidth, Y: padding + 1, W: arrowWidth, H: 1}
		nodeLayout.reference = nodeLayout.reference.WithTooltip("tooltip.openGroup")
		nodeLayout.metaWidth = contentWidth - referenceWidth - gap
		nodeLayout.referenceEnabled = ready
		nodeLayout.card.W = min(nodeLayout.card.W, nodeLayout.reference.X)
	}
	return nodeLayout
}

func (m *Frame) Node(gi, ni, width int) layout.Block {
	g := m.Snapshot.Groups[gi]
	node := g.All[ni]
	padding := m.CardPadding()
	nodeLayout := m.layoutNode(gi, ni, width, padding)
	id := nodeLayout.card.ID
	selected := g.Now == node && g.Type != "LoadBalance" && g.Type != "Relay"
	hovered := m.Hover != "" && (m.Hover == id || m.Hover == nodeLayout.reference.ID || m.Hover == nodeLayout.delay.ID)
	dark := m.Theme == preferences.ThemeDark
	surface := theme.GridCardBackground
	if selected {
		surface = theme.ProxyNodeSelectedBackground
	} else if hovered {
		surface = theme.Raised
		if !dark {
			surface = theme.ButtonHoverBackground
		}
	}
	emphasized := dark && (selected || hovered)
	focused := CardFocus(m.Focus) == id
	prefix := proxyFocusMarker(focused)
	rail, railColor, railSurface := " ", theme.Accent, surface
	if selected {
		rail = "▌"
		if padding > 0 {
			// Paint the inner half against the card while retaining the plain-text marker.
			railColor, railSurface = theme.Background, theme.Accent
		}
	}
	edge := theme.Render(rail, railColor, railSurface, false)
	actionIconColor := func(target layout.Region, enabled bool) string {
		if enabled && m.Hover == target.ID {
			return theme.Accent
		}
		return theme.Muted
	}
	color := proxyNodeForeground(nodeLayout.color, emphasized)
	if nodeLayout.value == components.IconTest {
		color = actionIconColor(nodeLayout.delay, nodeLayout.delayEnabled)
		if !hovered && !focused {
			nodeLayout.value = strings.Repeat(" ", nodeLayout.delay.W)
		}
	}
	name := layout.Clean(node)
	if nodeLayout.nameWidth > 0 && ansi.StringWidth(name) > nodeLayout.nameWidth {
		nodeLayout.card.Tooltip = layout.Tooltip{
			Owner: id, Text: name,
			TextAnchor: image.Rect(NodeInset, padding, NodeInset+nodeLayout.nameWidth, padding+1),
		}
	}
	nameLabel := lipgloss.NewStyle().Bold(true).Render(name)
	line := edge + theme.Render(prefix, theme.Focus, surface, false) + theme.Render(layout.Pad(nameLabel, nodeLayout.nameWidth), theme.Foreground, surface, false)
	if nodeLayout.delay.W > 0 {
		line += theme.Render(" "+nodeLayout.value, color, surface, false)
	}
	metaColor := proxyNodeForeground(theme.Muted, emphasized)
	metadata, currentMember := m.NodeMeta(g.Name, node)
	label := layout.Clean(metadata)
	if currentMember != "" {
		label += theme.Render(layout.Clean(currentMember), proxyNodeForeground(theme.ProxyCurrentMember, emphasized), surface, false)
	}
	meta := edge + theme.Render(" "+layout.Pad(label, nodeLayout.metaWidth), metaColor, surface, false)
	if nodeLayout.reference.W > 0 {
		arrowColor := actionIconColor(nodeLayout.reference, nodeLayout.referenceEnabled)
		if nodeLayout.referenceEnabled && m.Focus == id && m.Hover != nodeLayout.reference.ID {
			arrowColor = theme.Foreground
		}
		meta += theme.Render(" ", metaColor, surface, false) + theme.Render(IconEnterGroup, arrowColor, surface, false)
	}
	b := layout.Block{Lines: make([]string, CardHeight(padding))}
	b.Lines[padding] = theme.Render(layout.Pad(line, width), theme.Foreground, surface, false)
	b.Lines[padding+1] = theme.Render(layout.Pad(meta, width), theme.Foreground, surface, false)
	if padding > 0 {
		b.Lines[0], b.Lines[len(b.Lines)-1] = proxyCardEdges(width, surface, selected, m.Dim)
	}
	// Keep the primary region first for keyboard navigation. The remaining
	// cells select the card, except for the two inline actions.
	b.Targets = append(b.Targets, nodeLayout.card)
	for y := range b.Lines {
		x := nodeLayout.card.W
		action, enabled := layout.Region{}, false
		switch y {
		case padding:
			action, enabled = nodeLayout.delay, nodeLayout.delayEnabled
		case padding + 1:
			action, enabled = nodeLayout.reference, nodeLayout.referenceEnabled
		}
		if action.W > 0 {
			if action.X > x {
				b.Targets = append(b.Targets, layout.Region{ID: id, X: x, Y: y, W: action.X - x, H: 1})
			}
			if enabled {
				b.Targets = append(b.Targets, action)
			}
			x = action.X + action.W
		}
		if x < width {
			b.Targets = append(b.Targets, layout.Region{ID: id, X: x, Y: y, W: width - x, H: 1})
		}
	}
	return b
}

func proxyCardEdges(width int, surface string, selected, dimmed bool) (top, bottom string) {
	if dimmed {
		// The monochrome backdrop would turn the shaped edges into solid text.
		blank := strings.Repeat(" ", width)
		return blank, blank
	}
	// Mirror the face and its half-width rail around the two text rows.
	if selected && width > 0 {
		top = theme.Render("▗", theme.Accent, theme.Background, false)
		bottom = theme.Render("▝", theme.Accent, theme.Background, false)
		width--
	}
	top += theme.Render(strings.Repeat("▄", width), surface, theme.Background, false)
	bottom += theme.Render(strings.Repeat("▀", width), surface, theme.Background, false)
	return top, bottom
}

// For a padded card, the full-height primary region includes both text rows.
// The other regions for that card only matter for mouse input.
