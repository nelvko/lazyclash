package tui

import (
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

// All notification surfaces use the same result text. Errors keep the operation
// next to its cause so independent failures are readable even without color.
func notificationBody(item notificationItem, locale i18n.Localizer, spinner string) string {
	message := strings.TrimSpace(cleanMultiline(item.Message))
	switch item.Kind {
	case "error":
		if item.standaloneFailure {
			return message
		}
		label := layout.Clean(item.Context)
		if label == "" {
			label = locale.T("notification.error")
		}
		return locale.T("notification.message", label, message)
	case "warning":
		return locale.T("notification.message", locale.T("notification.warning"), message)
	case "working":
		return strings.TrimSpace(layout.Clean(spinner) + " " + message)
	default:
		return message
	}
}

func notificationExtra(item notificationItem) string {
	extra := strings.TrimSpace(cleanMultiline(item.Details))
	if strings.Contains(cleanMultiline(item.Message), extra) {
		return ""
	}
	return extra
}

// Preserve line breaks and indentation in text displayed in the terminal.
func cleanMultiline(value string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' {
			return r
		}
		if r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, ansi.Strip(value))
}
