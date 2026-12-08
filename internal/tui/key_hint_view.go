package tui

import (
	"slices"
	"sort"
	"strings"

	"charm.land/bubbles/v2/help"
	bubbleskey "charm.land/bubbles/v2/key"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// Keep the footer toggle visible while whole context hints compete for the remaining
// cells. Bubbles renders the selected bindings; the shell owns the pinned tail.
func dashboardKeyHints(o dashboardOptions) (string, layout.Region) {
	width := max(0, o.Width-4)
	tail := o.Locale.T("dashboard.footer.hideHints")
	minGap := 2
	hasTip := o.tooltips != nil && o.tooltips.focused(o.Focus).ID != ""
	info := o.Locale.T("tooltip.shortcut")
	if o.EditingInput {
		info = o.Locale.T("tooltip.editShortcut")
	}
	if o.OverlayOwnsKeys {
		tail = o.Locale.T("dashboard.footer.hideHintsAfterClose")
		if hasTip {
			tail = info
		}
		if (!hasTip || o.EditingInput && !o.tooltips.focused(o.Focus).TooltipOnly()) &&
			o.Help != "" && ansi.StringWidth(o.Help)+minGap+ansi.StringWidth(tail) > width {
			// Keep the dialog's primary editing and exit keys on a short footer.
			tail, minGap = "", 0
		}
	} else if o.EditingInput {
		tail = "Esc → " + tail
	} else if width >= 36 {
		quit := " · " + o.Locale.T("dashboard.footer.quit")
		primaryWidth := 0
		for _, hint := range strings.Split(o.Help, " · ") {
			if strings.HasPrefix(hint, "Enter ") {
				primaryWidth = ansi.StringWidth(hint)
				break
			}
		}
		if hasTip {
			primaryWidth = max(primaryWidth, ansi.StringWidth(info))
		}
		if primaryWidth+ansi.StringWidth(tail+quit)+minGap <= width {
			tail += quit
		} else {
			// Leave room for the focused action before the optional quit hint.
			minGap = 1
			if primaryWidth+ansi.StringWidth(tail)+minGap > width {
				tail = toggleKeyHintsKey.Help().Key
			}
		}
	}
	if ansi.StringWidth(tail) > width {
		fallback := toggleKeyHintsKey.Help().Key
		if o.EditingInput || o.OverlayOwnsKeys {
			fallback = "Esc"
		}
		return helpText(layout.Crop(fallback, width), theme.ShellBackground, o.Dim), layout.Region{}
	}
	context := o.Help
	if o.tooltips != nil && o.tooltips.open != "" {
		dismiss := o.Locale.T("tooltip.dismiss")
		tip := tooltipAnchor(o.tooltips.anchors, o.tooltips.open).Tooltip
		if tip.OnFocus || tip.KeepKeyHints {
			// The focused action still accepts its usual activation keys.
			hints := slices.DeleteFunc(strings.Split(context, " · "), func(hint string) bool {
				return hint == "" || strings.HasPrefix(hint, "Esc ") || strings.Contains(hint, " / Esc ")
			})
			context = strings.Join(append(hints, dismiss), " · ")
		} else {
			context = dismiss
		}
	}
	if context == "" {
		context = o.Locale.T("dashboard.footer.default")
	}
	if hasTip && !o.OverlayOwnsKeys && o.tooltips.open == "" {
		context += " · " + info
	}
	var bindings []bubbleskey.Binding
	for _, item := range strings.Split(context, " · ") {
		label, description, _ := strings.Cut(strings.TrimSpace(item), " ")
		if label == "" || label == toggleKeyHintsKey.Help().Key || label == "q" {
			continue
		}
		bindings = append(bindings, bubbleskey.NewBinding(bubbleskey.WithKeys(label), bubbleskey.WithHelp(label, description)))
	}
	narrowProxy := o.Page == "proxies" && o.Width < sidebarMinWidth
	sort.SliceStable(bindings, func(i, j int) bool {
		return keyHintPriority(bindings[i].Help().Key, narrowProxy) < keyHintPriority(bindings[j].Help().Key, narrowProxy)
	})
	view := help.Model{ShortSeparator: " · "}
	available := max(0, width-ansi.StringWidth(tail)-minGap)
	var selected []bubbleskey.Binding
	var searchHint layout.Region
	searchEnabled := o.Page == "proxies" && !o.Busy && !o.Dim && !o.SidebarOpen && !o.EditingInput && !o.OverlayOwnsKeys
	for _, binding := range bindings {
		candidate := append(append([]bubbleskey.Binding(nil), selected...), binding)
		lineWidth := ansi.StringWidth(strings.TrimSpace(view.ShortHelpView(candidate)))
		if lineWidth > available {
			continue
		}
		selected = candidate
		if searchEnabled && binding.Help().Key == "/" {
			itemWidth := ansi.StringWidth(strings.TrimSpace(view.ShortHelpView([]bubbleskey.Binding{binding})))
			searchHint = layout.Region{ID: "proxies.search-hint", X: lineWidth - itemWidth, W: itemWidth, H: 1}
		}
	}
	left := strings.TrimSpace(view.ShortHelpView(selected))
	leftWidth := ansi.StringWidth(left)
	if width >= 3 && o.OverlayOwnsKeys && tail == "" && strings.Contains(context, "Esc ") && !strings.Contains(left, "Esc ") {
		if left == "" {
			left = "Esc"
		} else if leftWidth+6 <= width {
			left += " · Esc"
		}
		leftWidth = ansi.StringWidth(left)
	}
	contextHints := helpText(left, theme.ShellBackground, o.Dim)
	if searchHint.ID != "" && o.Hover == searchHint.ID {
		start, end := searchHint.X, searchHint.X+searchHint.W
		contextHints = ansi.Cut(contextHints, 0, start) + theme.Render(ansi.Cut(left, start, end), theme.Foreground, theme.ShellBackground, false) + ansi.Cut(contextHints, end, leftWidth)
	}
	gap := width - leftWidth - ansi.StringWidth(tail)
	return contextHints + theme.Render(strings.Repeat(" ", gap), theme.Muted, theme.ShellBackground, o.Dim) + helpText(tail, theme.ShellBackground, o.Dim), searchHint
}

func keyHintPriority(label string, narrowProxy bool) int {
	switch label {
	case "Enter", "o":
		return 0
	case "/", "?", "F1":
		return 1
	case "↑↓", "↑↓←→", "←→", "→":
		if narrowProxy {
			return 4
		}
		return 2
	case "t", "T":
		if narrowProxy {
			return 3
		}
		return 4
	case "f":
		if narrowProxy {
			return 3
		}
		return 5
	case "Esc":
		if narrowProxy {
			return 2
		}
		return 3
	case "←":
		return 3
	case "Tab":
		return 4
	default:
		return 5
	}
}
