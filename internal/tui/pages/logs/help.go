package logs

import (
	"strings"

	"github.com/nelvko/lazyclash/internal/i18n"
)

func (m *Model) Help(locale i18n.Localizer, focus string, coreIdle, streamAvailable bool) string {
	tr := locale.T
	if m.editing {
		return tr("navigation.logs.searching")
	}
	state := "pause"
	if m.paused {
		state = "resume"
	}
	parts := []string{}
	action := ""
	switch focus {
	case "logs.search":
		action = "search"
	case "logs.reset-search":
		action = "reset"
	case "logs.reset-filters":
		parts = append(parts, tr("empty.clear_filters_hint"))
	case "logs.follow":
		action = state
	case "logs.clear":
		action = "clear"
	case "logs.latest":
		action = "latest"
	case "logs.level":
		parts = append(parts, tr("navigation.logs.action.level"))
	case "logs.case", "logs.word", "logs.regex":
		action = strings.TrimPrefix(focus, "logs.")
	}
	if action != "" {
		parts = append(parts, tr("navigation.logs.action."+action))
	}
	parts = append(parts, tr("navigation.logs.search"))
	if !coreIdle {
		parts = append(parts, tr("navigation.logs.reconnect"))
	}
	entries, _ := m.displayEntries()
	match, err := m.matcher()
	for _, entry := range entries {
		if err == nil && match(entry) {
			parts = append(parts, tr("navigation.logs.browse"), tr("navigation.logs.wrap"))
			break
		}
	}
	if m.canJumpToLatest() {
		parts = append(parts, tr("navigation.logs.latest"))
	}
	if m.CanPause(streamAvailable) {
		parts = append(parts, tr("navigation.logs."+state))
		if focus == "logs.list" {
			parts = append(parts, tr("navigation.logs.space."+state))
		}
	}
	parts = append(parts, tr("navigation.logs.controls"))
	return strings.Join(parts, " · ")
}
