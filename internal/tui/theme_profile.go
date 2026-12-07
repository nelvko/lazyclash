package tui

import (
	"github.com/charmbracelet/colorprofile"
)

func (m *Model) lowColor() bool {
	return m.noColor || m.colorProfile != colorprofile.Unknown && m.colorProfile <= colorprofile.ANSI
}
