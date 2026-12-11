package settings

import (
	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

type Model struct {
	Tab          Tab
	AppTab       AppTab
	PointerFocus bool
	Shortcut     string
	Number       NumberEditor
}

func (m *Model) SelectTab(id string) bool {
	for tab, target := range appSettingsTabs {
		if target == id {
			m.AppTab = AppTab(tab)
			return true
		}
	}
	for tab, target := range coreSettingsTabs {
		if target == id {
			m.Tab = Tab(tab)
			return true
		}
	}
	return false
}

func (m *Model) MoveTab(key, focus string) string {
	var items []string
	var next int
	switch focus {
	case m.AppTab.ID():
		items, next = appSettingsTabs[:], int(m.AppTab)
	case m.Tab.ID():
		items, next = coreSettingsTabs[:], int(m.Tab)
	default:
		return ""
	}
	count := len(items)
	switch key {
	case "left", "h":
		next = (next + count - 1) % count
	case "right", "l":
		next = (next + 1) % count
	case "home":
		next = 0
	case "end":
		next = count - 1
	default:
		return ""
	}
	m.SelectTab(items[next])
	return items[next]
}

func (t Tab) ID() string    { return coreSettingsTabs[t] }
func (t AppTab) ID() string { return appSettingsTabs[t] }

type Options struct {
	Snapshot                                                                                           app.Snapshot
	Locale                                                                                             i18n.Localizer
	Tab                                                                                                Tab
	AppTab                                                                                             AppTab
	Number                                                                                             *NumberEditor
	InitialSnapshot                                                                                    components.EmptyStateOptions
	Height                                                                                             int
	Focus, Hover, OpenSelect, PendingOperation                                                         string
	LanguagePreference, Theme, EffectiveTheme, StartPage, EditorCommand, DownloadMethod                string
	Busy, Dim, PlainButtons, Monochrome, HideKeyHints, KeyHintsPending, StateUnavailable, PointerFocus bool
	GeoBusy, SystemSettings, Tooltips, ClientUpdatePending                                             bool
}

type action struct {
	id, label        string
	enabled, primary bool
}

type Card struct {
	layout.Block
	Sections []layout.Region
}

func (b *Card) append(block Card) {
	offset := len(b.Lines)
	b.Append(block.Block)
	for _, area := range block.Sections {
		area.Y += offset
		b.Sections = append(b.Sections, area)
	}
}

func (o Options) button(id string, primary bool, surface string) components.ButtonOptions {
	kind := components.ButtonSecondary
	if primary {
		kind = components.ButtonPrimary
	}
	return components.ButtonOptions{Kind: kind, Surface: surface, Focused: o.Focus == id, Hovered: o.Hover == id, Plain: o.PlainButtons, Dim: o.Dim}
}

func (o Options) switchOptions(id, surface string) components.SwitchOptions {
	return components.SwitchOptions{Surface: surface, Focused: o.Focus == id, Hovered: o.Hover == id, Plain: o.PlainButtons, Dim: o.Dim}
}
