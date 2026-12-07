package tui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	profilepage "github.com/nelvko/lazyclash/internal/tui/pages/profiles"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const (
	minNotificationWidth = 26
	maxNotificationWidth = 52
)

type notificationOverlay struct {
	Content string
	Bounds  layout.Region
	Targets []layout.Region
	itemID  uint64
	compact bool
	area    layout.Region
	IDs     []uint64
}

func (card *notificationOverlay) position(x, y int) {
	card.Bounds.X, card.Bounds.Y = x, y
	for i := range card.Targets {
		card.Targets[i].X += x
		card.Targets[i].Y += y
	}
}

func (n *notificationState) covers(x, y int) bool {
	point := layout.Region{X: x, Y: y, W: 1, H: 1}
	for _, card := range n.overlays {
		if layout.Overlap(point, card.Bounds) {
			return true
		}
	}
	return false
}

// Only the copy requested in this dialog is shown above it. The regular
// notification card owns its close control and shares the usual expiry clock.
func (m *Model) renderDialogCopyNotification(o dashboardOptions) []notificationOverlay {
	p := &m.ports
	if p.copyAction == "" || len(p.controls) == 0 {
		return nil
	}
	n := &m.notification
	i := n.copyNotificationIndex()
	if i < 0 {
		return nil
	}
	o.Focus, o.Notifications = p.focus, n.items[i:i+1]
	area := layout.Region{Y: 1, W: o.Width - 2, H: 3}
	compact := o.Width < 100 || o.Height < 24
	if compact {
		area.Y = 0
	}
	cards := placeNotificationStack(o, area, compact, m.targets)
	for _, card := range cards {
		m.screen = layout.Overlay(m.screen, card.Content, card.Bounds.X, card.Bounds.Y, o.Width, o.Height)
		m.targets = append(m.targets, card.Targets...)
		p.controls = slices.Insert(p.controls, 0, card.Targets[0].ID)
	}
	return cards
}

func notificationLayout(o dashboardOptions, headerActions ...layout.Region) []notificationOverlay {
	if o.Dim || o.SidebarOpen || len(o.Notifications) == 0 || o.Width < 20 || o.Height < 7 {
		return nil
	}
	now := o.Now
	if now.IsZero() {
		now = time.Now()
	}
	items := make([]notificationItem, 0, len(o.Notifications))
	modeFeedback, hasError := false, false
	for _, errorsFirst := range []bool{true, false} {
		for _, item := range slices.Backward(o.Notifications) {
			if item.Silent || now.Before(item.showAfter) || (item.Kind == "error") != errorsFirst {
				continue
			}
			items = append(items, item)
			hasError = hasError || item.Kind == "error"
			if o.Page == "proxies" && item.Page == "proxies" && strings.HasPrefix(item.Key, "mode.") {
				modeFeedback = true
			}
		}
	}
	o.Notifications = items
	if len(items) == 0 {
		return nil
	}
	g := dashboardGeometry(o)
	compact := o.Width < 100 || o.Height < 24
	right := 2
	if g.sidebar {
		right = 3
	}
	rightEdge := o.Width - right
	// Right-side header actions may be covered, but the title, compact
	// navigation and core status must remain readable.
	page := "▎ " + pageTitle(o.Page, o.Locale)
	heading := dashboardHeaderTitle(o, g, page)
	titleX := heading.titleX
	title := dashboardTitle(o, heading.title, page, g.headerX+g.headerWidth-titleX)
	cornerWidth := min(maxNotificationWidth, rightEdge-titleX-ansi.StringWidth(title)-2)
	width := cornerWidth
	y := 0
	if compact {
		width = min(maxNotificationWidth, rightEdge)
		y = g.headerY + 1
	}
	x := rightEdge - width
	bottom := min(dashboardContentBottom(o), max(g.y, y+o.Height/3))
	inputTargets := notificationInputs(o, g)
	// A card originally confined to row zero can be wider than the space
	// beside the title. Keep the title and retry actions clear when moving it.
	protected := append(inputTargets, layout.Region{Y: g.headerY, W: rightEdge - cornerWidth, H: 1})
	if hasError {
		protected = append(protected, headerActions...)
	}
	if cards := anchoredNotifications(o, rightEdge, inputTargets, protected); len(cards) > 0 {
		return cards
	}
	if o.Page == "profiles" {
		if !hasError {
			headerActions = nil
		}
		if area, cards := profileNotificationLayout(o, g, inputTargets, headerActions, cornerWidth); len(cards) > 0 {
			return insetNotificationStack(o, area, false, cards, protected)
		}
	}
	singleResult := len(items) == 1 && items[0].Kind != "working"
	if modeFeedback {
		// Route changes can be retried from the fixed controls, including
		// when they wrap on a small terminal. Keep that whole strip exposed.
		y = g.y
		for _, input := range inputTargets {
			if input.Y == y {
				y += input.H
			}
		}
		if y >= dashboardContentBottom(o) {
			// Only the short header's separating row is free. A single
			// compact card keeps the notification accessible.
			y, bottom = g.headerHeight, g.headerHeight+1
		}
	}
	for _, input := range inputTargets {
		if input.X < x+width && input.X+input.W > x && input.Y >= y {
			bottom = min(bottom, input.Y)
		}
	}
	// A single padded result is three rows tall. It can occupy the full
	// header beside the title even when an input starts immediately below.
	paddedResultFits := singleResult && !compact && bottom-y >= 3
	if g.headerY > 0 && bottom == g.contentY && !modeFeedback && !paddedResultFits && (cornerWidth >= 16 || singleResult) {
		// A single compact result fits entirely above the title. A progress
		// action or overflow row must stay to the right of the title below.
		width = cornerWidth
		if singleResult {
			width = min(maxNotificationWidth, rightEdge)
			if width > cornerWidth {
				// This full-width card can only use the padding above the title.
				bottom = g.headerY
			}
		}
		x, y, compact = rightEdge-width, 0, true
	}
	// A failed operation can be retried from a page header action. Keep the
	// actual button cells available even when the error outlives this page.
	if hasError {
		for _, action := range headerActions {
			if action.X < x+width && action.X+action.W > x && action.Y >= y && action.Y < bottom {
				y = max(y, action.Y+action.H)
			}
		}
	}
	area := layout.Region{X: rightEdge - width, Y: y, W: width, H: bottom - y}
	if area.H < 1 {
		area.Y = 0
		if o.Height < 24 {
			area.Y = g.contentY - 1
		}
		area.H = 1
		area.W = min(maxNotificationWidth, rightEdge)
		area.X = rightEdge - area.W
		compact = true
	}
	cards := placeNotificationStack(o, area, compact, inputTargets)
	return insetNotificationStack(o, area, compact, cards, protected)
}

