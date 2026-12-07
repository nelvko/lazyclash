package logs

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/nelvko/lazyclash/internal/i18n"

	"charm.land/bubbles/v2/viewport"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type Controls struct {
	components.ControlState
	Locale          i18n.Localizer
	LevelOpen, Busy bool
}

type ViewOptions struct {
	Controls
	Width, Height                  int
	ToolbarPinned                  bool
	CoreIdle                       bool
	CoreState, CoreLabel           string
	CoreEmpty                      components.EmptyStateOptions
	ServiceFailure, RuntimeFailure string
	StreamAvailable                bool
}

func (m *Model) levelControl(width int, controls Controls) layout.Block {
	o := controls.Button(LevelID)
	o.Disabled = controls.Disabled
	value, hit := m.LevelDropdown(controls.Locale).Render(LevelID, o, controls.LevelOpen, width)
	b := layout.Block{Lines: []string{value}}
	if !o.Disabled {
		b.Targets = []layout.Region{hit}
	}
	return b
}

func (m *Model) MatchingButtons(controls Controls) layout.Block {
	return components.MatchingButtons(controls.ControlState, "logs", m.caseSensitive, m.wholeWord, m.regex)
}

func (m *Model) Count(locale i18n.Localizer) string {
	entries, _ := m.displayEntries()
	if len(entries) == 0 || !m.filterActive() {
		return strconv.Itoa(len(entries))
	}
	matched := 0
	if match, err := m.matcher(); err == nil {
		for _, entry := range entries {
			if match(entry) {
				matched++
			}
		}
	}
	return locale.T("logs.filtered_count", matched, len(entries))
}

func (m *Model) searchToolbar(width int, controls Controls) components.SearchToolbar {
	return components.SearchToolbar{Scope: m.levelControl(width, controls),
		CountWidth: components.SearchCountWidth(RetainedLimit), MatchingWidth: components.SearchControlWidth(m.MatchingButtons(controls))}
}

func (m *Model) ResizeInput(width int, controls Controls) {
	bar := m.searchToolbar(width, controls)
	fieldWidth, _ := bar.SearchGeometry(width)
	components.ResizeInput(&m.search, components.InputFieldTextWidth(fieldWidth, bar.MatchingWidth, true))
}

func (m *Model) ToolbarRows(width int, controls Controls) int {
	return m.searchToolbar(width, controls).Rows(width)
}

func (m *Model) Toolbar(width, rows int, controls Controls) layout.Block {
	width = max(1, width)
	bar := m.searchToolbar(width, controls)
	fieldWidth, _ := bar.SearchGeometry(width)
	_, err := m.matcher()
	input := m.search
	input.Placeholder = controls.Locale.T("logs.placeholder")
	const searchID, clearID = "logs.search", "logs.reset-search"
	search := components.InputField(input, components.InputFieldOptions{
		ID: searchID, ClearID: clearID, Surface: theme.Background, Width: min(components.MaxInputWidth, max(1, fieldWidth)),
		Focused: controls.Focus == searchID, Hovered: controls.Hover == searchID, Invalid: err != nil,
		Disabled: controls.Disabled, ClearFocused: controls.Focus == clearID, ClearHovered: controls.Hover == clearID,
		Trailing: m.MatchingButtons(controls),
	})
	b := bar.Render(search, width, m.Count(controls.Locale))
	b.Lines = b.Lines[:min(rows, len(b.Lines))]
	visible := b.Targets[:0]
	for _, target := range b.Targets {
		if clipped, ok := layout.Clip(target, 0, 0, width, len(b.Lines)); ok && !controls.Busy {
			visible = append(visible, clipped)
		}
	}
	b.Targets = visible
	return b
}

func (m *Model) prefix(v ViewOptions) layout.Block {
	var b layout.Block
	if !v.ToolbarPinned {
		b = m.Toolbar(v.Width, m.ToolbarRows(v.Width, v.Controls), v.Controls)
	}
	entries, _ := m.displayEntries()
	if len(entries) == 0 || v.CoreIdle {
		return b
	}
	if detail := m.failure(v); detail != "" {
		value := v.Locale.T("logs.unavailable", detail)
		lines := strings.Split(layout.Wrap(theme.Render(value, theme.Error, theme.Background, false), max(1, v.Width)), "\n")
		b.Lines = append(b.Lines, lines[:min(2, len(lines))]...)
	}
	return b
}

func (m *Model) failure(v ViewOptions) string {
	if v.ServiceFailure != "" {
		return v.ServiceFailure
	}
	if m.err != nil {
		return layout.Clean(v.Locale.Error(m.err))
	}
	return v.RuntimeFailure
}

func (m *Model) capacity(v ViewOptions) int {
	status, _ := m.Status(v)
	return logViewportRows(v.Height-len(m.prefix(v).Lines), status != "" || m.canJumpToLatest())
}

func logViewportRows(available int, hasFooter bool) int {
	if hasFooter {
		available--
	}
	return max(1, available)
}

