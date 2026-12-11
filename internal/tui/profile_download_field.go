package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const profileProxyUpdatesID = "profile-settings.proxy-updates"

func (m *Model) profileProxyUpdatesVisible() bool {
	return m.form == "profile-settings" && m.profileDialogs.fields.remoteSource()
}

func (p *profileCreateState) effectiveProxyUpdates() bool {
	return p.remoteSource() && p.proxyUpdates
}

func (m *Model) profileProxyUpdateSwitch() components.Switch {
	return components.Switch{
		On:       m.profileDialogs.fields.effectiveProxyUpdates(),
		Disabled: !m.profileProxyUpdatesVisible() || m.profilesNeedCore() || m.busy || m.quitting,
	}
}

func (m *Model) renderProfileProxyUpdates(width int) layout.Block {
	control := m.profileProxyUpdateSwitch()
	focused := m.focus == profileProxyUpdatesID
	color := theme.Muted
	if focused {
		color = theme.Foreground
	}
	face := control.View(components.SwitchOptions{
		Focused: focused, Hovered: m.hover == profileProxyUpdatesID,
		Surface: modalBackground, Plain: m.buttonPlain(),
	})
	faceWidth := ansi.StringWidth(face)
	label := m.tr("profile_settings.proxy_updates")
	renderLabel := func(line string) string {
		return theme.Render(line, color, modalBackground, false)
	}
	var block layout.Block
	room := width - faceWidth - 1
	if room >= ansi.StringWidth(label) {
		block.Lines = []string{renderLabel(layout.Pad(label, room)+" ") + face}
	} else {
		for _, line := range strings.Split(layout.Wrap(label, width), "\n") {
			block.Lines = append(block.Lines, renderLabel(line))
		}
		block.Lines = append(block.Lines, renderLabel(strings.Repeat(" ", max(0, width-faceWidth)))+face)
	}
	if control.Enabled() {
		block.Targets = []layout.Region{{ID: profileProxyUpdatesID, W: width, H: len(block.Lines)}}
	}
	return block
}

func (m *Model) setProfileProxyUpdates(on bool) {
	m.profileCreateSetField(profileCreateProxyUpdates)
	m.profileDialogs.fields.proxyUpdates = on
	m.failure = ""
}
