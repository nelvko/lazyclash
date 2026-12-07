package tui

import (
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type noticePaint struct {
	background, foreground, signal, marker string
}

func notificationPaint(kind string) noticePaint {
	switch kind {
	case "done":
		return noticePaint{theme.NoticeSlate, theme.NoticeText, theme.NoticeCheck, "✓"}
	case "error":
		return noticePaint{theme.NoticeErrorFill, theme.NoticeErrorText, theme.NoticeErrorMark, "!"}
	case "warning":
		return noticePaint{theme.NoticeSlate, theme.NoticeText, theme.NoticeWarning, "!"}
	case "info":
		return noticePaint{theme.NoticeSlate, theme.NoticeText, theme.NoticeText, "i"}
	default: // Working notifications already include a spinner.
		return noticePaint{theme.NoticeSlate, theme.NoticeText, theme.NoticeText, ""}
	}
}

func (p noticePaint) button(id, label string, kind components.ButtonKind, width int, o dashboardOptions) string {
	label = layout.Crop(strings.Trim(label, "[] "), max(1, width-4))
	return layout.Crop(components.Button(label, components.ButtonOptions{
		Kind: kind, Surface: p.background, TextColor: p.foreground,
		Focused: o.Focus == id, Hovered: o.Hover == id, Plain: o.PlainButtons,
	}), width)
}
