package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

// The event already carries the requested UI value. Business commands translate
// it to the persisted representation and publish a fresh observation on return.
func (m *Model) applySettingsSwitch(id string, on bool) tea.Cmd {
	switch id {
	case "key-hints.toggle":
		return m.saveKeyHints(!on)
	case settingspage.AutostartID:
		if !m.snapshot.Capabilities.Autostart.Supported {
			return nil
		}
		return m.begin(m.tr("model.updating_autostart"), m.tr("model.autostart_saved"), func(ctx context.Context) error {
			return m.backend.SetAutostart(ctx, on)
		}, notificationOperation{Key: id, Context: m.tr("settings.autostart")})
	}
	key, current, value := settingspage.ToggleEdit(m.snapshot.CoreSettings, id, on)
	return m.saveCoreSetting(id, key, current, value)
}
