package tui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/layout"
)

type proxyBodyPart struct {
	y       int
	block   layout.Block
	group   int
	members []int
	header  layout.Block // Original inline heading for this grid, including its controls.
}

type proxyBodyLayout struct {
	width, total int
	memberGutter int
	grid         proxyGridLayout
	parts        []proxyBodyPart
}

func (l *proxyBodyLayout) appendBlock(block layout.Block) {
	if len(block.Lines) == 0 {
		return
	}
	l.parts = append(l.parts, proxyBodyPart{y: l.total, block: block})
	l.total += len(block.Lines)
}

func (l *proxyBodyLayout) appendGrid(group int, members []int, header layout.Block) {
	l.parts = append(l.parts, proxyBodyPart{y: l.total, group: group, members: members, header: header})
	rows := (len(members) + l.grid.columns - 1) / l.grid.columns
	l.total += rows*l.grid.stride() - l.grid.rowGap
}

// Pin the inline heading at the top of the list until the end of its grid
// pushes it offscreen. Return only the rows and controls that still fit.
func (l proxyBodyLayout) pinnedHeader(start, height int) layout.Block {
	for i, part := range l.parts {
		header := part.header
		h := len(header.Lines)
		if h == 0 || height <= h {
			continue
		}
		if start <= part.y-l.memberGutter-h {
			break
		}
		end := l.total
		if i+1 < len(l.parts) {
			end = l.parts[i+1].y
		}
		if start >= end {
			continue
		}
		first := max(0, h-(end-start))
		pinned := layout.Block{Lines: header.Lines[first:]}
		for _, hit := range header.Targets {
			hit.Y -= first
			if hit, ok := layout.Clip(hit, 0, 0, l.width, h-first); ok {
				pinned.Targets = append(pinned.Targets, hit)
			}
		}
		return pinned
	}
	return layout.Block{}
}

func (l proxyBodyLayout) visibleRows(part proxyBodyPart, start, end, inset int) (int, int) {
	y := part.y + inset
	if start >= end || end <= y {
		return 0, 0
	}
	stride := l.grid.stride()
	height := proxyCardHeight(l.grid.cardPadding) - 2*inset
	rows := (len(part.members) + l.grid.columns - 1) / l.grid.columns
	first := max(0, (start-y)/stride)
	if y+first*stride+height <= start {
		first++
	}
	last := min(rows, (end-1-y)/stride+1)
	return first, last
}

func (m *Model) paintProxiesBody(body proxyBodyLayout, start, end int) layout.Block {
	out := layout.Block{Lines: make([]string, end-start)}
	for _, part := range body.parts {
		if len(part.members) == 0 {
			out.CopyVisible(part.block, part.y, start)
			continue
		}
		first, last := body.visibleRows(part, start, end, 0)
		if first < last {
			block := m.proxyGroupRows(part.group, body.width, body.grid, part.members, first, last)
			out.CopyVisible(block, part.y+first*body.grid.stride(), start)
		}
	}
	return out
}

// A node grid row has fixed geometry even when only some cards in it are
// painted. Logical keyboard targets retain offsets into the whole body.
func (m *Model) proxyTargets(width int, listOnly bool) []layout.Region {
	body := m.layoutProxiesBody(width)
	var targets []layout.Region
	for _, part := range body.parts {
		if len(part.members) == 0 {
			for _, target := range part.block.Targets {
				if !listOnly || strings.HasPrefix(target.ID, "group.") {
					target.Y += part.y
					targets = append(targets, target)
				}
			}
			continue
		}
		grid := body.grid
		for i, member := range part.members {
			x := grid.indent + (i%grid.columns)*(grid.cardWidth+proxyColumnGap)
			y := part.y + (i/grid.columns)*grid.stride()
			if listOnly {
				targets = append(targets, layout.Region{
					ID: fmt.Sprintf("node.%d.%d", part.group, member), X: x, Y: y,
					W: grid.cardWidth, H: proxyCardHeight(grid.cardPadding),
				})
				continue
			}
			for _, target := range m.proxyNodeKeyboardTargets(part.group, member, grid) {
				target.X += x
				target.Y += y
				targets = append(targets, target)
			}
		}
	}
	return targets
}

func (m *Model) proxyBodyRange(layout proxyBodyLayout, start, end int) string {
	first, last, total, groups := 0, 0, 0, 0
	for _, part := range layout.parts {
		if len(part.members) == 0 {
			continue
		}
		groups++
		from, to := layout.visibleRows(part, start, end, layout.grid.cardPadding)
		if from < to {
			if first == 0 {
				first = total + from*layout.grid.columns + 1
			}
			last = total + min(len(part.members), to*layout.grid.columns)
		}
		total += len(part.members)
	}
	return proxyMemberRange(m.locale, first, last, total, groups, layout.width)
}

// The group arrow is a mouse shortcut. Keyboard users browse from the card with o.
func (m *Model) proxyNodeKeyboardTargets(gi, ni int, grid proxyGridLayout) []layout.Region {
	body := m.layoutProxyNode(gi, ni, grid.cardWidth, grid.cardPadding)
	targets := []layout.Region{body.card}
	if body.delayEnabled {
		targets = append(targets, body.delay)
	}
	return targets
}

func (m *Model) proxyListFocusValid() bool {
	if !m.proxiesReady() || m.proxiesDirect() {
		return false
	}
	gi, group, node, ok := m.proxyAtFocus()
	if !ok || !slices.Contains(m.visibleProxyGroups(), gi) {
		return false
	}
	if strings.HasPrefix(m.focus, "group.") {
		return m.focus == fmt.Sprintf("group.%d", gi)
	}
	query := m.proxySearchQuery()
	return node != "" && m.proxyGroupExpanded(group.Name) && (m.proxySearchMatchesGroup(query, group) || m.proxySearchMatchesNode(query, group.Name, node))
}
