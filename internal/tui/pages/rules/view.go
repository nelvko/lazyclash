package rules

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// View carries the shell state for one frame. The shell owns global focus and
// viewport position, while the model owns the query, selection and expansion.
type View struct {
	*Model
	Locale                   i18n.Localizer
	Controls                 components.ControlState
	Width, Height, FixedRows int
	Idle, Busy, Quitting     bool
	CoreEmpty                components.EmptyStateOptions
	HasCoreEmpty             bool
	CanOpenProxy             func(string) bool
}

func (m View) FilterButtons() layout.Block {
	return components.MatchingButtons(m.Controls, "rules", m.CaseSensitive, m.WholeWord, m.Regex)
}

func (m View) SearchWidth(width int) int {
	bar := m.SearchToolbar()
	fieldWidth, _ := bar.SearchGeometry(width)
	return components.InputFieldTextWidth(fieldWidth, bar.MatchingWidth, true)
}

func (m View) SearchToolbar() components.SearchToolbar {
	bar := components.SearchToolbar{MatchingWidth: components.SearchControlWidth(m.FilterButtons())}
	if m.ready(m.Idle) {
		bar.CountWidth = components.SearchCountWidth(len(m.Snapshot.Rules))
	}
	return bar
}

func (m View) CountLabel() string {
	if !m.ready(m.Idle) {
		return ""
	}
	total := len(m.Snapshot.Rules)
	if strings.TrimSpace(m.Search.Value()) == "" {
		return m.Locale.T("rules.count", total)
	}
	return m.Locale.T("rules.filtered_count", len(m.List(m.Idle).Rows), total)
}

func (m View) Toolbar(width, rows int) layout.Block {
	MatchErr := m.List(m.Idle).MatchErr
	bar := m.SearchToolbar()
	fieldWidth, _ := bar.SearchGeometry(width)
	input := m.Search
	input.Placeholder = m.Locale.T("rules.search_placeholder")
	search := components.InputField(input, components.InputFieldOptions{
		ID: "rules.search", ClearID: "rules.clear", Surface: theme.Background,
		Width:   min(components.MaxInputWidth, max(1, fieldWidth)),
		Focused: m.Controls.Focus == "rules.search", Hovered: m.Controls.Hover == "rules.search",
		Invalid: MatchErr != nil, Disabled: m.Controls.Disabled,
		ClearFocused: m.Controls.Focus == "rules.clear", ClearHovered: m.Controls.Hover == "rules.clear",
		Trailing: m.FilterButtons(),
	})
	b := bar.Render(search, width, m.CountLabel())
	for _, item := range []struct{ id, key string }{{"rules.case", "rules.filter_case"}, {"rules.word", "rules.filter_word"}, {"rules.regex", "rules.filter_regex"}, {"rules.clear", "rules.filter_clear"}} {
		if MatchErr == nil && (m.Controls.Focus == item.id || m.Controls.Hover == item.id) {
			hint := " · " + m.Locale.T(item.key)
			if ansi.StringWidth(b.Lines[1])+ansi.StringWidth(hint) <= width {
				b.Lines[1] += theme.Render(hint, theme.Accent, theme.Background, false)
			}
			break
		}
	}
	b.Lines = b.Lines[:min(rows, len(b.Lines))]
	visible := b.Targets[:0]
	for _, target := range b.Targets {
		if clipped, ok := layout.Clip(target, 0, 0, width, len(b.Lines)); ok && !m.Busy {
			visible = append(visible, clipped)
		}
	}
	b.Targets = visible
	return b
}

type Body struct {
	layout.Block
	Start, Total, Prefix int
}

func (m View) Full(width int) (string, []layout.Region) {
	body := m.Window(width, 0, -1)
	return strings.Join(body.Lines, "\n"), body.Targets
}

func (m View) Targets(width int) []layout.Region {
	return m.Window(width, 0, 0).Targets
}

// Only the expanded rule can have a different height for a given width.
type rulesRowLayout struct {
	width, prefix, rowHeight int
	expanded, extraHeight    int
}

