package tui

import (
	"strings"

	"github.com/nelvko/lazyclash/internal/i18n"
)

// The four middle cards share the height of the standard two-column IP grid.
const overviewSummaryHeight = 9

// Keep card identities independent of their position and translated contents.
func overviewLayout(o dashboardOptions, width int) dashboardBlock {
	if o.initialSnapshot.Title != "" {
		return o.emptyState(width, dashboardGeometry(o).height, o.initialSnapshot)
	}
	if overviewSetupVisible(o) {
		return overviewNamedCard("dashboard.control.core", overviewCoreCard(o, width), width)
	}
	cards := []struct {
		id     string
		render func(dashboardOptions, int) dashboardBlock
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
	var body dashboardBlock
	for index := 0; index < len(cards); {
		if index > 0 {
			body.blank()
		}
		render := func(index, w int, options dashboardOptions) dashboardBlock {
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
				for y := range row.lines {
					row.lines[y] += themed(" ", text, bg, o.Dim)
				}
			}
			body.append(row)
			index += 2
		} else {
			body.append(render(index, width, o))
			index++
		}
	}
	return body
}

func overviewNamedCard(id string, block dashboardBlock, width int) dashboardBlock {
	if width >= 4 {
		block.cards = []hitRegion{{ID: "overview.card." + id, W: width, H: len(block.lines)}}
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
	margin := themed(strings.Repeat(" ", inset), text, panel, o.Dim)
	result[0] = themed(strings.Repeat(" ", width), text, panel, o.Dim)
	for y := 1; y < height-1; y++ {
		content := ""
		if y-1 < len(lines) {
			content = lines[y-1]
		}
		result[y] = margin + themed(cellPad(content, width-2*inset), text, panel, o.Dim) + margin
	}
	result[height-1] = result[0]
	return result
}

func overviewColumns(o dashboardOptions, left, right dashboardBlock, width int) dashboardBlock {
	height := max(len(left.lines), len(right.lines))
	left = overviewCardHeight(o, left, width, height)
	right = overviewCardHeight(o, right, width, height)
	var b dashboardBlock
	for y := 0; y < height; y++ {
		b.lines = append(b.lines, cellPad(left.lines[y], width)+themed("  ", text, bg, o.Dim)+cellPad(right.lines[y], width))
	}
	b.targets = append(b.targets, left.targets...)
	b.cards = append(b.cards, left.cards...)
	for _, target := range right.targets {
		target.X += width + 2
		b.targets = append(b.targets, target)
	}
	for _, card := range right.cards {
		card.X += width + 2
		b.cards = append(b.cards, card)
	}
	return b
}

func overviewCardHeight(o dashboardOptions, block dashboardBlock, width, height int) dashboardBlock {
	padding := height - len(block.lines)
	if padding <= 0 {
		return block
	}
	insert := len(block.lines) - 1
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
	lines = append(lines, block.lines[:block.emptyBodyY]...)
	for range above {
		lines = append(lines, blank)
	}
	lines = append(lines, block.lines[block.emptyBodyY:insert]...)
	for range padding - above {
		lines = append(lines, blank)
	}
	block.lines = append(lines, block.lines[insert:]...)
	for i := range block.targets {
		if block.targets[i].Y >= insert {
			block.targets[i].Y += padding
		} else if block.targets[i].Y >= block.emptyBodyY {
			block.targets[i].Y += above
		}
	}
	for i := range block.cards {
		block.cards[i].H = height
	}
	return block
}

func overviewVersion(s, fallback string, locale i18n.Localizer) string {
	if s = clean(s); s != "" {
		return s
	}
	return locale.T(fallback)
}
