package tui

import (
	"strings"
	"unicode"

	"charm.land/bubbles/v2/textinput"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	// Components use Mariana colors. The renderer maps them to the active
	// terminal palette. See docs/theme-mariana.md for the color roles.
	bg                      = "#2e3842"
	shellBackground         = "#303841"
	panel                   = "#262d34"
	gridCardBackground      = "#29323a"
	raised                  = "#3a424a"
	tooltipBackground       = "#171d24"
	sidebarBackground       = "#1d2227"
	inputBackground         = "#282b2f"
	text                    = "#d8dee9"
	pageTitleForeground     = "#f2f4f8"
	pageTitleMarker         = "#708ca8"
	muted                   = "#a9afbc"
	disabled                = "#7b8896"
	border                  = "#647382"
	divider                 = "#444c54"
	textTabDivider          = "#353d46"
	accent                  = "#85b3e0"
	overviewAddressColor    = "#ed96c5"
	websiteSlowLatency      = "#e9cf76"
	focus                   = "#f9ae58"
	selectionBackground     = "#4c5864"
	selectionForeground     = text
	hoverBackground         = "#3c444c"
	primaryButtonBackground = "#5c99d6"
	primaryButtonForeground = sidebarBackground
	success                 = "#99c794"
	warning                 = focus
	errorColor              = "#f28d92"
	info                    = accent

	// Buttons keep their own interaction colors so changing an action does not
	// also restyle list rows, navigation or other selected surfaces.
	buttonSecondaryBackground      = "#414c57"
	buttonSecondaryHoverBackground = "#4f5f6d"
	buttonTextHoverForeground      = "#ffffff"
	buttonAccentHoverForeground    = "#9ac1e7"
	buttonHoverBackground          = "#46515c"
	buttonSelectedBackground       = "#425d78"
	buttonSelectedHoverBackground  = "#46617b"
	buttonPrimaryHoverBackground   = "#6aa4df"
	buttonDangerForeground         = "#f5a3a8"
	buttonDangerHoverBackground    = "#493940"

	modalButtonSecondaryBackground      = "#4e5b67"
	modalButtonSecondaryHoverBackground = "#54616d"

	proxyNodeSelectedBackground = "#3d546b"
	proxyCurrentMember          = "#c0c7d2"
	proxyNodeEmphasizedBlue     = "#b8cfec"
	proxyNodeEmphasizedMeta     = "#cfd5df"
	proxyNodeEmphasizedFast     = "#b8dfb3"
	proxyNodeEmphasizedSlow     = "#ffcc83"
	proxyNodeEmphasizedError    = "#f8b5b8"

	switchOnThumb = "#a8cff2"
)

func filledFieldSurface(hovered, inactive bool) string {
	if inactive {
		return panel
	}
	if hovered {
		return buttonSecondaryHoverBackground
	}
	return raised
}

func themed(s, foreground, background string, dimmed bool) string {
	if dimmed {
		return modalBackdrop(s)
	}
	style := lipgloss.NewStyle().Foreground(lipgloss.Color(foreground)).Background(lipgloss.Color(background))
	// Nested spans reset all SGR attributes. Restore the enclosing surface after
	// each span so padding and plain text keep their card/modal background.
	probe := style.Render("x")
	open, _, _ := strings.Cut(probe, "x")
	if open != "" {
		s = strings.NewReplacer("\x1b[0m", "\x1b[0m"+open, "\x1b[m", "\x1b[m"+open).Replace(s)
	}
	return style.Render(s)
}

// styleInput replaces Bubbles' independent default palette, including its
// placeholder, suggestion and cursor styles. Input geometry stays unchanged.
func styleInput(input *textinput.Model, background string, invalid bool) {
	style := func(fg string) lipgloss.Style {
		return lipgloss.NewStyle().Foreground(lipgloss.Color(fg)).Background(lipgloss.Color(background))
	}
	s := textinput.Styles{}
	s.Blurred = textinput.StyleState{Text: style(text), Placeholder: style(muted), Suggestion: style(muted), Prompt: style(muted)}
	s.Focused = s.Blurred
	s.Focused.Prompt = style(focus)
	if invalid {
		s.Focused.Prompt, s.Blurred.Prompt = style(errorColor), style(errorColor)
	}
	s.Cursor = textinput.CursorStyle{Color: lipgloss.Color(focus), Blink: true}
	input.SetStyles(s)
}

