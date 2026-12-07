package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func accessHeader(s components.Surface, title, phase string, inset int) {
	inner := s.Bounds.W - 2*inset
	s.Put(inset, 1, theme.Render(lipgloss.NewStyle().Bold(true).Render(layout.Crop(title, inner)), theme.PageTitleForeground, modalBackground, false))
	if phase != "" && ansi.StringWidth(title)+2+ansi.StringWidth(phase) <= inner {
		s.Put(s.Bounds.W-inset-ansi.StringWidth(phase), 1, theme.Render(phase, theme.Muted, modalBackground, false))
	}
	s.Divider(2)
}

// Wrap each column independently so multi-line changes keep their label.
func (d *wizardDocument) accessReviewRow(label, value string) {
	value = layout.Clean(value)
	if d.width < 48 {
		d.line(theme.Render(label, theme.Muted, modalBackground, false))
		for _, line := range strings.Split(layout.Wrap(value, d.width-2), "\n") {
			d.lines = append(d.lines, "  "+line)
		}
		return
	}
	labelWidth := min(27, d.width/3)
	labels := strings.Split(layout.Wrap(label, labelWidth), "\n")
	values := strings.Split(layout.Wrap(value, d.width-labelWidth-2), "\n")
	for i := range max(len(labels), len(values)) {
		var left, right string
		if i < len(labels) {
			left = labels[i]
		}
		if i < len(values) {
			right = values[i]
		}
		d.lines = append(d.lines, theme.Render(layout.Pad(left, labelWidth), theme.Muted, modalBackground, false)+"  "+right)
	}
}
