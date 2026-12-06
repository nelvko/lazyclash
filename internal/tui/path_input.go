package tui

import (
	"os"
	"strings"
)

func (m *Model) pathForm() bool {
	return m.form == "source" || m.form == "profile-overrides" || (m.profileFieldsForm() && m.profileCreate.field == profileCreateSource)
}

func (m *Model) pathInputValue() string {
	if m.profileFieldsForm() {
		return m.profileCreate.source.Value()
	}
	return m.input.Value()
}

func (m *Model) setPathInputValue(value string) {
	if m.profileFieldsForm() {
		m.profileCreate.source.SetValue(value)
		m.profileCreate.source.CursorEnd()
		return
	}
	m.input.SetValue(value)
	m.input.CursorEnd()
}

// A directory continues browsing; only a file can reach the import use case.
func (m *Model) browsePathDirectory() bool {
	value := strings.TrimSpace(m.pathInputValue())
	if value == "" || strings.HasPrefix(value, "http://") || strings.HasPrefix(value, "https://") {
		return false
	}
	path, err := resolveLocalPath(value)
	if err != nil {
		m.failure = m.localizeError(err)
		return true
	}
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		if !strings.HasSuffix(value, "/") {
			m.setPathInputValue(value + "/")
		}
		return true
	}
	return false
}
