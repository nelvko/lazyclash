package tui

import (
	"context"
	"image"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const (
	profileDragPrefix = "profile.drag."
	profileGripPrefix = "profile.grip."
	profileDropPrefix = "profile.drop."
)

type profileDragState struct {
	order         []string
	from, to      int
	press         image.Point
	grip, moved   bool
	sourceFocused bool
}

func (d profileDragState) active() bool { return len(d.order) > 0 }

func (m *Model) profileDragAvailable() bool {
	return m.profileMenuAvailable() && !m.menu.IsOpen() && !m.notification.panel.open && !m.providers.open
}

func (m *Model) cancelProfileDrag() {
	m.profilesUI.drag = profileDragState{}
	if strings.HasPrefix(m.hover, profileDragPrefix) || strings.HasPrefix(m.hover, profileGripPrefix) ||
		strings.HasPrefix(m.hover, profileDropPrefix) {
		m.hover = ""
	}
}

func (m *Model) profileDragHelp() string {
	if !m.profileDragAvailable() {
		return ""
	}
	d := m.profilesUI.drag
	if d.active() {
		if d.to < 0 || d.from == d.to {
			return m.tr("profiles.dragging")
		}
		key := "profiles.drop_before"
		if d.to > d.from {
			key = "profiles.drop_after"
		}
		return m.tr(key, layout.Clean(m.profileInfo(d.order[d.to]).Name))
	}
	if strings.HasPrefix(m.hover, profileDragPrefix) || strings.HasPrefix(m.hover, profileGripPrefix) {
		return m.tr("profiles.drag_hint")
	}
	return ""
}

func (m *Model) profileDragMouse(event tea.MouseMsg) (bool, tea.Cmd) {
	d := &m.profilesUI.drag
	if _, wheel := event.(tea.MouseWheelMsg); wheel {
		if d.active() {
			d.to, d.moved = -1, true
		}
		return false, nil
	}
	p := event.Mouse()
	_, press := event.(tea.MouseClickMsg)
	_, release := event.(tea.MouseReleaseMsg)
	if d.active() && (press || p.Button != tea.MouseLeft) {
		// Recover a release missed by the terminal.
		m.cancelProfileDrag()
	}
	if p.Button != tea.MouseLeft || !m.profileDragAvailable() || !press && !d.active() {
		return false, nil
	}
	hit := m.dragHit(p.X, p.Y)
	point := image.Pt(p.X, p.Y)
	if press {
		if strings.HasPrefix(hit.ID, profileDropPrefix) {
			return true, nil
		}
		names := m.profiles()
		grip := strings.HasPrefix(hit.ID, profileGripPrefix)
		prefix := profileDragPrefix
		if grip {
			prefix = profileGripPrefix
		}
		from, ok := profileActionIndex(hit.ID, prefix, len(names))
		if !ok || len(names) < 2 {
			return false, nil
		}
		id := "profile." + strconv.Itoa(from)
		*d = profileDragState{order: names, from: from, to: from, press: point,
			grip: grip, sourceFocused: m.focus == id}
		m.tooltip.dismiss()
		m.profilesUI.editing = false
		m.profilesUI.url.Blur()
		m.focus, m.hover = id, ""
		return true, nil
	}
	d.to = profileDropIndex(hit.ID, len(d.order))
	d.moved = d.moved || point != d.press
	if !release {
		return true, nil
	}
	drag := *d
	m.cancelProfileDrag()
	if drag.to == drag.from && !drag.moved && !drag.grip {
		return m.profileCardClick("profile." + strconv.Itoa(drag.from))
	}
	m.hover = hit.ID
	if drag.to < 0 || drag.to == drag.from {
		return true, nil
	}
	m.hover = ""
	source, neighbor := drag.order[drag.from], drag.order[drag.to]
	backend := m.backend
	return true, m.begin(m.tr("profiles.reordering"), m.tr("profiles.reordered"), func(ctx context.Context) error {
		return backend.RelocateProfile(ctx, source, neighbor, drag.to > drag.from)
	}, notificationOperation{Key: "profile.reorder", Context: m.tr("profiles.reorder")})
}

func profileDropIndex(id string, count int) int {
	for _, prefix := range []string{profileDragPrefix, profileGripPrefix, profileDropPrefix, "profile.", "profiles.refresh.", "profiles.validate.", "profiles.menu."} {
		if index, ok := profileActionIndex(id, prefix, count); ok {
			return index
		}
	}
	return -1
}

func (m *Model) paintProfileDropArrow(out *layout.Block, l profileGridLayout, start int) {
	d := m.profilesUI.drag
	if !d.active() || d.to < 0 || d.from == d.to {
		return
	}
	direction := gridDragDirection(d.from, d.to, l.columns)
	card := l.card(d.to)
	card.Y -= start
	if direction == "→" || direction == "←" {
		card.Y += m.profileCardTopPadding()
	}
	visible := layout.Block{Lines: out.Lines}
	paintGridDropArrow(&visible, l.width, card, profileDropPrefix+strconv.Itoa(d.to), direction, theme.Background, false)
	for _, target := range visible.Targets {
		target.Y += start
		out.Targets = append(out.Targets, target)
	}
}
