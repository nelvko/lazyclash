package tui

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/viewport"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type logPosition struct {
	entry uint64
	row   int
}

type logDocumentKey struct {
	first                           uint64
	firstEntry                      *controller.LogEntry
	count, width, level             int
	query                           string
	singleLine                      bool
	caseSensitive, wholeWord, regex bool
}

type logDocument struct {
	key       logDocumentKey
	lines     []string
	positions []logPosition
	matched   int
	content   viewport.Model
}

func logLevel(level string) (string, string) {
	switch strings.ToLower(level) {
	case "error", "fatal", "panic":
		return strings.ToUpper(level), theme.Error
	case "warn", "warning":
		return "WARN", theme.Warning
	case "info":
		return "INFO", theme.Info
	default:
		return strings.ToUpper(level), theme.Muted
	}
}

func (s *logsState) matches(entry controller.LogEntry) bool {
	match, err := s.matcher()
	return err == nil && match(entry)
}

func (s *logsState) matcher() (func(controller.LogEntry) bool, error) {
	match, err := components.SearchMatcher(s.search.Value(), s.caseSensitive, s.wholeWord, s.regex)
	if err != nil {
		return nil, err
	}
	filterLevel := s.level
	return func(entry controller.LogEntry) bool {
		level, _ := logLevel(entry.Level)
		if filterLevel != 0 && level != []string{"", "INFO", "WARN", "ERROR"}[filterLevel] {
			// Fatal events belong to the error filter as well.
			if filterLevel != 3 || level != "FATAL" && level != "PANIC" {
				return false
			}
		}
		return match(entry.Level + " " + entry.Message)
	}, nil
}

func (s *logsState) documentAtWidth(width int) *logDocument {
	width = max(1, width)
	entries, first := s.displayEntries()
	key := logDocumentKey{
		first: first, count: len(entries), width: width, level: s.level, singleLine: s.singleLine,
		query: strings.TrimSpace(s.search.Value()), caseSensitive: s.caseSensitive,
		wholeWord: s.wholeWord, regex: s.regex,
	}
	if len(entries) > 0 {
		key.firstEntry = &entries[0]
	}
	// The sequence and count cover appends even when the ring reuses its storage.
	if doc := s.document; doc != nil && doc.key == key {
		return doc
	}

	doc := &logDocument{key: key}
	match, err := s.matcher()
	if err == nil {
		s.renderDocument(doc, entries, first, width, match)
	}
	doc.content = logViewportContent(doc.lines, width)
	s.document = doc
	return doc
}

func (s *logsState) renderDocument(doc *logDocument, entries []controller.LogEntry, first uint64, width int, match func(controller.LogEntry) bool) {
	for index, entry := range entries {
		if !match(entry) {
			continue
		}
		doc.matched++
		stamp := "--:--:--"
		if !entry.Time.IsZero() {
			stamp = entry.Time.Local().Format("15:04:05")
		}
		level, color := logLevel(entry.Level)
		message := entry.Message
		var rows []string
		prefix := theme.Render(stamp+"  ", theme.Muted, theme.Background, false) + theme.Render(layout.Pad(level, 5)+"  ", color, theme.Background, false)
		if s.singleLine {
			message = strings.ReplaceAll(strings.ReplaceAll(message, "\r", " "), "\n", " ")
			rows = []string{layout.Crop(prefix+theme.Render(message, theme.Foreground, theme.Background, false), width)}
		} else {
			prefixWidth := ansi.StringWidth(prefix)
			if width >= prefixWidth+12 {
				for index, line := range strings.Split(layout.Wrap(theme.Render(message, theme.Foreground, theme.Background, false), width-prefixWidth), "\n") {
					gutter := prefix
					if index > 0 {
						gutter = theme.Render(strings.Repeat(" ", prefixWidth), theme.Muted, theme.Background, false)
					}
					rows = append(rows, gutter+line)
				}
			} else {
				rows = append(rows, layout.Crop(prefix, width))
				rows = append(rows, strings.Split(layout.Wrap(theme.Render(message, theme.Foreground, theme.Background, false), width), "\n")...)
			}
		}
		for row, value := range rows {
			doc.lines = append(doc.lines, value)
			doc.positions = append(doc.positions, logPosition{entry: first + uint64(index), row: row})
		}
	}
}

