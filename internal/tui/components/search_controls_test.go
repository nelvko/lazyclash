package components

import (
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestSearchMatchingOptionsUseTextEmphasisAndWholeWordIcon(t *testing.T) {
	for _, selected := range []bool{false, true} {
		for _, hovered := range []bool{false, true} {
			for _, label := range []string{"Aa", "ab", ".*"} {
				o := ButtonOptions{Selected: selected, Hovered: hovered}
				value := renderSearchToggle(label, o)
				color := theme.Muted
				if hovered {
					color = theme.Foreground
				}
				if selected {
					color = theme.Accent
				}
				face := lipgloss.NewStyle().Bold(selected).Underline(label == "ab").Render(label)
				want := theme.Render(" ", theme.Focus, theme.Background, false) + theme.Render(face, color, theme.Background, false)
				if value != want {
					t.Fatalf("selected=%t label=%s changed the page surface or icon emphasis: got %q want %q", selected, label, value, want)
				}
			}
		}
	}
}
