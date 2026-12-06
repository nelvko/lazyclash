package tui

import (
	"cmp"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type buttonKind uint8

const (
	buttonSecondary buttonKind = iota
	buttonModalSecondary
	buttonPrimary
	buttonText
	buttonIcon
	buttonFlatLabel // Keep the surface color and emphasize only the label on hover.
	buttonCardIcon
	buttonInlineIcon
	buttonDanger
	buttonDangerConfirm
)

type buttonOptions struct {
	Kind                 buttonKind
	Surface              string
	TextColor            string // Optional foreground for text and icon actions on colored surfaces.
	InlineIconHoverColor string // Optional foreground for inline icons on hover.
	Focused, Hovered     bool
	Disabled, Busy       bool
	Selected, Selectable bool
	Plain, Dim, Bold     bool
	Compact, AlignLeft   bool
	// Width is the minimum label width in terminal cells, excluding padding
	// and the focus gutter. Selectable peers pass their longest label width.
	Width int
}

func (o buttonOptions) focusGutter() string {
	if o.Kind == buttonInlineIcon {
		return "" // The icon's face padding doubles as its focus marker.
	}
	marker := " "
	if o.Focused && !o.Disabled {
		marker = "›"
	}
	if o.Compact {
		return marker
	}
	return " " + marker
}

// renderButton owns appearance only; callers own activation guards and hit
// regions. Bubbles has no button component, so actions share this small view.
// The focus gutter and face padding also bound the monochrome fallback: focus
// and terminal color capability never move adjacent controls.
func renderButton(label string, o buttonOptions) string {
	if o.Surface == "" {
		o.Surface = bg
	}
	neutral := raised
	if o.Surface == raised {
		neutral = panel
	}
	foreground, background := text, neutral
	bold := o.Bold
	switch o.Kind {
	case buttonSecondary:
		background = buttonSecondaryBackground
	case buttonModalSecondary:
		background = modalButtonSecondaryBackground
	case buttonPrimary:
		foreground, background, bold = primaryButtonForeground, primaryButtonBackground, true
	case buttonText, buttonIcon, buttonFlatLabel, buttonInlineIcon:
		foreground, background = cmp.Or(o.TextColor, accent), o.Surface
	case buttonCardIcon:
		foreground, background = muted, o.Surface
	case buttonDanger:
		foreground = buttonDangerForeground
	case buttonDangerConfirm:
		foreground, background, bold = primaryButtonForeground, errorColor, true
	}
	selected := o.Selectable && o.Selected
	markerColor := focus
	if selected {
		foreground, background, bold = text, buttonSelectedBackground, true
	}
	hovered := o.Hovered && !o.Disabled && !o.Busy
	if hovered {
		switch {
		case o.Kind == buttonText && foreground == accent:
			foreground = buttonAccentHoverForeground
		case o.Kind == buttonText:
			foreground = buttonTextHoverForeground
		case selected:
			background = buttonSelectedHoverBackground
		case o.Kind == buttonSecondary:
			background = buttonSecondaryHoverBackground
		case o.Kind == buttonModalSecondary:
			background = modalButtonSecondaryHoverBackground
		case o.Kind == buttonFlatLabel:
			label = lipgloss.NewStyle().Bold(true).Render(label)
		case o.Kind == buttonIcon:
			foreground, background = text, buttonHoverBackground
		case o.Kind == buttonCardIcon:
			foreground = accent
		case o.Kind == buttonInlineIcon:
			foreground = cmp.Or(o.InlineIconHoverColor, text)
		case o.Kind == buttonPrimary:
			background = buttonPrimaryHoverBackground
		case o.Kind == buttonDanger:
			background = buttonDangerHoverBackground
		case o.Kind == buttonDangerConfirm:
			background = buttonDangerForeground
		default:
			background = buttonHoverBackground
		}
	}
	icon := o.Kind == buttonIcon || o.Kind == buttonCardIcon || o.Kind == buttonInlineIcon
	flat := o.Kind == buttonText || o.Kind == buttonFlatLabel || icon
	if (o.Disabled || o.Busy) && !selected {
		foreground, background, bold = muted, neutral, false
		if flat {
			background = o.Surface
		}
		if o.Disabled {
			foreground = disabled
		}
	}
	width := max(ansi.StringWidth(label), o.Width)
	padding := width - ansi.StringWidth(label)
	leftPadding := padding / 2
	if o.AlignLeft {
		leftPadding = 0
	}
	label = strings.Repeat(" ", leftPadding) + label + strings.Repeat(" ", padding-leftPadding)
	left, right := " ", " "
	if o.Plain {
		switch {
		case o.Disabled || o.Busy:
			// Use the same one-cell selection marker as read-only text tabs.
			if selected {
				left = "*"
			}
		case selected:
			left, right = "<", ">"
		case !flat || o.Selectable || (icon && hovered):
			left, right = "[", "]"
		}
	}
	// Limited palettes may have only one readable red. Reuse the padding
	// cells to show a pointer over the destructive action in those terminals.
	if o.Plain && o.Kind == buttonDangerConfirm && hovered {
		left, right = ">", "<"
	}
	style := lipgloss.NewStyle().Bold(bold)
	if o.Kind == buttonInlineIcon {
		// The left padding doubles as the focus marker.
		if o.Focused && !o.Disabled {
			left, right = themed(iconFocus, markerColor, background, o.Dim), " "
		}
		return themed(left+style.Render(label)+right, foreground, background, o.Dim)
	}
	face := style.Render(left + label + right)
	if o.Busy {
		markerColor = muted
	}
	return themed(o.focusGutter(), markerColor, o.Surface, o.Dim) + themed(face, foreground, background, o.Dim)
}

func (m *Model) buttonPlain() bool {
	return m.lowColor()
}

func dashboardButtonOptions(id string, o dashboardOptions, primary bool, surface string) buttonOptions {
	kind := buttonSecondary
	if primary {
		kind = buttonPrimary
	}
	return buttonOptions{Kind: kind, Surface: surface, Focused: o.Focus == id, Hovered: o.Hover == id, Plain: o.PlainButtons, Dim: o.Dim}
}
