package tui

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	profilepage "github.com/nelvko/lazyclash/internal/tui/pages/profiles"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func (m *Model) renderProfileFieldsForm(base string) (string, []layout.Region) {
	width, height := min(profilepage.InputMaxWidth+2*components.DialogPadding, m.width), m.height-2
	if width < 24 || height < 12 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	inner := width - 2*components.DialogPadding
	title := m.tr("profiles.create_title")
	if m.form == "profile-settings" {
		title = m.tr("profile_settings.title")
	}
	header := theme.Render(lipgloss.NewStyle().Bold(true).Render(layout.Crop(title, inner)), theme.Foreground, modalBackground, false)
	bodyY := 2
	if height >= 26 {
		bodyY++
	}
	footer := m.profileFormFooter(inner)
	bodyH := height - bodyY - len(footer.Lines) - 2
	body, overflow := m.profileFormBody(inner, bodyH)
	m.profileDialogs.fields.scrollable = overflow
	if !overflow {
		bodyH = len(body.Lines)
	}
	height = bodyY + bodyH + len(footer.Lines) + 2
	surface := m.newModalSurface(width, height)
	put := func(row int, line string) { surface.Put(components.DialogPadding, row, layout.Crop(line, inner)) }
	put(1, header)
	for i, line := range body.Lines {
		put(bodyY+i, line)
	}
	surface.Divider(bodyY + bodyH)
	if overflow {
		surface.Put(width-components.DialogPadding-1, bodyY+bodyH, theme.Render("↕", theme.Muted, modalBackground, false))
	}
	var targets []layout.Region
	for _, hit := range body.Targets {
		hit.X += components.DialogPadding
		hit.Y += bodyY
		targets = append(targets, surface.Screen(hit))
	}
	footerY := bodyY + bodyH + 1
	targets = append(targets, surface.PutBlock(components.DialogPadding, footerY, footer)...)
	return surface.Render(base), targets
}

func (m *Model) profileFormField(field, width int) layout.Block {
	if field == profileCreateProxyUpdates {
		return m.renderProfileProxyUpdates(width)
	}
	label := ""
	switch field {
	case profileCreateSource:
		label = "profile_settings.address"
		fields := &m.profileDialogs.fields
		if !fields.remoteSource() && (m.form == "profile-settings" || strings.TrimSpace(fields.source.Value()) != "") {
			label = "profile_settings.local_path"
		}
	case profileCreateUserAgent:
		label = "profile_settings.user_agent"
	case profileCreateName:
		label = "profile_settings.name"
	case profileCreateDescription:
		label = "profiles.description"
	}
	id := profileCreateFieldID(field)
	color := theme.Muted
	if m.focus == id {
		color = theme.Foreground
	}
	heading := theme.Render(m.tr(label), color, modalBackground, false)
	block := layout.Block{Lines: []string{heading}}
	options := components.InputOptions{
		ID: id, ClearID: id + ".clear", Width: width, Surface: modalBackground,
		Focused: m.focus == id, Hovered: m.hover == id, Invalid: m.failure != "" && m.focus == id && m.profileCreateNotice() == nil,
		Disabled: m.busy || m.quitting, ClearHovered: m.hover == id+".clear", ClearFocused: m.focus == id+".clear",
	}
	if m.profileSourceReadOnly(field) {
		options.ID, options.ClearID, options.Disabled = "", "", true
	}
	input := *m.profileDialogs.fields.input(field)
	if field == profileCreateUserAgent && input.Value() == "" {
		agent := layout.Clean(strings.ReplaceAll(m.snapshot.ClientSettings.UserAgent(), "\t", " "))
		textWidth := components.InputTextWidth(width, 0, options.ClearID != "")
		input.Placeholder = layout.Crop(agent, textWidth)
	}
	block.Append(components.Input(input, options))
	return block
}

