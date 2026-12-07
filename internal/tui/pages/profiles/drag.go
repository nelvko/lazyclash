package profiles

import (
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"

	"image"
	"strconv"
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const (
	DragPrefix = "profile.drag."
	GripPrefix = "profile.Grip."
	DropPrefix = "profile.drop."
)

type Drag struct {
	Order         []string
	From, To      int
	Press         image.Point
	Grip, Moved   bool
	SourceFocused bool
}

func (d Drag) Active() bool { return len(d.Order) > 0 }

func DropIndex(id string, count int) int {
	for _, prefix := range []string{DragPrefix, GripPrefix, DropPrefix, "profile.", "profiles.refresh.", "profiles.validate.", "profiles.menu."} {
		if index, ok := ActionIndex(id, prefix, count); ok {
			return index
		}
	}
	return -1
}

func (m View) paintProfileDropArrow(out *layout.Block, l Grid, start int) {
	d := m.Drag
	if !d.Active() || d.To < 0 || d.From == d.To {
		return
	}
	direction := components.GridDragDirection(d.From, d.To, l.Columns)
	card := l.Card(d.To)
	card.Y -= start
	if direction == "→" || direction == "←" {
		card.Y += m.TopPadding()
	}
	visible := layout.Block{Lines: out.Lines}
	components.PaintGridDropArrow(&visible, l.width, card, DropPrefix+strconv.Itoa(d.To), direction, theme.Background, false)
	for _, target := range visible.Targets {
		target.Y += start
		out.Targets = append(out.Targets, target)
	}
}
func (m View) DragHelp() string {
	if !m.DragAvailable {
		return ""
	}
	d := m.Drag
	if d.Active() {
		if d.To < 0 || d.From == d.To {
			return m.Locale.T("profiles.dragging")
		}
		key := "profiles.drop_before"
		if d.To > d.From {
			key = "profiles.drop_after"
		}
		return m.Locale.T(key, layout.Clean(profileview.Info(&m.Snapshot, d.Order[d.To]).Name))
	}
	if strings.HasPrefix(m.Hover, DragPrefix) || strings.HasPrefix(m.Hover, GripPrefix) {
		return m.Locale.T("profiles.drag_hint")
	}
	return ""
}

func ActionIndex(id, prefix string, size int) (int, bool) {
	if !strings.HasPrefix(id, prefix) {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimPrefix(id, prefix))
	return n, err == nil && n >= 0 && n < size
}
