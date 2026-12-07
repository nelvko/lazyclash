package tui

import (
	"image"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/i18n"
)

const (
	tooltipIcon   = "ⓘ"
	tooltipPrefix = "tooltip:"
)

// The owner is the control's focus ID. A text anchor narrows both hover and placement.
type tooltipBinding struct {
	owner, text string
	messageKey  string          // Shared controls can defer translation until their frame is displayed.
	onFocus     bool            // Show immediately when keyboard navigation reaches this action.
	textAnchor  image.Rectangle // Relative to the hit region.
	aboveRows   int             // Rows free of other text above the text anchor.
}

func (b tooltipBinding) id() string { return tooltipPrefix + b.owner }

func (r hitRegion) iconHelp(key string) hitRegion {
	r.tip = tooltipBinding{owner: r.ID, messageKey: key, onFocus: true}
	return r
}

func (r hitRegion) tooltipOnly() bool { return strings.HasPrefix(r.ID, tooltipPrefix) }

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

func (r hitRegion) tooltipTextRect() image.Rectangle {
	return r.tip.textAnchor.Add(image.Pt(r.X, r.Y))
}

func (b tooltipBinding) label(label string, o dashboardOptions, surface string, width int) dashboardBlock {
	lines := strings.Split(lipgloss.Wrap(label+" "+tooltipIcon, max(1, width), "/"), "\n")
	last := len(lines) - 1
	iconWidth := ansi.StringWidth(tooltipIcon)
	x := ansi.StringWidth(lines[last]) - iconWidth
	iconColor := muted
	if o.Hover == b.id() {
		iconColor = accent
	}
	for y, line := range lines {
		if y == last {
			line = ansi.Cut(line, 0, x) + themed(tooltipIcon, iconColor, surface, o.Dim)
		}
		lines[y] = themed(line, text, surface, o.Dim)
	}
	block := dashboardBlock{lines: lines}
	// Only the screen layout collects pointer targets. Keyboard navigation
	// measures the same labels without adding a stop for the icon.
	if o.tooltips != nil {
		block.targets = []hitRegion{{ID: b.id(), tip: b, X: x, Y: last, W: iconWidth, H: 1}}
	}
	return block
}

type tooltipDelayMsg uint64

type tooltipState struct {
	anchors      []hitRegion // Visible icons in the current interactive layer.
	offscreen    hitRegion   // Focused icon outside the viewport, in body coordinates.
	pointer      hitRegion   // Its position must still match when the timer fires.
	generation   tooltipDelayMsg
	open         string // Icon ID, for both keyboard and mouse.
	keyboard     bool
	focusRequest string // One keyboard focus change, resolved against the next frame.
	bounds       hitRegion
}

func tooltipAnchor(targets []hitRegion, id string) hitRegion {
	for _, hit := range targets {
		if hit.ID == id && hit.tip.text != "" {
			return hit
		}
	}
	return hitRegion{}
}

func (t *tooltipState) focused(focus string) hitRegion {
	if t.offscreen.ID != "" && t.offscreen.tip.owner == focus {
		return t.offscreen
	}
	if hit := tooltipAnchor(t.anchors, focus); hit.ID != "" {
		return hit
	}
	// A field's own explanation takes precedence over its embedded clear button.
	if hit := tooltipAnchor(t.anchors, tooltipPrefix+focus); hit.ID != "" {
		return hit
	}
	for _, hit := range t.anchors {
		if hit.tip.owner == focus {
			return hit
		}
	}
	return hitRegion{}
}

func (t *tooltipState) dismiss() {
	t.open, t.keyboard, t.pointer, t.bounds = "", false, hitRegion{}, hitRegion{}
	t.focusRequest = ""
}

// A deliberate hover over a different icon can replace a keyboard tooltip.
// Passing over it briefly leaves the keyboard tooltip open.
func (t *tooltipState) motion(hover string, point image.Point) tea.Cmd {
	hit := tooltipAnchor(t.anchors, hover)
	if !hit.tip.textAnchor.Empty() && !point.In(hit.tooltipTextRect()) {
		hit = hitRegion{}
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

func (t *tooltipState) sync(targets []hitRegion, focus, hover string, locale i18n.Localizer) {
	for _, hit := range targets {
		if hit.tip.messageKey != "" {
			hit.tip.text = locale.T(hit.tip.messageKey)
		}
		if hit.tip.text != "" {
			t.anchors = append(t.anchors, hit)
		}
	}
	// A pinned group header represents the same action as its offscreen original.
	if t.offscreen.ID != "" && tooltipAnchor(t.anchors, t.offscreen.ID).ID != "" {
		t.offscreen = hitRegion{}
	}
	if t.focusRequest != "" {
		if hit := tooltipAnchor(t.anchors, t.focusRequest); hit.tip.onFocus && hit.ID == focus {
			t.open, t.keyboard = hit.ID, true
		}
		t.focusRequest = ""
	}
	if t.pointer.ID != "" && (hover != t.pointer.ID || tooltipAnchor(t.anchors, t.pointer.ID) != t.pointer) {
		t.pointer = hitRegion{}
	}
	open := tooltipAnchor(t.anchors, t.open)
	if open.ID == "" || t.keyboard && open.tip.owner != focus && open.ID != focus || !t.keyboard && open.ID != t.pointer.ID {
		t.open, t.keyboard, t.bounds = "", false, hitRegion{}
	}
}
