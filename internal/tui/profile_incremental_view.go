package tui

import (
	"slices"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const (
	incrementalPrependGlyph = "⤒"
	incrementalAppendGlyph  = "⤓"
)

func (m *Model) incrementalButton(id, label string, kind components.ButtonKind) components.FooterButton {
	return m.modalButton(id, label, kind, m.profileDialogs.customization.page.focus)
}

func (m *Model) incrementalModeTabs() components.Segmented {
	c := &m.profileDialogs.customization
	selected := incrementalFormTab
	if c.incremental.mode == incrementalYAMLMode {
		selected = incrementalYAMLTab
	}
	return components.Segmented{
		Items: []components.Segment{
			{ID: incrementalFormTab, Label: m.incrementalLabel("form_tab")},
			{ID: incrementalYAMLTab, Label: m.incrementalLabel("yaml_tab")},
		},
		Selected: selected, Focused: c.page.focus, Hovered: m.hover,
		Disabled: m.busy || m.quitting || c.draft.Token == "", Plain: m.buttonPlain(),
	}
}

func (m *Model) incrementalYAMLCanZoom() bool {
	// Mid-width views can also reclaim the two rows above the editor.
	return m.canFloatDocument() || m.width >= 60 && m.height >= 24
}

func (m *Model) renderIncremental(base string) (string, []layout.Region) {
	c := &m.profileDialogs.customization
	e := &c.incremental
	width, height := m.width, m.modalHeight()
	editingYAML := e.mode == incrementalYAMLMode
	expanded := editingYAML && e.yamlZoomed
	wide := m.canFloatDocument() && !expanded
	headerRows := 0
	if wide {
		width, height = min(120, width-10), min(34, height-4)
		if sidebarVisible(m.width, m.height) {
			width = min(width, m.width-sidebarWidth-2)
		}
	} else if !expanded && width >= 60 && m.height >= 24 {
		headerRows = 2
		height -= headerRows
	}
	if width < 28 || height < 10 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	const pad = components.DialogPadding
	inner := width - 2*pad
	showList := !editingYAML
	left, right := inner, 0
	if wide && showList {
		left = (inner - 3) / 2
		right = inner - left - 3
	}
	mode := m.incrementalModeTabs().Layout(inner)
	tabWidth := lipgloss.Width(mode.Lines[0])
	buttons := m.incrementalFooterButtons()
	actions := components.FooterButtons(inner, buttons...)
	if editingYAML && c.draft.Token != "" && !m.busy && !m.quitting {
		showZoom := expanded || m.incrementalYAMLCanZoom()
		if !showZoom && c.page.focus == yamlToolZoom {
			m.focusIncremental(incrementalYAMLText)
		}
		actions = m.yamlFooter(inner, c.page.focus, yamlFooterTools{editable: true, showZoom: showZoom, zoomed: expanded}, buttons...)
	}
	footerRow := height - max(1, len(actions.Lines)) - 1
	bodyTop := 1 + len(mode.Lines)
	status, statusColor := m.customizationStatus()
	if !m.busy && m.failure == "" && c.draft.BuildError == nil && !c.hasUnstagedYAML() && (c.dirty || m.message == "") && c.page.name == "rules" &&
		slices.ContainsFunc(c.draft.View.Notices, func(notice mihomo.EditNotice) bool { return notice.Code == "diagnostic.edits.afterMatch" }) {
		status, statusColor = m.tr("diagnostic.edits.afterMatch"), theme.Warning
	}
	if !m.busy {
		if warning := m.incrementalDeleteWarning(); warning != "" {
			status, statusColor = warning, theme.Warning
		}
	}
	// Keep the editor viewport stable while a preview starts or finishes.
	reserveStatus := status != "" || showList
	if reserveStatus {
		footerRow--
	}
	bodyHeight := footerRow - bodyTop
	if bodyHeight < 2 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	surface := m.newModalSurface(width, height)
	if headerRows > 0 {
		bounds := surface.Bounds
		bounds.Y = headerRows
		surface = components.NewSurface(bounds, m.width, m.height, modalBackground, false)
	}

	var hits []layout.Region
	hits = append(hits, surface.PutBlock(pad+inner-tabWidth, 1, mode)...)
	caption := m.incrementalLabel(c.page.name)
	if name := m.customizationProfileName(); name != "" {
		caption += "  ·  " + name
	}
	captionWidth := max(1, inner-tabWidth-1)
	surface.Put(pad, 1, lipgloss.NewStyle().Bold(true).Render(layout.Crop(caption, captionWidth)))

	if c.draft.Token != "" {
		editor := m.incrementalEditorBlock(left, bodyHeight, wide)
		if showList && wide {
			for i := bodyTop; i < footerRow; i++ {
				surface.Put(pad+left+1, i, theme.Render("│", theme.Divider, modalBackground, false))
			}
			list := m.incrementalListBlock(right, bodyHeight, true)
			hits = append(hits, surface.PutBlock(pad+left+3, bodyTop, list)...)
		} else if showList {
			editor.Lines = append(editor.Lines, theme.Render(strings.Repeat("─", left), theme.Divider, modalBackground, false))
			editor.Append(m.incrementalListBlock(left, bodyHeight-len(editor.Lines), false))
		}
		e.pageSize = bodyHeight
		e.scrollMax = max(0, len(editor.Lines)-bodyHeight)
		e.scroll = min(e.scroll, e.scrollMax)
		if e.followFocus {
			m.revealIncrementalFocus(editor, bodyHeight)
		}
		for _, target := range editor.Targets {
			if e.area(target.ID) != nil {
				// PositionAt handles the line numbers inside the textarea's padding.
				e.areaOrigin.X = surface.Bounds.X + pad + target.X + profileTextareaInset
				e.areaOrigin.Y = surface.Bounds.Y + bodyTop + target.Y - e.scroll
				break
			}
		}
		hits = append(hits, surface.PutBlock(pad, bodyTop, sliceIncrementalBlock(editor, left, e.scroll, bodyHeight))...)
	}
	if status != "" {
		surface.Put(pad, footerRow, theme.Render(layout.Crop(layout.Clean(status), inner), statusColor, modalBackground, false))
	}
	if reserveStatus {
		footerRow++
	}
	hits = append(hits, surface.PutBlock(pad, footerRow, actions)...)
	if m.busy {
		hits = nil
	}
	if wide && sidebarVisible(m.width, m.height) && surface.Bounds.X < sidebarWidth {
		// A centered dialog can cut through the navigation at intermediate widths.
		// Use a uniform backdrop beside the dialog so partial labels never show.
		row := theme.Backdrop(strings.Repeat(" ", m.width))
		band := strings.Repeat(row+"\n", height-1) + row
		base = layout.Overlay(base, band, 0, surface.Bounds.Y, m.width, m.height)
	}
	screen := surface.Render(base)
	if m.menu.IsOpen() && m.ownsIncrementalMenu() {
		m.reanchorMenu(hits)
		screen = m.renderMenu(screen, surface.Bounds.Y+bodyTop+bodyHeight)
	}
	return screen, hits
}

func (m *Model) incrementalFooterButtons() []components.FooterButton {
	saving := m.busy && m.job == "profile.customization.save"
	if m.busy && !saving {
		return nil
	}
	cancel := m.incrementalButton(customBack, m.tr("customization.cancel"), components.ButtonSecondary)
	cancel.Options.Disabled = saving
	save := m.incrementalButton(customSave, m.tr("customization.save"), components.ButtonPrimary)
	save.Options.Disabled = saving || !m.profileDialogs.customization.canSave()
	if !saving && m.profileDialogs.customization.incremental.blockedDelete != nil {
		references := m.incrementalButton(incrementalReferences, m.incrementalLabel("view_references"), components.ButtonModalAccent)
		return []components.FooterButton{references, cancel, save}
	}
	return []components.FooterButton{cancel, save}
}

func sliceIncrementalBlock(block layout.Block, width, offset, height int) layout.Block {
	start := min(offset, len(block.Lines))
	var result layout.Block
	for _, line := range block.Lines[start:min(len(block.Lines), start+height)] {
		result.Lines = append(result.Lines, layout.Crop(line, width))
	}
	for _, target := range block.Targets {
		if hit, ok := layout.Clip(target, 0, offset, width, height); ok {
			hit.Y -= offset
			result.Targets = append(result.Targets, hit)
		}
	}
	return result
}

func (m *Model) revealIncrementalFocus(block layout.Block, height int) {
	c := &m.profileDialogs.customization
	e := &c.incremental
	id := c.page.focus
	if id == incrementalMemberRows {
		names := c.incrementalCandidates()
		if e.memberIndex < len(names) {
			id = incrementalMemberPrefix + names[e.memberIndex]
		}
	}
	if id == customList {
		row := customizationAction(c.page.selected)
		if slices.ContainsFunc(block.Targets, func(target layout.Region) bool { return target.ID == row }) {
			id = row
		}
	}
	for _, target := range block.Targets {
		if target.ID == id {
			e.scroll = min(e.scrollMax, max(0, min(e.scroll, target.Y), target.Y+target.H-height))
			return
		}
	}
}

func (m *Model) incrementalEditorBlock(width, depth int, roomy bool) layout.Block {
	c := &m.profileDialogs.customization
	e := &c.incremental
	if e.mode == incrementalYAMLMode {
		return m.incrementalYAMLBlock(width, depth)
	}
	var form layout.Block
	addField := func(field layout.Block) {
		form.Append(field)
		if roomy {
			form.Blank()
		}
	}
	switch c.page.name {
	case "rules":
		addField(m.incrementalField(incrementalRuleType, "rule_type", "", width))
		addField(m.incrementalField(incrementalRuleContent, "rule_content", "", width))
		addField(m.incrementalField(incrementalPolicy, "policy", "", width))
	case "proxies":
		rows := 3
		if roomy {
			rows = min(7, max(3, depth-8))
		}
		lines := profileTextareaLines(&e.links, theme.Panel, width, rows)
		form.Append(layout.Block{
			Lines:   lines,
			Targets: []layout.Region{{ID: incrementalLinks, W: width, H: len(lines)}},
		})
	case "groups":
		addField(m.incrementalField(incrementalGroupType, "group_type", "", width))
		addField(m.incrementalField(incrementalGroupName, "group_name", "", width))
		members := strings.Join(e.picked, "、")
		if members == "" {
			members = m.incrementalLabel("choose_members")
		}
		addField(m.incrementalField(incrementalMembers, "members", members, width))
		if e.picking {
			form.Append(m.incrementalPicker(width))
			return form
		}
	}
	if !roomy || c.page.name == "proxies" {
		form.Blank()
	}
	form.Append(m.incrementalAddButtons(width))
	if roomy && c.page.name == "proxies" {
		form.Blank()
		for _, hint := range strings.Split(layout.Wrap(m.incrementalLabel("links_hint"), width), "\n") {
			form.Lines = append(form.Lines, theme.Render(hint, theme.Muted, modalBackground, false))
		}
	}
	return form
}

func (m *Model) incrementalField(id, key, value string, width int) layout.Block {
	c := &m.profileDialogs.customization
	e := &c.incremental
	label := m.incrementalLabel(key)
	labelWidth := min(16, max(10, width/3), width/2)
	fieldWidth := max(1, width-labelWidth)
	marker, bg := "  ", theme.Panel
	if c.page.focus == id && !m.busy {
		marker = theme.Render("› ", theme.Focus, modalBackground, false)
		bg = theme.SelectionBackground
	}
	head := layout.Pad(marker+label, labelWidth)
	if choice, choices := c.incrementalChoice(id); choice != nil || id == incrementalMembers {
		expanded := m.menu.SelectOpen(id)
		options := components.ButtonOptions{
			Surface: bg, Hovered: m.hover == id, Disabled: m.busy || len(choices) == 0, Plain: m.buttonPlain(),
		}
		if id == incrementalMembers {
			// The inline member picker shares the field face, not the single-choice menu.
			options = components.ButtonOptions{Surface: bg}
			expanded = e.picking
		} else {
			value = *choice
		}
		selector := components.Select{Value: value, FieldFace: true, ShowCursor: true}
		face, hit := selector.Render(id, options, expanded, fieldWidth)
		block := layout.Block{Lines: []string{head + face}}
		if hit.H > 0 {
			if id == incrementalMembers {
				hit.W = width
			} else {
				hit.X += labelWidth
			}
			block.Targets = []layout.Region{hit}
		}
		return block
	}
	if input := e.input(id); input != nil {
		input.SetWidth(max(1, fieldWidth-3))
		components.StyleInput(input, bg, false)
		value = input.View()
	}
	face := theme.Render(layout.Pad(" "+value, fieldWidth), theme.Foreground, bg, false)
	return layout.Block{Lines: []string{head + face}, Targets: []layout.Region{{ID: id, W: width, H: 1}}}
}

func (m *Model) incrementalAddButtons(width int) layout.Block {
	page := m.profileDialogs.customization.page.name
	prepend := m.incrementalButton(incrementalPrepend, incrementalPrependGlyph+" "+m.incrementalLabel("prepend_"+page), components.ButtonModalAccent)
	appendButton := m.incrementalButton(incrementalAppend, incrementalAppendGlyph+" "+m.incrementalLabel("append_"+page), components.ButtonModalAccent)
	disabled := !m.canAddIncremental()
	for _, button := range []*components.FooterButton{&prepend, &appendButton} {
		button.Options.Compact = true
		button.Options.Disabled = disabled
	}
	// Compact footer buttons leave one cell between faces. Give the group
	// just that much space so the existing trailing layout starts at column 0.
	if pairWidth := prepend.Width() + 1 + appendButton.Width(); pairWidth <= width {
		return components.FooterButtons(pairWidth, prepend, appendButton)
	}
	var block layout.Block
	for _, button := range []components.FooterButton{prepend, appendButton} {
		block.Append(components.FooterButtons(min(width, button.Width()), button))
	}
	return block
}

func (m *Model) incrementalPicker(width int) layout.Block {
	c := &m.profileDialogs.customization
	e := &c.incremental
	block := m.incrementalField(incrementalMemberQuery, "filter", "", width)
	names := c.incrementalCandidates()
	if len(names) == 0 {
		block.Lines = append(block.Lines, m.tr("customization.empty"))
	}
	e.memberIndex = min(e.memberIndex, max(0, len(names)-1))
	e.memberTop = min(max(0, e.memberIndex-4, e.memberTop), e.memberIndex)
	for i := e.memberTop; i < min(len(names), e.memberTop+5); i++ {
		name := names[i]
		check := "[ ] "
		if slices.Contains(e.picked, name) {
			check = "[x] "
		}
		bg, prefix := theme.Panel, "  "
		if c.page.focus == incrementalMemberRows && e.memberIndex == i {
			bg = theme.SelectionBackground
			prefix = theme.Render(components.IconFocus+" ", theme.Focus, bg, false)
		}
		block.Append(layout.Block{
			Lines:   []string{theme.Render(layout.Pad(prefix+check+layout.Clean(name), width), theme.Foreground, bg, false)},
			Targets: []layout.Region{{ID: incrementalMemberPrefix + name, W: width, H: 1}},
		})
	}
	block.Append(components.FooterButtons(width, m.incrementalButton(incrementalMemberDone, m.incrementalLabel("members_done"), components.ButtonPrimary)))
	return block
}

func (m *Model) incrementalYAMLBlock(width, depth int) layout.Block {
	c := &m.profileDialogs.customization
	lines := c.incremental.yaml.lines(width, depth)
	return layout.Block{
		Lines:   lines,
		Targets: []layout.Region{{ID: incrementalYAMLText, W: width, H: len(lines)}},
	}
}

func (m *Model) incrementalListHeader(width int) (layout.Block, []int, int) {
	c := &m.profileDialogs.customization
	filtered, err := m.incrementalMatches()
	total := len(c.outbounds())
	if c.page.name == "rules" {
		total = len(c.rules())
	}
	return m.incrementalSearchBar(width, len(filtered), total, err), filtered, total
}

func (m *Model) incrementalListBlock(width, limit int, roomy bool) layout.Block {
	c := &m.profileDialogs.customization
	block, filtered, total := m.incrementalListHeader(width)
	if len(filtered) == 0 {
		return block
	}
	const linesPerItem = 2
	gap := 0
	if roomy {
		gap = 1
	}
	if roomy && width >= 24 {
		block.Lines = append(block.Lines, theme.Render(strings.Repeat("─", width), theme.Divider, modalBackground, false))
	}
	remaining := limit - len(block.Lines)
	// The last item has no following gap, so exactly 2N+(N−1) lines
	// are enough for N items in the wide list.
	maxItems := max(1, (remaining+gap)/(linesPerItem+gap))
	selected := slices.Index(filtered, c.page.selected)
	if selected < 0 {
		selected, c.page.selected = 0, filtered[0]
	}
	c.page.top = min(max(0, c.page.top, selected-maxItems+1), selected, max(len(filtered)-maxItems, 0))
	numberWidth := len(strconv.Itoa(total))
	titleIndent := 2 + numberWidth + 2
	rowsStart := len(block.Lines)
	rowWidth := width
	if len(filtered) > maxItems && width >= 2 {
		rowWidth--
	}
	for offset, index := range filtered[c.page.top:min(len(filtered), c.page.top+maxItems)] {
		if offset > 0 && gap > 0 {
			block.Blank()
		}
		number := strconv.Itoa(index + 1)
		number = strings.Repeat(" ", numberWidth-len(number)) + number + "  "
		if c.page.name == "rules" {
			block.Append(m.incrementalRuleResult(index, rowWidth, titleIndent, number))
			continue
		}
		block.Append(m.incrementalOutboundResult(index, rowWidth, titleIndent, number))
	}
	if rowWidth < width {
		drawIncrementalRuleScrollbar(block.Lines[rowsStart:], rowWidth, c.page.top, maxItems, len(filtered))
	}
	return block
}

func (m *Model) incrementalRuleResult(index, width, indent int, number string) layout.Block {
	c := &m.profileDialogs.customization
	rule := c.rules()[index]
	id := customizationAction(index)
	move := incrementalRuleActionID("relocate", index)
	remove := incrementalRuleActionID("remove", index)
	restore := incrementalRuleActionID("restore", index)
	bg, secondary, marker := c.incrementalResultColors(index, rule.Source == mihomo.EditSourceCustom, rule.Removed, move, remove, restore)
	title, detail, policy := m.incrementalRuleColumns(rule.Text)
	const actionWidth = 3 // ButtonInlineIcon: one glyph and two padding cells.
	actionX := max(0, width-2*actionWidth)
	bodyWidth := max(0, actionX-indent)
	body := layout.Pad(title, bodyWidth)
	if policy != "" && bodyWidth >= 3 {
		policyWidth := min(20, max(1, bodyWidth/3))
		const gap, minTitleWidth = 1, 13
		// Center the policy against the full row, including gutter and actions.
		// In a tight pane, move it just enough to keep the rule title readable.
		titleWidth := min(minTitleWidth, bodyWidth-policyWidth-gap)
		policyStart := min(bodyWidth-policyWidth, max(titleWidth+gap, (width-policyWidth)/2-indent))
		policy = layout.Crop(policy, policyWidth)
		policy = strings.Repeat(" ", (policyWidth-ansi.StringWidth(policy))/2) + policy
		body = layout.Pad(title, policyStart-gap) + " " +
			theme.Render(layout.Pad(policy, bodyWidth-policyStart), theme.Foreground, bg, false)
	}
	var hits []layout.Region
	button := func(id, glyph, tooltip, hoverColor string, x int) string {
		return m.incrementalResultButton(&hits, id, glyph, tooltip, hoverColor, bg, secondary, x)
	}
	moveButton, trailingButton := "   ", "   "
	actionsVisible := c.incrementalRuleActionsVisible() && width >= 2*actionWidth
	if actionsVisible && rule.Removed {
		trailingButton = button(restore, "↶", "restore_rule", theme.Accent, actionX+actionWidth)
	} else if actionsVisible {
		if rule.Source == mihomo.EditSourceCustom {
			switch rule.Position {
			case mihomo.RulePrepend:
				moveButton = button(move, incrementalAppendGlyph, "move_rule_to_end", theme.Accent, actionX)
			case mihomo.RuleAppend:
				moveButton = button(move, incrementalPrependGlyph, "move_rule_to_start", theme.Accent, actionX)
			}
		}
		trailingButton = button(remove, "×", "remove_rule", theme.Error, actionX+actionWidth)
	}
	gutter := marker + theme.Render(number, secondary, bg, false)
	titleLine := layout.Pad(gutter+body, actionX) + moveButton + trailingButton
	return layout.Block{
		Lines: []string{
			theme.Render(layout.Pad(titleLine, width), theme.Foreground, bg, false),
			theme.Render(layout.Pad(strings.Repeat(" ", indent)+layout.Crop(detail, bodyWidth), width), secondary, bg, false),
		},
		// Buttons must win hit testing where the two-line row overlaps them.
		Targets: append(hits, layout.Region{ID: id, W: width, H: 2}),
	}
}

func (m *Model) incrementalRuleColumns(raw string) (title, detail, policy string) {
	raw = layout.Clean(raw)
	parts := strings.SplitN(raw, ",", 4)
	kind := strings.TrimSpace(parts[0])
	if kind == "MATCH" && len(parts) == 2 && strings.TrimSpace(parts[1]) != "" {
		return m.incrementalLabel("fallback"), kind, strings.TrimSpace(parts[1])
	}
	if len(parts) < 3 || !incrementalSimpleRuleType(kind) || strings.TrimSpace(parts[1]) == "" || strings.TrimSpace(parts[2]) == "" {
		return raw, kind, ""
	}
	if len(parts) == 4 {
		if strings.HasSuffix(kind, "-REGEX") {
			return raw, kind, "" // The extra comma may belong to the expression.
		}
		kind += "  ·  " + strings.TrimSpace(parts[3])
	}
	return strings.TrimSpace(parts[1]), kind, strings.TrimSpace(parts[2])
}

// Added and removed rows keep their status color when the row or an action has focus.
func (c customizationEditor) incrementalResultColors(index int, added, removed bool, controls ...string) (background, secondary, marker string) {
	background, secondary, marker = modalBackground, theme.Muted, "  "
	selected := c.page.focus == customList && c.page.selected == index
	focused := selected || slices.Contains(controls, c.page.focus)
	if focused {
		secondary = theme.SelectionForeground
	}
	switch {
	case removed:
		background = theme.IncrementalRuleRemovedBackground
	case added:
		background = theme.IncrementalRuleAddedBackground
	case focused:
		background = theme.SelectionBackground
	}
	if selected {
		marker = theme.Render(components.IconFocus+" ", theme.Focus, background, false)
	}
	return
}

func (m *Model) incrementalResultButton(hits *[]layout.Region, id, glyph, tooltip, hoverColor, background, secondary string, x int) string {
	*hits = append(*hits, (layout.Region{ID: id, X: x, W: 3, H: 1}).WithTooltip("customization.editor."+tooltip))
	return components.Button(glyph, components.ButtonOptions{
		Kind: components.ButtonInlineIcon, Surface: background, TextColor: secondary, InlineIconHoverColor: hoverColor,
		Focused: m.profileDialogs.customization.page.focus == id, Hovered: m.hover == id, Plain: m.buttonPlain(),
	})
}

func (m *Model) incrementalOutboundResult(index, width, indent int, number string) layout.Block {
	c := &m.profileDialogs.customization
	row := c.outbounds()[index]
	move := incrementalOutboundActionID("relocate", index)
	remove, restore := incrementalOutboundActionID("remove", index), incrementalOutboundActionID("restore", index)
	added := row.Source == mihomo.EditSourceCustom
	bg, secondary, marker := c.incrementalResultColors(index, added, row.Removed, move, remove, restore)
	kind, _ := row.Fields["type"].(string)
	detail := layout.Clean(kind)
	if c.page.name == "groups" {
		if members := outboundNames(row.Fields["proxies"]); len(members) != 0 {
			detail += "  ·  " + layout.Clean(strings.Join(members, "、"))
		}
		if providers := outboundNames(row.Fields["use"]); len(providers) != 0 {
			detail += "  ·  " + layout.Clean(strings.Join(providers, "、"))
		}
	}
	var hits []layout.Region
	const actionWidth = 3
	actionX := max(0, width-2*actionWidth)
	actions := strings.Repeat(" ", 2*actionWidth)
	button := func(id, glyph, tooltip, hoverColor string, slot int) string {
		return m.incrementalResultButton(&hits, id, glyph, tooltip, hoverColor, bg, secondary, actionX+slot*actionWidth)
	}
	if c.incrementalOutboundActionsVisible() && width >= 2*actionWidth {
		if row.Removed {
			actions = "   " + button(restore, "↶", "restore_rule", theme.Accent, 1)
		} else {
			switch {
			case added && row.Prepend:
				actions = button(move, incrementalAppendGlyph, "move_rule_to_end", theme.Accent, 0)
			case added:
				actions = button(move, incrementalPrependGlyph, "move_rule_to_start", theme.Accent, 0)
			default:
				actions = "   "
			}
			actions += button(remove, "×", "remove_rule", theme.Error, 1)
		}
	}
	bodyWidth := max(0, actionX-indent)
	gutter := marker + theme.Render(number, secondary, bg, false)
	top := layout.Pad(gutter+layout.Pad(layout.Clean(row.Name), bodyWidth), actionX) + actions
	return layout.Block{
		Lines: []string{
			theme.Render(layout.Pad(top, width), theme.Foreground, bg, false),
			theme.Render(layout.Pad(strings.Repeat(" ", indent)+layout.Crop(detail, bodyWidth), width), secondary, bg, false),
		},
		Targets: append(hits, layout.Region{ID: customizationAction(index), W: width, H: 2}),
	}
}

func outboundNames(value any) []string {
	switch values := value.(type) {
	case []string:
		return values
	case []any:
		var names []string
		for _, value := range values {
			if name, ok := value.(string); ok {
				names = append(names, name)
			}
		}
		return names
	default:
		return nil
	}
}

// The visual editor can create fewer rule types than Mihomo can read from YAML.
// Only decompose known single-payload types; nested or unknown syntax stays raw.
func incrementalSimpleRuleType(kind string) bool {
	switch kind {
	case "DOMAIN", "DOMAIN-SUFFIX", "DOMAIN-KEYWORD", "DOMAIN-REGEX", "DOMAIN-WILDCARD", "GEOSITE",
		"GEOIP", "SRC-GEOIP", "IP-ASN", "SRC-IP-ASN", "IP-CIDR", "IP-CIDR6", "SRC-IP-CIDR", "IP-SUFFIX", "SRC-IP-SUFFIX",
		"SRC-PORT", "DST-PORT", "IN-PORT", "DSCP", "NETWORK", "UID", "IN-TYPE", "IN-USER", "IN-NAME", "REMATCH-NAME",
		"PROCESS-NAME", "PROCESS-PATH", "PROCESS-NAME-REGEX", "PROCESS-PATH-REGEX", "PROCESS-NAME-WILDCARD", "PROCESS-PATH-WILDCARD", "RULE-SET":
		return true
	}
	return false
}
