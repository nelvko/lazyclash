package tui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func (m *Model) ruleFilterButtons() layout.Block {
	return components.MatchingButtons(m.searchControls(), "rules", m.rules.caseSensitive, m.rules.wholeWord, m.rules.regex)
}

func (m *Model) ruleSearchWidth(width int) int {
	bar := m.ruleSearchToolbar()
	fieldWidth, _ := bar.SearchGeometry(width)
	return components.InputFieldTextWidth(fieldWidth, bar.MatchingWidth, true)
}

func (m *Model) ruleSearchToolbar() components.SearchToolbar {
	bar := components.SearchToolbar{MatchingWidth: components.SearchControlWidth(m.ruleFilterButtons())}
	if m.rulesReady() {
		bar.CountWidth = components.SearchCountWidth(len(m.rules.snapshot.Rules))
	}
	return bar
}

func (m *Model) ruleCount() string {
	if !m.rulesReady() {
		return ""
	}
	total := len(m.rules.snapshot.Rules)
	if strings.TrimSpace(m.rules.search.Value()) == "" {
		return m.tr("rules.count", total)
	}
	return m.tr("rules.filtered_count", len(m.filteredRules()), total)
}

func (m *Model) rulesToolbar(width, rows int) layout.Block {
	matchErr := m.rulesList().matchErr
	bar := m.ruleSearchToolbar()
	fieldWidth, _ := bar.SearchGeometry(width)
	search := m.searchToolbar("rules.search", m.tr("rules.search_placeholder"), m.rules.search,
		m.ruleFilterButtons(), fieldWidth, matchErr != nil)
	b := bar.Render(search, width, m.ruleCount())
	for _, item := range []struct{ id, key string }{{"rules.case", "rules.filter_case"}, {"rules.word", "rules.filter_word"}, {"rules.regex", "rules.filter_regex"}, {"rules.clear", "rules.filter_clear"}} {
		if matchErr == nil && (m.focus == item.id || m.hover == item.id) {
			hint := " · " + m.tr(item.key)
			if ansi.StringWidth(b.Lines[1])+ansi.StringWidth(hint) <= width {
				b.Lines[1] += theme.Render(hint, theme.Accent, theme.Background, false)
			}
			break
		}
	}
	b.Lines = b.Lines[:min(rows, len(b.Lines))]
	visible := b.Targets[:0]
	for _, target := range b.Targets {
		if clipped, ok := layout.Clip(target, 0, 0, width, len(b.Lines)); ok && !m.busy {
			visible = append(visible, clipped)
		}
	}
	b.Targets = visible
	return b
}

type ruleBodyWindow struct {
	layout.Block
	start, total, prefix int
}

func (m *Model) rulesBody(width int) (string, []layout.Region) {
	body := m.rulesBodyWindow(width, 0, -1)
	return strings.Join(body.Lines, "\n"), body.Targets
}

func (m *Model) rulesTargets(width int) []layout.Region {
	return m.rulesBodyWindow(width, 0, 0).Targets
}

// Only the expanded rule can have a different height for a given width.
type rulesRowLayout struct {
	width, prefix, rowHeight int
	expanded, extraHeight    int
}