func (m *Model) profileFormBody(width, height int) (layout.Block, bool) {
	var rows []layout.Block
	switchRow := -1
	for _, field := range m.profileFieldOrder() {
		if m.profileDialogs.fields.input(field) == nil && field != profileCreateProxyUpdates {
			break // The remaining controls live in the fixed footer.
		}
		if field == profileCreateProxyUpdates {
			switchRow = len(rows)
		}
		row := m.profileFormField(field, width)
		if field == profileCreateSource && m.profileDialogs.fields.field == field {
			row.Lines = append(row.Lines, m.paths.view(width, min(4, height-len(row.Lines)), m.locale)...)
		}
		rows = append(rows, row)
	}
	if m.form == "profile-settings" {
		meta := m.profileSettingsMetadata(profileview.Info(&m.snapshot, m.name), width)
		for lines := range slices.Chunk(meta.Lines, height) {
			rows = append(rows, layout.Block{Lines: lines})
		}
	}

	// Keep each editor with its label and any path candidates while scrolling.
	active, total := len(rows)-1, 0
	for i, row := range rows {
		total += len(row.Lines)
		for _, hit := range row.Targets {
			if hit.ID == m.focus {
				active = i
			}
		}
	}
	allGaps := total+len(rows)-1 <= height
	gapBefore := func(i int) int {
		if i > 0 && (allGaps || (i == switchRow && total < height)) {
			return 1
		}
		return 0
	}
	if m.profileDialogs.fields.manualScroll {
		active = len(rows) - 1
	}
	first, used := active, len(rows[active].Lines)
	for first > 0 && used+gapBefore(first)+len(rows[first-1].Lines) <= height {
		used += gapBefore(first) + len(rows[first-1].Lines)
		first--
	}
	if m.profileDialogs.fields.manualScroll {
		// Stop at the first row of the last page, even after a resize.
		first = min(m.profileDialogs.fields.firstRow, first)
	}
	var body layout.Block
	visible := 0
	for i, row := range rows[first:] {
		if visible > 0 {
			gap := gapBefore(first + i)
			if len(body.Lines)+gap+len(row.Lines) > height {
				break
			}
			if gap > 0 {
				body.Blank()
			}
		}
		body.Append(row)
		visible++
	}
	m.profileDialogs.fields.firstRow, m.profileDialogs.fields.pageRows = first, visible
	return body, visible < len(rows)
}

func (m *Model) profileFormFooter(width int) layout.Block {
	var footer layout.Block
	if notice := m.profileCreateNotice(); notice != nil {
		options := dashboardOptions{Locale: m.locale, Focus: m.focus, Hover: m.hover, PlainButtons: m.buttonPlain()}
		card := notificationCard(*notice, options, width, max(1, min(4, m.height-13)), true)
		footer = layout.Block{Lines: strings.Split(card.Content, "\n"), Targets: card.Targets}
	} else if m.failure != "" {
		footer.Lines = append(footer.Lines, theme.Render(layout.Crop(m.failure, width), theme.Error, modalBackground, false))
	} else if m.busy && !m.importingProfile() {
		footer.Lines = append(footer.Lines, theme.Render(layout.Crop(m.spinner.View()+" "+m.message, width), theme.Accent, modalBackground, false))
	}

	var buttons []profilepage.Button
	for _, action := range m.profileFormActions() {
		buttons = append(buttons, profilepage.Button{
			ID: profileCreateFieldID(action.field), Label: m.tr(action.label), Primary: action.field == profileCreateSave,
		})
	}
	actions := m.profileFooter(width, buttons...)
	if m.form == "profile-settings" {
		info := profileview.Info(&m.snapshot, m.name)
		if status := m.profileSettingsLastUpdate(info, width); status != "" {
			statusWidth := ansi.StringWidth(status)
			// Use the blank space left by the existing trailing button group,
			// without moving its hit areas. Otherwise give the date its own row.
			if len(actions.Lines) == 1 && strings.HasPrefix(actions.Lines[0], strings.Repeat(" ", statusWidth+2)) {
				actions.Lines[0] = theme.Render(status, theme.Muted, modalBackground, false) + actions.Lines[0][statusWidth:]
			} else {
				footer.Lines = append(footer.Lines, theme.Render(status, theme.Muted, modalBackground, false))
			}
		}
	}
	footer.Append(actions)
	return footer
}
