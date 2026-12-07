package overview

import (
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

var cards = [...]struct {
	id     string
	render func(View, int) cardBlock
}{
	{"dashboard.control.core", overviewCoreCard},
	{"dashboard.profile.title", overviewProfileCard},
	{"dashboard.overview.network", overviewNetworkCard},
	{"dashboard.control.routingMode", overviewModeCard},
	{"dashboard.website.title", overviewWebsiteCard},
	{"dashboard.overview.ipInfo", overviewIPCard},
	{"dashboard.traffic.title", overviewTrafficCard},
}

// Keep card identities independent of their position and translated contents.
func (o View) Page(width int) PageLayout {
	if o.Initial.Title != "" {
		return PageLayout{Block: o.emptyState(width, o.ViewportHeight, o.Initial)}
	}
	if !o.StateUnavailable && !o.Snapshot.Installed {
		card := overviewNamedCard("dashboard.control.core", overviewCoreCard(o, width), width)
		return PageLayout{Block: card.Block, Cards: card.cards}
	}
	paired := width >= 90
	columnWidth := (width - 2) / 2
	var body cardBlock
	for index := 0; index < len(cards); {
		if index > 0 {
			body.Blank()
		}
		render := func(index, w int, options View) cardBlock {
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
	return PageLayout{Block: body.Block, Cards: body.cards}
}

type PageLayout struct {
	layout.Block
	Cards []layout.Region
}

func (p PageLayout) FocusTargets() []layout.Region { return overviewFocusRegions(p.Cards, p.Targets) }

func overviewNamedCard(id string, block cardBlock, width int) cardBlock {
	if width >= 4 {
		block.cards = []layout.Region{{ID: "overview.card." + id, W: width, H: len(block.Lines)}}
	}
	return block
}

// Reserve the same perimeter as a framed panel so focus can draw an outline
// without moving the content, actions or adjacent cards.
func overviewSurface(lines []string, width, height int, o View) []string {
	return layout.Panel(lines, width, height, 2, o.Dim)
}

func overviewColumns(o View, left, right cardBlock, width int) cardBlock {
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

func overviewCardHeight(o View, block cardBlock, width, height int) cardBlock {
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

// HasControls evaluates only the focused card with its current viewport.
func (o View) HasControls(width int) bool {
	if o.Focus == "overview.card.dashboard.traffic.title" {
		return false
	}
	if width >= 90 && (o.StateUnavailable || o.Snapshot.Installed) {
		width = (width - 2) / 2
		o.overviewCardHeight = overviewSummaryHeight
	}
	return len(o.Card(o.Focus, width).Targets) > 0
}

// Card lays out a single card at the given cell width.
func (o View) Card(id string, width int) layout.Block {
	for _, card := range cards {
		if id == "overview.card."+card.id {
			return card.render(o, width).Block
		}
	}
	return layout.Block{}
}

func WebsiteInnerWidth(width int) int {
	if width >= 90 {
		width = (width - 2) / 2
	}
	return overviewInnerWidth(width)
}

func (o View) RouteEnd(width int) (layout.Region, bool) {
	for _, card := range o.Page(width).Cards {
		if card.ID != "overview.card.dashboard.control.routingMode" {
			continue
		}
		if card.W < width {
			o.overviewCardHeight = card.H
		}
		return layout.Region{Y: card.Y + len(overviewModeCard(o, card.W).Lines) - 2, H: 1}, true
	}
	return layout.Region{}, false
}