func (m View) rulesRowLayout(width, prefix int, list *List) rulesRowLayout {
	layout := rulesRowLayout{width: width, prefix: prefix, rowHeight: 2, expanded: -1}
	if _, table := TableColumns(width, list.NumberWidth); table {
		layout.rowHeight = 1
	}
	if index, ok := list.Position(m.Expanded); ok {
		layout.expanded = index
		layout.extraHeight = m.RowHeight(list.Rows[index], width, list.NumberWidth) - layout.rowHeight
	}
	return layout
}

func (l rulesRowLayout) target(rule controller.Rule, index int) layout.Region {
	row, height := l.prefix+index*l.rowHeight, l.rowHeight
	if l.expanded >= 0 {
		if index > l.expanded {
			row += l.extraHeight
		} else if index == l.expanded {
			height += l.extraHeight
		}
	}
	return layout.Region{ID: ID(rule), Y: row, W: l.width, H: height}
}

func (l rulesRowLayout) positionAt(y int) int {
	row := max(0, y-l.prefix)
	if l.expanded >= 0 {
		expandedEnd := (l.expanded+1)*l.rowHeight + l.extraHeight
		if row >= expandedEnd {
			row -= l.extraHeight
		} else if row >= l.expanded*l.rowHeight {
			return l.expanded
		}
	}
	return row / l.rowHeight
}

func (m View) rulesBodyLeading(width int, list *List) layout.Block {
	var body layout.Block
	// Very short terminals fold the fixed toolbar into the scrollable body.
	if m.FixedRows == 0 {
		body = m.Toolbar(width, m.SearchToolbar().Rows(width))
	}
	if len(list.Rows) == 0 {
		state := m.EmptyState()
		available := max(1, m.Height-len(body.Lines))
		if state.Error && state.ActionID == "rules.empty.clear" {
			// Both the error and its action must fit in the scrollable body.
			available = max(2, available)
		}
		body.Append(m.empty(width, available, state))
		return body
	}
	// Keep usable rules and their diagnostic together after a refresh failure.
	detail := ""
	if m.Err != nil {
		detail = layout.Clean(m.Locale.Error(m.Err))
	} else if m.Snapshot.Error != "" {
		detail = m.Locale.Diagnostic(m.Snapshot.Error, m.Snapshot.Diagnostic)
	}
	if detail != "" {
		diagnostic := theme.Render(layout.Clean(detail), theme.Error, theme.Background, false)
		body.Lines = append(body.Lines, strings.Split(layout.Wrap(diagnostic, max(1, width)), "\n")...)
	}
	return body
}

// A window includes only the rows it paints. Zero requests the complete
// logical geometry for keyboard focus, and a negative height exports all rows.
func (m View) Window(width, start, height int) Body {
	list := m.List(m.Idle)
	leading := m.rulesBodyLeading(width, list)
	prefix := len(leading.Lines)
	body := Body{Block: leading, Total: prefix, Prefix: prefix}
	if len(list.Rows) == 0 {
		return body
	}
	rows := m.rulesRowLayout(width, prefix, list)
	body.Total += len(list.Rows)*rows.rowHeight + rows.extraHeight
	if height < 0 {
		start, height = 0, body.Total
	} else {
		start = max(0, min(start, max(0, body.Total-height)))
	}
	end := min(body.Total, start+height)
	body.Start = start
	first, last := min(prefix, start), min(prefix, end)
	body.Lines = leading.Lines[first:last:last]
	if height == 0 {
		for index, rule := range list.Rows {
			body.Targets = append(body.Targets, rows.target(rule, index))
		}
		return body
	}

	var links []layout.Region
	for index := rows.positionAt(start); index < len(list.Rows); index++ {
		rule := list.Rows[index]
		target := rows.target(rule, index)
		if target.Y >= end {
			break
		}
		body.Targets = append(body.Targets, target)
		block := m.ruleRowBlock(rule, width, list.NumberWidth, rows.expanded == index)
		body.Lines = append(body.Lines, block.Lines[max(0, start-target.Y):min(target.H, end-target.Y)]...)
		for _, link := range block.Targets {
			link.Y += target.Y
			if clipped, ok := layout.Clip(link, 0, start, width, end-start); ok {
				links = append(links, clipped)
			}
		}
	}
	// Links take precedence over the containing row for mouse hits.
	body.Targets = append(links, body.Targets...)
	return body
}