func logViewportContent(lines []string, width int) viewport.Model {
	v := viewport.New(viewport.WithWidth(max(1, width)))
	// SetContentLines may normalize line endings in its input slice.
	v.SetContentLines(slices.Clone(lines))
	return v
}

func (s *logsState) viewportFor(doc *logDocument, width, height int) viewport.Model {
	// The viewport copies its visible lines before painting them. Share the
	// loaded content and keep offset/size updates local to this view.
	v := doc.content
	v.SetWidth(max(1, width))
	v.SetHeight(max(1, height))
	if s.holding {
		index := sort.Search(len(doc.positions), func(i int) bool {
			return doc.positions[i].entry >= s.anchor.entry
		})
		if index < len(doc.positions) {
			// Reflow or switching to one line may shorten the anchored entry. Keep the
			// same entry and clamp its row instead of skipping to the next one.
			for index+1 < len(doc.positions) && doc.positions[index+1].entry == s.anchor.entry && doc.positions[index+1].row <= s.anchor.row {
				index++
			}
			v.SetYOffset(index)
			return v
		}
	}
	v.SetYOffset(v.TotalLineCount())
	return v
}

func (m *Model) logLevelControl(width int) layout.Block {
	const id = "logs.level"
	o := m.searchControlOptions(id)
	o.Disabled = m.busy || m.quitting
	value, hit := m.logLevelDropdown().render(id, o, m.menu.dropdownOpen(id), width)
	b := layout.Block{Lines: []string{value}}
	if !o.Disabled {
		b.Targets = []layout.Region{hit}
	}
	return b
}

func (m *Model) logSearchButtons() layout.Block {
	return components.MatchingButtons(m.searchControls(), "logs", m.logs.caseSensitive, m.logs.wholeWord, m.logs.regex)
}

func (s *logsState) filterActive() bool {
	return strings.TrimSpace(s.search.Value()) != "" || s.level != 0
}

func (m *Model) logCount() string {
	entries, _ := m.logs.displayEntries()
	if len(entries) == 0 || !m.logs.filterActive() {
		return strconv.Itoa(len(entries))
	}
	matched := 0
	if match, err := m.logs.matcher(); err == nil {
		for _, entry := range entries {
			if match(entry) {
				matched++
			}
		}
	}
	return m.tr("logs.filtered_count", matched, len(entries))
}

func (m *Model) logSearchToolbar(width int) components.SearchToolbar {
	return components.SearchToolbar{Scope: m.logLevelControl(width),
		CountWidth: components.SearchCountWidth(retainedLogLimit), MatchingWidth: components.SearchControlWidth(m.logSearchButtons())}
}

func (m *Model) logSearchWidth(width int) int {
	fieldWidth, _ := m.logSearchToolbar(width).SearchGeometry(width)
	return components.InputFieldTextWidth(fieldWidth, components.SearchControlWidth(m.logSearchButtons()), true)
}

func (m *Model) logFilterRows(width int) int {
	return m.logSearchToolbar(width).Rows(width)
}

func (m *Model) logFilterBar(width int) layout.Block {
	bar := m.logSearchToolbar(width)
	fieldWidth, _ := bar.SearchGeometry(width)
	_, err := m.logs.matcher()
	search := m.searchToolbar("logs.search", m.tr("logs.placeholder"), m.logs.search,
		m.logSearchButtons(), fieldWidth, err != nil)
	return bar.Render(search, width, m.logCount())
}

