package tui

import (
	"strings"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// cardBlock carries section locations and vertical padding anchors for the two card layouts.
type cardBlock struct {
	layout.Block
	cards               []layout.Region
	footerY, emptyBodyY int
}

func (b *cardBlock) appendCards(block cardBlock) {
	offset := len(b.Lines)
	b.Append(block.Block)
	for _, card := range block.cards {
		card.Y += offset
		b.cards = append(b.cards, card)
	}
}

// The four middle cards share the height of the standard two-column IP grid.
const overviewSummaryHeight = 9

// Keep card identities independent of their position and translated contents.
func overviewLayout(o dashboardOptions, width int) cardBlock {
	if o.initialSnapshot.Title != "" {
		return cardBlock{Block: o.emptyState(width, dashboardGeometry(o).height, o.initialSnapshot)}
	}
	if overviewSetupVisible(o) {
		return overviewNamedCard("dashboard.control.core", overviewCoreCard(o, width), width)
	}
	cards := []struct {
		id     string
		render func(dashboardOptions, int) cardBlock
	}{
		{"dashboard.control.core", overviewCoreCard},
		{"dashboard.profile.title", overviewProfileCard},
		{"dashboard.overview.network", overviewNetworkCard},
		{"dashboard.control.routingMode", overviewModeCard},
		{"dashboard.website.title", overviewWebsiteCard},
		{"dashboard.overview.ipInfo", overviewIPCard},
		{"dashboard.traffic.title", overviewTrafficCard},
	}
	paired := width >= 90
	columnWidth := (width - 2) / 2
	var body cardBlock
	for index := 0; index < len(cards); {
		if index > 0 {
			body.Blank()
		}
		render := func(index, w int, options dashboardOptions) cardBlock {
			card := cards[index]
			return overviewNamedCard(card.id, card.render(options, w), w)
		}
		if paired && cards[index].id != "dashboard.traffic.title" {
			options := o
			if cards[index].id == "dashboard.overview.network" || cards[index].id == "dashboard.website.title" {
				options.overviewCardHeight = overviewSummaryHeight
			}
			row := overviewColumns(o, render(index, columnWidth, options), render(index+1, columnWidth, options), columnWidth)
			// An odd spare cell stays outside the cards, preserving equal widths.
			if 2*columnWidth+2 < width {
				for y := range row.Lines {
					row.Lines[y] += theme.Render(" ", theme.Foreground, theme.Background, o.Dim)
				}
			}
			body.appendCards(row)
			index += 2
		} else {
			body.appendCards(render(index, width, o))
			index++
		}
	}
	return body
}

func overviewNamedCard(id string, block cardBlock, width int) cardBlock {
	if width >= 4 {
		block.cards = []layout.Region{{ID: "overview.card." + id, W: width, H: len(block.Lines)}}
	}
	return block
}

// Reserve the same perimeter as a framed panel so focus can draw an outline
// without moving the content, actions or adjacent cards.
func overviewSurface(lines []string, width, height int, o dashboardOptions) []string {
	return paddedOverviewSurface(lines, width, height, 2, o)
}

func paddedOverviewSurface(lines []string, width, height, inset int, o dashboardOptions) []string {
	if width < 2*inset {
		return panelFrame(lines, width, height, o)
	}
	height = max(height, len(lines)+2)
	result := make([]string, height)
	margin := theme.Render(strings.Repeat(" ", inset), theme.Foreground, theme.Panel, o.Dim)
	result[0] = theme.Render(strings.Repeat(" ", width), theme.Foreground, theme.Panel, o.Dim)
	for y := 1; y < height-1; y++ {
		content := ""
		if y-1 < len(lines) {
			content = lines[y-1]
		}
		result[y] = margin + theme.Render(layout.Pad(content, width-2*inset), theme.Foreground, theme.Panel, o.Dim) + margin
	}
	result[height-1] = result[0]
	return result
}

func overviewColumns(o dashboardOptions, left, right cardBlock, width int) cardBlock {
	height := max(len(left.Lines), len(right.Lines))
	left = overviewCardHeight(o, left, width, height)
	right = overviewCardHeight(o, right, width, height)
	var b cardBlock
	for y := 0; y < height; y++ {
		b.Lines = append(b.Lines, layout.Pad(left.Lines[y], width)+theme.Render("  ", theme.Foreground, theme.Background, o.Dim)+layout.Pad(right.Lines[y], width))
	}
	b.Targets = append(b.Targets, left.Targets...)
	b.cards = append(b.cards, left.cards...)
	for _, target := range right.Targets {
		target.X += width + 2
		b.Targets = append(b.Targets, target)
	}
	for _, card := range right.cards {
		card.X += width + 2
		b.cards = append(b.cards, card)
	}
	return b
}

func overviewCardHeight(o dashboardOptions, block cardBlock, width, height int) cardBlock {
	padding := height - len(block.Lines)
	if padding <= 0 {
		return block
	}
	insert := len(block.Lines) - 1
	if block.footerY > 0 {
		insert = block.footerY
		block.footerY += padding
	}
	blank := overviewSurface(nil, width, 3, o)[1]
	above := 0
	if block.emptyBodyY > 0 {
		above = padding / 2
	}
	lines := make([]string, 0, height)
	lines = append(lines, block.Lines[:block.emptyBodyY]...)
	for range above {
		lines = append(lines, blank)
	}
	lines = append(lines, block.Lines[block.emptyBodyY:insert]...)
	for range padding - above {
		lines = append(lines, blank)
	}
	block.Lines = append(lines, block.Lines[insert:]...)
	for i := range block.Targets {
		if block.Targets[i].Y >= insert {
			block.Targets[i].Y += padding
		} else if block.Targets[i].Y >= block.emptyBodyY {
			block.Targets[i].Y += above
		}
	}
	for i := range block.cards {
		block.cards[i].H = height
	}
	return block
}

func overviewVersion(s, fallback string, locale i18n.Localizer) string {
	if s = layout.Clean(s); s != "" {
		return s
	}
	return locale.T(fallback)
}
