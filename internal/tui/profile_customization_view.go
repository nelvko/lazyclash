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
		kind := components.ButtonDanger
		if c.confirmation == "delete" {
			kind = components.ButtonDangerConfirm
		}
		return []customizationButton{
			{customBack, "cancel", components.ButtonSecondary}, {customSave, c.confirmation, kind},
		}
	case "input":
		return []customizationButton{
			{customBack, "cancel", components.ButtonSecondary}, {customSave, "stage", components.ButtonPrimary},
		}
	case "hub":
		back.label = "close"
	case inheritedGlobalPage:
		back.label = "workspace.back_preview"
		buttons := []customizationButton{back}
		if _, _, available := m.workspaceDocument(); available {
			buttons = append(buttons, customizationButton{customOpenDocument, "workspace.open_document", components.ButtonSecondary})
		}
		return append(buttons, customizationButton{customManageGlobal, "workspace.manage_global", components.ButtonPrimary})
	case "profile", globalOverridePage:
		id, editable := c.editableOverrideID()
		if c.page.name == "profile" {
			back.label = "workspace.back_preview"
		} else if len(c.history) == 0 {
			back.label = "close"
		}
		buttons := []customizationButton{back}
		if !editable {
			return buttons
		}
		_, present, enabled := c.currentOverride(id == "")
		if present {
			label := "workspace.enable"
			if enabled {
				label = "workspace.disable"
			}
			buttons = append(buttons, customizationButton{customOverrideToggle, label, components.ButtonSecondary},
				customizationButton{customOverrideDelete, "workspace.delete", components.ButtonDanger})
		}
		label := "workspace.create"
		if present {
			label = "workspace.edit"
		}
		return append(buttons, customizationButton{customOverrideEdit, label, components.ButtonPrimary})
	}
	buttons := []customizationButton{back}
	if _, _, available := m.workspaceDocument(); available {
		buttons = append(buttons, customizationButton{customOpenDocument, "workspace.open_document", components.ButtonSecondary})
	}
	switch c.page.name {
	case "rules", "proxies", "groups":
		buttons = append(buttons, customizationButton{customAdd, "add", components.ButtonSecondary})
	}
	if c.canSave() && !c.direct {
		switch c.page.name {
		case "hub", "rules", "proxies", "groups":
			buttons = append(buttons, customizationButton{customSave, "save", components.ButtonPrimary})
		}
	}
	return buttons
}

func (m *Model) customizationFocusOrder(hasRows bool) []string {
	if m.profileDialogs.customization.incrementalPage() {
		return m.incrementalFocusOrder()
	}
	var focus []string
	c := &m.profileDialogs.customization
	if c.page.name == "hub" && c.draft.Token != "" {
		for i := range m.customizationRail() {
			focus = append(focus, customizationAction(i))
		}
		for _, tab := range customizationPreviewTabs {
			focus = append(focus, customizationPreviewPrefix+tab)
		}
		focus = append(focus, customDocument)
	} else if hasRows {
		focus = append(focus, customList)
	}
	if c.scope() {
		if _, _, available := m.workspaceDocument(); available {
			focus = append(focus, customDocument)
		}
	}
	if c.page.name == "input" {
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
		name := m.customizationProfileName()
		if name != "" {
			return m.tr("customization.title") + " · " + name
		}
		return m.tr("customization.title")
	}
	if c.page.name == inheritedGlobalPage {
		return m.tr("customization.global_inherited")
	}
	if c.page.name == globalOverridePage {
		return m.tr("customization.global")
	}
	return m.tr("customization." + c.page.name)
}

