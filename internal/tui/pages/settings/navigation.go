package settings

import (
	"slices"
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func (o Options) KeyboardTargets(targets []layout.Region) []layout.Region {
	return slices.DeleteFunc(targets, func(hit layout.Region) bool {
		return (strings.HasPrefix(hit.ID, "settings.tab.") && hit.ID != o.Tab.ID()) ||
			(strings.HasPrefix(hit.ID, "settings.appTab.") && hit.ID != o.AppTab.ID())
	})
}

func (o Options) Move(width int, key string) (layout.Region, bool, bool) {
	if o.Focus == "menu" || o.Focus == "nav.settings" {
		return layout.Region{}, false, false
	}
	var dx, dy int
	switch key {
	case "left", "h":
		dx = -1
	case "right", "l":
		dx = 1
	case "up", "k":
		dy = -1
	case "down", "j":
		dy = 1
	default:
		return layout.Region{}, false, false
	}
	left, right, leftWidth := o.Columns(width)
	if dx != 0 && leftWidth == width {
		return layout.Region{}, false, false
	}
	columns := [...][]layout.Region{o.KeyboardTargets(left.Targets), o.KeyboardTargets(right.Targets)}
	origins := columns
	if dx != 0 && o.Busy {
		// A save can temporarily disable the focused control. Locate its row
		// in the idle layout, while keeping destinations limited to enabled controls.
		o.Busy = false
		left, right, _ := o.Columns(width)
		origins = [2][]layout.Region{o.KeyboardTargets(left.Targets), o.KeyboardTargets(right.Targets)}
	}
	for c, column := range origins {
		for i, target := range column {
			if target.ID != o.Focus {
				continue
			}
			switch {
			case dy != 0:
				for j := i + dy; j >= 0 && j < len(column); j += dy {
					if column[j].Y != target.Y {
						target = column[j]
						break
					}
				}
			case c+dx < 0:
				return layout.Region{}, true, true
			case c+dx < len(columns):
				target = nearestSettingsRow(target, columns[c+dx])
			}
			return target, false, true
		}
	}
	return layout.Region{}, false, false
}

func nearestSettingsRow(source layout.Region, candidates []layout.Region) layout.Region {
	nearest, bestDistance := source, 0
	for i, target := range candidates {
		// Overlapping rows have distance zero. Visual order breaks ties upwards.
		distance := max(0, target.Y-(source.Y+source.H-1), source.Y-(target.Y+target.H-1))
		if i == 0 || distance < bestDistance {
			nearest, bestDistance = target, distance
		}
	}
	return nearest
}
