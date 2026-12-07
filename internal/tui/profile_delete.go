package tui

import (
	"context"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const (
	deleteCancel  = "profile-delete.cancel"
	deleteConfirm = "profile-delete.confirm"
	deleteChoice  = "profile-delete.replacement"
)

func (m *Model) openProfileDelete(name string) {
	m.form, m.name, m.failure = "profile-delete", name, ""
	m.input.Reset()
	m.paths.reset()
	m.profileDeleteSetFocus(deleteCancel)
	m.profileDialogs.deleteCurrent = m.canUseDefaultFrom(m.name)
	m.profileDialogs.deleteReplacement = ""
	if m.profileDialogs.deleteCurrent {
		items := m.profileReplacementDropdown().Items
		// The final item is direct routing. Preselect the sole saved alternative,
		// or direct routing if the library has no alternative.
		if len(items) <= 2 {
			m.profileDialogs.deleteReplacement = items[0].ID
		}
	}
}

func (m *Model) profileReplacementDropdown() components.Dropdown {
	var items []components.MenuItem
	for _, id := range profileview.IDs(m.snapshot.Profiles) {
		if id != m.name {
			items = append(items, components.MenuItem{ID: id, Label: layout.Clean(profileview.Info(&m.snapshot, id).Name)})
		}
	}
	items = append(items, components.MenuItem{ID: "default", Label: m.tr("profiles.direct")})
	return components.Dropdown{Items: items, Value: m.profileDialogs.deleteReplacement, Placeholder: m.tr("profiles.choose_replacement")}
}

func (m *Model) renderReplacementMenu() {
	for _, hit := range m.targets {
		if hit.ID == deleteChoice {
			m.menu.SetAnchor(hit)
			m.screen = m.renderMenu(m.screen, m.modalHeight())
			return
		}
	}
	m.menu.Dismiss()
}

func (m *Model) profileDeleteMouse(id string) tea.Cmd {
	if m.form != "profile-delete" || m.busy || m.quitting {
		return nil
	}
	m.profileDeleteSetFocus(id)
	return m.profileDeleteKey(tea.KeyPressMsg{Code: tea.KeyEnter})
}

func (m *Model) profileDeleteKey(k tea.KeyPressMsg) tea.Cmd {
	if m.busy || m.quitting {
		return nil
	}
	if k.String() == "esc" {
		m.closeProfileForm()
		m.message, m.failure = "", ""
		return nil
	}
	_, targets := m.renderProfileDeleteForm("")
	if len(targets) == 0 {
		return nil
	}
	idx := slices.IndexFunc(targets, func(hit layout.Region) bool { return hit.ID == m.profileDialogs.deleteFocus })
	switch k.String() {
	case "tab", "right", "shift+tab", "left":
		step := 1
		if k.String() == "shift+tab" || k.String() == "left" {
			step = -1
		}
		m.profileDeleteSetFocus(targets[(idx+step+len(targets))%len(targets)].ID)
	case "enter":
		if idx < 0 {
			return nil
		}
		switch targets[idx].ID {
		case deleteCancel:
			m.closeProfileForm()
		case deleteChoice:
			m.profileReplacementDropdown().Show(&m.menu, targets[idx])
		case deleteConfirm:
			name, replacement := m.name, m.profileDialogs.deleteReplacement
			m.closeProfileForm()
			label := m.tr("profiles.deleting")
			message := m.tr("feedback.deleted", m.profileFeedbackName(name))
			if replacement == "default" {
				message += " · " + m.tr("profiles.none_selected")
			} else if replacement != "" {
				message += " · " + m.tr("feedback.selected", m.profileFeedbackName(replacement))
			}
			return m.begin(label, message, func(ctx context.Context) error {
				return m.backend.DeleteProfileWithReplacement(ctx, name, replacement)
			}, m.profileNotification("delete", m.tr("profiles.delete"), name))
		}
	}
	return nil
}

func (m *Model) renderProfileDeleteForm(base string) (string, []layout.Region) {
	width := min(components.MaxInputWidth+2*components.DialogPadding, m.width)
	if width < 24 || m.modalHeight() < 6 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}

	inner := width - 2*components.DialogPadding
	active := m.profileDialogs.deleteCurrent
	valid := slices.Contains(profileview.IDs(m.snapshot.Profiles), m.name) && active == m.canUseDefaultFrom(m.name)
	hint, confirm := m.tr("profiles.delete_hint"), m.tr("profiles.delete_confirm")
	var choice components.Dropdown
	if !valid {
		hint = m.tr("profiles.delete_stale")
	} else if active {
		replacements := m.profileReplacementDropdown()
		selected := slices.IndexFunc(replacements.Items, func(item components.MenuItem) bool { return item.ID == replacements.Value })
		if selected < 0 {
			valid = false
			hint = replacements.Placeholder
		} else {
			if replacements.Value == "default" {
				hint = m.tr("profiles.delete_direct")
				confirm = m.tr("profiles.confirm_direct")
			} else {
				hint = m.tr("profiles.delete_switch", replacements.Items[selected].Label)
				confirm = m.tr("profiles.confirm_switch")
			}
			if !m.snapshot.Service.Active && m.snapshot.ServiceError == "" {
				hint += " " + m.tr("profiles.delete_stopped")
			}
		}
		if len(replacements.Items) > 1 || selected < 0 {
			choice = replacements
		}
	}
	title := m.tr("profiles.delete_title", layout.Clean(profileview.Info(&m.snapshot, m.name).Name))
	lines := strings.Split(layout.Wrap(hint, inner), "\n")
	cancel := m.modalButton(deleteCancel, m.tr("profiles.create_cancel"), components.ButtonSecondary, m.profileDialogs.deleteFocus)
	remove := m.modalButton(deleteConfirm, confirm, components.ButtonDangerConfirm, m.profileDialogs.deleteFocus)
	cancel.Options.Disabled = m.busy || m.quitting
	remove.Options.Disabled = !valid || cancel.Options.Disabled
	buttons := components.FooterButtons(inner, cancel, remove)
	height := min(8, m.modalHeight())
	if active {
		height = 4 + len(lines) + len(buttons.Lines)
		if len(choice.Items) > 0 {
			height++
		}
		// An active deletion changes routing. Its consequences must fit before
		// confirmation is offered, including when a terminal is resized.
		if height > m.modalHeight() {
			return m.renderModalNotice(m.resizeDialogMessage())
		}
	}
	surface := m.newModalSurface(width, height)
	put := func(row int, value string) { surface.Put(components.DialogPadding, row, layout.Crop(value, inner)) }
	put(1, theme.Render(layout.Crop(title, inner), theme.Foreground, modalBackground, false))
	buttonRow := height - 1 - len(buttons.Lines)
	for i, line := range lines {
		if 2+i >= buttonRow {
			break
		}
		put(2+i, theme.Render(line, theme.Muted, modalBackground, false))
	}
	var hits []layout.Region
	if len(choice.Items) > 0 {
		row := buttonRow - 1
		o := components.ButtonOptions{Surface: modalBackground, Focused: m.profileDialogs.deleteFocus == deleteChoice, Hovered: m.hover == deleteChoice, Disabled: m.busy || m.quitting, Plain: m.buttonPlain()}
		value, hit := choice.Render(deleteChoice, o, m.menu.DropdownOpen(deleteChoice), inner)
		put(row, value)
		if !o.Disabled {
			hit.X += components.DialogPadding
			hit.Y += row
			hits = append(hits, surface.Screen(hit))
		}
	}
	hits = append(hits, surface.PutBlock(components.DialogPadding, buttonRow, buttons)...)
	return surface.Render(base), hits
}
