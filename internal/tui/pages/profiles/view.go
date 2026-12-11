package profiles

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/app"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// Bubbles supplies the URL editor; the responsive card grid is a small custom
// view because a vertical list/table would not preserve its spatial navigation.
func (m View) Body(width int) (string, []layout.Region) {
	layout := m.Grid(width)
	body := m.Paint(layout, 0, layout.Total)
	return strings.Join(body.Lines, "\n"), body.Targets
}

func (m View) paintProfileRow(grid Grid, first int) layout.Block {
	var cards []layout.Block
	height := grid.Card(first).H
	for index := first; index < min(first+grid.Columns, len(grid.Names)); index++ {
		name := grid.Names[index]
		cards = append(cards, m.paintProfileCard(name, index, grid.CardWidth, len(grid.Names) > 1, grid.failures[name], height))
	}
	var row layout.Block
	gap := theme.Render(strings.Repeat(" ", profileColumnGap), theme.Foreground, theme.Background, false)
	for y := range cards[0].Lines {
		line := ""
		for column, card := range cards {
			if column > 0 {
				line += gap
			}
			line += card.Lines[y]
		}
		row.Lines = append(row.Lines, layout.Pad(line, grid.width))
	}
	for column, card := range cards {
		for _, hit := range card.Targets {
			hit.X += column * (grid.CardWidth + profileColumnGap)
			row.Targets = append(row.Targets, hit)
		}
	}
	return row
}

// The same installation shortcut appears in the empty library and above saved cards.
func (m View) profilesInstallNotice(width int, empty bool) layout.Block {
	var notice layout.Block
	message := m.Locale.T("profiles.install_required")
	if empty {
		title := layout.Wrap(m.Locale.T("empty.profiles.none"), width)
		bold := lipgloss.NewStyle().Bold(true)
		for _, line := range strings.Split(title, "\n") {
			notice.Lines = append(notice.Lines, theme.Render(bold.Render(line), theme.Foreground, theme.Background, false))
		}
	} else {
		for _, line := range strings.Split(layout.Wrap(message, width), "\n") {
			notice.Lines = append(notice.Lines, theme.Render(line, theme.Muted, theme.Background, false))
		}
	}
	if reason := corestatus.InstallIssue(m.Snapshot, m.Locale); reason != "" {
		notice.Lines = append(notice.Lines, strings.Split(layout.Wrap(theme.Render(reason, theme.Warning, theme.Background, false), width), "\n")...)
		return notice
	}
	options := components.ButtonOptions{Kind: components.ButtonPrimary, Surface: theme.Background,
		Focused: m.Focus == "profiles.install", Hovered: m.Hover == "profiles.install", Disabled: m.Quitting, Plain: m.Plain}
	label := components.Button(m.Locale.T("profiles.go_install"), options)
	if ansi.StringWidth(label) > width {
		label = components.Button(m.Locale.T("profiles.go_install_short"), options)
	}
	button := layout.Block{Lines: []string{layout.Crop(label, width)}}
	if !m.Quitting {
		button.Targets = []layout.Region{{ID: "profiles.install", W: min(width, ansi.StringWidth(label)), H: 1}}
	}
	if !empty && ansi.StringWidth(message)+1+ansi.StringWidth(label) <= width {
		return components.Join(1, notice, button)
	}
	if empty {
		notice.Blank()
	}
	notice.Append(button)
	return notice
}

const CancelImportID = "profiles.cancel-import"