func (m View) EmptyState() components.EmptyStateOptions {
	// Snapshot errors take priority over search, including a ready snapshot
	// whose refresh failed before it returned any rows.
	detail := ""
	if m.Err != nil {
		detail = layout.Clean(m.Locale.Error(m.Err))
	} else if m.Snapshot.Error != "" {
		detail = m.Locale.Diagnostic(m.Snapshot.Error, m.Snapshot.Diagnostic)
	}
	idle := m.Idle
	if !idle && (detail != "" || !m.Received || m.Snapshot.State != "ready" || len(m.Snapshot.Rules) == 0) {
		if state, ok := m.CoreEmpty, m.HasCoreEmpty; ok {
			if state.Error {
				state.InlineAction = true
				if state.ActionID == "" {
					state.ActionID, state.ActionLabel = "rules.retry", m.Locale.T("rules.retry_label")
					state.ActionKind = components.ButtonPrimary
				}
			}
			return state
		}
	}
	if detail != "" {
		return components.EmptyStateOptions{Title: m.Locale.T("empty.rules.failed"), Detail: detail, Error: true,
			ActionID: "rules.retry", ActionLabel: m.Locale.T("rules.retry_label"), ActionKind: components.ButtonPrimary, InlineAction: true}
	}
	if idle {
		switch m.Snapshot.State {
		case "", "ready", "uninstalled", "stopped":
			return components.EmptyStateOptions{Title: m.Locale.T("rules.core_idle")}
		}
	}
	if !m.Received {
		return components.EmptyStateOptions{Title: m.Locale.T("rules.loading"), Detail: m.Locale.T("rules.description")}
	}
	if m.Snapshot.State != "ready" {
		title := m.status()
		if m.Snapshot.State == "unavailable" {
			title = m.Locale.T("empty.rules.failed")
		}
		return components.EmptyStateOptions{Title: title, Error: true,
			ActionID: "rules.retry", ActionLabel: m.Locale.T("rules.retry_label"), ActionKind: components.ButtonPrimary, InlineAction: true}
	}
	if m.List(m.Idle).MatchErr != nil {
		return components.EmptyStateOptions{Title: m.Locale.T("rules.invalid_regex"), Detail: m.Locale.T("empty.rules.invalid_search"), Error: true,
			ActionID: "rules.empty.clear", ActionLabel: m.Locale.T("empty.rules.clear_search")}
	}
	if len(m.Snapshot.Rules) > 0 && strings.TrimSpace(m.Search.Value()) != "" {
		return components.EmptyStateOptions{Title: m.Locale.T("rules.no_matches")}
	}
	return components.EmptyStateOptions{Title: m.Locale.T("rules.empty")}
}

// Compare the focused row's rendered text so expansion follows actual clipping,
// including narrow metadata, full-width characters, and optional entry counts.
func (m View) CanExpand(r controller.Rule) bool {
	width, numberWidth := m.Width, m.List(m.Idle).NumberWidth
	collapsed := ansi.Strip(strings.Join(m.ruleRowBlock(r, width, numberWidth, false).Lines, "\n"))
	expanded := ansi.Strip(strings.Join(m.ruleRowBlock(r, width, numberWidth, true).Lines, "\n"))
	return collapsed != expanded
}

func (m View) RowLines(r controller.Rule, width, numberWidth int) []string {
	expanded := m.Expanded != "" && m.Expanded == Identity(r)
	return m.ruleRowBlock(r, width, numberWidth, expanded).Lines
}

