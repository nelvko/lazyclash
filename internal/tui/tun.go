package tui

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func (m *Model) tunAction(enabled bool) tea.Cmd {
	if m.busy || m.quitting {
		return nil
	}
	if !m.tunAvailable() {
		return nil
	}
	if enabled {
		m.form, m.overview.tunFocus = "tun-confirm", "tun.cancel"
		m.failure = ""
		m.input.Blur()
		return nil
	}
	return m.applyTUN(false)
}

func (m *Model) tunAvailable() bool {
	if !m.snapshot.Capabilities.TUN.Supported {
		m.prepareNotification("tun", m.tr("tun.title"))
		m.failure = m.tr("dashboard.control.tunHint")
		return false
	}
	if issue := corestatus.ControlIssue(m.snapshot, m.locale); issue != "" {
		m.prepareNotification("tun", m.tr("tun.title"))
		m.failure = issue
		return false
	}
	return true
}

func (m *Model) applyTUN(enabled bool) tea.Cmd {
	return m.begin(m.tr("tun.applying"), m.tr("tun.saved"), func(ctx context.Context) error {
		return m.backend.SetTUN(ctx, enabled)
	}, notificationOperation{Key: "tun", Context: m.tr("tun.title")})
}

func (m *Model) tunConfirmationKey(key tea.KeyPressMsg) tea.Cmd {
	switch key.String() {
	case "esc":
		return m.tunConfirmationAction("tun.cancel")
	case "tab", "shift+tab", "left", "right", "h", "l":
		if m.overview.tunFocus == "tun.confirm" {
			m.overview.tunFocus = "tun.cancel"
		} else {
			m.overview.tunFocus = "tun.confirm"
		}
	case "enter":
		return m.tunConfirmationAction(m.overview.tunFocus)
	}
	return nil
}

func (m *Model) tunConfirmationAction(id string) tea.Cmd {
	if m.form != "tun-confirm" || m.busy || m.quitting {
		return nil
	}
	if id != "tun.cancel" && id != "tun.confirm" {
		return nil
	}
	if id == "tun.confirm" {
		if _, targets := m.renderTUNConfirmation(""); len(targets) == 0 {
			return nil
		}
	}
	m.form, m.overview.tunFocus = "", ""
	if id == "tun.cancel" {
		return nil
	}
	if !m.tunAvailable() {
		return nil
	}
	return m.applyTUN(true)
}

func (m *Model) renderTUNConfirmation(base string) (string, []layout.Region) {
	width := min(76, m.width)
	if width < 24 || m.modalHeight() < 9 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	inner := width - 2*modalPaddingX
	lines := strings.Split(layout.Wrap(theme.Render(m.tr("tun.confirm_title"), theme.Foreground, modalBackground, false), inner), "\n")
	lines = append(lines, "")
	for _, detail := range []string{m.tr("tun.confirm_host"), m.tr("tun.confirm_restart")} {
		lines = append(lines, strings.Split(layout.Wrap(theme.Render(detail, theme.Warning, modalBackground, false), inner), "\n")...)
	}
	lines = append(lines, "")
	buttons := renderFooterButtons(inner,
		m.modalButton("tun.cancel", m.tr("wizard.cancel"), components.ButtonSecondary, m.overview.tunFocus),
		m.modalButton("tun.confirm", m.tr("tun.enable"), components.ButtonDangerConfirm, m.overview.tunFocus),
	)
	height := len(lines) + len(buttons.Lines) + 2
	if height > m.modalHeight() {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	surface := m.newModalSurface(width, height)
	for i, line := range lines {
		surface.put(modalPaddingX, i+1, line)
	}
	targets := surface.putBlock(modalPaddingX, len(lines)+1, buttons)
	return surface.render(base), targets
}
