package tui

import (
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/components"
)

func TestTUIIconsOccupyOneCell(t *testing.T) {
	for _, icon := range []string{iconCollapsed, iconExpanded, components.IconFocus, iconEnterProxyGroup, iconLocateProxy, iconProxySortDefault, profileRuntimeIcon} {
		if width := ansi.StringWidth(icon); width != 1 {
			t.Errorf("%q occupies %d grapheme cells, want 1", icon, width)
		}
		if width := ansi.StringWidthWc(icon); width != 1 {
			t.Errorf("%q occupies %d wcwidth cells, want 1", icon, width)
		}
	}
}
