package tui

import "github.com/nelvko/lazyclash/internal/tui/components"

func (m *Model) modalButton(id, label string, kind components.ButtonKind, focusID string) components.FooterButton {
	return components.ModalFooterButton(id, label, components.ButtonOptions{Kind: kind,
		Focused: focusID == id, Hovered: m.hover == id, Plain: m.buttonPlain()})
}
