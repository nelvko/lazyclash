package settings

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
	tabItems           []string
	selectedTab        string
	loose              bool
	label, value, note string
	inlineNote         string
	color              string
	actions            []action
	control            settingsControl
	switchValue        components.Switch
	tip                layout.Tooltip
	rightAlign         bool // Keep the current value at the trailing edge when the label wraps.
}

func ThemeItems(locale i18n.Localizer) []components.MenuItem {
	return []components.MenuItem{
		{ID: preferences.ThemeAuto, Label: locale.T("settings.theme.auto")},
		{ID: preferences.ThemeLight, Label: locale.T("settings.theme.light")},
		{ID: preferences.ThemeDark, Label: locale.T("settings.theme.dark")},
	}
}

func (o Options) Select(id string) components.Select {
	switch id {
	case "settings.language":
		return components.Select{Value: cmp.Or(o.LanguagePreference, i18n.Auto), Items: []components.MenuItem{
			{ID: i18n.Auto, Label: o.Locale.T("language.auto")},
			{ID: i18n.English, Label: "English"},
			{ID: i18n.Chinese, Label: "简体中文"},
		}}
	case "settings.startPage":
		pages := preferences.StartPages()
		items := make([]components.MenuItem, len(pages))
		for i, page := range pages {
			items[i] = components.MenuItem{ID: page, Label: o.Locale.T("dashboard.page." + page)}
		}
		return components.Select{Items: items, Value: cmp.Or(o.StartPage, preferences.StartPageOverview)}
	case "settings.theme":
		return components.Select{Items: ThemeItems(o.Locale), Value: cmp.Or(o.Theme, preferences.ThemeDark)}
	case "settings.logLevel":
		return components.Select{Items: coreLogLevelItems, Value: o.Snapshot.CoreSettings.LogLevel}
	case "settings.geodataLoader":
		return components.Select{Value: o.Snapshot.CoreSettings.GeodataLoader, Items: []components.MenuItem{
			{ID: "memconservative", Label: o.Locale.T("settings.loaderMemory")},
			{ID: "standard", Label: o.Locale.T("settings.loaderStandard")},
		}}
	case "settings.findProcessMode":
		return components.Select{Value: o.Snapshot.CoreSettings.FindProcessMode, Items: []components.MenuItem{
			{ID: "strict", Label: o.Locale.T("settings.processAsNeeded")},
			{ID: "always", Label: o.Locale.T("settings.processAlways")},
			{ID: "off", Label: o.Locale.T("settings.processOff")},
		}}
	}
	return components.Select{}
}

func settingsSelectRow(o Options, id, label string) settingsRow {
	return settingsRow{label: label, control: settingsSelect, actions: []action{
		{id: id, enabled: !o.Busy},
	}}
}

func (o Options) switchRow(id, label string) settingsRow {
	control, _ := o.Switch(id)
	return settingsRow{label: label, control: settingsSwitch, switchValue: control,
		actions: []action{{id: id, enabled: control.Enabled()}}}
}

const (
	settingsColumnGap = 2
	ColumnsMinWidth   = 80
)

func (o Options) Columns(width int) (left, right Card, leftWidth int) {
	stack := func(cardWidth int, sections ...func(Options, int) Card) Card {
		var column Card
		for _, section := range sections {
			card := section(o, cardWidth)
			if len(card.Lines) == 0 {
				continue
			}
			if len(column.Lines) > 0 {
				column.Blank()
			}
			column.append(card)
		}
		return column
	}
	if width < ColumnsMinWidth {
		if !o.Snapshot.Installed {
			return stack(width, Interface, Core, Mihomo, NetworkCard), Card{}, width
		}
		return stack(width, Interface, Mihomo, Core, NetworkCard), Card{}, width
	}
	leftWidth = (width - settingsColumnGap) / 2
	left = stack(leftWidth, Interface, Core, NetworkCard)
	right = Mihomo(o, width-leftWidth-settingsColumnGap)
	return left, right, leftWidth
}

