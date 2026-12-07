package tui

import (
	"cmp"
	"strings"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func (m *Model) openOverviewSettings(section, target string) {
	m.browsePage("settings")
	m.settings.shortcut = section
	m.settings.pointerFocus = false
	m.focus = target

	o := m.navigationOptions()
	left, _, _ := settingsColumns(o, dashboardBodyWidth(o))
	for _, card := range left.cards {
		if card.ID == section {
			// Reveal the section from its heading if it is taller than the viewport.
			card.H = min(card.H, max(1, dashboardGeometry(o).height))
			m.revealBodyTarget(card)
			break
		}
	}
	m.revealContentFocus()
}

func settingsCore(o dashboardOptions, width int) cardBlock {
	tr, s := o.Locale.T, o.Snapshot
	title := tr("settings.core")
	download := settingsRow{
		label: tr("settings.downloadSettings"), value: tr("wizard.method." + cmp.Or(o.DownloadMethod, download.MethodDirect)),
		control: settingsLink, rightAlign: true,
		actions: []overviewControlButton{{id: "network", label: settingsDetailChevron, enabled: !o.Busy}},
	}
	if o.StateUnavailable {
		if state := o.initialSnapshot; state.Title != "" {
			row := settingsRow{label: state.Title, note: state.Detail, control: settingsTrailing, rightAlign: true}
			if state.Error {
				row.actions = []overviewControlButton{{id: state.ActionID, label: state.ActionLabel, enabled: !o.Busy && !state.Disabled, primary: true}}
			}
			return settingsSection(o, width, title, "", []settingsRow{row, download})
		}
		return settingsSection(o, width, title, "", []settingsRow{
			{label: tr("settings.mihomoVersion"), value: tr("dashboard.status.unknown"), control: settingsReadOnly},
			download,
		})
	}
	if !s.Installed {
		if reason := installPlatformReason(s, o.Locale); reason != "" {
			return settingsSection(o, width, title, "", []settingsRow{
				{label: tr("settings.mihomoVersion"), value: tr("dashboard.status.notInstalled"), note: reason, control: settingsReadOnly},
				download,
			})
		}
		return settingsSection(o, width, title, "", []settingsRow{
			{label: tr("settings.mihomoVersion"), value: tr("dashboard.status.notInstalled"), control: settingsTrailing, rightAlign: true,
				actions: []overviewControlButton{{id: "install", label: tr("dashboard.action.install"), enabled: !o.Busy, primary: true}}},
			download,
		})
	}

	version := cmp.Or(layout.Clean(s.Version), tr("dashboard.status.unknown"))
	rows := []settingsRow{
		{label: tr("settings.mihomoVersion"), control: settingsLink, rightAlign: true,
			actions: []overviewControlButton{{id: "install", label: version + " " + settingsDetailChevron, enabled: !o.Busy}}},
		{label: tr("core_update.check"), control: settingsLink,
			actions: []overviewControlButton{{id: "core.checkUpdate", label: settingsDetailChevron, enabled: !o.Busy}}},
		download,
	}

	if runtimeStopIssue(s, o.Locale) == "" {
		rows = append(rows, settingsAutostart(o))
	}

	serviceTitle := tr("dashboard.overview.serviceLabel")
	switch s.Capabilities.Scope {
	case "user":
		serviceTitle = tr("settings.userService")
	case "system":
		serviceTitle = tr("settings.systemService")
	}
	if s.Capabilities.Backend == service.BuiltinBackend {
		serviceTitle = managerLabel(o.Locale, s.Capabilities)
	}
	restart := settingsRow{label: serviceTitle, control: settingsTrailing, rightAlign: true,
		actions: []overviewControlButton{{id: "restart", label: tr("dashboard.action.restart"), enabled: !o.Busy && runtimeControlIssue(s, o.Locale) == ""}}}
	if s.GeoRestartPending {
		restart.note, restart.color = tr("settings.geoRestart"), theme.Warning
	}
	rows = append(rows, restart)
	card := settingsSection(o, width, title, "", rows)
	card.cards = []layout.Region{{ID: "settings.core", W: width, H: len(card.Lines)}}
	return card
}

const autostartToggleTarget = "autostart.toggle"

func autostartActionLabel(enabled bool) string {
	if enabled {
		return "dashboard.settings.disableAutostart"
	}
	return "dashboard.settings.enableAutostart"
}

func autostartStateKnown(s app.Snapshot) bool {
	return s.Capabilities.Autostart.Supported && s.ServiceError == "" && (s.Service.EnableState == "enabled" || s.Service.EnableState == "disabled")
}

func settingsAutostart(o dashboardOptions) settingsRow {
	tr, s := o.Locale.T, o.Snapshot
	label := tr("settings.autostart")
	if !s.Capabilities.Autostart.Supported {
		return settingsRow{label: label, value: tr("dashboard.status.unsupported"), control: settingsReadOnly, rightAlign: true}
	}
	note := ""
	if s.Capabilities.Backend == service.SystemdBackend && s.Capabilities.Scope == "user" {
		switch {
		case s.ServiceError != "" || !s.Service.LingerKnown:
			note = tr("dashboard.settings.lingerUnknown")
		case !s.Service.Linger:
			note = tr("dashboard.settings.lingerDisabled")
		}
	}
	if autostartStateKnown(s) {
		row := o.switchRow(autostartToggleTarget, label)
		row.note = note
		if s.Desired.Known && s.Desired.Autostart != s.Service.Enabled {
			row.note = strings.TrimSpace(note + "\n" + tr("diagnostic.snapshot.autostartDrift"))
			row.color = theme.Warning
		}
		return row
	}
	return settingsRow{label: label, note: note, value: tr("dashboard.status.unknown"), control: settingsReadOnly, rightAlign: true}
}