func (m *Model) Status(v ViewOptions) (string, string) {
	entries, _ := m.displayEntries()
	if len(entries) == 0 {
		// Initial reads, failures and handshakes occupy the empty viewport.
		// A recent recovery can still need a separate notice.
		if !m.recoveryUntil.IsZero() && m.live {
			return v.Locale.T("logs.recovered"), theme.Info
		}
		return "", ""
	}
	if v.CoreIdle {
		return v.Locale.T("logs.ended"), theme.Muted
	}
	if v.CoreState != "" {
		return v.CoreLabel + " · " + v.Locale.T("logs.ended"), theme.Muted
	}
	if m.reconnecting {
		return v.Locale.T("logs.reconnecting"), theme.Warning
	}
	if !m.recoveryUntil.IsZero() {
		return v.Locale.T("logs.recovered"), theme.Info
	}
	if m.paused {
		return v.Locale.T("logs.display_paused"), theme.Warning
	}
	if !m.live {
		return v.Locale.T("logs.opening"), theme.Muted
	}
	if m.holding {
		return v.Locale.T("logs.browsing"), theme.Info
	}
	return v.Locale.T("logs.capturing"), theme.Info
}

func (m *Model) View(v ViewOptions) layout.Block {
	width := max(1, v.Width)
	doc := m.documentAtWidth(width)
	b := m.prefix(v)
	height := v.Height
	status, color := m.Status(v)
	// Keep the input and external controls together before spending a row
	// on the footer. A tiny terminal still needs one row for log content.
	hasFooter := status != "" || m.canJumpToLatest()
	prefixLimit := logViewportRows(height, hasFooter) - 1
	if !v.ToolbarPinned {
		controlsRows := m.ToolbarRows(width, v.Controls)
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
	var view viewport.Model
	if len(doc.lines) == 0 {
		options := m.EmptyState(v)
		button := v.Button(options.ActionID)
		button.Disabled = v.Disabled
		empty := components.EmptyState(width, capacity, options, button)
		for _, target := range empty.Targets {
			target.Y += len(b.Lines)
			b.Targets = append(b.Targets, target)
		}
		view = logViewportContent(empty.Lines, width)
		view.SetHeight(capacity)
		view.SetYOffset(view.TotalLineCount())
	} else {
		view = m.viewportFor(doc, width, capacity)
	}
	b.Targets = append(b.Targets, layout.Region{ID: "logs.list", Y: len(b.Lines), W: width, H: capacity})
	b.Lines = append(b.Lines, strings.Split(view.View(), "\n")...)
	if hasFooter && len(b.Lines) < height {
		b.Append(m.footer(v, width, status, color))
	}
	return b
}

func (m *Model) footer(v ViewOptions, width int, status, color string) layout.Block {
	if !m.canJumpToLatest() {
		return layout.Block{Lines: []string{theme.Render(layout.Pad(status, width), color, theme.Background, false)}}
	}
	label := v.Locale.T("logs.latest")
	if width < 60 {
		label = "↓"
	}
	if m.unread > 0 {
		label += fmt.Sprintf(" +%d", m.unread)
	}
	o := v.Button("logs.latest")
	o.Kind, o.Disabled = components.ButtonSecondary, v.Busy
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

func (m *Model) EmptyState(v ViewOptions) components.EmptyStateOptions {
	entries, _ := m.displayEntries()
	idle := v.CoreIdle
	if len(entries) == 0 && !idle {
		if core := v.CoreEmpty; core.Title != "" {
			if core.ActionID != "snapshot.retry" {
				// The page header owns the installed core's recovery controls;
				// the initial snapshot failure has a separate recovery action.
				core.ActionID, core.ActionLabel = "", ""
			}
			return core
		}
	}
	if _, err := m.matcher(); err != nil {
		return components.EmptyStateOptions{Title: v.Locale.T("logs.invalid_regex"), Error: true,
			ActionID: "logs.reset-filters", ActionLabel: v.Locale.T("empty.clear_filters")}
	}
	if len(entries) > 0 && m.filterActive() {
		return components.EmptyStateOptions{Title: v.Locale.T("logs.no_matches"), ActionID: "logs.reset-filters", ActionLabel: v.Locale.T("empty.clear_filters")}
	}
	if idle {
		return components.EmptyStateOptions{Title: v.Locale.T("logs.core_idle")}
	}
	detail := m.failure(v)
	if m.reconnecting {
		return components.EmptyStateOptions{Title: v.Locale.T("logs.reconnecting"), Detail: detail, Error: detail != ""}
	}
	if detail != "" {
		return components.EmptyStateOptions{Title: v.Locale.T("empty.read_failed"), Detail: detail, Error: true}
	}
	if m.paused {
		return components.EmptyStateOptions{Title: v.Locale.T("logs.display_paused")}
	}
	if !m.live {
		return components.EmptyStateOptions{Title: v.Locale.T("logs.opening")}
	}
	return components.EmptyStateOptions{Title: v.Locale.T("logs.waiting")}
}