// Bubbles textinput owns editing and horizontal scrolling. The dashboard owns
// list scrolling; a small row renderer preserves its shared keyboard/mouse model
// and the core's order without introducing a second list viewport.
func (m View) ruleRowBlock(r controller.Rule, width, numberWidth int, expanded bool) layout.Block {
	index := strconv.Itoa(r.Index)
	id := "rule." + index
	surface, marker := theme.Background, "  "
	if m.Controls.Focus == id {
		marker = "› "
		surface = theme.Panel
	}
	if m.Controls.Hover == id || m.Controls.Hover == ProxyActionPrefix+index {
		surface = theme.HoverBackground
	}
	if columns, ok := TableColumns(width, numberWidth); ok {
		return m.ruleTableRows(r, width, numberWidth, columns, surface, marker, expanded)
	}
	indent := 2 + numberWidth + 2
	available := max(1, width-indent-1)
	payload := r.Payload
	if payload == "" {
		payload = m.Locale.T("rules.empty_payload")
		if strings.EqualFold(r.Type, "Match") {
			payload = m.Locale.T("rules.match_all")
		}
	}
	primaryColor := theme.Foreground
	if r.Extra != nil && r.Extra.Disabled {
		primaryColor = theme.Muted
	}
	number := fmt.Sprintf("%*d  ", numberWidth, r.Index+1)
	payloadLines := []string{layout.Crop(layout.Clean(payload), available)}
	if expanded {
		payloadLines = strings.Split(layout.Wrap(layout.Clean(payload), available), "\n")
	}
	var rows []string
	for i, line := range payloadLines {
		gutter := strings.Repeat(" ", indent)
		if i == 0 {
			gutter = theme.Render(marker, theme.Focus, surface, false) + theme.Render(number, theme.Muted, surface, false)
		}
		rows = append(rows, theme.Render(layout.Pad(gutter+theme.Render(line, primaryColor, surface, false), width), theme.Foreground, surface, false))
	}
	proxy := layout.Clean(r.Proxy)
	if proxy == "" {
		proxy = "--"
	}
	ruleType := layout.Clean(r.Type)
	typeWidth := ruleTypeColumnWidth(proxy, available)
	if expanded {
		typeWidth = max(typeWidth, ansi.StringWidth(ruleType))
	}
	meta := m.ruleProxyBlock(r, proxy, theme.Render(layout.Pad(ruleType, typeWidth)+" → ", theme.Muted, surface, false), available, expanded, surface)
	for i, line := range meta.Lines {
		meta.Lines[i] = theme.Render(layout.Pad(strings.Repeat(" ", indent)+line, width), theme.Foreground, surface, false)
	}
	for i := range meta.Targets {
		meta.Targets[i].X += indent
	}
	block := layout.Block{Lines: rows}
	block.Append(meta)
	if expanded {
		for _, line := range m.ruleEntryCountLines(r, available) {
			block.Lines = append(block.Lines, theme.Render(layout.Pad(strings.Repeat(" ", indent)+line, width), theme.Muted, surface, false))
		}
	}
	return block
}

func (m View) RowHeight(r controller.Rule, width, numberWidth int) int {
	if m.Expanded != "" && m.Expanded == Identity(r) {
		return len(m.RowLines(r, width, numberWidth))
	}
	if _, table := TableColumns(width, numberWidth); table {
		return 1
	}
	return 2
}

// Keep the payload flexible while aligning rule types and targets across rows.
// Narrow screens retain the two-line reading order instead of tiny columns.
func TableColumns(width, numberWidth int) ([3]int, bool) {
	available := width - (2 + numberWidth + 2) - 1
	proxy := min(24, max(16, available/4))
	columns := [3]int{available - 20 - proxy - 5, 20, proxy}
	return columns, width >= 80 && columns[0] >= 20
}