func (m *Model) rulesRowLayout(width, prefix int, list *rulesList) rulesRowLayout {
	layout := rulesRowLayout{width: width, prefix: prefix, rowHeight: 2, expanded: -1}
	if _, table := ruleTableColumns(width, list.numberWidth); table {
		layout.rowHeight = 1
	}
	if index, ok := list.identityPosition(m.rules.expanded); ok {
		layout.expanded = index
		layout.extraHeight = m.ruleHeight(list.rows[index], width, list.numberWidth) - layout.rowHeight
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
	return layout.Region{ID: ruleID(rule), Y: row, W: l.width, H: height}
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

func (m *Model) rulesBodyLeading(width int, list *rulesList) layout.Block {
	var body layout.Block
	// Very short terminals fold the fixed toolbar into the scrollable body.
	if m.dashboardOptions().BodyTopRows == 0 {
		body = m.rulesToolbar(width, m.filterToolbarRows(width))
	}
	if len(list.rows) == 0 {
		state := m.rulesEmptyState()
		available := max(1, dashboardGeometry(m.dashboardOptions()).height-len(body.Lines))
		if state.Error && state.ActionID == "rules.empty.clear" {
			// Both the error and its action must fit in the scrollable body.
			available = max(2, available)
		}
		body.Append(m.emptyState(width, available, state))
		return body
	}
	// Keep usable rules and their diagnostic together after a refresh failure.
	detail := ""
	if m.rules.err != nil {
		detail = m.localizeError(m.rules.err)
	} else if m.rules.snapshot.Error != "" {
		detail = m.locale.Diagnostic(m.rules.snapshot.Error, m.rules.snapshot.Diagnostic)
	}
	if detail != "" {
		diagnostic := theme.Render(layout.Clean(detail), theme.Error, theme.Background, false)
		body.Lines = append(body.Lines, strings.Split(layout.Wrap(diagnostic, max(1, width)), "\n")...)
	}
	return body
}

// A window includes only the rows it paints. Zero requests the complete
// logical geometry for keyboard focus, and a negative height exports all rows.
func (m *Model) rulesBodyWindow(width, start, height int) ruleBodyWindow {
	list := m.rulesList()
	leading := m.rulesBodyLeading(width, list)
	prefix := len(leading.Lines)
	body := ruleBodyWindow{Block: leading, total: prefix, prefix: prefix}
	if len(list.rows) == 0 {
		return body
	}
	rows := m.rulesRowLayout(width, prefix, list)
	body.total += len(list.rows)*rows.rowHeight + rows.extraHeight
	if height < 0 {
		start, height = 0, body.total
	} else {
		start = max(0, min(start, max(0, body.total-height)))
	}
	end := min(body.total, start+height)
	body.start = start
	first, last := min(prefix, start), min(prefix, end)
	body.Lines = leading.Lines[first:last:last]
	if height == 0 {
		for index, rule := range list.rows {
			body.Targets = append(body.Targets, rows.target(rule, index))
		}
		return body
	}

	var links []layout.Region
	for index := rows.positionAt(start); index < len(list.rows); index++ {
		rule := list.rows[index]
		target := rows.target(rule, index)
		if target.Y >= end {
			break
		}
		body.Targets = append(body.Targets, target)
		block := m.ruleRowBlock(rule, width, list.numberWidth, rows.expanded == index)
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

func (m *Model) rulesEmptyState() components.EmptyStateOptions {
	// Snapshot errors take priority over search, including a ready snapshot
	// whose refresh failed before it returned any rows.
	detail := ""
	if m.rules.err != nil {
		detail = m.localizeError(m.rules.err)
	} else if m.rules.snapshot.Error != "" {
		detail = m.locale.Diagnostic(m.rules.snapshot.Error, m.rules.snapshot.Diagnostic)
	}
	idle := m.coreListIdle()
	if !idle && (detail != "" || !m.rules.received || m.rules.snapshot.State != "ready" || len(m.rules.snapshot.Rules) == 0) {
		if state, ok := m.coreEmptyState(); ok {
			if state.Error {
				state.InlineAction = true
				if state.ActionID == "" {
					state.ActionID, state.ActionLabel = "rules.retry", m.tr("rules.retry_label")
				}
			}
			return state
		}
	}
	if detail != "" {
		return components.EmptyStateOptions{Title: m.tr("empty.rules.failed"), Detail: detail, Error: true,
			ActionID: "rules.retry", ActionLabel: m.tr("rules.retry_label"), InlineAction: true}
	}
	if idle {
		switch m.rules.snapshot.State {
		case "", "ready", "uninstalled", "stopped":
			return components.EmptyStateOptions{Title: m.tr("rules.core_idle")}
		}
	}
	if !m.rules.received {
		return components.EmptyStateOptions{Title: m.tr("rules.loading"), Detail: m.tr("rules.description")}
	}
	if m.rules.snapshot.State != "ready" {
		title := m.rulesStatus()
		if m.rules.snapshot.State == "unavailable" {
			title = m.tr("empty.rules.failed")
		}
		return components.EmptyStateOptions{Title: title, Error: true,
			ActionID: "rules.retry", ActionLabel: m.tr("rules.retry_label"), InlineAction: true}
	}
	if m.rulesList().matchErr != nil {
		return components.EmptyStateOptions{Title: m.tr("rules.invalid_regex"), Detail: m.tr("empty.rules.invalid_search"), Error: true,
			ActionID: "rules.empty.clear", ActionLabel: m.tr("empty.rules.clear_search")}
	}
	if len(m.rules.snapshot.Rules) > 0 && strings.TrimSpace(m.rules.search.Value()) != "" {
		return components.EmptyStateOptions{Title: m.tr("rules.no_matches")}
	}
	return components.EmptyStateOptions{Title: m.tr("rules.empty")}
}

// Compare the focused row's rendered text so expansion follows actual clipping,
// including narrow metadata, full-width characters, and optional entry counts.
func (m *Model) ruleCanExpand(r controller.Rule) bool {
	width, numberWidth := dashboardBodyWidth(m.dashboardOptions()), m.rulesList().numberWidth
	collapsed := ansi.Strip(strings.Join(m.ruleRowBlock(r, width, numberWidth, false).Lines, "\n"))
	expanded := ansi.Strip(strings.Join(m.ruleRowBlock(r, width, numberWidth, true).Lines, "\n"))
	return collapsed != expanded
}

func (m *Model) ruleRows(r controller.Rule, width, numberWidth int) []string {
	expanded := m.rules.expanded != "" && m.rules.expanded == ruleIdentity(r)
	return m.ruleRowBlock(r, width, numberWidth, expanded).Lines
}

// Bubbles textinput owns editing and horizontal scrolling. The dashboard owns
// list scrolling; a small row renderer preserves its shared keyboard/mouse model
// and the core's order without introducing a second list viewport.
func (m *Model) ruleRowBlock(r controller.Rule, width, numberWidth int, expanded bool) layout.Block {
	index := strconv.Itoa(r.Index)
	id := "rule." + index
	surface, marker := theme.Background, "  "
	if m.focus == id {
		marker = "› "
		surface = theme.Panel
	}
	if m.hover == id || m.hover == ruleProxyActionPrefix+index {
		surface = theme.HoverBackground
	}
	if columns, ok := ruleTableColumns(width, numberWidth); ok {
		return m.ruleTableRows(r, width, numberWidth, columns, surface, marker, expanded)
	}
	indent := 2 + numberWidth + 2
	available := max(1, width-indent-1)
	payload := r.Payload
	if payload == "" {
		payload = m.tr("rules.empty_payload")
		if strings.EqualFold(r.Type, "Match") {
			payload = m.tr("rules.match_all")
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

func (m *Model) ruleHeight(r controller.Rule, width, numberWidth int) int {
	if m.rules.expanded != "" && m.rules.expanded == ruleIdentity(r) {
		return len(m.ruleRows(r, width, numberWidth))
	}
	if _, table := ruleTableColumns(width, numberWidth); table {
		return 1
	}
	return 2
}

// Keep the payload flexible while aligning rule types and targets across rows.
// Narrow screens retain the two-line reading order instead of tiny columns.
func ruleTableColumns(width, numberWidth int) ([3]int, bool) {
	available := width - (2 + numberWidth + 2) - 1
	proxy := min(24, max(16, available/4))
	columns := [3]int{available - 20 - proxy - 5, 20, proxy}
	return columns, width >= 80 && columns[0] >= 20
}

func (m *Model) ruleTableRows(r controller.Rule, width, numberWidth int, columns [3]int, surface, marker string, expanded bool) layout.Block {
	payload := layout.Clean(r.Payload)
	if payload == "" {
		payload = m.tr("rules.empty_payload")
		if strings.EqualFold(r.Type, "Match") {
			payload = m.tr("rules.match_all")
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
func (m *Model) ruleProxyBlock(r controller.Rule, label, prefix string, width int, expanded bool, surface string) layout.Block {
	color := theme.Accent
	switch strings.ToUpper(r.Proxy) {
	case "DIRECT":
		color = theme.Success
	case "REJECT", "REJECT-DROP":
		color = theme.Error
	}
	badge := ""
	if r.Extra != nil && r.Extra.Disabled {
		badge = m.tr("rules.disabled_suffix")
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
	_, linked := m.ruleProxyGroup(r.Proxy)
	action := ruleProxyActionPrefix + strconv.Itoa(r.Index)
	for i, line := range labels {
		if i > 0 {
			prefix = strings.Repeat(" ", x)
		}
		if cells := ansi.StringWidth(line); linked && cells > 0 {
			block.Targets = append(block.Targets, layout.Region{ID: action, X: x, Y: len(block.Lines), W: cells, H: 1})
			if m.hover == action {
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

func (m *Model) ruleEntryCountLines(r controller.Rule, width int) []string {
	if r.Size < 0 {
		return nil
	}
	return strings.Split(layout.Wrap(m.tr("rules.entries", r.Size), width), "\n")
}
