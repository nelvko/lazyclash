package overview

import (
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/layout"
)

// Wrapped controls contribute a mouse region per painted line. Keyboard
// navigation uses the bounding box to reveal the whole control as one stop.
func overviewFocusRegions(stops, targets []layout.Region) []layout.Region {
	for _, hit := range targets {
		if strings.HasPrefix(hit.ID, WebsiteDragPrefix) || strings.HasPrefix(hit.ID, websiteDropPrefix) {
			continue
		}
		if n := len(stops); n > 0 && stops[n-1].ID == hit.ID {
			stop := &stops[n-1]
			stop.W = max(stop.W, hit.W)
			stop.H = hit.Y + hit.H - stop.Y
			continue
		}
		stops = append(stops, hit)
	}
	return stops
}
