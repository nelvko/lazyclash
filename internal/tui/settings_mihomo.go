package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"
)

func (m *Model) saveCoreSetting(id, key, current, value string) tea.Cmd {
	if value == current || !m.pageSelectionMenuAvailable("settings") || !m.snapshot.Installed {
		return nil
	}
	label := m.tr("settings.coreSaving", m.tr(id))
	saved := m.tr("settings.coreSaved", m.tr(id))
	backend := m.backend
	op := notificationOperation{Key: id, Context: m.tr(id)}
	switch key {
	case "disable-keep-alive", "keep-alive-idle", "keep-alive-interval":
		return m.beginAction(label, func(ctx context.Context) resultMsg {
			review, err := backend.SetKeepAliveSetting(ctx, key, value)
			if err != nil {
				return resultMsg{err: err}
			}
			if review != nil {
				return resultMsg{keepAliveReview: &keepAliveReview{setting: id, value: value, confirmation: *review}}
			}
			return resultMsg{success: saved}
		}, op)
	}
	return m.begin(label, saved, func(ctx context.Context) error {
		return backend.SetCoreSetting(ctx, key, value)
	}, op)
}
