package tui

import (
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func helpText(s, background string, dimmed bool) string {
	// Keep key names brighter than explanations without changing cell geometry.
	parts := strings.Fields(s)
	keys := map[string]bool{"Tab": true, "Enter": true, "Esc": true, "F1": true, "Ctrl+C": true, toggleKeyHintsKey.Help().Key: true, "↑↓": true, "←→": true, "?": true, "q": true}
	for i, word := range parts {
		color := theme.Muted
		// Translations can attach punctuation directly to a key name.
		if keys[strings.TrimRight(word, ":：")] {
			color = theme.Foreground
		}
		parts[i] = theme.Render(word, color, background, dimmed)
	}
	return strings.Join(parts, theme.Render(" ", theme.Muted, background, dimmed))
}