// Keep the card under the pointer or keyboard focus in its previous slot.
func anchoredNotifications(o dashboardOptions, right int, inputs, protected []layout.Region) []notificationOverlay {
	held := o.heldNotice
	if held == nil || held.area.X+held.area.W != right ||
		slices.ContainsFunc(inputs, func(r layout.Region) bool { return layout.Overlap(held.Bounds, r) }) {
		return nil
	}
	index := slices.IndexFunc(o.Notifications, func(item notificationItem) bool { return item.ID == held.itemID })
	if index < 0 {
		return nil
	}
	card := notificationCard(o.Notifications[index], o, held.Bounds.W, held.Bounds.H, held.compact)
	card.position(right-card.Bounds.W, held.Bounds.Y)
	if card.Bounds != held.Bounds {
		return nil
	}
	card.area = held.area
	cards := []notificationOverlay{card}
	o.Notifications = slices.Delete(slices.Clone(o.Notifications), index, index+1)
	for _, span := range [][2]int{{held.area.Y, card.Bounds.Y - 1}, {card.Bounds.Y + card.Bounds.H + 1, held.area.Y + held.area.H}} {
		slot := held.area
		slot.Y, slot.H = span[0], span[1]-span[0]
		more := placeNotificationStack(o, slot, held.compact, protected)
		for i := range more {
			more[i].area = held.area
		}
		cards = append(cards, more...)
		o.Notifications = o.Notifications[len(more):]
	}
	slices.SortFunc(cards, func(a, b notificationOverlay) int { return a.Bounds.Y - b.Bounds.Y })
	return cards
}

