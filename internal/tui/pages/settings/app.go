package settings

import (
	"strconv"
	"strings"

	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

type AppTab int

const (
	AppGeneral AppTab = iota
	AppSubscriptions
	AppSpeedTest
)

var appSettingsTabs = [...]string{"settings.appTab.general", "settings.appTab.profiles", "settings.appTab.speedTest"}

func IsTabID(id string) bool {
	return strings.HasPrefix(id, "settings.tab.") || strings.HasPrefix(id, "settings.appTab.")
}

func AppCardTarget(id string) bool {
	switch id {
	case "settings.language", "settings.startPage", "settings.theme", "key-hints.toggle",
		"editor.configure", ClientUpdateID:
		return true
	}
	return strings.HasPrefix(id, "settings.app.") || strings.HasPrefix(id, "settings.appTab.")
}

func Interface(o Options, width int) Card {
	title := o.Locale.T("settings.interface")
	var selected Card
	height := 0
	for tab := range appSettingsTabs {
		rows := []settingsRow{{control: settingsTabStrip, tabItems: appSettingsTabs[:], selectedTab: AppTab(tab).ID(), loose: true}}
		rows = append(rows, appSettingsRows(o, AppTab(tab), width)...)
		card := settingsSection(o, width, title, "", rows)
		height = max(height, len(card.Lines))
		if AppTab(tab) == o.AppTab {
			selected = card
		}
	}
	for len(selected.Lines) < height {
		selected.Lines = append(selected.Lines, selected.Lines[0])
	}
	return selected
}

func appSettingsRows(o Options, tab AppTab, width int) []settingsRow {
	p := o.Snapshot.ClientSettings
	tr := o.Locale.T
	link := func(key preferences.ClientSetting, value string) settingsRow {
		id := string(key)
		return settingsRow{
			label: tr(id), value: layout.Clean(value), control: settingsLink, rightAlign: true,
			actions: []action{{id: id, label: settingsDetailChevron, enabled: !o.Busy}},
		}
	}
	switch tab {
	case AppSubscriptions:
		return []settingsRow{link(preferences.SubscriptionUserAgent, p.UserAgent()), link(preferences.SubscriptionTimeout, tr("settings.seconds", strconv.Itoa(p.TimeoutSeconds())))}
	case AppSpeedTest:
		return []settingsRow{link(preferences.ManualDelayEndpoint, p.DelayURL())}
	default:
		return generalSettingsRows(o, width)
	}
}
