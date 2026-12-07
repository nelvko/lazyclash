package tui

import (
	"context"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type coreRemovalTarget struct {
	settings    app.RuntimeSettings
	serviceName string
	scope       string
}

// The settings page can only offer removal for an observed, stopped instance.
// The backend checks the reviewed installation and service again under its lock.
func (m *Model) coreRemovalIssue() string {
	s := m.snapshot
	switch {
	case m.wizard.step == stepRemoveCore && (s.ServiceName != m.wizard.removalTarget.serviceName || s.Capabilities.Scope != m.wizard.removalTarget.scope):
		return m.tr("diagnostic.removal.installationChanged")
	case !m.snapshotReady || m.snapshotStale || s.ServiceError != "":
		return m.tr("settings.removeUnknown")
	case !s.Installed:
		return m.tr("runtime.not_installed")
	case !s.Capabilities.Runtime.Supported || (s.Capabilities.Scope != "system" && s.Capabilities.Scope != "user"):
		return m.tr("runtime.management_unavailable")
	case s.Service.Active || s.Service.PID != 0 || s.Service.State == "activating" || s.Service.State == "deactivating" || s.Service.State == "reloading":
		return m.tr("settings.removeStop")
	case s.Service.State != "inactive" && s.Service.State != "failed":
		return m.tr("settings.removeUnknown")
	case s.Service.Enabled || strings.HasPrefix(s.Service.EnableState, "enabled"):
		return m.tr("settings.removeDisable")
	case s.Capabilities.Autostart.Supported && !settingspage.AutostartKnown(s):
		return m.tr("settings.removeUnknown")
	}
	return ""
}

func (m *Model) coreRemovalDocument(d wizardDocument) (wizardDocument, []wizardButton, string) {
	scope := "settings.userService"
	if m.wizard.removalTarget.scope == "system" {
		scope = "settings.systemService"
	}
	d.pair(m.tr(scope), m.wizard.removalTarget.serviceName)
	d.space()
	d.line(m.tr("settings.removeEffect"))
	d.line(m.tr("settings.removeKeep"))
	buttons := []wizardButton{{"cancel", m.tr("wizard.cancel")}}
	if issue := m.coreRemovalIssue(); issue != "" {
		d.line(theme.Render(issue, theme.Warning, modalBackground, false))
		m.wizard.focus = "cancel"
	} else {
		buttons = append(buttons, wizardButton{"confirm-removal", m.tr("settings.removeConfirm")})
	}
	return d, buttons, m.tr("settings.remove")
}

func (m *Model) coreRemovalAction(id string) tea.Cmd {
	w := &m.wizard
	if !w.open || m.busy || m.quitting {
		return nil
	}
	switch id {
	case "back", "cancel":
		w.step, w.focus, w.reveal = stepCore, "remove-core", true
		if m.coreRemovalIssue() != "" {
			w.focus = "cancel"
		}
	case "confirm-removal":
		if m.coreRemovalIssue() != "" || !slices.Contains(w.controls, id) {
			return nil
		}
		observed, backend := w.removalTarget.settings, m.backend
		w.open, w.step = false, stepCore
		label := m.tr("settings.remove")
		return m.begin(m.tr("settings.removing"), m.tr("settings.removed"), func(ctx context.Context) error {
			return backend.RemoveInstalledCore(ctx, observed)
		}, notificationOperation{Key: "core.remove", Context: label})
	}
	return nil
}