func (o Options) Content(width int) (string, []layout.Region) {
	left, right, leftWidth := o.Columns(width)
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

const ClientUpdateID = "settings.clientUpdate"

func generalSettingsRows(o Options, width int) []settingsRow {
	tr := o.Locale.T
	hints := o.switchRow("key-hints.toggle", tr("dashboard.interface.keyHints"))
	hints.tip = layout.Tooltip{Owner: "key-hints.toggle", Text: tr("settings.keyHints.tooltip")}
	check := tr(ClientUpdateID)
	if o.ClientUpdatePending {
		check = tr("client_update.checking")
	} else if ansi.StringWidth(check)+2*components.DialogPadding+4 > width {
		check = tr("settings.clientUpdateShort")
	}
	return []settingsRow{
		settingsSelectRow(o, "settings.language", tr("dashboard.language.title")),
		settingsSelectRow(o, "settings.startPage", tr("settings.startPage")),
		hints,
		settingsThemeRow(o),
		{label: tr("settings.editor"), value: layout.Clean(o.EditorCommand), control: settingsLink, rightAlign: true,
			actions: []action{{id: "editor.configure", label: settingsDetailChevron, enabled: !o.Busy}}},
		{label: tr("settings.clientVersion"), value: buildinfo.Version, control: settingsTrailing, rightAlign: true,
			actions: []action{{id: ClientUpdateID, label: check, enabled: !o.Busy}}},
	}
}

func settingsThemeRow(o Options) settingsRow {
	row := settingsSelectRow(o, "settings.theme", o.Locale.T("settings.theme"))
	if o.Theme == preferences.ThemeAuto {
		effective := components.Select{Items: ThemeItems(o.Locale), Value: o.EffectiveTheme}
		row.inlineNote = o.Locale.T("settings.themeAuto", effective.Label())
	}
	return row
}

// Keep keyboard focus distinct from both the card and the inactive rail in ANSI 256.
func (o Options) markSettingsRow() bool {
	return o.Monochrome || o.EffectiveTheme == preferences.ThemeLight
}

// Navigation, hints and tooltips use the logical focus even when the settings
// control itself has no visible focus indicator.
func (o Options) settingsControlAppearance() Options {
	o.Hover = ""
	if o.PointerFocus || o.markSettingsRow() && o.OpenSelect == o.Focus {
		o.Focus = ""
	}
	return o
}

func settingsSection(o Options, width int, title, description string, rows []settingsRow) Card {
	o = o.settingsControlAppearance()
	inset := min(2, max(0, (width-1)/2))
	inner := max(1, width-2*inset)
	padding := strings.Repeat(" ", inset)
	blank := theme.Render(strings.Repeat(" ", width), theme.Foreground, theme.Panel, o.Dim)
	b := Card{Block: layout.Block{Lines: []string{blank}}}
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
	loose := tabbed && rows[0].loose
	spacious := tabbed && !loose && width >= 48 && o.Height >= 36
	rowIndent := 0
	if spacious {
		rowIndent = 2
	}
	for i, row := range rows {
		if !tabbed || loose || spacious || row.control == settingsGroup || row.control == settingsTabStrip {
			b.Lines = append(b.Lines, blank)
		}
		if spacious && row.control == settingsGroup && i > 0 && rows[i-1].control != settingsTabStrip {
			b.Lines = append(b.Lines, blank)
		}
		if row.control == settingsTabStrip {
			b.Append(settingsTabs(o, width, inset, row.tabItems, row.selectedTab))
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

func renderSettingsRow(o Options, row settingsRow, inner, labelColumn int, surface string) layout.Block {
	if o.Number != nil && len(row.actions) == 1 && row.actions[0].id == o.Number.ID {
		return o.Number.row(row.label, inner, surface, o.Dim)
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
		b = components.TooltipLabel(row.tip, row.label, surface, inner, o.Hover, o.Dim, o.Tooltips)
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
			options := o.button(action.id, action.primary, surface)
			options.Disabled = !action.enabled
			// One row marker suffices for a single control. When actions share
			// a row, mark the focused action as well.
			if o.markSettingsRow() && len(row.actions) == 1 {
				options.Focused = false
			}
			var face string
			switch row.control {
			case settingsSelect:
				face, _ = o.Select(action.id).Render(action.id, options, o.OpenSelect == action.id, inner)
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
		inlineNoteShown := false
		if len(b.Lines) == 1 {
			used := ansi.StringWidth(b.Lines[0])
			available := inner - used - total
			if row.inlineNote != "" {
				note := " · " + row.inlineNote
				width := ansi.StringWidth(note)
				if width+2 <= available {
					b.Lines[0] += style(note, color)
					used, available = used+width, available-width
					inlineNoteShown = true
				}
			}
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
				hit := layout.Region{ID: action.id, X: x, Y: len(b.Lines) - 1, W: w, H: 1, SelectRight: row.control == settingsSelect && x > 0}
				if o.Tooltips {
					if row.inlineNote != "" && !inlineNoteShown {
						hit.Tooltip = layout.Tooltip{Owner: action.id, Text: row.inlineNote, OnFocus: true}
					} else if action.id == "settings.copyProxyAddress" {
						hit.Tooltip = layout.Tooltip{Owner: action.id, Text: o.Locale.T(CopyAddressHint(o.Snapshot.RuntimeSettings.ProxyUserCount))}
					}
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
