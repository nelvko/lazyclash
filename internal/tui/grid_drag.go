package tui

import (
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func (m *Model) dragHit(x, y int) layout.Region {
	point := layout.Region{X: x, Y: y, W: 1, H: 1}
	if m.notification.covers(x, y) || layout.Overlap(point, m.tooltip.bounds) {
		return layout.Region{}
	}
	for _, target := range m.targets {
		if layout.Overlap(point, target) {
			return target
		}
	}
	return layout.Region{}
}