// Apply the outer margin after choosing the location. A padded card may extend
// one row beyond its original area when its actual width clears nearby controls.
func insetNotificationStack(o dashboardOptions, area layout.Region, compact bool, cards []notificationOverlay, protected []layout.Region) []notificationOverlay {
	if area.Y != 0 || len(cards) == 0 || cards[0].Bounds.Y != 0 {
		return cards
	}
	for _, card := range cards {
		bounds := card.Bounds
		bounds.Y++
		if bounds.Y+bounds.H > dashboardContentBottom(o) || slices.ContainsFunc(protected, func(r layout.Region) bool { return layout.Overlap(bounds, r) }) {
			// Reflow inside the original area. Use the top row for content
			// if taking it away would fold a previously readable notice.
			if area.H > 1 {
				area.Y++
				area.H--
				inset := placeNotificationStack(o, area, compact, protected)
				if len(inset) >= len(cards) && completeNotificationCount(inset) >= completeNotificationCount(cards) {
					return inset
				}
			}
			return cards
		}
	}
	for i := range cards {
		cards[i].area.Y++
		cards[i].Bounds.Y++
		for j := range cards[i].Targets {
			cards[i].Targets[j].Y++
		}
	}
	return cards
}

func completeNotificationCount(cards []notificationOverlay) int {
	count := 0
	for _, card := range cards {
		count += len(card.IDs)
	}
	return count
}

func placeNotificationStack(o dashboardOptions, area layout.Region, compact bool, inputTargets []layout.Region) []notificationOverlay {
	if area.W < 9 {
		return nil
	}
	var cards []notificationOverlay
	y := area.Y
	bottom := y + area.H
	for _, item := range o.Notifications {
		if y >= bottom {
			break
		}
		card := notificationCard(item, o, area.W, bottom-y, compact)
		card.position(area.X+area.W-card.Bounds.W, y)
		if card.Bounds.Y+card.Bounds.H > bottom || slices.ContainsFunc(inputTargets, func(r layout.Region) bool { return layout.Overlap(card.Bounds, r) }) {
			break
		}
		card.area = area
		cards = append(cards, card)
		y += card.Bounds.H + 1
	}
	return cards
}

// Keep the address field and its actions available. Prefer the header or the
// space beside the toolbar when the entire stack fits there with its padding.
// A taller report can use the viewport below the toolbar without moving it.
func profileNotificationLayout(o dashboardOptions, g dashboardLayout, toolbar, headerActions []layout.Region, cornerWidth int) (layout.Region, []notificationOverlay) {
	top := 0
	if cornerWidth < minNotificationWidth {
		top = g.headerY + 1
	}
	for _, action := range headerActions {
		top = max(top, action.Y+action.H)
	}
	fullWidth := min(maxNotificationWidth, g.width)
	headerWidth := fullWidth
	if top <= g.headerY {
		headerWidth = cornerWidth
	}
	bottom := dashboardContentBottom(o)
	right := g.x + g.width
	toolbarTop, toolbarRight, toolbarBottom := bottom, 0, max(top, g.headerY+1)
	for _, target := range toolbar {
		toolbarTop = min(toolbarTop, target.Y)
		toolbarRight = max(toolbarRight, target.X+target.W)
		toolbarBottom = max(toolbarBottom, target.Y+target.H)
	}
	height := min(bottom-top, o.Height/3)
	visible := len(o.Notifications)
	var bestRegion layout.Region
	var best []notificationOverlay
	bestRead, bestArea := -1, 0
	for _, area := range []layout.Region{
		{Y: top, W: headerWidth, H: min(height, toolbarTop-top)},
		{Y: top, W: min(headerWidth, right-toolbarRight), H: height},
		{Y: toolbarBottom, W: fullWidth, H: min(bottom-toolbarBottom, o.Height/3)},
	} {
		if area.W < min(minNotificationWidth, fullWidth) || area.H < 1 {
			continue
		}
		area.X = right - area.W
		cards := placeNotificationStack(o, area, false, toolbar)
		readable, padded := 0, 0
		for _, card := range cards {
			if len(card.IDs) > 0 {
				readable++
				if card.Targets[0].Y > card.Bounds.Y {
					padded++
				}
			}
		}
		if padded == visible {
			return area, cards
		}
		cells := area.W * area.H
		if readable > bestRead || readable == bestRead && readable < visible && cells > bestArea {
			bestRegion, best, bestRead, bestArea = area, cards, readable, cells
		}
	}
	return bestRegion, best
}

