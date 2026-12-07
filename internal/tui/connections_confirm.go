package tui

import (
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func (m *Model) renderConnectionsCloseAll(base string) (string, []layout.Region) {
	width := min(64, max(1, m.width-2))
	inner := max(1, width-2*modalPaddingX)
	cancel := m.modalButton("conn.cancel", m.tr("connections.cancel"), components.ButtonSecondary, m.focus)
	confirm := m.modalButton("conn.confirm", m.tr("connections.close_all"), components.ButtonDangerConfirm, m.focus)
	cancel.options.Compact, confirm.options.Compact = true, true
	actions := renderFooterButtons(inner, cancel, confirm)
	rows := strings.Split(layout.Wrap(m.tr("connections.confirm_all_title"), inner), "\n")
	rows = append(rows, "")
	rows = append(rows, strings.Split(layout.Wrap(m.tr("connections.confirm_all_hint"), inner), "\n")...)
	rows = append(rows, "")
	height := len(rows) + len(actions.Lines) + 2
	if height > m.modalHeight() || inner < max(cancel.width(), confirm.width()) {
		surface := m.newModalSurface(width, 1)
		surface.put(0, 0, layout.Crop(m.resizeDialogMessage(), width))
		return surface.render(base), nil
	}
	surface := m.newModalSurface(width, height)
	for i, line := range rows {
		surface.put(modalPaddingX, 1+i, line)
	}
	hits := surface.putBlock(modalPaddingX, 1+len(rows), actions)
	return surface.render(base), hits
}
