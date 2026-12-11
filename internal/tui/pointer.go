package tui

import (
	"cmp"
	"image"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	profilepage "github.com/nelvko/lazyclash/internal/tui/pages/profiles"
	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

// Proxy cards and tooltips use the current frame's hit regions for hover.
// Repaint when the hovered target or displayed tooltip changes.
func (m *Model) updateDashboardHover(event tea.MouseMotionMsg) (bool, tea.Cmd) {
	if m.profilesUI.Drag.Active() || m.profileDialogs.textareaSelection != "" {
		return false, nil
	}
	if m.page != "proxies" && len(m.tooltip.anchors) == 0 {
		return false, nil
	}
	if m.menu.IsOpen() {
		return false, nil
	}
	previous, previousTip, previousNotice := m.hover, m.tooltip.open, m.notification.pointerID
	m.mouse(event)
	if m.notification.panel.open {
		m.hover = m.notification.panel.actionAtPointer()
	}
	cmd := m.tooltip.motion(m.hover, image.Pt(event.X, event.Y))
	if m.hover != previous || m.tooltip.open != previousTip || m.notification.pointerID != previousNotice {
		m.renderLayout()
		// This frame can reveal delayed progress and move a timed card to overflow.
		return true, tea.Batch(cmd, m.syncNotificationTimers(time.Now()))
	}
	return true, cmd
}

func (m *Model) mouse(event tea.MouseMsg) tea.Cmd {
	if m.page == "profiles" {
		if handled, cmd := m.profileDragMouse(event); handled {
			return cmd
		}
	}
	k := event.Mouse()
	m.notification.pointerID = 0
	for _, card := range m.notification.overlays {
		if layout.Overlap(layout.Region{X: k.X, Y: k.Y, W: 1, H: 1}, card.Bounds) {
			m.notification.pointerID = card.itemID
			break
		}
	}
	covered := m.tooltip.bounds.W > 0 && layout.Overlap(layout.Region{X: k.X, Y: k.Y, W: 1, H: 1}, m.tooltip.bounds)
	switch event.(type) {
	case tea.MouseClickMsg, tea.MouseWheelMsg:
		m.tooltip.dismiss()
	}
	if _, wheel := event.(tea.MouseWheelMsg); covered && !wheel {
		m.hover = ""
		return nil
	}
	if m.settings.Number.ID != "" {
		if click, ok := event.(tea.MouseClickMsg); ok && click.Button == tea.MouseLeft {
			var tab string
			for _, target := range m.targets {
				if click.X < target.X || click.X >= target.X+target.W || click.Y < target.Y || click.Y >= target.Y+target.H {
					continue
				}
				if target.ID == m.settings.Number.ID {
					return nil
				}
				if settingspage.IsTabID(target.ID) {
					tab = target.ID
				}
			}
			if cmd := m.updateCoreNumber(tea.KeyPressMsg{Code: tea.KeyEnter}); cmd != nil || m.settings.Number.ID != "" {
				if tab != "" && m.settings.Number.ID == "" {
					m.hover = tab
					m.settings.PointerFocus = true
					m.settingsAction(tab)
				}
				return cmd
			}
		} else {
			return nil
		}
	}
	if m.providersOpen {
		frame := m.providerFrame()
		return m.applyProviderFrame(frame, frame.Mouse(event, m.targets))
	}
	if m.notification.panel.open {
		m.notificationAction(m.notification.panel.mouse(event))
		return nil
	}
	if m.menu.IsOpen() {
		if _, motion := event.(tea.MouseMotionMsg); motion && m.page == "settings" && m.menu.HasSelect() {
			return nil
		}
		return m.applyMenuResult(m.menu.Mouse(event))
	}
	if m.ports.open {
		return m.portsMouse(event)
	}
	if m.form == clientUpdateForm {
		return m.clientUpdateMouse(event)
	}
	if m.page == "connections" && (m.connections.detail != nil || m.connections.confirming) {
		return m.connectionDialogMouse(event)
	}
	if (m.form == customizationForm || m.form == "profile-document") && !m.wizard.open && !m.wizard.networkOpen {
		if handled, cmd := m.profileTextareaMouse(event); handled {
			return cmd
		}
	}
	if _, wheel := event.(tea.MouseWheelMsg); wheel && m.notification.covers(k.X, k.Y) {
		return nil
	}
	if wheel, ok := event.(tea.MouseWheelMsg); ok && m.form == customizationForm {
		m.customizationWheel(wheel)
		return nil
	}
	if wheel, ok := event.(tea.MouseWheelMsg); ok && m.form == "profile-document" && !m.busy && !m.quitting {
		if e := m.profileDialogs.editor.inline; e != nil && e.preview != nil && !e.discardPrompt() {
			for _, hit := range m.targets {
				if hit.ID == profileEditorPreview && k.X >= hit.X && k.X < hit.X+hit.W && k.Y >= hit.Y && k.Y < hit.Y+hit.H {
					return e.preview.scroll(wheel)
				}
			}
		}
	}
	if wheel, ok := event.(tea.MouseWheelMsg); ok && m.form == "runtime-config" {
		return m.profileDialogs.runtimeConfig.scroll(wheel)
	}
	if wheel, ok := event.(tea.MouseWheelMsg); ok && m.form == "website-list" {
		m.websiteListWheel(wheel)
		return nil
	}
	if wheel, ok := event.(tea.MouseWheelMsg); ok && m.sidebarWheel(wheel) {
		return nil
	}
	if m.sidebarOpen && !m.wizard.open && !m.wizard.networkOpen && m.form == "" {
		if _, clicked := event.(tea.MouseClickMsg); clicked && k.Button == tea.MouseLeft && k.X >= min(sidebarWidth, m.width) {
			m.sidebarOpen, m.focus = false, "menu"
			return nil
		}
	}
	if _, clicked := event.(tea.MouseClickMsg); clicked && k.Button == tea.MouseRight {
		if m.page == "overview" {
			m.openWebsiteMenuAt(k.X, k.Y)
			return nil
		}
		m.openProfileMenuAt(k.X, k.Y)
		return nil
	}
	if _, wheel := event.(tea.MouseWheelMsg); wheel {
		if m.page == "settings" {
			m.hover = ""
		}
		if k.Button != tea.MouseWheelUp && k.Button != tea.MouseWheelDown {
			return nil
		}
		d := 3
		if k.Button == tea.MouseWheelUp {
			d = -3
		}
		if m.wizard.open || m.wizard.networkOpen {
			m.wizard.scroll = max(0, m.wizard.scroll+d)
		} else if m.page == "logs" && m.form == "" {
			m.applyLogs(m.logs.Scroll(d, m.logViewport()))
		} else if m.profileFieldsForm() {
			m.profileDialogs.fields.scrollBy(cmp.Compare(d, 0))
		} else if m.form == "" {
			m.scroll = max(0, m.scroll+d)
		}
		return nil
	}
	m.hover = ""
	_, pressed := event.(tea.MouseClickMsg)
	for _, r := range m.targets {
		if k.X >= r.X && k.X < r.X+r.W && k.Y >= r.Y && k.Y < r.Y+r.H {
			m.hover = r.ID
			if r.TooltipOnly() {
				return nil
			}
			if pressed && k.Button == tea.MouseLeft {
				if handled, cmd := m.clearInputField(r.ID); handled {
					return cmd
				}
				if m.wizard.open || m.wizard.networkOpen {
					m.wizard.focus = r.ID
					return m.wizardActivate(r.ID)
				}
				if m.form != "" {
					if m.form == "runtime-config" {
						return m.runtimeConfigClick(r.ID)
					}
					if m.form == "website-list" {
						return m.websiteListAction(r.ID)
					}
					if m.form == "website-editor" {
						return m.websiteEditorAction(r.ID)
					}
					if m.form == "tun-confirm" {
						return m.tunConfirmationAction(r.ID)
					}
					if m.profileFieldsForm() {
						return m.profileCreateMouse(r.ID)
					}
					if m.form == "profile-document" {
						return m.profileEditorActivate(r.ID)
					}
					if m.form == customizationForm {
						return m.customizationClick(r.ID)
					}
					if m.form == "profile-delete" {
						return m.profileDeleteMouse(r.ID)
					}
					return m.singleInputAction(r.ID)
				}
				if strings.HasPrefix(r.ID, "nav.") {
					popup := m.sidebarOpen
					m.browsePage(strings.TrimPrefix(r.ID, "nav."))
					if popup {
						m.settings.PointerFocus = m.page == "settings"
						m.enterContent()
					}
					return nil
				}
				if m.notificationAction(r.ID) {
					return nil
				}
				if r.ID == settingspage.GeoID && m.busy {
					return m.manageGeo()
				}
				if strings.HasPrefix(r.ID, "setup.") {
					m.focus = r.ID
					return m.inlineInstallActivate(r.ID)
				}
				if !m.busy || r.ID == "key-hints.toggle" || r.ID == "profiles.install" || r.ID == profilepage.CancelImportID || settingspage.IsTabID(r.ID) {
					if r.ID == "logo" {
						return m.startLogoPulse()
					}
					if m.page == "proxies" && (r.ID == "proxies.search" || r.ID == "proxies.search-hint") {
						return m.focusProxySearch()
					}
					m.focus = r.ID
					m.settings.PointerFocus = m.page == "settings"
					if handled, cmd := m.profileCardClick(r.ID); handled {
						return cmd
					}
					if m.page == "rules" && strings.HasPrefix(r.ID, "rule.") {
						m.selectRule(r.ID)
						return nil
					}
					return m.activate(r.ID)
				}
			}
			break
		}
	}
	return nil
}
