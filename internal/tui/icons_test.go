package tui

import (
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/components"
	proxies "github.com/nelvko/lazyclash/internal/tui/pages/proxies"
)

func TestTUIIconsOccupyOneCell(t *testing.T) {
	for _, icon := range []string{proxies.IconCollapsed, proxies.IconExpanded, components.IconFocus, proxies.IconEnterGroup, proxies.IconLocate, proxies.IconSortDefault, profileRuntimeIcon} {
		if width := ansi.StringWidth(icon); width != 1 {
			t.Errorf("%q occupies %d grapheme cells, want 1", icon, width)
		}
		if width := ansi.StringWidthWc(icon); width != 1 {
			t.Errorf("%q occupies %d wcwidth cells, want 1", icon, width)
		}
	}
}
