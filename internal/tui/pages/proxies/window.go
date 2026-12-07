package proxies

import (
	"fmt"
	"slices"
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/layout"
)

type BodyPart struct {
	Y       int
	Block   layout.Block
	Group   int
	Members []int
	Header  layout.Block // Original inline heading for this grid, including its controls.
}

type BodyLayout struct {
	Width, Total int
	MemberGutter int
	Grid         Grid
	Parts        []BodyPart
}

func (l *BodyLayout) appendBlock(block layout.Block) {
	if len(block.Lines) == 0 {
		return
	}
	l.Parts = append(l.Parts, BodyPart{Y: l.Total, Block: block})
	l.Total += len(block.Lines)
}

func (l *BodyLayout) appendGrid(group int, members []int, header layout.Block) {
	l.Parts = append(l.Parts, BodyPart{Y: l.Total, Group: group, Members: members, Header: header})
	rows := (len(members) + l.Grid.Columns - 1) / l.Grid.Columns
	l.Total += rows*l.Grid.stride() - l.Grid.RowGap
}

// Pin the inline heading at the top of the list until the end of its grid
// pushes it offscreen. Return only the rows and controls that still fit.
func (l BodyLayout) PinnedHeader(start, height int) layout.Block {
	for i, part := range l.Parts {
		header := part.Header
		h := len(header.Lines)
		if h == 0 || height <= h {
			continue
		}
		if start <= part.Y-l.MemberGutter-h {
			break
		}
		end := l.Total
		if i+1 < len(l.Parts) {
			end = l.Parts[i+1].Y
		}
		if start >= end {
			continue
		}
		first := max(0, h-(end-start))
		pinned := layout.Block{Lines: header.Lines[first:]}
		for _, hit := range header.Targets {
			hit.Y -= first
			if hit, ok := layout.Clip(hit, 0, 0, l.Width, h-first); ok {
				pinned.Targets = append(pinned.Targets, hit)
			}
		}
		return pinned
	}
	return layout.Block{}
}

func (l BodyLayout) visibleRows(part BodyPart, start, end, inset int) (int, int) {
	y := part.Y + inset
	if start >= end || end <= y {
		return 0, 0
	}
	stride := l.Grid.stride()
	height := CardHeight(l.Grid.CardPadding) - 2*inset
	rows := (len(part.Members) + l.Grid.Columns - 1) / l.Grid.Columns
	first := max(0, (start-y)/stride)
	if y+first*stride+height <= start {
		first++
	}
	last := min(rows, (end-1-y)/stride+1)
	return first, last
}

func (m *Frame) PaintBody(body BodyLayout, start, end int) layout.Block {
	out := layout.Block{Lines: make([]string, end-start)}
	for _, part := range body.Parts {
		if len(part.Members) == 0 {
			out.CopyVisible(part.Block, part.Y, start)
			continue
		}
		first, last := body.visibleRows(part, start, end, 0)
		if first < last {
			block := m.groupRows(part.Group, body.Width, body.Grid, part.Members, first, last)
			out.CopyVisible(block, part.Y+first*body.Grid.stride(), start)
		}
	}
	return out
}

// A node grid row has fixed geometry even when only some cards in it are
// painted. Logical keyboard targets retain offsets into the whole body.
func (m *Frame) Targets(width int, listOnly bool) []layout.Region {
	body := m.LayoutBody(width)
	var targets []layout.Region
	for _, part := range body.Parts {
		if len(part.Members) == 0 {
			for _, target := range part.Block.Targets {
				if !listOnly || strings.HasPrefix(target.ID, "group.") {
					target.Y += part.Y
					targets = append(targets, target)
				}
			}
			continue
		}
		grid := body.Grid
		for i, member := range part.Members {
			x := grid.Indent + (i%grid.Columns)*(grid.CardWidth+ColumnGap)
			y := part.Y + (i/grid.Columns)*grid.stride()
			if listOnly {
				targets = append(targets, layout.Region{
					ID: fmt.Sprintf("node.%d.%d", part.Group, member), X: x, Y: y,
					W: grid.CardWidth, H: CardHeight(grid.CardPadding),
				})
				continue
			}
			for _, target := range m.nodeKeyboardTargets(part.Group, member, grid) {
				target.X += x
				target.Y += y
				targets = append(targets, target)
			}
		}
	}
	return targets
}

func (m *Frame) BodyRangeLabel(layout BodyLayout, start, end int) string {
	first, last, total, groups := 0, 0, 0, 0
	for _, part := range layout.Parts {
		if len(part.Members) == 0 {
			continue
		}
		groups++
		from, to := layout.visibleRows(part, start, end, layout.Grid.CardPadding)
		if from < to {
			if first == 0 {
				first = total + from*layout.Grid.Columns + 1
			}
			last = total + min(len(part.Members), to*layout.Grid.Columns)
		}
		total += len(part.Members)
	}
	return proxyMemberRange(m.Locale, first, last, total, groups, layout.Width)
}

// The group arrow is a mouse shortcut. Keyboard users browse from the card with o.
func (m *Frame) nodeKeyboardTargets(gi, ni int, grid Grid) []layout.Region {
	body := m.layoutNode(gi, ni, grid.CardWidth, grid.CardPadding)
	targets := []layout.Region{body.card}
	if body.delayEnabled {
		targets = append(targets, body.delay)
	}
	return targets
}

func (m *Frame) ListFocusValid() bool {
	if !m.Ready() || m.Direct() {
		return false
	}
	gi, group, node, ok := m.AtFocus()
	if !ok || !slices.Contains(m.VisibleGroups(), gi) {
		return false
	}
	if strings.HasPrefix(m.Focus, "group.") {
		return m.Focus == fmt.Sprintf("group.%d", gi)
	}
	query := m.Query()
	return node != "" && m.ExpandedGroup(group.Name) && (m.matchesGroup(query, group) || m.SearchMatchesNode(query, group.Name, node))
}

type Window struct {
	layout.Block
	Pinned       layout.Block
	Start, Total int
	RangeLabel   string
}

func (m *Frame) Window() Window {
	body := m.LayoutBody(m.BodyWidth)
	height, _ := m.viewport()
	start := min(m.Scroll, max(0, body.Total-height))
	end := min(body.Total, start+height)
	pinned := body.PinnedHeader(start, height)
	bodyStart := start + len(pinned.Lines)
	return Window{Block: m.PaintBody(body, bodyStart, end), Pinned: pinned, Start: bodyStart,
		Total: body.Total, RangeLabel: m.BodyRangeLabel(body, bodyStart, end)}
}
