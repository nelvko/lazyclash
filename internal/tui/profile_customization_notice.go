package tui

import (
	"fmt"

	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func workspaceSaveCloseID(id uint64) string {
	return fmt.Sprintf("notification.close.%d", id)
}

// Publish only the completed save, not progress or errors from its editor.
// Unlike a dashboard toast, it belongs to this instance of one preview.
func (m *Model) publishWorkspaceSaveNotice(message string) {
	c := &m.profileDialogs.customization
	n := &m.notification
	op := n.operation
	n.publish(Notification{
		Operation: op.ID, Key: op.Key, Page: op.Page, Message: message, Kind: "done",
		workspacePage: c.page.name, remaining: notificationSuccessDuration,
	}, -1)
	c.saveNoticeID = n.nextID
}

func (m *Model) ownsWorkspaceSaveNotice(item Notification) bool {
	c := &m.profileDialogs.customization
	return item.workspacePage != "" && item.ID == c.saveNoticeID && item.workspacePage == c.page.name &&
		m.form == customizationForm && !m.busy && !m.quitting
}

func (m *Model) workspaceSaveNotice() *Notification {
	id := m.profileDialogs.customization.saveNoticeID
	if id == 0 {
		return nil
	}
	for i, item := range m.notification.items {
		if item.ID == id && m.ownsWorkspaceSaveNotice(item) {
			return &m.notification.items[i]
		}
	}
	return nil
}

func (m *Model) discardLeftWorkspaceNotices() {
	for i := len(m.notification.items) - 1; i >= 0; i-- {
		item := m.notification.items[i]
		if item.workspacePage != "" && !m.ownsWorkspaceSaveNotice(item) {
			m.dismissNotificationID(item.ID)
		}
	}
}

// Compose just this card above the preview. A compact window uses the blank
// top chrome row, so neither the caption nor any document cell is displaced.
func (m *Model) renderWorkspaceSaveNotice(o dashboardOptions) []notificationOverlay {
	item := m.workspaceSaveNotice()
	if item == nil {
		return nil
	}
	if len(m.targets) == 0 {
		// A resize notice is not a live preview; never queue a toast for later.
		m.dismissNotificationID(item.ID)
		return nil
	}
	right, height := 2, 3
	if sidebarVisible(o.Width, o.Height) {
		right = 3
	}
	compact := !m.canFloatDocument()
	if compact {
		height = 1
	}
	o.Focus, o.Notifications = m.profileDialogs.customization.page.focus, []Notification{*item}
	area := layout.Region{W: o.Width - right, H: height}
	cards := placeNotificationStack(o, area, compact, m.targets)
	if len(cards) != 1 || len(cards[0].Targets) != 1 {
		m.dismissNotificationID(item.ID)
		return nil
	}
	card := cards[0]
	m.screen = layout.Overlay(m.screen, card.Content, card.Bounds.X, card.Bounds.Y, o.Width, o.Height)
	m.targets = append(m.targets, card.Targets...)
	return cards
}