func (m View) Toolbar(width int) layout.Block {
	var body layout.Block
	if m.NeedsCore {
		return m.profilesInstallNotice(width, false)
	}
	input := m.URL
	input.Placeholder = m.Locale.T("profiles.url_placeholder")
	importing := m.ImportActive
	importLabel := m.Locale.T("profiles.add")
	if importing {
		importLabel = m.Spinner + " " + m.Locale.T("profiles.importing")
	}
	buttons := []Button{{"profiles.add", importLabel, true}, {"profiles.create", m.Locale.T("profiles.create"), false}}
	buttonWidth := 0
	for _, b := range buttons {
		buttonWidth += ansi.StringWidth(m.Button(b, theme.Background))
	}
	inline := width >= 70
	fieldWidth := min(width, InputMaxWidth)
	if inline {
		fieldWidth = min(InputMaxWidth, width-buttonWidth-2)
	}
	invalid := m.URLError != "" && m.URLErrorValue == input.Value()
	disabled := m.Busy || m.Quitting
	cancelLabel := m.Locale.T("profiles.create_cancel")
	actionID, label, kind := "profiles.url.paste", "⎘", components.ButtonIcon
	if importing {
		actionID, label, kind = CancelImportID, cancelLabel, components.ButtonText
	}
	action := components.Button(label, components.ButtonOptions{Kind: kind, Surface: theme.Background, Compact: true, Plain: m.Plain,
		Width: ansi.StringWidth(cancelLabel), Hovered: m.Hover == actionID, Focused: m.Focus == actionID,
		Disabled: m.Quitting || m.Busy && !importing})
	var trailing layout.Block
	if w := ansi.StringWidth(action); w <= fieldWidth {
		hit := layout.Region{ID: actionID, W: w, H: 1}
		if !importing {
			hit = hit.WithTooltip("tooltip.pasteProfile")
		}
		trailing = layout.Block{Lines: []string{action}, Targets: []layout.Region{hit}}
	}
	body = components.Input(input, components.InputOptions{ID: "profiles.url", ClearID: "profiles.url.clear", ClearHovered: m.Hover == "profiles.url.clear", ClearFocused: m.Focus == "profiles.url.clear", Width: fieldWidth, Surface: theme.Background,
		Focused: m.Focus == "profiles.url", Hovered: m.Hover == "profiles.url", Invalid: invalid,
		Disabled: disabled, Trailing: trailing, TrailingActiveWhenDisabled: importing && !m.Quitting})
	if inline {
		x := fieldWidth + 2
		body.Lines[1] += theme.Render("  ", theme.Foreground, theme.Background, false)
		for _, b := range buttons {
			options := m.ButtonOptions(b, theme.Background)
			value := components.Button(b.Label, options)
			body.Lines[1] += value
			if !options.Disabled && !options.Busy {
				body.Targets = append(body.Targets, layout.Region{ID: b.ID, X: x, Y: 1, W: ansi.StringWidth(value), H: 1})
			}
			x += ansi.StringWidth(value)
		}
		body.Lines[1] = layout.Crop(body.Lines[1], width)
	}
	if m.PasteUnavailable {
		for _, line := range strings.Split(layout.Wrap(m.Locale.T("profiles.clipboard_unavailable"), fieldWidth), "\n") {
			body.Lines = append(body.Lines, theme.Render(line, theme.Muted, theme.Background, false))
		}
	} else if invalid {
		for _, line := range strings.Split(layout.Wrap(layout.Clean(m.URLError), fieldWidth), "\n") {
			body.Lines = append(body.Lines, theme.Render(line, theme.Error, theme.Background, false))
		}
	}
	if !inline {
		body.Append(m.Buttons(buttons, width, theme.Background))
	}
	return body
}

type Button struct {
	ID, Label string
	Primary   bool
}

func (m View) Button(b Button, surface string) string {
	return components.Button(b.Label, m.ButtonOptions(b, surface))
}

func (m View) ButtonOptions(b Button, surface string) components.ButtonOptions {
	kind := components.ButtonSecondary
	if b.Primary {
		kind = components.ButtonPrimary
	} else if strings.HasPrefix(b.ID, "profiles.refresh.") || strings.HasPrefix(b.ID, "profiles.validate.") || strings.HasPrefix(b.ID, "profiles.menu.") {
		kind = components.ButtonCardIcon
	} else if strings.HasPrefix(b.ID, "profile-settings.") {
		kind = components.ButtonText
	} else if strings.HasPrefix(b.ID, "profiles.delete.") {
		kind = components.ButtonDanger
	}
	options := components.ButtonOptions{Kind: kind, Surface: surface,
		Focused: m.Focus == b.ID && b.ID != "", Hovered: m.Hover == b.ID && b.ID != "",
		Disabled: b.ID == "" || m.Busy || m.Quitting, Plain: b.ID != "" && m.Plain}
	switch b.ID {
	case "profiles.add":
		// MiniDot occupies one cell, followed by a space before the label.
		options.Width = max(ansi.StringWidth(m.Locale.T("profiles.add")), 2+ansi.StringWidth(m.Locale.T("profiles.importing")))
		options.Busy = m.ImportActive
		options.Disabled = m.Quitting || !options.Busy && (m.Busy || m.Source() == "")
	case "profile-create.save":
		options.Busy, options.Disabled = m.Busy, m.Quitting
	case "profile-create.cancel":
		if m.ImportActive {
			options.Disabled = m.Quitting
		}
	}
	return options
}

func (m View) Buttons(buttons []Button, width int, surface string) layout.Block {
	body := layout.Block{Lines: []string{""}}
	x, y := 0, 0
	for _, b := range buttons {
		options := m.ButtonOptions(b, surface)
		value := components.Button(b.Label, options)
		w := min(width, ansi.StringWidth(value))
		if x > 0 && x+w > width {
			body.Lines = append(body.Lines, "")
			x, y = 0, y+1
		}
		body.Lines[y] += layout.Crop(value, w)
		if !options.Disabled && !options.Busy {
			body.Targets = append(body.Targets, layout.Region{ID: b.ID, X: x, Y: y, W: w, H: 1})
		}
		x += w
	}
	return body
}

