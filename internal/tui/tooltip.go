package tui

import (
	"image"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const (
	tooltipIcon = "ⓘ"
)

// Each dialog uses the same owner as its Enter handler.
func (m *Model) tooltipFocus() string {
	if p := &m.notification.panel; p.open && len(p.targets) == 1 {
		return p.targets[0].ID
	}
	if m.ports.open {
		return m.ports.focus
	}
	if m.wizard.open || m.wizard.networkOpen {
		return m.wizard.focus
	}
	switch m.form {
	case "editor-preference", "source":
		return m.inputFocus
	case "profile-delete":
		return m.profilesUI.deleteFocus
	}
	return m.focus
}

func tooltipLabel(b layout.Tooltip, label string, o dashboardOptions, surface string, width int) layout.Block {
	lines := strings.Split(lipgloss.Wrap(label+" "+tooltipIcon, max(1, width), "/"), "\n")
	last := len(lines) - 1
	iconWidth := ansi.StringWidth(tooltipIcon)
	x := ansi.StringWidth(lines[last]) - iconWidth
	iconColor := theme.Muted
	if o.Hover == b.ID() {
		iconColor = theme.Accent
	}
	for y, line := range lines {
		if y == last {
			line = ansi.Cut(line, 0, x) + theme.Render(tooltipIcon, iconColor, surface, o.Dim)
		}
		lines[y] = theme.Render(line, theme.Foreground, surface, o.Dim)
	}
	block := layout.Block{Lines: lines}
	// Only the screen layout collects pointer targets. Keyboard navigation
	// measures the same labels without adding a stop for the icon.
	if o.tooltips != nil {
		block.Targets = []layout.Region{{ID: b.ID(), Tooltip: b, X: x, Y: last, W: iconWidth, H: 1}}
	}
	return block
}

type tooltipDelayMsg uint64

type tooltipState struct {
	anchors      []layout.Region // Visible icons in the current interactive layer.
	offscreen    layout.Region   // Focused icon outside the viewport, in body coordinates.
	pointer      layout.Region   // Its position must still match when the timer fires.
	generation   tooltipDelayMsg
	open         string // Icon ID, for both keyboard and mouse.
	keyboard     bool
	focusRequest string // One keyboard focus change, resolved against the next frame.
	bounds       layout.Region
}

func tooltipAnchor(targets []layout.Region, id string) layout.Region {
	for _, hit := range targets {
		if hit.ID == id && hit.Tooltip.Text != "" {
			return hit
		}
	}
	return layout.Region{}
}

func (t *tooltipState) focused(focus string) layout.Region {
	if t.offscreen.ID != "" && t.offscreen.Tooltip.Owner == focus {
		return t.offscreen
	}
	if hit := tooltipAnchor(t.anchors, focus); hit.ID != "" {
		return hit
	}
	// A field's own explanation takes precedence over its embedded clear button.
	if hit := tooltipAnchor(t.anchors, layout.TooltipPrefix+focus); hit.ID != "" {
		return hit
	}
	for _, hit := range t.anchors {
		if hit.Tooltip.Owner == focus {
			return hit
		}
	}
	return layout.Region{}
}

func (t *tooltipState) dismiss() {
	t.open, t.keyboard, t.pointer, t.bounds = "", false, layout.Region{}, layout.Region{}
	t.focusRequest = ""
}

// A deliberate hover over a different icon can replace a keyboard tooltip.
// Passing over it briefly leaves the keyboard tooltip open.
func (t *tooltipState) motion(hover string, point image.Point) tea.Cmd {
	hit := tooltipAnchor(t.anchors, hover)
	if !hit.Tooltip.TextAnchor.Empty() && !point.In(hit.TooltipTextRect()) {
		hit = layout.Region{}
	}
	if t.pointer == hit {
		return nil
	}
	t.pointer = hit
	t.generation++
	if !t.keyboard {
		t.open = ""
	}
	if hit.ID == "" || hit.ID == t.open {
		return nil
	}
	id := t.generation
	return tea.Tick(300*time.Millisecond, func(time.Time) tea.Msg { return id })
}

func (t *tooltipState) showAfterDelay(id tooltipDelayMsg) bool {
	if id != t.generation || t.pointer.ID == "" || t.pointer.ID == t.open {
		return false
	}
	t.open, t.keyboard = t.pointer.ID, false
	return true
}

func (t *tooltipState) key(msg tea.KeyPressMsg, focus string, editing bool) bool {
	switch msg.String() {
	case "esc":
		if t.open == "" {
			return false
		}
	case "?", "？":
		if editing {
			return false
		}
		fallthrough
	case "f1":
		hit := t.focused(focus)
		if hit.ID == "" {
			return false
		}
		if msg.IsRepeat {
			return true
		}
		if t.open != hit.ID {
			t.dismiss()
			t.open, t.keyboard = hit.ID, true
			return true
		}
	default:
		return false
	}
	t.dismiss()
	return true
}

func (t *tooltipState) sync(targets []layout.Region, focus, hover string, locale i18n.Localizer) {
	for _, hit := range targets {
		if hit.Tooltip.MessageKey != "" {
			hit.Tooltip.Text = locale.T(hit.Tooltip.MessageKey)
		}
		if hit.Tooltip.Text != "" {
			t.anchors = append(t.anchors, hit)
		}
	}
	// A pinned group header represents the same action as its offscreen original.
	if t.offscreen.ID != "" && tooltipAnchor(t.anchors, t.offscreen.ID).ID != "" {
		t.offscreen = layout.Region{}
	}
	if t.focusRequest != "" {
		if hit := tooltipAnchor(t.anchors, t.focusRequest); hit.Tooltip.OnFocus && hit.ID == focus {
			t.open, t.keyboard = hit.ID, true
		}
		t.focusRequest = ""
	}
	if t.pointer.ID != "" && (hover != t.pointer.ID || tooltipAnchor(t.anchors, t.pointer.ID) != t.pointer) {
		t.pointer = layout.Region{}
	}
	open := tooltipAnchor(t.anchors, t.open)
	if open.ID == "" || t.keyboard && open.Tooltip.Owner != focus && open.ID != focus || !t.keyboard && open.ID != t.pointer.ID {
		t.open, t.keyboard, t.bounds = "", false, layout.Region{}
	}
}