func (m View) ruleTableRows(r controller.Rule, width, numberWidth int, columns [3]int, surface, marker string, expanded bool) layout.Block {
	payload := layout.Clean(r.Payload)
	if payload == "" {
		payload = m.Locale.T("rules.empty_payload")
		if strings.EqualFold(r.Type, "Match") {
			payload = m.Locale.T("rules.match_all")
		}
	}
	proxy := layout.Clean(r.Proxy)
	if proxy == "" {
		proxy = "--"
	}
	payloadColor := theme.Foreground
	if r.Extra != nil && r.Extra.Disabled {
		payloadColor = theme.Muted
	}
	target := m.ruleProxyBlock(r, proxy, "", columns[2], expanded, surface)
	values := []string{theme.Render(payload, payloadColor, surface, false), theme.Render(layout.Clean(r.Type), theme.Muted, surface, false)}
	cells := [3][]string{nil, nil, target.Lines}
	height := len(target.Lines)
	for i, value := range values {
		cells[i] = []string{layout.Crop(value, columns[i])}
		if expanded {
			cells[i] = strings.Split(layout.Wrap(value, columns[i]), "\n")
		}
		height = max(height, len(cells[i]))
	}
	indent := 2 + numberWidth + 2
	rows := make([]string, 0, height+1)
	for row := range height {
		gutter := theme.Render(strings.Repeat(" ", indent), theme.Muted, surface, false)
		if row == 0 {
			gutter = theme.Render(marker, theme.Focus, surface, false) + theme.Render(fmt.Sprintf("%*d  ", numberWidth, r.Index+1), theme.Muted, surface, false)
		}
		line := gutter
		for i, column := range cells {
			value := ""
			if row < len(column) {
				value = column[row]
			}
			line += layout.Pad(value, columns[i])
			if i == 0 {
				line += "  "
			} else if i == 1 {
				separator := "   "
				if row == 0 {
					separator = " → "
				}
				line += theme.Render(separator, theme.Muted, surface, false)
			}
		}
		rows = append(rows, theme.Render(layout.Pad(line, width), theme.Foreground, surface, false))
	}
	if expanded {
		for _, line := range m.ruleEntryCountLines(r, width-indent-1) {
			rows = append(rows, theme.Render(layout.Pad(strings.Repeat(" ", indent)+line, width), theme.Muted, surface, false))
		}
	}
	for i := range target.Targets {
		target.Targets[i].X += indent + columns[0] + 2 + columns[1] + 3
	}
	return layout.Block{Lines: rows, Targets: target.Targets}
}

// The target name owns its painted cells. Keeping it separate from the type,
// arrow and badge also gives each wrapped fragment its own mouse region.
func (m View) ruleProxyBlock(r controller.Rule, label, prefix string, width int, expanded bool, surface string) layout.Block {
	color := theme.Accent
	switch strings.ToUpper(r.Proxy) {
	case "DIRECT":
		color = theme.Success
	case "REJECT", "REJECT-DROP":
		color = theme.Error
	}
	badge := ""
	if r.Extra != nil && r.Extra.Disabled {
		badge = m.Locale.T("rules.disabled_suffix")
	}
	block := layout.Block{}
	labelWidth := width - ansi.StringWidth(prefix)
	var labels []string
	if expanded {
		if prefix != "" && labelWidth < min(2, ansi.StringWidth(label)) {
			block.Lines = strings.Split(layout.Wrap(prefix, width), "\n")
			prefix, labelWidth = "", width
		}
		labels = strings.Split(ansi.Hardwrap(label, labelWidth, true), "\n")
		for i := range labels {
			labels[i] = layout.Crop(labels[i], labelWidth)
		}
	} else {
		// Reserve space for the disabled marker before clipping the label.
		room := max(0, width-ansi.StringWidth(badge))
		prefix = layout.Crop(prefix, room)
		labels = []string{layout.Crop(label, room-ansi.StringWidth(prefix))}
	}
	x := ansi.StringWidth(prefix)
	linked := m.CanOpenProxy != nil && m.CanOpenProxy(r.Proxy)
	action := ProxyActionPrefix + strconv.Itoa(r.Index)
	for i, line := range labels {
		if i > 0 {
			prefix = strings.Repeat(" ", x)
		}
		if cells := ansi.StringWidth(line); linked && cells > 0 {
			block.Targets = append(block.Targets, layout.Region{ID: action, X: x, Y: len(block.Lines), W: cells, H: 1})
			if m.Controls.Hover == action {
				line = ansi.NewStyle().Underline(true).Styled(line)
			}
		}
		block.Lines = append(block.Lines, prefix+theme.Render(line, color, surface, false))
	}
	last := len(block.Lines) - 1
	remaining := width - ansi.StringWidth(block.Lines[last])
	if expanded && ansi.StringWidth(badge) > remaining {
		block.Lines = append(block.Lines, strings.Split(layout.Wrap(theme.Render(strings.TrimSpace(badge), theme.Warning, surface, false), width), "\n")...)
	} else {
		block.Lines[last] += theme.Render(layout.Crop(badge, remaining), theme.Warning, surface, false)
	}
	return block
}

