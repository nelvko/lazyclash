package logs

import (
	"slices"
	"sort"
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

func (s *Model) matcher() (func(controller.LogEntry) bool, error) {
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

func (s *Model) documentAtWidth(width int) *logDocument {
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

func (s *Model) renderDocument(doc *logDocument, entries []controller.LogEntry, first uint64, width int, match func(controller.LogEntry) bool) {
	for index, entry := range entries {
		if !match(entry) {
			continue
		}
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

func (s *Model) viewportFor(doc *logDocument, width, height int) viewport.Model {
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

func (s *Model) filterActive() bool {
	return strings.TrimSpace(s.search.Value()) != "" || s.level != 0
}
