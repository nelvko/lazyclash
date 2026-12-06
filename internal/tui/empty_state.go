package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Empty states share placement, text wrapping and action geometry, while each
// page remains responsible for choosing the state from its own data source.
// Bubbles has no empty-state component; existing inputs and viewports retain
// ownership of editing and scrolling around this small view.
type emptyStateOptions struct {
	Title, Detail, ActionID, ActionLabel, Surface string
	ActionKind                                    buttonKind
	Error, Disabled, InlineAction                 bool
}

func (m *Model) emptyState(width, height int, o emptyStateOptions) dashboardBlock {
	o.Disabled = o.Disabled || m.quitting
	var dashboard dashboardOptions
	if o.ActionID != "" {
		dashboard = m.navigationOptions()
	}
	return dashboard.emptyState(width, height, o)
}

func (dashboard dashboardOptions) emptyState(width, height int, o emptyStateOptions) dashboardBlock {
	if width <= 0 || height <= 0 {
		return dashboardBlock{}
	}
	if o.Surface == "" {
		o.Surface = bg
	}
	textWidth := min(60, width)
	color := text
	if o.Error {
		color = errorColor
	}
	var b dashboardBlock
	for _, line := range strings.Split(wrapText(clean(strings.ReplaceAll(o.Title, "\n", " ")), textWidth), "\n") {
		b.lines = append(b.lines, themed(line, color, o.Surface, false))
	}
	hasAction := o.ActionID != "" && o.ActionLabel != ""
	actionRows := 0
	var action hitRegion
	var button string
	if hasAction {
		options := dashboardButtonOptions(o.ActionID, dashboard, false, o.Surface)
		options.Kind = o.ActionKind
		options.Dim, options.Disabled = false, o.Disabled || dashboard.Busy
		label := clean(o.ActionLabel)
		if width >= 5 {
			label = cellCrop(label, width-4)
		}
		button = cellCrop(renderButton(label, options), width)
		action = hitRegion{W: ansi.StringWidth(button), H: 1}
		if !options.Disabled {
			action.ID = o.ActionID
		}
		if o.InlineAction && len(b.lines) == 1 && ansi.StringWidth(b.lines[0])+1+action.W <= width {
			action.X = ansi.StringWidth(b.lines[0]) + 1
			b.lines[0] += " " + button
		} else {
			actionRows = 1
		}
	}
	// Keep the title and recovery action visible even in a short viewport.
	b.lines = b.lines[:min(len(b.lines), max(0, height-actionRows))]
	if o.Detail != "" {
		detail := strings.Split(wrapText(clean(strings.ReplaceAll(o.Detail, "\n", " ")), textWidth), "\n")
		space := height - len(b.lines) - actionRows
		if space > 0 {
			for _, line := range detail[:min(len(detail), min(3, space))] {
				b.lines = append(b.lines, themed(line, muted, o.Surface, false))
			}
		}
	}
	if actionRows > 0 {
		if len(b.lines)+2 <= height {
			b.blank()
		}
		action.Y = len(b.lines)
		b.lines = append(b.lines, button)
	}
	if action.ID != "" {
		b.targets = append(b.targets, action)
	}
	b = centerContentBlock(b, width, height)
	for i, line := range b.lines {
		b.lines[i] = themed(line, text, o.Surface, false)
	}
	return b
}

// Place each text row and its hit regions together, including wide characters.
func centerContentBlock(block dashboardBlock, width, height int) dashboardBlock {
	if width <= 0 || height <= 0 {
		return dashboardBlock{}
	}
	top := max(0, (height-len(block.lines))/2)
	rows := make([]string, max(height, len(block.lines)))
	shifts := make([]int, len(block.lines))
	for i := range rows {
		rows[i] = strings.Repeat(" ", width)
	}
	for i, line := range block.lines {
		line = cellCrop(line, width)
		left := max(0, (width-ansi.StringWidth(line))/2)
		shifts[i] = left
		rows[top+i] = strings.Repeat(" ", left) + cellPad(line, width-left)
	}
	var targets []hitRegion
	for _, target := range block.targets {
		if target.Y < 0 || target.Y >= len(shifts) {
			continue
		}
		target.X += shifts[target.Y]
		target.Y += top
		if clipped, ok := clipRegion(target, 0, 0, width, len(rows)); ok {
			targets = append(targets, clipped)
		}
	}
	return dashboardBlock{lines: rows, targets: targets}
}

func (m *Model) initialSnapshotState() emptyStateOptions {
	if m.busy && (m.job == "refresh" || m.snapshotReadError == nil) {
		return emptyStateOptions{Title: m.tr("empty.loading")}
	}
	detail := m.failure
	if m.snapshotReadError != nil {
		detail = m.localizeError(m.snapshotReadError)
	}
	return emptyStateOptions{Title: m.tr("empty.read_failed"), Detail: detail, Error: true,
		ActionID: "snapshot.retry", ActionLabel: m.tr("empty.retry"), Disabled: m.quitting}
}

func (m *Model) coreEmptyState() (emptyStateOptions, bool) {
	if !m.snapshotReady {
		return m.initialSnapshotState(), true
	}
	state, label := m.corePageState()
	if state == "" {
		return emptyStateOptions{}, false
	}
	o := emptyStateOptions{Title: label}
	switch state {
	case "uninstalled", "stopped":
		o.ActionID, o.ActionLabel = m.corePageAction()
	case "unavailable":
		o.Title, o.Error = m.tr("empty.read_failed"), true
		o.Detail = label
		if m.snapshot.ServiceError != "" {
			o.Detail = m.locale.Diagnostic(m.snapshot.ServiceError, m.snapshot.ServiceDiagnostic)
		}
	}
	return o, true
}
