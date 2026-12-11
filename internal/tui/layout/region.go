package layout

import (
	"image"
	"strings"
)

const TooltipPrefix = "tooltip:"

// The owner is the control's focus ID. A text anchor narrows both hover and placement.
type Tooltip struct {
	Owner, Text  string
	MessageKey   string          // Shared controls can defer translation until their frame is displayed.
	OnFocus      bool            // Show immediately when keyboard navigation reaches this action.
	KeepKeyHints bool            // Keep the focused control's shortcuts in the footer while shown.
	TextAnchor   image.Rectangle // Relative to the hit region.
	AboveRows    int             // Rows free of other text above the text anchor.
	AvoidAbove   int             // Keep this many rows immediately above the hit visible.
}

func (b Tooltip) ID() string { return TooltipPrefix + b.Owner }

func (r Region) WithTooltip(key string) Region {
	r.Tooltip = Tooltip{Owner: r.ID, MessageKey: key, OnFocus: true}
	return r
}

func (r Region) TooltipOnly() bool { return strings.HasPrefix(r.ID, TooltipPrefix) }

func (r Region) TooltipTextRect() image.Rectangle {
	return r.Tooltip.TextAnchor.Add(image.Pt(r.X, r.Y))
}

// RevealScroll returns the body offset needed to keep the target visible.
func RevealScroll(scroll, height, inset int, hit Region) int {
	if hit.Y-inset < scroll {
		scroll = max(0, hit.Y-inset)
	}
	if hit.Y+hit.H > scroll+height {
		scroll = max(0, hit.Y+hit.H-height)
	}
	return scroll
}