func (m View) Card(index, width int) layout.Block {
	names := profileview.IDs(m.Snapshot.Profiles)
	reason := profileview.FailureLines(profileview.Info(&m.Snapshot, names[index]), width, m.Locale)
	return m.paintProfileCard(names[index], index, width, len(names) > 1, reason, 0)
}

const DiagnosticsPrefix = "profiles.diagnostics."

func (m View) paintProfileCard(name string, index, width int, reorderable bool, reason []string, height int) layout.Block {
	info := profileview.Info(&m.Snapshot, name)
	id := fmt.Sprintf("profile.%d", index)
	dragID := fmt.Sprintf("%s%d", DragPrefix, index)
	gripID := fmt.Sprintf("%s%d", GripPrefix, index)
	actionPrefix := "profiles.refresh."
	if info.ValidationFailure.Code != "" {
		actionPrefix = "profiles.validate."
	}
	refreshID := fmt.Sprintf("%s%d", actionPrefix, index)
	menuID := fmt.Sprintf("profiles.menu.%d", index)
	selected := name == m.Snapshot.Applied
	d := m.Drag
	dragging := d.Active() && d.From == index
	hovered := m.Hover == id || m.Hover == dragID || m.Hover == gripID
	surface := theme.GridCardBackground
	if hovered || m.Hover == refreshID || m.Hover == menuID || m.Focus == id || m.Focus == refreshID || m.Focus == menuID {
		surface = theme.Raised
	}
	inner := max(1, width-3) // One marker cell on the left and two padding cells on the right.
	draggable := reorderable && m.DragAvailable
	controls := m.profileCardControls(refreshID, menuID, width)
	controlViews := make([]string, len(controls))
	controlsWidth := 0
	widths := make(map[string]int, len(controls))
	for i, control := range controls {
		controlViews[i] = m.Button(control, surface)
		widths[control.Label] = ansi.StringWidth(controlViews[i])
		controlsWidth += widths[control.Label]
	}
	titleWidth := max(1, inner-controlsWidth)
	prefix, grip := "", ""
	focused := dragging && d.SourceFocused || !dragging && m.Focus == id
	if reorderable && titleWidth >= 4 {
		grip = components.DragGrip(dragging, draggable && !d.Active() && hovered, surface, false)
		prefix = layout.Pad(grip, 1)
	}
	// The cell immediately before the name also separates it from the grip.
	if titleWidth > 1 {
		marker := " "
		if focused {
			marker = theme.Render(components.IconFocus, theme.Focus, surface, false)
		}
		prefix += marker
	}
	nameStart := ansi.StringWidth(prefix)
	label := layout.Crop(layout.Clean(info.Name), titleWidth-nameStart)
	style, titleSurface := lipgloss.NewStyle().Bold(true), surface
	if dragging {
		titleSurface = theme.SelectionBackground
	} else if d.Active() && d.To == index {
		style, titleSurface = style.Underline(true), theme.HoverBackground
	}
	title := prefix + theme.Render(style.Render(label), theme.Foreground, titleSurface, false)
	title = layout.Pad(title, titleWidth)
	for _, control := range controlViews {
		title += control
	}
	detailInset := strings.Repeat(" ", nameStart)
	titleRow := m.TopPadding()
	lines := make([]string, titleRow, titleRow+profileCardContentRows)
	lines = append(lines, title)
	details, diagnostic := m.profileCardDetails(info, inner, nameStart, surface, len(reason) != 0)
	for _, line := range details {
		lines = append(lines, detailInset+line)
	}
	for _, line := range reason {
		lines = append(lines, detailInset+theme.Render(line, theme.Warning, surface, false))
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	picture := profileCardSurface(lines, width, surface, selected, titleRow > 0 && !m.Plain && !m.Dim)
	if diagnostic.ID != "" && m.Focus == diagnostic.ID && diagnostic.X > 1 {
		marker := theme.Render(components.IconFocus, theme.Focus, surface, false)
		layout.PutRows(picture, diagnostic.X-1, diagnostic.Y, marker, width)
	}
	parent := layout.Region{ID: id, W: width, H: len(picture)}
	var targets []layout.Region
	if draggable && ansi.StringWidth(label) > 0 {
		x := 1 + nameStart
		targets = append(targets, layout.Region{ID: dragID, X: x, Y: titleRow, W: ansi.StringWidth(label), H: 1})
		if grip != "" {
			// Keep the cell between the grip and name in the drag target.
			gripHit := layout.Region{ID: gripID, X: x - 2, Y: titleRow, W: 2, H: 1}.WithTooltip("profiles.drag_hint")
			gripHit.Tooltip.Owner, gripHit.Tooltip.OnFocus = id, false
			targets = append(targets, gripHit)
		}
	}
	if diagnostic.ID != "" {
		targets = append(targets, diagnostic)
	}
	targets = append(targets, m.profileCardTargets(parent, controls, widths)...)
	return layout.Block{Lines: picture, Targets: targets}
}

func (m View) profileCardDetails(info app.ProfileInfo, inner, inset int, surface string, hasFailure bool) ([3]string, layout.Region) {
	status, diagnostic := profileview.CardStatus(info, &m.Snapshot, m.Locale)
	if m.Checking != nil && m.Checking(info.ID) {
		status, diagnostic = m.Locale.T("profiles.validation_running"), false
	}
	width := inner - inset
	details := profileview.Details(info, time.Now(), m.Locale, width, surface, theme.Muted, status)
	row := 2
	if m.TopPadding() > 0 && status != "" && !hasFailure && ansi.StringWidth(details[1]) == 0 {
		// A standalone warning shares the quota baseline with neighboring cards.
		details[1], details[2], row = details[2], "", 1
	}
	if !diagnostic || m.Busy || m.Quitting {
		return details, layout.Region{}
	}
	label := layout.Crop(status, width)
	w := ansi.StringWidth(label)
	offset := ansi.StringWidth(details[row]) - w
	if w == 0 || offset < 0 {
		return details, layout.Region{}
	}
	id := DiagnosticsPrefix + info.ID
	link := lipgloss.NewStyle().Underline(true)
	if m.Hover == id || m.Focus == id {
		link = link.Bold(true)
	}
	details[row] = layout.Slice(details[row], 0, offset) + theme.Render(link.Render(label), theme.Warning, surface, false)
	return details, layout.Region{ID: id, X: 1 + inset + offset, Y: m.TopPadding() + 1 + row, W: w, H: 1}
}

func (m View) profileCardControls(refreshID, menuID string, width int) []Button {
	var controls []Button
	if width >= 16 && !m.NeedsCore {
		label := "↻"
		if strings.HasPrefix(refreshID, "profiles.validate.") {
			label = m.Locale.T("profiles.retry")
		}
		controls = append(controls, Button{ID: refreshID, Label: label})
	}
	if width >= 12 {
		controls = append(controls, Button{ID: menuID, Label: "⋯"})
	}
	return controls
}

func (m View) profileCardTargets(card layout.Region, controls []Button, widths map[string]int) []layout.Region {
	var hits []layout.Region
	if len(controls) > 0 && !m.Busy && !m.Quitting {
		totalWidth := 0
		for _, control := range controls {
			totalWidth += widths[control.Label]
		}
		x := card.X + 1 + max(1, card.W-3-totalWidth)
		y := card.Y + m.TopPadding()
		for _, control := range controls {
			w := widths[control.Label]
			hit := layout.Region{ID: control.ID, X: x, Y: y, W: w, H: 1}
			switch control.Label {
			case "↻":
				hit = hit.WithTooltip("profile_menu.update")
			case "⋯":
				hit = hit.WithTooltip("tooltip.profileMenu")
			}
			hits = append(hits, hit)
			x += w
		}
	}
	// Card controls win hit testing over the containing card.
	return append(hits, card)
}

func profileCardSurface(lines []string, width int, surface string, selected, halfTop bool) []string {
	marker := " "
	if selected {
		marker = theme.Render("▌", theme.Accent, surface, false)
	}
	rows := make([]string, len(lines))
	for i, line := range lines {
		if i == 0 && halfTop {
			// Keep the layout row, but only paint its lower half as part of the card.
			start := ""
			if selected {
				start = theme.Render("▖", theme.Accent, theme.Background, false)
			}
			rows[i] = start + theme.Render(strings.Repeat("▄", width-ansi.StringWidth(start)), surface, theme.Background, false)
			continue
		}
		rows[i] = theme.Render(layout.Pad(marker+layout.Crop(line, max(0, width-3)), width), theme.Foreground, surface, false)
	}
	return rows
}

// An unreadable library is not an empty library. Keep the first-load failure
// separate from the last successful snapshot, which survives refresh errors.
func (m View) unavailableProfiles(width int) (string, []layout.Region) {
	height := m.ViewportHeight
	state := m.Initial
	state.Title = m.Locale.T("profiles.loading")
	if state.Error {
		state.Title = m.Locale.T("profiles.unavailable")
		state.ActionID, state.ActionLabel = "page.refresh", m.Locale.T("profiles.retry")
	}
	body := m.empty(width, height, state)
	return strings.Join(body.Lines, "\n"), body.Targets
}
