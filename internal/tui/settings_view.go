package tui

import (
	"cmp"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/buildinfo"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/termtext"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const settingsDetailChevron = "❯"

type settingsControl uint8

const (
	settingsInline settingsControl = iota
	settingsTrailing
	settingsSelect
	settingsSwitch
	settingsLink
	settingsReadOnly
	settingsAddress
	settingsGroup
	settingsTabStrip
)

type settingsRow struct {
	label, value, note string
	color              string
	actions            []overviewControlButton
	control            settingsControl
	switchValue        components.Switch
	tip                layout.Tooltip
	rightAlign         bool // Keep the current value at the trailing edge when the label wraps.
}

func themeMenuItems(locale i18n.Localizer) []components.MenuItem {
	return []components.MenuItem{
		{ID: preferences.ThemeAuto, Label: locale.T("settings.theme.auto")},
		{ID: preferences.ThemeLight, Label: locale.T("settings.theme.light")},
		{ID: preferences.ThemeDark, Label: locale.T("settings.theme.dark")},
	}
}

func (o dashboardOptions) settingsDropdown(id string) components.Dropdown {
	switch id {
	case "settings.language":
		return components.Dropdown{Value: cmp.Or(o.LanguagePreference, i18n.Auto), Items: []components.MenuItem{
			{ID: i18n.Auto, Label: o.Locale.T("language.auto")},
			{ID: i18n.English, Label: "English"},
			{ID: i18n.Chinese, Label: "简体中文"},
		}}
	case "settings.startPage":
		pages := navPages()
		items := make([]components.MenuItem, len(pages))
		for i, page := range pages {
			items[i] = components.MenuItem{ID: page, Label: pageTitle(page, o.Locale)}
		}
		return components.Dropdown{Items: items, Value: cmp.Or(o.StartPage, preferences.StartPageOverview)}
	case "settings.theme":
		return components.Dropdown{Items: themeMenuItems(o.Locale), Value: cmp.Or(o.Theme, preferences.ThemeDark)}
	case "settings.logLevel":
		return components.Dropdown{Items: coreLogLevelItems, Value: o.Snapshot.CoreSettings.LogLevel}
	case "settings.geodataLoader":
		return components.Dropdown{Value: o.Snapshot.CoreSettings.GeodataLoader, Items: []components.MenuItem{
			{ID: "memconservative", Label: o.Locale.T("settings.loaderMemory")},
			{ID: "standard", Label: o.Locale.T("settings.loaderStandard")},
		}}
	case "settings.findProcessMode":
		return components.Dropdown{Value: o.Snapshot.CoreSettings.FindProcessMode, Items: []components.MenuItem{
			{ID: "strict", Label: o.Locale.T("settings.processAsNeeded")},
			{ID: "always", Label: o.Locale.T("settings.processAlways")},
			{ID: "off", Label: o.Locale.T("settings.processOff")},
		}}
	}
	return components.Dropdown{}
}

func settingsSelectRow(o dashboardOptions, id, label string) settingsRow {
	return settingsRow{label: label, control: settingsSelect, actions: []overviewControlButton{
		{id: id, enabled: !o.Busy},
	}}
}

func (o dashboardOptions) switchRow(id, label string) settingsRow {
	control, _ := o.settingsSwitch(id)
	return settingsRow{label: label, control: settingsSwitch, switchValue: control,
		actions: []overviewControlButton{{id: id, enabled: control.Enabled()}}}
}

const (
	settingsColumnGap       = 2
	settingsColumnsMinWidth = 80
)

func settingsColumns(o dashboardOptions, width int) (left, right cardBlock, leftWidth int) {
	stack := func(cardWidth int, sections ...func(dashboardOptions, int) cardBlock) cardBlock {
		var column cardBlock
		for _, section := range sections {
			card := section(o, cardWidth)
			if len(card.Lines) == 0 {
				continue
			}
			if len(column.Lines) > 0 {
				column.Blank()
			}
			column.appendCards(card)
		}
		return column
	}
	if width < settingsColumnsMinWidth {
		if !o.Snapshot.Installed {
			return stack(width, settingsInterface, settingsCore, settingsMihomo, settingsNetwork), cardBlock{}, width
		}
		return stack(width, settingsInterface, settingsMihomo, settingsCore, settingsNetwork), cardBlock{}, width
	}
	leftWidth = (width - settingsColumnGap) / 2
	left = stack(leftWidth, settingsInterface, settingsCore, settingsNetwork)
	right = settingsMihomo(o, width-leftWidth-settingsColumnGap)
	return left, right, leftWidth
}

func settingsContent(o dashboardOptions, width int) (string, []layout.Region) {
	left, right, leftWidth := settingsColumns(o, width)
	if leftWidth == width {
		return strings.Join(left.Lines, "\n"), left.Targets
	}
	blank := func(cells int) string {
		return theme.Render(strings.Repeat(" ", cells), theme.Foreground, theme.Background, o.Dim)
	}
	leftBlank, gutter, rightBlank := blank(leftWidth), blank(settingsColumnGap), blank(width-leftWidth-settingsColumnGap)
	lines := make([]string, max(len(left.Lines), len(right.Lines)))
	for y := range lines {
		l, r := leftBlank, rightBlank
		if y < len(left.Lines) && left.Lines[y] != "" {
			l = left.Lines[y]
		}
		if y < len(right.Lines) && right.Lines[y] != "" {
			r = right.Lines[y]
		}
		lines[y] = l + gutter + r
	}
	targets := left.Targets
	for _, hit := range right.Targets {
		hit.X += leftWidth + settingsColumnGap
		targets = append(targets, hit)
	}
	return strings.Join(lines, "\n"), targets
}

func settingsInterface(o dashboardOptions, width int) cardBlock {
	tr := o.Locale.T
	hints := o.switchRow("key-hints.toggle", tr("dashboard.interface.keyHints"))
	hints.tip = layout.Tooltip{Owner: "key-hints.toggle", Text: tr("settings.keyHints.tooltip")}
	return settingsSection(o, width, tr("settings.interface"), "", []settingsRow{
		settingsSelectRow(o, "settings.language", tr("dashboard.language.title")),
		settingsSelectRow(o, "settings.startPage", tr("settings.startPage")),
		hints,
		settingsThemeRow(o),
		{label: tr("settings.editor"), value: layout.Clean(o.EditorCommand), control: settingsLink, rightAlign: true,
			actions: []overviewControlButton{{id: "editor.configure", label: settingsDetailChevron, enabled: !o.Busy}}},
		{label: tr("settings.clientVersion"), value: buildinfo.Version, control: settingsReadOnly, rightAlign: true},
	})
}

func settingsThemeRow(o dashboardOptions) settingsRow {
	row := settingsSelectRow(o, "settings.theme", o.Locale.T("settings.theme"))
	if o.Theme == preferences.ThemeAuto {
		effective := components.Dropdown{Items: themeMenuItems(o.Locale), Value: o.EffectiveTheme}
		row.note = o.Locale.T("settings.themeAuto", effective.Label())
	}
	return row
}

// Keep keyboard focus distinct from both the card and the inactive rail in ANSI 256.
func (o dashboardOptions) markSettingsRow() bool {
	return o.Monochrome || o.EffectiveTheme == preferences.ThemeLight
}

// Navigation, hints and tooltips use the logical focus even when the settings
// control itself has no visible focus indicator.
func (o dashboardOptions) settingsControlAppearance() dashboardOptions {
	o.Hover = ""
	if o.settingsPointerFocus || o.markSettingsRow() && o.OpenDropdown == o.Focus {
		o.Focus = ""
	}
	return o
}

func settingsSection(o dashboardOptions, width int, title, description string, rows []settingsRow) cardBlock {
	o = o.settingsControlAppearance()
	inset := min(2, max(0, (width-1)/2))
	inner := max(1, width-2*inset)
	padding := strings.Repeat(" ", inset)
	blank := theme.Render(strings.Repeat(" ", width), theme.Foreground, theme.Panel, o.Dim)
	b := cardBlock{Block: layout.Block{Lines: []string{blank}}}
	header := lipgloss.NewStyle().Bold(true).Render(title)
	for _, line := range strings.Split(layout.Wrap(header, inner), "\n") {
		b.Lines = append(b.Lines, theme.Render(padding+layout.Pad(line, inner)+padding, theme.Foreground, theme.Panel, o.Dim))
	}
	if description != "" {
		for _, line := range strings.Split(layout.Wrap(description, inner), "\n") {
			b.Lines = append(b.Lines, theme.Render(padding+layout.Pad(line, inner)+padding, theme.Muted, theme.Panel, o.Dim))
		}
	}

	labelColumn := 0
	for _, row := range rows {
		labelColumn = max(labelColumn, ansi.StringWidth(row.label))
	}
	tabbed := len(rows) > 0 && rows[0].control == settingsTabStrip
	spacious := tabbed && width >= 48 && o.Height >= 36
	rowIndent := 0
	if spacious {
		rowIndent = 2
	}
	for i, row := range rows {
		if !tabbed || spacious || row.control == settingsGroup || row.control == settingsTabStrip {
			b.Lines = append(b.Lines, blank)
		}
		if spacious && row.control == settingsGroup && i > 0 && rows[i-1].control != settingsTabStrip {
			b.Lines = append(b.Lines, blank)
		}
		if row.control == settingsTabStrip {
			b.Append(settingsTabs(o, width, inset))
			continue
		}
		if row.control == settingsGroup {
			for _, line := range strings.Split(layout.Wrap(row.label, inner), "\n") {
				b.Lines = append(b.Lines, theme.Render(padding+layout.Pad(line, inner)+padding, theme.Accent, theme.Panel, o.Dim))
			}
			continue
		}
		surface, focused := theme.Panel, false
		for _, action := range row.actions {
			if action.enabled && o.Focus == action.id {
				focused = true
				if !o.markSettingsRow() {
					surface = theme.SettingsRowHighlight
				}
				break
			}
		}
		item := renderSettingsRow(o, row, inner-rowIndent, min(28, labelColumn), surface)
		for y, line := range item.Lines {
			prefix := padding
			if y == 0 && focused && (o.markSettingsRow() || row.control == settingsLink) && inset > 0 {
				marker := "›"
				if o.EffectiveTheme == preferences.ThemeLight {
					marker = theme.Render(marker, theme.Focus, surface, o.Dim)
				}
				prefix = marker + padding[1:]
			}
			item.Lines[y] = theme.Render(prefix+layout.Pad(strings.Repeat(" ", rowIndent)+line, inner)+padding, theme.Foreground, surface, o.Dim)
		}
		for j := range item.Targets {
			item.Targets[j].X += inset + rowIndent
		}
		if row.control == settingsLink && len(item.Targets) == 1 && item.Targets[0].InputWidth == 0 {
			item.Targets[0] = layout.Region{ID: item.Targets[0].ID, W: width, H: len(item.Lines)}
		}
		b.Append(item)
	}
	b.Lines = append(b.Lines, blank)
	return b
}

func renderSettingsRow(o dashboardOptions, row settingsRow, inner, labelColumn int, surface string) layout.Block {
	if o.coreNumber != nil && len(row.actions) == 1 && row.actions[0].id == o.coreNumber.id {
		return o.coreNumber.row(o, row.label, inner, surface)
	}
	var b layout.Block
	style := func(s, color string) string { return theme.Render(s, color, surface, o.Dim) }
	addText := func(s, color string) {
		for _, line := range strings.Split(layout.Wrap(s, inner), "\n") {
			b.Lines = append(b.Lines, style(line, color))
		}
	}
	addTrailingLine := func(line, ink string) {
		line = layout.Crop(line, inner)
		b.Lines = append(b.Lines, style(strings.Repeat(" ", max(0, inner-ansi.StringWidth(line)))+line, ink))
	}
	addTrailingValue := func(value, ink string) {
		for line := range strings.SplitSeq(ansi.Hardwrap(value, inner, true), "\n") {
			addTrailingLine(line, ink)
		}
	}
	color := row.color
	if color == "" {
		color = theme.Muted
	}
	if row.tip.Text != "" {
		b = tooltipLabel(row.tip, row.label, o, surface, inner)
	} else if row.label != "" {
		addText(row.label, theme.Foreground)
	}
	if row.control == settingsLink && len(row.actions) == 1 && ansi.StringWidth(row.actions[0].label) > inner {
		action := row.actions[0]
		ink := theme.Foreground
		if action.enabled {
			b.Targets = append(b.Targets, layout.Region{ID: action.id, W: inner, H: 1})
		} else {
			ink = theme.Disabled
		}
		addTrailingValue(action.label, ink)
		return b
	}
	// A shared label column keeps values close to their names on wide cards.
	// Long labels, values and action groups flow below instead of truncating.
	valueWithAction := (row.control == settingsTrailing || row.control == settingsAddress) && row.rightAlign && row.value != ""
	if row.value != "" && row.control != settingsLink && !valueWithAction {
		valueWidth := ansi.StringWidth(row.value)
		column := labelColumn + 2
		if row.control == settingsReadOnly {
			column = inner - valueWidth
		}
		if len(b.Lines) == 1 && ansi.StringWidth(b.Lines[0])+2 <= column && column+valueWidth <= inner {
			gap := column - ansi.StringWidth(b.Lines[0])
			b.Lines[0] += style(strings.Repeat(" ", gap), theme.Foreground) + style(row.value, color)
		} else if row.rightAlign {
			addTrailingValue(row.value, color)
		} else {
			addText(row.value, color)
		}
	}
	if len(row.actions) > 0 {
		var values []string
		total := 0
		for _, action := range row.actions {
			options := dashboardButtonOptions(action.id, o, action.primary, surface)
			options.Disabled = !action.enabled
			// One row marker suffices for a single control. When actions share
			// a row, mark the focused action as well.
			if o.markSettingsRow() && len(row.actions) == 1 {
				options.Focused = false
			}
			var face string
			switch row.control {
			case settingsSelect:
				face, _ = o.settingsDropdown(action.id).Render(action.id, options, o.OpenDropdown == action.id, inner)
			case settingsLink:
				ink := theme.Foreground
				if !action.enabled {
					ink = theme.Disabled
				}
				caption := action.label
				if row.value != "" {
					// Keep the arrow visible when a command is too long for the row.
					suffixWidth := 1 + ansi.StringWidth(caption)
					room := inner - ansi.StringWidth(row.label) - 2
					if room <= suffixWidth {
						room = inner
					}
					if preview := layout.Crop(row.value, room-suffixWidth); preview != "" {
						caption = preview + " " + caption
					}
				}
				face = style(caption, ink)
			case settingsAddress:
				ink := theme.Accent
				if !action.enabled {
					ink = theme.Disabled
				}
				face = style(action.label, ink)
			case settingsSwitch:
				switchStyle := o.switchOptions(action.id, surface)
				switchStyle.Focused = options.Focused
				face = row.switchValue.View(switchStyle)
			default:
				face = components.Button(action.label, options)
			}
			value := layout.Crop(face, inner)
			values = append(values, value)
			total += ansi.StringWidth(value)
		}
		// Keep the value and its actions together at the trailing edge when they fit.
		prefix := ""
		if valueWithAction {
			value, gap := row.value, 1
			if row.control == settingsAddress {
				lines := termtext.WrapProxyAddress(value, inner)
				for _, line := range lines[:len(lines)-1] {
					addTrailingLine(line, color)
				}
				value, gap = lines[len(lines)-1], 2
			}
			if w := ansi.StringWidth(value) + gap; w+total <= inner {
				prefix = style(value+strings.Repeat(" ", gap), color)
				total += w
			} else {
				addTrailingValue(value, color)
			}
		}
		x := 0
		if len(b.Lines) == 1 {
			used := ansi.StringWidth(b.Lines[0])
			available := inner - used - total
			gap := labelColumn + 2 - used
			switch {
			case row.control != settingsInline:
				gap = max(2, available)
			case row.value != "":
				gap = 1
			}
			if gap > 0 && gap <= available {
				b.Lines[0] += style(strings.Repeat(" ", gap), theme.Foreground)
				x = used + gap
			}
		}
		if x == 0 {
			b.Blank()
			if row.rightAlign && total < inner {
				x = inner - total
				b.Lines[len(b.Lines)-1] = style(strings.Repeat(" ", x), theme.Foreground)
			}
		}
		b.Lines[len(b.Lines)-1] += prefix
		x += ansi.StringWidth(prefix)
		for i, action := range row.actions {
			w := ansi.StringWidth(values[i])
			if x+w > inner {
				b.Blank()
				x = 0
			}
			if action.enabled {
				hit := layout.Region{ID: action.id, X: x, Y: len(b.Lines) - 1, W: w, H: 1, DropdownRight: row.control == settingsSelect && x > 0}
				if action.id == "settings.copyProxyAddress" && o.tooltips != nil {
					hit.Tooltip = layout.Tooltip{Owner: action.id, Text: o.Locale.T(proxyAddressCopyHelpKey(o.Snapshot.RuntimeSettings.ProxyUserCount))}
				}
				b.Targets = append(b.Targets, hit)
			}
			b.Lines[len(b.Lines)-1] += values[i]
			x += w
		}
	}
	if row.note != "" {
		addText(row.note, color)
	}
	return b
}