func (m *Model) logsToolbar(width, rows int) layout.Block {
	width = max(1, width)
	b := m.logFilterBar(width)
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

func (m *Model) logsPrefix(width int) layout.Block {
	var b layout.Block
	if m.dashboardOptions().BodyTopRows == 0 {
		b = m.logsToolbar(width, m.filterToolbarRows(width))
	}
	entries, _ := m.logs.displayEntries()
	if len(entries) == 0 || m.coreListIdle() {
		return b
	}
	if detail := m.logsFailure(); detail != "" {
		value := m.tr("logs.unavailable", detail)
		lines := strings.Split(layout.Wrap(theme.Render(value, theme.Error, theme.Background, false), max(1, width)), "\n")
		b.Lines = append(b.Lines, lines[:min(2, len(lines))]...)
	}
	return b
}

func (m *Model) logsFailure() string {
	// The ownership check can fail before a log socket exists.
	if m.snapshot.ServiceError != "" {
		return m.locale.Diagnostic(m.snapshot.ServiceError, m.snapshot.ServiceDiagnostic)
	}
	if m.logs.err != nil {
		return m.localizeError(m.logs.err)
	}
	s := &m.runtime.snapshot
	if (s.State == "unavailable" || s.State == "unsupported") && s.Error != "" {
		return m.locale.Diagnostic(s.Error, s.Diagnostic)
	}
	return ""
}

func (m *Model) logsCapacity(width int) int {
	status, _ := m.logsStatus()
	return logViewportRows(dashboardGeometry(m.dashboardOptions()).height-len(m.logsPrefix(width).Lines), status != "" || m.logs.canJumpToLatest())
}

func logViewportRows(available int, hasFooter bool) int {
	if hasFooter {
		available--
	}
	return max(1, available)
}

func (m *Model) logsStatus() (string, string) {
	entries, _ := m.logs.displayEntries()
	if len(entries) == 0 {
		// Initial reads, failures and handshakes occupy the empty viewport.
		// A recent recovery can still need a separate notice.
		if !m.logs.recoveryUntil.IsZero() && m.logs.live {
			return m.tr("logs.recovered"), theme.Info
		}
		return "", ""
	}
	if m.coreListIdle() {
		return m.tr("logs.ended"), theme.Muted
	}
	if state, status := m.corePageState(); state != "" {
		return status + " · " + m.tr("logs.ended"), theme.Muted
	}
	if m.logs.reconnecting {
		return m.tr("logs.reconnecting"), theme.Warning
	}
	if !m.logs.recoveryUntil.IsZero() {
		return m.tr("logs.recovered"), theme.Info
	}
	if m.logs.paused {
		return m.tr("logs.display_paused"), theme.Warning
	}
	if !m.logs.live {
		return m.tr("logs.opening"), theme.Muted
	}
	if m.logs.holding {
		return m.tr("logs.browsing"), theme.Info
	}
	return m.tr("logs.capturing"), theme.Info
}

func (m *Model) logsBody(width int) (string, []layout.Region) {
	width = max(1, width)
	doc := m.logs.documentAtWidth(width)
	b := m.logsPrefix(width)
	height := dashboardGeometry(m.dashboardOptions()).height
	status, color := m.logsStatus()
	// Keep the input and external controls together before spending a row
	// on the footer. A tiny terminal still needs one row for log content.
	hasFooter := status != "" || m.logs.canJumpToLatest()
	prefixLimit := logViewportRows(height, hasFooter) - 1
	if m.dashboardOptions().BodyTopRows == 0 {
		controlsRows := m.logFilterRows(width)
		prefixLimit = max(prefixLimit, min(controlsRows, max(0, height-1)))
	}
	if len(b.Lines) > prefixLimit {
		b.Lines = b.Lines[:prefixLimit]
		visible := b.Targets[:0]
		for _, target := range b.Targets {
			if clipped, ok := layout.Clip(target, 0, 0, width, len(b.Lines)); ok {
				visible = append(visible, clipped)
			}
		}
		b.Targets = visible
	}
	capacity := logViewportRows(height-len(b.Lines), hasFooter)
	var v viewport.Model
	if len(doc.lines) == 0 {
		empty := m.emptyState(width, capacity, m.logsEmptyState())
		for _, target := range empty.Targets {
			target.Y += len(b.Lines)
			b.Targets = append(b.Targets, target)
		}
		v = logViewportContent(empty.Lines, width)
		v.SetHeight(capacity)
		v.SetYOffset(v.TotalLineCount())
	} else {
		v = m.logs.viewportFor(doc, width, capacity)
	}
	b.Targets = append(b.Targets, layout.Region{ID: "logs.list", Y: len(b.Lines), W: width, H: capacity})
	b.Lines = append(b.Lines, strings.Split(v.View(), "\n")...)
	if hasFooter && len(b.Lines) < height {
		b.Append(m.logsFooter(width, status, color))
	}
	return strings.Join(b.Lines, "\n"), b.Targets
}

func (m *Model) logsFooter(width int, status, color string) layout.Block {
	if !m.logs.canJumpToLatest() {
		return layout.Block{Lines: []string{theme.Render(layout.Pad(status, width), color, theme.Background, false)}}
	}
	label := m.tr("logs.latest")
	if width < 60 {
		label = "↓"
	}
	if m.logs.unread > 0 {
		label += fmt.Sprintf(" +%d", m.logs.unread)
	}
	o := dashboardButtonOptions("logs.latest", m.navigationOptions(), false, theme.Background)
	o.Disabled = m.busy
	button := layout.Crop(components.Button(label, o), width)
	buttonWidth := ansi.StringWidth(button)
	x := width - buttonWidth
	line := theme.Render(layout.Pad(status, max(0, x-1)), color, theme.Background, false)
	if x > 0 {
		line += theme.Render(" ", theme.Foreground, theme.Background, false)
	}
	b := layout.Block{Lines: []string{line + button}}
	if !o.Disabled {
		hit := layout.Region{ID: "logs.latest", X: x, W: buttonWidth, H: 1}
		if width < 60 {
			hit = hit.WithTooltip("tooltip.latestLogs")
		}
		b.Targets = []layout.Region{hit}
	}
	return b
}

func (m *Model) logsEmptyState() components.EmptyStateOptions {
	entries, _ := m.logs.displayEntries()
	idle := m.coreListIdle()
	if len(entries) == 0 && !idle {
		if core, ok := m.coreEmptyState(); ok {
			if core.ActionID != "snapshot.retry" {
				// The page header owns the installed core's recovery controls;
				// the initial snapshot failure has a separate recovery action.
				core.ActionID, core.ActionLabel = "", ""
			}
			return core
		}
	}
	if _, err := m.logs.matcher(); err != nil {
		return components.EmptyStateOptions{Title: m.tr("logs.invalid_regex"), Error: true,
			ActionID: "logs.reset-filters", ActionLabel: m.tr("empty.clear_filters")}
	}
	if len(entries) > 0 && m.logs.filterActive() {
		return components.EmptyStateOptions{Title: m.tr("logs.no_matches"), ActionID: "logs.reset-filters", ActionLabel: m.tr("empty.clear_filters")}
	}
	if idle {
		return components.EmptyStateOptions{Title: m.tr("logs.core_idle")}
	}
	detail := m.logsFailure()
	if m.logs.reconnecting {
		return components.EmptyStateOptions{Title: m.tr("logs.reconnecting"), Detail: detail, Error: detail != ""}
	}
	if detail != "" {
		return components.EmptyStateOptions{Title: m.tr("empty.read_failed"), Detail: detail, Error: true}
	}
	if m.logs.paused {
		return components.EmptyStateOptions{Title: m.tr("logs.display_paused")}
	}
	if !m.logs.live {
		return components.EmptyStateOptions{Title: m.tr("logs.opening")}
	}
	return components.EmptyStateOptions{Title: m.tr("logs.waiting")}
}
