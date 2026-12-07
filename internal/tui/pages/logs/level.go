package logs

import (
	"strconv"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/components"
)

const LevelID = "logs.level"

var logLevelKeys = [...]string{"logs.level_all", "logs.level_info", "logs.level_warn", "logs.level_error"}

func (m *Model) LevelDropdown(locale i18n.Localizer) components.Dropdown {
	items := make([]components.MenuItem, len(logLevelKeys))
	for level, key := range logLevelKeys {
		items[level] = components.MenuItem{ID: strconv.Itoa(level), Label: locale.T(key)}
	}
	return components.Dropdown{Items: items, Value: strconv.Itoa(m.level)}
}

func (m *Model) SelectLevel(id, focus string) Result {
	level, err := strconv.Atoi(id)
	if err != nil || level < 0 || level >= len(logLevelKeys) {
		return Result{}
	}
	f := m.Filters()
	f.Level = level
	return m.SetFilters(f, focus)
}
