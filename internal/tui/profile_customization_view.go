package tui

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type customizationButton struct {
	id, label string
	kind      components.ButtonKind
}

func (m *Model) customizationButtons() []customizationButton {
	c := &m.profileDialogs.customization
	back := customizationButton{customBack, "back", components.ButtonSecondary}
	switch c.page.name {
	case "confirm":
		return []customizationButton{
			{customBack, "cancel", components.ButtonSecondary}, {customSave, c.confirmation, components.ButtonDanger},
		}
	case "input":
		label := "stage"
		if c.operation == "find" {
			label = "browse"
		}
		return []customizationButton{
			{customBack, "cancel", components.ButtonSecondary}, {customSave, label, components.ButtonPrimary},
		}
	case "hub":
		back.label = "close"
	}
	buttons := []customizationButton{back}
	switch c.page.name {
	case "rules", "proxies", "groups":
		buttons = append(buttons, customizationButton{customMore, "more", components.ButtonSecondary})
		buttons = append(buttons, customizationButton{customAdd, "add", components.ButtonSecondary})
	case "members", "providers":
		if c.hasGroupListEdits() {
			buttons = append(buttons, customizationButton{customMore, "reset", components.ButtonSecondary})
		}
		buttons = append(buttons, customizationButton{customAdd, "add", components.ButtonSecondary})
	}
	if c.page.name == "choose-member" {
		buttons = append(buttons, customizationButton{customAdd, "paste-names", components.ButtonSecondary})
	}
	if c.dirty && c.draft.BuildError == nil {
		switch c.page.name {
		case "hub", "rules", "proxies", "groups", "members", "providers":
			label := "save"
			if c.draft.Applied {
				label = "apply"
			}
			buttons = append(buttons, customizationButton{customSave, label, components.ButtonPrimary})
		}
	}
	return buttons
}

func (m *Model) customizationFocusOrder(hasRows bool) []string {
	if m.profileDialogs.customization.incrementalPage() {
		return m.incrementalFocusOrder()
	}
	var focus []string
	if hasRows {
		focus = append(focus, customList)
	}
	if m.profileDialogs.customization.page.name == "input" {
		focus = append(focus, customText)
	}
	for _, button := range m.customizationButtons() {
		focus = append(focus, button.id)
	}
	return focus
}

func (m *Model) customizationTitle() string {
	c := &m.profileDialogs.customization
	if c.page.name == "input" {
		return m.tr("customization." + c.operation)
	}
	if c.page.name == "hub" {
		name := layout.Clean(c.draft.ProfileName)
		if c.id == "default" {
			name = m.tr("customization.default")
		}
		if name != "" {
			return m.tr("customization.title") + " · " + name
		}
		return m.tr("customization.title")
	}
	if c.page.name == "profile" && c.id == "default" {
		return m.tr("customization.default_override")
	}
	if c.page.name == "members" || c.page.name == "providers" {
		return m.tr("customization."+c.page.name) + " · " + layout.Clean(c.currentGroup().Name)
	}
	return m.tr("customization." + c.page.name)
}

func (m *Model) customizationDiagnostics() string {
	c := &m.profileDialogs.customization
	var lines []string
	if c.draft.BuildError != nil {
		lines = append(lines, m.localizeError(c.draft.BuildError))
	}
	for _, notice := range c.draft.View.Notices {
		text := m.tr(notice.Code)
		if text == notice.Code {
			text = notice.Message
		}
		lines = append(lines, notice.Path+" · "+text)
	}
	if len(c.draft.View.Managed) != 0 {
		lines = append(lines, m.tr("customization.managed", strings.Join(c.draft.View.Managed, ", ")))
	}
	return strings.Join(lines, "\n")
}

func (m *Model) customizationStatus() (string, string) {
	c := &m.profileDialogs.customization
	switch {
	case m.busy:
		return m.message, theme.Muted
	case m.failure != "":
		return m.failure, theme.Error
	case c.draft.BuildError != nil && !c.hasUnstagedYAML():
		return m.localizeError(c.draft.BuildError), theme.Error
	case c.dirty || c.hasUnstagedYAML():
		return m.tr("customization.dirty"), theme.Warning
	case m.message != "":
		return m.message, theme.Muted
	case len(c.draft.View.Notices) != 0:
		return m.tr("customization.notices", len(c.draft.View.Notices)), theme.Warning
	default:
		return "", theme.Muted
	}
}

