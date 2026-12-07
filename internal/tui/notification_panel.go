package tui

import (
	"fmt"
	"image"
	"strings"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// A single notification keeps its own scroll position until the reader returns.
type notificationPanel struct {
	open     bool
	detailID uint64
	viewport viewport.Model
	pointer  *image.Point
	targets  []layout.Region
	bounds   layout.Region
	contentY int
}

func (p *notificationPanel) show(id uint64) {
	p.pointer = nil
	p.open, p.detailID = true, id
	p.viewport = viewport.New()
}
func (p *notificationPanel) dismiss() { *p = notificationPanel{} }

func (p *notificationPanel) key(msg tea.KeyPressMsg) string {
	switch msg.String() {
	case "ctrl+n": // The viewport otherwise interprets Ctrl+N as scroll down.
		return ""
	case "esc", "q":
		return "notification.panel.close"
	case "x", "delete", "backspace":
		if p.bounds.H == 1 {
			return ""
		}
		fallthrough
	case "enter", "space", " ":
		if len(p.targets) == 1 {
			return p.targets[0].ID
		}
	case "home":
		p.viewport.GotoTop()
	case "end":
		p.viewport.GotoBottom()
	default:
		p.viewport, _ = p.viewport.Update(msg)
	}
	return ""
}

func (p *notificationPanel) mouse(msg tea.MouseMsg) string {
	point := msg.Mouse()
	position := image.Pt(point.X, point.Y)
	p.pointer = &position
	inside := point.X >= p.bounds.X && point.X < p.bounds.X+p.bounds.W && point.Y >= p.bounds.Y && point.Y < p.bounds.Y+p.bounds.H
	_, click := msg.(tea.MouseClickMsg)
	if !inside {
		if click && point.Button == tea.MouseLeft {
			return "notification.panel.close"
		}
		return ""
	}
	if _, wheel := msg.(tea.MouseWheelMsg); wheel {
		p.viewport, _ = p.viewport.Update(msg)
		return ""
	}
	if !click || point.Button != tea.MouseLeft {
		return ""
	}
	return p.actionAtPointer()
}

func (p *notificationPanel) actionAtPointer() string {
	if p.pointer != nil {
		for _, target := range p.targets {
			if p.pointer.In(image.Rect(target.X, target.Y, target.X+target.W, target.Y+target.H)) {
				return target.ID
			}
		}
	}
	return ""
}

func (p *notificationPanel) render(items []notificationItem, width, height int, locale i18n.Localizer, plain ...bool) (string, []layout.Region) {
	options := dashboardOptions{Locale: locale, PlainButtons: len(plain) > 0 && plain[0], Hover: p.actionAtPointer()}
	view, targets := p.renderContents(items, width, height, options)
	// A scroll, resize or replacement can move another card under a stationary pointer.
	if hovered := p.actionAtPointer(); hovered != options.Hover {
		options.Hover = hovered
		return p.renderContents(items, width, height, options)
	}
	return view, targets
}

func (p *notificationPanel) renderContents(items []notificationItem, width, height int, options dashboardOptions) (string, []layout.Region) {
	p.targets = nil
	if !p.open || len(items) == 0 || width <= 0 || height <= 0 {
		p.bounds = layout.Region{}
		p.viewport.GotoTop()
		return "", nil
	}

	// Match the Toast right edge. Compact layouts expand below the page
	// title, keeping the menu and footer available as points of reference.
	right := 2
	if sidebarVisible(width, height) {
		right = 3
	}
	if width < 24 {
		right = 0
	}
	w := min(maxNotificationWidth, width-2*right)
	x, y := width-right-w, 1
	if width < 100 || height < 24 {
		y = min(2, max(1, height-6), height-1)
	}
	maxHeight := max(8, height/2)
	maxHeight = min(maxHeight, height-y-1)
	p.bounds = layout.Region{X: x, Y: y, W: w, H: maxHeight}
	if w < 20 || maxHeight < 5 {
		options.Focus, options.Hover = "notification.panel.close", ""
		button := notificationButton(options.Focus, "‹", components.ButtonIcon, w, options)
		if w < 5 {
			button = theme.Render("‹", theme.Foreground, theme.Raised, false)
		}
		buttonWidth := ansi.StringWidth(button)
		p.bounds = layout.Region{X: width - right - buttonWidth, Y: y, W: buttonWidth, H: 1}
		p.targets = []layout.Region{layout.Region{ID: options.Focus, X: p.bounds.X, Y: y, W: buttonWidth, H: 1}.WithTooltip("tooltip.closeDetail")}
		return button, p.targets
	}
	for _, item := range items {
		if item.ID == p.detailID {
			return p.renderDetail(item, options.Locale, options)
		}
	}
	return "", nil
}

func (p *notificationPanel) renderDetail(item notificationItem, locale i18n.Localizer, options dashboardOptions) (string, []layout.Region) {
	paint := notificationPaint(item.Kind)
	body, extra := notificationBody(item, locale, ""), notificationExtra(item)
	prefix := ""
	if paint.marker != "" {
		prefix = theme.Render(paint.marker+" ", paint.signal, paint.background, false)
	}
	prefixWidth := ansi.StringWidth(prefix)
	id := fmt.Sprintf("notification.panel.dismiss.%d", item.ID)
	close := paint.button(id, "×", components.ButtonFlatLabel, p.bounds.W, options)
	closeWidth := ansi.StringWidth(close)
	w := min(p.bounds.W, max(minNotificationWidth, 4+prefixWidth+max(lipgloss.Width(body), lipgloss.Width(extra))+closeWidth))
	p.bounds.X += p.bounds.W - w
	p.bounds.W = w
	inner := w - 4
	readingWidth := inner - closeWidth - prefixWidth
	if extra != "" {
		body += "\n\n" + extra
	}
	lines := notificationLines(body, readingWidth, readingWidth)
	for i := range lines {
		if i == 0 {
			lines[i] = prefix + lines[i]
		} else {
			lines[i] = strings.Repeat(" ", prefixWidth) + lines[i]
		}
	}
	p.bounds.H = min(p.bounds.H, 2+len(lines))
	p.contentY = p.bounds.Y + 1
	p.viewport.SetWidth(inner - closeWidth)
	p.viewport.SetHeight(p.bounds.H - 2)
	p.viewport.SetContentLines(lines)

	rows := strings.Split(p.viewport.View(), "\n")
	rows[0] = layout.Pad(rows[0], p.viewport.Width()) + close
	p.targets = append(p.targets, layout.Region{ID: id, X: p.bounds.X + 2 + p.viewport.Width(), Y: p.contentY, W: closeWidth, H: 1}.WithTooltip("tooltip.dismissNotice"))
	blank := theme.Render(strings.Repeat(" ", w), paint.foreground, paint.background, false)
	for i, row := range rows {
		rows[i] = theme.Render("  "+layout.Pad(row, inner)+"  ", paint.foreground, paint.background, false)
	}
	arrow := p.scrollIndicator()
	bottom := theme.Render(strings.Repeat(" ", w-ansi.StringWidth(arrow)-2)+arrow+"  ", paint.foreground, paint.background, false)
	return blank + "\n" + strings.Join(rows, "\n") + "\n" + bottom, p.targets
}

func (p *notificationPanel) scrollIndicator() string {
	switch {
	case !p.viewport.AtTop() && !p.viewport.AtBottom():
		return "↕"
	case !p.viewport.AtBottom():
		return "↓"
	case !p.viewport.AtTop():
		return "↑"
	}
	return ""
}
