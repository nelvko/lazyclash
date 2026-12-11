package tui

import (
	"context"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/buildinfo"
	"github.com/nelvko/lazyclash/internal/clientrelease"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const (
	clientUpdateForm = "client-release"
	clientCopyLink   = "client-release.copy"
	clientClose      = "client-release.close"
)

type clientUpdateState struct {
	check             func(context.Context, string) clientrelease.Result
	request           context.Context
	cancel            context.CancelFunc
	latest            clientrelease.Result
	current, focus    string
	scroll, maxScroll int
	copyRequested     bool
}

type clientUpdateResult struct {
	request context.Context
	result  clientrelease.Result
	current string
}

func (m *Model) beginClientUpdate() tea.Cmd {
	s := &m.clientUpdate
	if m.page != "settings" || m.settings.AppTab != settingspage.AppGeneral || m.busy || m.quitting || m.feedbackDialogOpen() || s.request != nil {
		return nil
	}
	if n := &m.notification; len(n.items) > 0 {
		if at := slices.IndexFunc(n.items, func(item Notification) bool { return item.Key == settingspage.ClientUpdateID }); at >= 0 {
			m.dismissNotificationID(n.items[at].ID)
		}
	}
	ctx, cancel := context.WithCancel(m.ctx)
	s.request, s.cancel = ctx, cancel
	current, check := buildinfo.Version, s.check
	if check == nil {
		check = clientrelease.Check
	}
	return func() tea.Msg {
		return clientUpdateResult{request: ctx, result: check(ctx, current), current: current}
	}
}

func (m *Model) cancelClientUpdate() {
	s := &m.clientUpdate
	if s.cancel != nil {
		s.cancel()
		s.request, s.cancel = nil, nil
	}
}

func (m *Model) acceptClientUpdate(msg clientUpdateResult) {
	s := &m.clientUpdate
	if s.request == nil || s.request != msg.request {
		return
	}
	m.cancelClientUpdate()
	if m.page != "settings" || m.settings.AppTab != settingspage.AppGeneral || m.busy || m.quitting || m.feedbackDialogOpen() || m.sidebarOpen ||
		m.menu.IsOpen() || m.notification.panel.open {
		return
	}
	key, kind := "failed", "error"
	switch msg.result.Status {
	case clientrelease.Newer:
		s.current, s.latest, s.focus = msg.current, msg.result, clientClose
		s.scroll, s.copyRequested = 0, false
		m.form, m.hover = clientUpdateForm, ""
		m.tooltip.dismiss()
		return
	case clientrelease.Current:
		key, kind = "latest", "done"
	case clientrelease.Ahead:
		key, kind = "ahead", "info"
	case clientrelease.NotComparable:
		key, kind = "unknown", "info"
	case clientrelease.NoStableRelease:
		key, kind = "no_stable", "info"
	case clientrelease.RateLimited:
		key, kind = "rate_limit", "warning"
	case clientrelease.Malformed:
		key = "bad_response"
	}
	n := &m.notification
	n.nextOperation++
	n.publish(Notification{
		Key: settingspage.ClientUpdateID, Operation: n.nextOperation, Page: m.page,
		Kind: kind, Message: m.tr("client_update." + key), remaining: notificationSuccessDuration,
	}, slices.IndexFunc(n.items, func(item Notification) bool { return item.Key == settingspage.ClientUpdateID }))
}

func (m *Model) clientUpdateAction(id string) tea.Cmd {
	s := &m.clientUpdate
	switch id {
	case clientClose:
		m.form, m.hover = "", ""
		s.latest = clientrelease.Result{}
		m.focus = settingspage.ClientUpdateID
		m.revealContentFocus()
	case clientCopyLink:
		s.focus, s.copyRequested = id, true
		return tea.SetClipboard(s.latest.URL)
	}
	return nil
}

func (m *Model) clientUpdateKey(key string) tea.Cmd {
	s := &m.clientUpdate
	switch key {
	case "esc":
		return m.clientUpdateAction(clientClose)
	case "tab", "shift+tab", "left", "right":
		if s.focus == clientClose {
			s.focus = clientCopyLink
		} else {
			s.focus = clientClose
		}
	case "enter", "space", " ":
		return m.clientUpdateAction(s.focus)
	case "up", "k":
		s.scroll--
	case "down", "j":
		s.scroll++
	case "pgup", "home":
		s.scroll = 0
	case "pgdown", "end":
		s.scroll = s.maxScroll
	}
	return nil
}

func (m *Model) clientUpdateMouse(event tea.MouseMsg) tea.Cmd {
	pos := event.Mouse()
	s := &m.clientUpdate
	m.hover = ""
	switch event.(type) {
	case tea.MouseWheelMsg:
		switch pos.Button {
		case tea.MouseWheelDown:
			s.scroll += 3
		case tea.MouseWheelUp:
			s.scroll -= 3
		}
	case tea.MouseClickMsg, tea.MouseMotionMsg:
		for _, hit := range m.targets {
			if pos.X >= hit.X && pos.X < hit.X+hit.W && pos.Y >= hit.Y && pos.Y < hit.Y+hit.H {
				m.hover = hit.ID
				if _, click := event.(tea.MouseClickMsg); click && pos.Button == tea.MouseLeft {
					return m.clientUpdateAction(hit.ID)
				}
				break
			}
		}
	}
	return nil
}

func (m *Model) renderClientUpdate(base string) (string, []layout.Region) {
	s := &m.clientUpdate
	width := min(72, m.width)
	if width < 20 || m.modalHeight() < 7 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	pad := components.DialogPadding
	inner := width - 2*pad
	close := m.modalButton(clientClose, m.tr("profiles.close"), components.ButtonSecondary, s.focus)
	copy := m.modalButton(clientCopyLink, m.tr("client_update.copy"), components.ButtonPrimary, s.focus)
	footer := components.FooterButtons(inner, close, copy)
	versions := strings.Split(layout.Wrap(s.current+" → "+s.latest.Latest, inner), "\n")
	notes := s.latest.Notes
	if notes == "" {
		notes = m.tr("client_update.empty_notes")
	}
	lines := strings.Split(layout.Wrap(notes, inner), "\n")
	height := min(m.modalHeight(), 5+len(versions)+len(lines)+len(footer.Lines))
	surface := m.newModalSurface(width, height)
	put := func(row int, value, ink string) {
		surface.Put(pad, row, theme.Render(layout.Crop(value, inner), ink, modalBackground, false))
	}
	put(1, m.tr("client_update.title"), theme.Foreground)
	buttonY := height - 1 - len(footer.Lines)
	y := 2
	for _, line := range versions {
		if y >= buttonY {
			break
		}
		put(y, line, theme.Accent)
		y++
	}
	labelY := buttonY - 1
	if labelY >= y {
		if s.copyRequested {
			put(labelY, m.tr("notification.copyRequested"), theme.Muted)
		} else if len(lines) > labelY-y {
			put(labelY, m.tr("client_update.scroll"), theme.Muted)
		}
	}
	s.maxScroll = max(0, len(lines)-max(0, labelY-y))
	s.scroll = min(max(0, s.scroll), s.maxScroll)
	for i, line := range lines[s.scroll:] {
		if y+i >= labelY {
			break
		}
		put(y+i, line, theme.Foreground)
	}
	hits := surface.PutBlock(pad, buttonY, footer)
	return surface.Render(base), hits
}
