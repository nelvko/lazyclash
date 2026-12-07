package settings

import (
	"net"
	"strconv"
	"strings"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

// Desktop, shell and host each report their own management capability.
func NetworkCard(o Options, width int) Card {
	enabled := !o.Busy && !o.StateUnavailable && o.SystemSettings
	row := func(id, label, value string) settingsRow {
		return settingsRow{label: o.Locale.T(label), value: value, control: settingsLink, rightAlign: true,
			actions: []action{{id: id, label: settingsDetailChevron, enabled: enabled}}}
	}
	var rows []settingsRow
	if o.Snapshot.Installed {
		rows = append(rows, row("network.terminalDetails", "terminal.title", o.Snapshot.TerminalProxy.Shell))
	}
	if o.SystemSettings {
		rows = append(rows, row("network.systemDetails", "dashboard.field.systemProxy", o.Snapshot.SystemProxy.Desktop))
	}
	if o.Snapshot.Installed {
		scope := "network.tunConfig.requiresSystem"
		if o.Snapshot.Capabilities.TUN.Supported {
			scope = "network.tunConfig.scope"
		}
		rows = append(rows, row("network.tunDetails", "dashboard.network.tun", o.Locale.T(scope)))
	}
	if len(rows) == 0 {
		return Card{}
	}
	card := settingsSection(o, width, o.Locale.T("dashboard.overview.network"), "", rows)
	card.Sections = []layout.Region{{ID: "settings.network", W: width, H: len(card.Lines)}}
	return card
}
func LANAccessSummary(s app.RuntimeSettings, locale i18n.Localizer) string {
	if !s.AllowLAN {
		return locale.T("dashboard.control.off")
	}
	address := s.ConfiguredBindAddress()
	if address == "*" {
		address = locale.T("settings.allAddresses")
	}
	return locale.T("dashboard.control.on") + " · " + address
}

func AccessRulesSummary(s app.RuntimeSettings, locale i18n.Localizer) string {
	if s.LANAllowedIPs == mihomo.DefaultLANAllowedIPs && s.LANDisallowedIPs == "" {
		return locale.T("access.rulesDefault")
	}
	if s.DeniesAllSources() {
		return locale.T("access.rulesDenyAll")
	}
	return locale.T("access.rulesCounts", len(strings.Fields(s.LANAllowedIPs)), len(strings.Fields(s.LANDisallowedIPs)))
}

func ControllerAddress(s app.RuntimeSettings) string {
	if s.ControllerPort == 0 {
		return ""
	}
	host := s.ControllerHost
	if host == "" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, strconv.Itoa(s.ControllerPort))
}