func notificationInputs(o dashboardOptions, g dashboardLayout) []layout.Region {
	var targets []layout.Region
	total := len(strings.Split(o.Body, "\n"))
	if o.BodyTotal > 0 {
		total = o.BodyTotal
	}
	scroll := max(0, min(o.Scroll, max(0, total-g.height)))
	for _, target := range o.BodyTop.Targets {
		switch target.ID {
		case "proxies.search", "conn.search", "rules.search", "providers.search", "logs.search":
			target.X += g.x
			target.Y += g.contentY
			targets = append(targets, target)
		}
	}
	for _, target := range o.BodyTargets {
		switch target.ID {
		case "profiles.url", "profiles.url.paste", "profiles.url.clear", "profiles.add", "profiles.create", profilepage.CancelImportID,
			"proxies.search", "conn.search", "rules.search", "providers.search", "logs.search":
		default:
			if !strings.HasPrefix(target.ID, "profiles.validate.") {
				continue
			}
		}
		target.X += g.x
		target.Y += g.y - scroll
		if target, ok := layout.Clip(target, g.x, g.y, g.width, g.height); ok {
			targets = append(targets, target)
		}
	}
	return targets
}

func notificationButton(id, label string, kind components.ButtonKind, width int, o dashboardOptions) string {
	return noticePaint{background: theme.Raised, foreground: theme.Accent}.button(id, label, kind, width, o)
}

// Wrap at Unicode line breaks (including breaks between CJK characters).
// Only the first row shares its width with the controls.
func notificationLines(body string, firstWidth, width int) []string {
	var lines []string
	limit := firstWidth
	for paragraph := range strings.SplitSeq(body, "\n") {
		for {
			cut, cells, lastBreak := len(paragraph), 0, 0
			graphemes := uniseg.NewGraphemes(paragraph)
			for graphemes.Next() {
				start, end := graphemes.Positions()
				cluster := graphemes.Str()
				cells += ansi.StringWidth(cluster)
				if cells > limit {
					cut = start // A word or identifier may need a hard wrap.
					if lastBreak > 0 && cluster != " " {
						cut = lastBreak
					}
					if cut == 0 && limit == width {
						cut = end // Always advance, even at a single-cell width.
					}
					break
				}
				if graphemes.LineBreak() != uniseg.LineDontBreak {
					lastBreak = end
				}
			}
			lines = append(lines, strings.TrimRight(paragraph[:cut], " "))
			paragraph = strings.TrimLeft(paragraph[cut:], " ")
			limit = width
			if paragraph == "" {
				break
			}
		}
	}
	return lines
}

