package connections

import (
	"strings"

	"charm.land/bubbles/v2/table"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/termtext"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const TableMinWidth = 85

type ListView struct {
	Source
	Locale i18n.Localizer
	components.ControlState
	Selected                 string
	Detail                   *controller.Connection
	DetailCurrent            bool
	Order                    Sort
	Reversed, CanSort, Light bool
}

func (v ListView) RowSelected(c controller.Connection) bool {
	if d := v.Detail; d != nil {
		return v.DetailCurrent && d.ID == c.ID && d.Start.Equal(c.Start)
	}
	return RowKey(c, v.Closed) == v.Selected
}

func connectionNumberCell(value string, width int) string {
	value = layout.Crop(value, width)
	return strings.Repeat(" ", max(0, width-ansi.StringWidth(value))) + value
}

// Bubbles table handles cell sizing, ANSI-aware truncation and selection. The
// dashboard retains the only scrolling viewport and maps rows to opaque IDs.
func (v ListView) Table(list []controller.Connection, width int) layout.Block {
	cols, chainColumn, numericColumn := columns(width, v.Locale)
	var rows []table.Row
	for _, c := range list {
		marker := " "
		if v.RowSelected(c) {
			marker = "▌"
		}
		if v.Focus == "connection."+RowKey(c, v.Closed) {
			marker = "›"
		}
		row := table.Row{marker, Destination(c), strings.ToUpper(layout.Clean(c.Metadata.Network))}
		if width >= 125 {
			row = append(row, Text(c.Metadata.Process))
		}
		row = append(row, chainCell(c, cols[chainColumn].Width))
		if width >= 125 {
			row = append(row, Rule(c))
		}
		rate := v.Source.Rate(c)
		row = append(row, termtext.Rate(rate.Download), termtext.Rate(rate.Upload))
		if width >= 155 {
			row = append(row, termtext.Bytes(c.Download), termtext.Bytes(c.Upload))
		}
		row = append(row, Duration(c, v.Source.Time(c)))
		for index := numericColumn; index < len(row); index++ {
			row[index] = connectionNumberCell(row[index], cols[index].Width)
		}
		rows = append(rows, row)
	}
	headers, hits := v.headers(cols, numericColumn)
	t := table.New(table.WithColumns(headers), table.WithRows(rows), table.WithWidth(width), table.WithHeight(max(2, len(rows)+1)), table.WithStyles(table.Styles{
		Header: lipgloss.NewStyle().PaddingRight(1), Cell: lipgloss.NewStyle().PaddingRight(1), Selected: lipgloss.NewStyle(),
	}))
	lines := strings.Split(t.View(), "\n")[:len(rows)+1]
	lines[0] = theme.Render(lines[0], theme.Muted, theme.Panel, false)
	for i, c := range list {
		surface := theme.Background
		if v.RowSelected(c) {
			surface = theme.SelectionBackground
		}
		if v.Hover == "connection."+RowKey(c, v.Closed) {
			surface = theme.HoverBackground
		}
		lines[i+1] = v.rowLine(lines[i+1], surface, width, v.Focus == "connection."+RowKey(c, v.Closed))
	}
	return layout.Block{Lines: lines, Targets: hits}
}

func (v ListView) compactRow(c controller.Connection, width int) []string {
	id, surface, marker := "connection."+RowKey(c, v.Closed), theme.Background, "  "
	if v.RowSelected(c) {
		surface, marker = theme.Panel, "▌ "
	}
	if v.Hover == id {
		surface = theme.HoverBackground
	}
	if v.Focus == id {
		marker = "› "
	}
	rate := v.Source.Rate(c)
	first := marker + Destination(c) + " · " + strings.ToUpper(layout.Clean(c.Metadata.Network))
	second := "  ↓ " + termtext.Rate(rate.Download) + " ↑ " + termtext.Rate(rate.Upload) + " · " + Text(c.Metadata.Process) + " · " + Chain(c) + " · " + Rule(c) + " · " + Duration(c, v.Source.Time(c))
	return []string{v.rowLine(first, surface, width, v.Focus == id), theme.Render(layout.Pad(second, width), theme.Muted, surface, false)}
}

func (v ListView) rowLine(line, surface string, width int, focused bool) string {
	line = layout.Pad(line, width)
	if !focused {
		return theme.Render(line, theme.Foreground, surface, false)
	}
	if !v.Light {
		return theme.Render(line, theme.Focus, surface, false)
	}
	// Both layouts reserve the first cell for the focus marker.
	return theme.Render(ansi.Cut(line, 0, 1), theme.Focus, surface, false) + theme.Render(ansi.Cut(line, 1, width), theme.Foreground, surface, false)
}

// FillViewport keeps complete logical hit regions for keyboard navigation and
// paints only the connection rows that intersect the dashboard viewport.
func (v ListView) FillViewport(block *layout.Block, list []controller.Connection, width, height, scroll int) {
	// Keep logical rows and hit regions for the dashboard's shared navigation,
	// but let Bubbles size and render only the visible part of a busy list.
	rowHeight := 1
	if width < TableMinWidth {
		rowHeight = 2
	}
	prefix := len(block.Lines)
	height = max(1, height)
	start := max(0, min(scroll, max(0, prefix+len(list)*rowHeight-height)))
	first := min(len(list), max(0, (start-prefix)/rowHeight))
	end := min(len(list), max(first, (start+height-prefix+rowHeight-1)/rowHeight))
	var tableRows []string
	if width >= TableMinWidth && end > first {
		tableRows = v.Table(list[first:end], width).Lines[1:]
	}
	for i, c := range list {
		row := len(block.Lines)
		if i < first || i >= end {
			block.Lines = append(block.Lines, make([]string, rowHeight)...)
		} else if width >= TableMinWidth {
			block.Lines = append(block.Lines, tableRows[i-first])
		} else {
			block.Lines = append(block.Lines, v.compactRow(c, width)...)
		}
		block.Targets = append(block.Targets, layout.Region{ID: "connection." + RowKey(c, v.Closed), Y: row, W: width, H: len(block.Lines) - row})
	}
}