func (m *Model) renderCustomization(base string) (string, []layout.Region) {
	c := &m.profileDialogs.customization
	if c.incrementalPage() {
		return m.renderIncremental(base)
	}
	rows := m.customizationRows()
	width, height := m.width, m.modalHeight()
	if m.canFloatDocument() {
		width, height = min(100, width-12), min(28, height-4)
		if c.page.name != "input" {
			height = min(height, max(8, len(rows)+5))
		}
	}
	if width < 24 || height < 7 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	inner := width - 2*components.DialogPadding
	focus := m.customizationFocusOrder(len(rows) != 0)
	if !m.busy && !slices.Contains(focus, c.page.focus) {
		c.page.focus = focus[0]
	}
	var actions []components.FooterButton
	if !m.busy {
		for _, button := range m.customizationButtons() {
			actions = append(actions, m.modalButton(button.id, m.tr("customization."+button.label), button.kind, c.page.focus))
		}
	}
	footer := components.FooterButtons(inner, actions...)
	footerRow := height - len(footer.Lines) - 1
	if footerRow < 3 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	surface := m.newModalSurface(width, height)
	put := func(row int, value string) { surface.Put(components.DialogPadding, row, layout.Crop(value, inner)) }
	put(1, m.customizationTitle())
	row := 2
	if status, ink := m.customizationStatus(); status != "" && footerRow-row >= 2 {
		put(row, theme.Render(layout.Crop(layout.Clean(status), inner), ink, modalBackground, false))
		row++
	}
	var hits []layout.Region
	switch c.page.name {
	case "confirm":
		for _, line := range strings.Split(layout.Wrap(m.tr("customization.confirm."+c.confirmation), inner), "\n") {
			if row >= footerRow {
				break
			}
			put(row, line)
			row++
		}
	case "input":
		if footerRow-row >= 2 {
			put(row, theme.Render(layout.Crop(m.tr("customization.input."+c.operation), inner), theme.Muted, modalBackground, false))
			row++
		}
		if footerRow > row {
			style := lipgloss.NewStyle().Foreground(lipgloss.Color(theme.Foreground)).Background(lipgloss.Color(modalBackground))
			state := textarea.StyleState{Base: style, Text: style, CursorLine: style, Placeholder: style.Foreground(lipgloss.Color(theme.Muted))}
			c.text.SetStyles(textarea.Styles{Focused: state, Blurred: state, Cursor: textarea.CursorStyle{Color: lipgloss.Color(theme.Focus)}})
			edge := theme.Border
			if c.page.focus == customText {
				edge = theme.Accent
			}
			frameHeight := 0
			if footerRow-row >= 3 {
				frameHeight = 2
			}
			c.text.SetWidth(inner - 2*frameHeight)
			c.text.SetHeight(footerRow - row - frameHeight)
			lines := strings.Split(c.text.View(), "\n")
			if frameHeight != 0 {
				lines = components.InputFrame(lines, inner, edge, modalBackground)
			}
			block := layout.Block{Lines: lines[:min(len(lines), footerRow-row)]}
			if !m.busy {
				block.Targets = []layout.Region{{ID: customText, W: inner, H: len(block.Lines)}}
			}
			hits = append(hits, surface.PutBlock(components.DialogPadding, row, block)...)
		}
	default:
		available := footerRow - row
		if available > 0 {
			hits = m.paintCustomizationRows(surface, row, inner, available, rows, put)
		}
	}
	hits = append(hits, surface.PutBlock(components.DialogPadding, footerRow, footer)...)
	return surface.Render(base), hits
}

func (m *Model) paintCustomizationRows(surface components.Surface, row, inner, available int, items []customizationItem, put func(int, string)) []layout.Region {
	c := &m.profileDialogs.customization
	if len(items) == 0 {
		if c.page.name != "hub" || c.draft.Token != "" {
			put(row, theme.Render(m.tr("customization.empty"), theme.Muted, modalBackground, false))
		}
		return nil
	}
	c.page.selected = min(c.page.selected, len(items)-1)
	c.page.top = min(max(c.page.top, c.page.selected-available+1), c.page.selected)
	c.page.top = min(c.page.top, max(len(items)-available, 0))
	var hits []layout.Region
	for index := c.page.top; index < min(len(items), c.page.top+available); index++ {
		item := items[index]
		id := customizationAction(index)
		marker, bg := "  ", modalBackground
		if index == c.page.selected && c.page.focus == customList {
			marker, bg = "› ", theme.SelectionBackground
		} else if m.hover == id {
			bg = theme.SelectionBackground
		}
		note := layout.Crop(item.note, max(0, (inner-3)/3))
		space := inner - ansi.StringWidth(note) - 2
		line := theme.Render(marker+layout.Pad(layout.Crop(item.label, space), space), theme.Foreground, bg, false)
		if note != "" {
			line += theme.Render(note, theme.Muted, bg, false)
		}
		put(row, line)
		if !m.busy {
			hits = append(hits, surface.PutBlock(components.DialogPadding, row, layout.Block{
				Targets: []layout.Region{{ID: id, W: inner, H: 1}},
			})...)
		}
		row++
	}
	return hits
}

func (m *Model) customizationHelp() string {
	c := &m.profileDialogs.customization
	if !m.busy && c.incrementalPage() {
		if c.page.focus == incrementalYAMLText {
			return m.incrementalLabel("yaml_keys")
		}
		if c.incrementalRuleActionsVisible() && c.page.focus == customList {
			return m.incrementalLabel("rule_list_keys")
		}
		return m.incrementalLabel("keys")
	}
	if m.busy {
		return m.tr("navigation.hints.busy")
	}
	if c.page.name == "input" {
		return m.tr("customization.input_keys")
	}
	if c.page.name == "rules" || c.page.name == "proxies" || c.page.name == "groups" {
		return m.tr("customization.list_keys")
	}
	return m.tr("customization.keys")
}

func (m *Model) customizationWheel(wheel tea.MouseWheelMsg) {
	key := ""
	switch wheel.Button {
	case tea.MouseWheelUp:
		key = "up"
	case tea.MouseWheelDown:
		key = "down"
	}
	if key != "" && !m.busy && !m.quitting && m.profileDialogs.customization.page.name != "input" {
		c := &m.profileDialogs.customization
		if c.incrementalPage() {
			delta := 1
			if key == "up" {
				delta = -1
			}
			for _, target := range m.targets {
				if wheel.X >= target.X && wheel.X < target.X+target.W && wheel.Y >= target.Y && wheel.Y < target.Y+target.H {
					if strings.HasPrefix(target.ID, "customization.row.") || target.ID == customList {
						m.focusIncremental(customList)
						m.moveIncrementalSelection(key, delta)
						return
					}
				}
			}
			m.scrollIncremental(delta * 3)
			return
		}
		m.moveCustomizationRow(key, len(m.customizationRows()))
	}
}

func (m *Model) customizationProfileName() string {
	c := &m.profileDialogs.customization
	if c.id == "default" {
		return m.tr("customization.default")
	}
	return layout.Clean(c.draft.ProfileName)
}