func notificationCard(item notificationItem, o dashboardOptions, maxWidth, maxHeight int, compact bool) notificationOverlay {
	closeID, detailsID := fmt.Sprintf("notification.close.%d", item.ID), fmt.Sprintf("notification.details.%d", item.ID)
	maxWidth = min(maxNotificationWidth, maxWidth)
	paint := notificationPaint(item.Kind)
	if item.groupTestIssues {
		paint.marker, paint.signal = "!", theme.NoticeErrorMark
	}
	leading, trailing := 2, 2
	if compact {
		// The close button already includes one cell of trailing padding.
		leading, trailing = 1, 0
	}
	if maxWidth < minNotificationWidth {
		leading, trailing = 0, 0
	}
	prefix := ""
	if paint.marker != "" {
		prefix = theme.Render(paint.marker+" ", paint.signal, paint.background, false)
	}
	beforeBody := leading + ansi.StringWidth(prefix)
	close := paint.button(closeID, "×", components.ButtonFlatLabel, maxWidth, o)
	closeWidth := ansi.StringWidth(close)
	body := notificationBody(item, o.Locale, o.Spinner)
	if extra := notificationExtra(item); extra != "" {
		body += "\n" + extra
	}
	cancelID := fmt.Sprintf("notification.cancel.%d", item.ID)
	cancel := ""
	bodyRows := maxHeight
	if item.Kind == "working" && o.Busy {
		cancel = paint.button(cancelID, o.Locale.T("notification.cancel"), components.ButtonFlatLabel, maxWidth-leading-trailing, o)
		bodyRows--
	}
	inlineCancel := cancel != "" && maxHeight == 1
	if inlineCancel {
		if ansi.StringWidth(cancel)+closeWidth+beforeBody+trailing+6 > maxWidth {
			cancel = paint.button(cancelID, "■", components.ButtonIcon, maxWidth, o)
		}
		closeWidth += ansi.StringWidth(cancel)
	}
	bodyRows = max(1, bodyRows)
	linesFor := notificationLines
	countsStart := -1
	if item.groupTestIssues {
		title, counts, _ := strings.Cut(body, "\n")
		countsStart = 1
		if bodyRows == 1 {
			body, countsStart = counts, 0
		} else {
			// Reserve the first line for the group. Even a long name leaves
			// the following line available for the counts.
			linesFor = func(_ string, firstWidth, width int) []string {
				return append([]string{layout.Crop(title, firstWidth)}, notificationLines(counts, width, width)...)
			}
		}
	}
	first, _, _ := strings.Cut(body, "\n")
	desiredFirst := beforeBody + ansi.StringWidth(first) + closeWidth + trailing
	width := min(maxWidth, max(minNotificationWidth, desiredFirst, beforeBody+lipgloss.Width(body)+trailing, leading+ansi.StringWidth(cancel)+trailing))
	bodyWidth := width - beforeBody - trailing
	firstWidth := bodyWidth - closeWidth
	// Decide whether to fold at the full available width, before reserving
	// cells for Details. A shorter card already fits every explicit line.
	maxBodyWidth := maxWidth - beforeBody - trailing
	preview := linesFor(body, maxBodyWidth-closeWidth, maxBodyWidth)
	truncated := len(preview) > bodyRows
	details := ""
	if truncated {
		details = paint.button(detailsID, o.Locale.T("notification.details"), components.ButtonFlatLabel, maxWidth, o)
		if ansi.StringWidth(details) > (maxBodyWidth-closeWidth)/2 {
			details = paint.button(detailsID, "⋯", components.ButtonFlatLabel, maxWidth, o)
		}
		width = min(maxWidth, max(width, desiredFirst+ansi.StringWidth(details)))
		bodyWidth = width - beforeBody - trailing
		firstWidth = bodyWidth - closeWidth - ansi.StringWidth(details)
		preview = linesFor(body, firstWidth, bodyWidth)
		truncated = len(preview) > bodyRows
		if truncated {
			preview = preview[:bodyRows]
			lastWidth := bodyWidth
			if bodyRows == 1 {
				lastWidth = firstWidth
			}
			preview[bodyRows-1] = layout.Crop(strings.TrimRight(preview[bodyRows-1], " ")+"…", lastWidth)
		} else {
			details = ""
			firstWidth = bodyWidth - closeWidth
		}
	}
	if countsStart >= 0 {
		for i := countsStart; i < len(preview); i++ {
			preview[i] = theme.Render(preview[i], theme.NoticeErrorMark, paint.background, false)
		}
	}
	var lines []string
	var targets []layout.Region
	fill := func(row string) string {
		return theme.Render(layout.Pad(row, width), paint.foreground, paint.background, false)
	}
	padded := !compact && len(preview)+2 <= bodyRows
	if padded {
		lines = append(lines, fill(""))
	}
	row := strings.Repeat(" ", leading) + prefix + layout.Pad(preview[0], firstWidth)
	if details != "" {
		hit := layout.Region{ID: detailsID, X: beforeBody + firstWidth, Y: len(lines), W: ansi.StringWidth(details), H: 1}
		if strings.Contains(details, "⋯") {
			hit = hit.WithTooltip("tooltip.noticeDetails")
		}
		targets = append(targets, hit)
		row += details
	}
	if inlineCancel {
		hit := layout.Region{ID: cancelID, X: width - trailing - closeWidth, Y: len(lines), W: ansi.StringWidth(cancel), H: 1}
		if strings.Contains(cancel, "■") {
			hit = hit.WithTooltip("tooltip.cancelTask")
		}
		targets = append(targets, hit)
		row += cancel
		closeWidth -= ansi.StringWidth(cancel)
		cancel = ""
	}
	targets = append(targets, layout.Region{ID: closeID, X: width - trailing - closeWidth, Y: len(lines), W: closeWidth, H: 1}.WithTooltip("tooltip.dismissNotice"))
	lines = append(lines, fill(row+close))
	for _, line := range preview[1:] {
		lines = append(lines, fill(strings.Repeat(" ", beforeBody)+line))
	}
	if cancel != "" {
		targets = append(targets, layout.Region{ID: cancelID, X: leading, Y: len(lines), W: ansi.StringWidth(cancel), H: 1})
		lines = append(lines, fill(strings.Repeat(" ", leading)+cancel))
	}
	if padded {
		lines = append(lines, fill(""))
	}
	card := notificationOverlay{
		itemID: item.ID, compact: compact,
		Content: strings.Join(lines, "\n"),
		Bounds:  layout.Region{ID: "notification", W: width, H: len(lines)},
		Targets: targets,
	}
	if !truncated {
		card.IDs = []uint64{item.ID}
	}
	return card
}