func (m *Model) customizationProfileName() string {
	return layout.Clean(m.profileDialogs.customization.draft.ProfileName)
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
	case c.page.name == globalOverridePage && !c.dirty:
		return m.message, theme.Muted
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
	wide := width >= customizationWideWidth && height >= 15
	showRail := c.railVisible(wide)
	if m.canFloatDocument() {
		width, height = min(120, width-10), min(34, height-4)
		if c.page.name != "input" && !showRail && !c.scope() {
			height = min(height, max(8, len(rows)+5))
		}
	}
	if width < 24 || height < 7 || c.page.name == "hub" && height < 12 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	inner := width - 2*components.DialogPadding
	x, paneWidth := components.DialogPadding, inner
	railWidth := inner
	if showRail && wide {
		railWidth = min(34, max(28, inner/3))
		x += railWidth + 3
		paneWidth -= railWidth + 3
	}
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
	footer := components.FooterButtons(paneWidth, actions...)
	footerRow := height - len(footer.Lines) - 1
	if footerRow < 3 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	surface := m.newModalSurface(width, height)
	put := func(row int, value string) { surface.Put(x, row, layout.Crop(value, paneWidth)) }
	status, ink := m.customizationStatus()
	compactStatus := status != "" && c.page.name == "hub" && showRail && !wide && height <= 16
	row := 2
	if showRail || c.scope() {
		caption := m.tr("customization.title")
		if c.page.name == globalOverridePage {
			caption = m.customizationTitle()
		} else if name := m.customizationProfileName(); name != "" {
			caption += " · " + name
		}
		surface.Put(components.DialogPadding, 1, lipgloss.NewStyle().Bold(true).Render(layout.Crop(caption, inner)))
		if !compactStatus {
			surface.Divider(2)
		}
		row = 3
	} else {
		put(1, m.customizationTitle())
	}
	if compactStatus {
		put(2, theme.Render(layout.Clean(status), ink, modalBackground, false))
	} else if status != "" && footerRow-row >= 2 {
		put(row, theme.Render(layout.Clean(status), ink, modalBackground, false))
		row++
	}
	var hits []layout.Region
	if showRail {
		railTop := 3
		if !wide {
			railTop = row
		}
		end, railHits := m.paintWorkspaceRail(surface, components.DialogPadding, railTop, railWidth, wide)
		hits = append(hits, railHits...)
		if wide {
			for y := railTop; y < footerRow; y++ {
				surface.Put(x-2, y, theme.Render("│", theme.Divider, modalBackground, false))
			}
		} else {
			row = max(row, end)
			if height >= 19 {
				row++
			}
		}
	}
	if showRail && wide && c.page.name != "hub" && !c.scope() {
		put(row, theme.Render(m.customizationTitle(), theme.Accent, modalBackground, false))
		row++
	}
	switch c.page.name {
	case "hub":
		if c.draft.Token != "" {
			hits = append(hits, m.paintWorkspacePreview(surface, x, row, paneWidth, footerRow-row)...)
		}
	case "profile", inheritedGlobalPage, globalOverridePage:
		hits = append(hits, m.paintOverrideScope(surface, x, row, paneWidth, footerRow-row)...)
	case "confirm":
		message := "customization.confirm." + c.confirmation
		if c.confirmation == "delete" && len(c.history) > 0 && c.history[len(c.history)-1].name == globalOverridePage {
			message = "customization.confirm.delete_global"
		}
		for _, line := range strings.Split(layout.Wrap(m.tr(message), inner), "\n") {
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
			hits = append(hits, m.paintCustomizationRows(surface, x, row, paneWidth, available, rows, put)...)
		}
	}
	hits = append(hits, surface.PutBlock(x, footerRow, footer)...)
	return surface.Render(base), hits
}

func (m *Model) paintCustomizationRows(surface components.Surface, x, row, inner, available int, items []customizationItem, put func(int, string)) []layout.Region {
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
			hits = append(hits, surface.PutBlock(x, row, layout.Block{
				Targets: []layout.Region{{ID: id, W: inner, H: 1}},
			})...)
		}
		row++
	}
	return hits
}

func (m *Model) customizationHelp() string {
	c := &m.profileDialogs.customization
	if m.busy {
		if c.incrementalPage() && m.job == "profile.customization.save" {
			return ""
		}
		return m.tr("navigation.hints.busy")
	}
	if c.incrementalPage() {
		if c.page.focus == incrementalMemberRows {
			return m.incrementalLabel("member_keys")
		}
		if c.page.focus == incrementalYAMLText {
			return m.incrementalLabel("yaml_keys")
		}
		if c.page.focus == customList {
			if c.incrementalRuleActionsVisible() {
				return m.incrementalLabel("rule_list_keys")
			}
			if c.incrementalOutboundActionsVisible() {
				return m.incrementalLabel("outbound_list_keys")
			}
		}
		return m.incrementalLabel("keys")
	}
	if c.page.focus == customDocument {
		if _, _, available := m.workspaceDocument(); available {
			return m.tr("customization.workspace.document_keys")
		}
		return m.tr("customization.workspace.rules_keys")
	}
	if c.scope() {
		if c.page.name == globalOverridePage && len(c.history) == 0 {
			return m.tr("customization.workspace.global_keys")
		}
		return m.tr("customization.workspace.scope_keys")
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
					if strings.HasPrefix(target.ID, incrementalMemberPrefix) {
						m.focusIncremental(incrementalMemberRows)
						m.moveIncrementalSelection(key, delta)
						return
					}
				}
			}
			m.scrollIncremental(delta * 3)
			return
		}
		for _, target := range m.targets {
			if target.ID == customDocument && wheel.X >= target.X && wheel.X < target.X+target.W && wheel.Y >= target.Y && wheel.Y < target.Y+target.H {
				c.inline.view, _ = c.inline.view.Update(wheel)
				return
			}
		}
		if c.page.name == "hub" {
			m.customizationHomeDirection(key)
			return
		}
		m.moveCustomizationRow(key, len(m.customizationRows()))
	}
}