func ruleTypeColumnWidth(proxy string, available int) int {
	proxyWidth := min(ansi.StringWidth(proxy), max(1, available/2))
	return min(20, max(1, available-proxyWidth-3))
}

func (m View) ruleEntryCountLines(r controller.Rule, width int) []string {
	if r.Size < 0 {
		return nil
	}
	return strings.Split(layout.Wrap(m.Locale.T("rules.entries", r.Size), width), "\n")
}

func (m View) Help() string {
	if m.Editing {
		return m.Locale.T("navigation.rules.searching")
	}
	if m.Controls.Focus == "rules.empty.clear" {
		return m.Locale.T("empty.rules.clear_hint")
	}
	list := m.List(m.Idle)
	base := m.Locale.T("navigation.rules")
	if len(list.Rows) == 0 {
		base = m.Locale.T("navigation.rules.empty")
		if m.Controls.Focus == "rules.retry" {
			return "Enter " + m.Locale.T("rules.retry_label") + " · " + base
		}
	}
	index, found := list.Positions[m.Controls.Focus]
	if !found {
		return base
	}
	rule := list.Rows[index]
	if m.CanOpenProxy != nil && m.CanOpenProxy(rule.Proxy) {
		base = m.Locale.T("navigation.rules.open_proxy") + " · " + base
	}
	if m.Expanded == Identity(rule) {
		return m.Locale.T("navigation.rules.collapse") + " · " + base
	}
	if m.CanExpand(rule) {
		return m.Locale.T("navigation.rules.expand") + " · " + base
	}
	return base
}

func (m View) ToolbarRows(width int) int {
	return m.SearchToolbar().Rows(width)
}

func (m View) empty(width, height int, state components.EmptyStateOptions) layout.Block {
	state.Disabled = state.Disabled || m.Quitting
	action := m.Controls.Button(state.ActionID)
	action.Kind, action.Surface, action.Disabled = components.ButtonSecondary, state.Surface, m.Busy
	return components.EmptyState(width, height, state, action)
}

func (m View) FocusValid() bool {
	list := m.List(m.Idle)
	if strings.HasPrefix(m.Controls.Focus, "rule.") {
		_, found := list.Positions[m.Controls.Focus]
		return found
	}
	leading := m.rulesBodyLeading(m.Width, list)
	fixed := m.Toolbar(m.Width, m.FixedRows)
	for _, target := range append(leading.Targets, fixed.Targets...) {
		if target.ID == m.Controls.Focus {
			return true
		}
	}
	return false
}

func (m View) SelectedRegion() (layout.Region, bool) {
	list := m.List(m.Idle)
	index, found := list.Position(m.Selected)
	if !found {
		return layout.Region{}, false
	}
	leading := m.rulesBodyLeading(m.Width, list)
	rows := m.rulesRowLayout(m.Width, len(leading.Lines), list)
	hit := rows.target(list.Rows[index], index)
	hit.H = min(hit.H, max(1, m.Height))
	return hit, true
}
func (m View) status() string {
	if !m.Received {
		return m.Locale.T("rules.loading")
	}
	switch m.Snapshot.State {
	case "ready":
		return m.Locale.T("rules.loaded")
	case "uninstalled":
		return m.Locale.T("runtime.status.not_installed")
	case "stopped":
		return m.Locale.T("runtime.status.stopped")
	case "unsupported":
		return m.Locale.T("rules.unsupported")
	default:
		return m.Locale.T("rules.unavailable")
	}
}