func inputFrame(lines []string, width int, edge, surface string) []string {
	if width < 4 {
		var out []string
		for _, line := range lines {
			out = append(out, cellCrop(line, width))
		}
		return out
	}
	rows := []string{themed("╭"+strings.Repeat("─", width-2)+"╮", edge, surface, false)}
	for _, line := range lines {
		rows = append(rows, themed("│ "+cellPad(line, width-4)+" │", edge, surface, false))
	}
	return append(rows, themed("╰"+strings.Repeat("─", width-2)+"╯", edge, surface, false))
}

func helpText(s, background string, dimmed bool) string {
	// Keep key names brighter than explanations without changing cell geometry.
	parts := strings.Fields(s)
	keys := map[string]bool{"Tab": true, "Enter": true, "Esc": true, "F1": true, "Ctrl+C": true, toggleKeyHintsKey.Help().Key: true, "↑↓": true, "←→": true, "?": true, "q": true}
	for i, word := range parts {
		color := muted
		// Translations can attach punctuation directly to a key name.
		if keys[strings.TrimRight(word, ":：")] {
			color = text
		}
		parts[i] = themed(word, color, background, dimmed)
	}
	return strings.Join(parts, themed(" ", muted, background, dimmed))
}

// cellCrop and wrapText operate on display cells rather than bytes or runes.
// Hard wrapping also keeps unbroken URLs and CJK text inside their container.
func cellCrop(s string, w int) string {
	if w <= 0 {
		return ""
	}
	return ansi.Truncate(s, w, "…")
}
func cellPad(s string, w int) string {
	s = cellCrop(s, w)
	return s + strings.Repeat(" ", max(0, w-ansi.StringWidth(s)))
}
func wrapText(s string, w int) string {
	if w <= 0 {
		return ""
	}
	lines := strings.Split(ansi.Wrap(s, w, "/"), "\n")
	for i := range lines {
		lines[i] = cellCrop(lines[i], w)
	}
	return strings.Join(lines, "\n")
}

// overlay places an ANSI-styled box on an existing terminal-sized canvas.
// Negative coordinates and partial wide characters are clipped by cell width.
// width/height describe the resulting canvas, not the size of the box.
func overlay(base, box string, x, y, width, height int) string {
	if width <= 0 || height <= 0 {
		return ""
	}
	rows := strings.Split(base, "\n")
	result := make([]string, height)
	for i := range result {
		if i < len(rows) {
			result[i] = cellPad(rows[i], width)
		} else {
			result[i] = strings.Repeat(" ", width)
		}
	}
	putRows(result, x, y, box, width)
	return strings.Join(result, "\n")
}

func putRows(rows []string, x, y int, s string, width int) {
	for i, line := range strings.Split(s, "\n") {
		row := y + i
		if row < 0 || row >= len(rows) || x >= width {
			continue
		}
		start := max(0, x)
		lineWidth := ansi.StringWidth(line)
		end := min(width, x+lineWidth)
		if end <= start {
			continue
		}
		fragment := cellSlice(line, start-x, end-x)
		left := cellSlice(rows[row], 0, start)
		right := cellSlice(rows[row], end, width)
		rows[row] = left + fragment + right
	}
}

// cellSlice preserves the exact cell coordinates of a styled line. A wide
// grapheme cut by either edge becomes spaces in the cells that remain visible.
func cellSlice(s string, start, end int) string {
	if end <= start {
		return ""
	}
	fragment := ansi.Cut(s, start, end)
	// ansi.Cut retains a whole grapheme intersected by its left edge. Find that
	// first printable cluster, remove it, and pad its visible cells in place.
	if overhang := start - ansi.StringWidth(ansi.Cut(s, 0, start)); overhang > 0 {
		remaining := fragment
		var state byte
		for len(remaining) > 0 {
			_, width, consumed, next := ansi.DecodeSequence(remaining, state, nil)
			state, remaining = next, remaining[consumed:]
			if width > 0 {
				fragment = strings.Repeat(" ", max(0, min(end-start, width-overhang))) + ansi.Cut(fragment, width, ansi.StringWidth(fragment))
				break
			}
		}
	}
	return cellPad(fragment, end-start)
}

func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, ansi.Strip(s))
}
