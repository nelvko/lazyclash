package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
)

// Bubbles supplies the URL editor; the responsive card grid is a small custom
// view because a vertical list/table would not preserve its spatial navigation.
func (m *Model) profilesBody(width int) (string, []hitRegion) {
	layout := m.layoutProfiles(width)
	body := m.paintProfiles(layout, 0, layout.total)
	return strings.Join(body.lines, "\n"), body.targets
}

func (m *Model) profilesIntro(width int) dashboardBlock {
	body := m.profilesToolbar(width)
	body.blank()
	return body
}

func hasSavedProfiles(ids []string) bool {
	for _, id := range ids {
		if id != "default" {
			return true
		}
	}
	return false
}

func (m *Model) paintProfileRow(layout profileGridLayout, first int) dashboardBlock {
	var cards []dashboardBlock
	height := layout.card(first).H
	for index := first; index < min(first+layout.columns, len(layout.names)); index++ {
		name := layout.names[index]
		cards = append(cards, m.paintProfileCard(name, index, layout.cardWidth, len(layout.names) > 1, layout.failures[name], height))
	}
	var row dashboardBlock
	gap := themed(strings.Repeat(" ", profileColumnGap), text, bg, false)
	for y := range cards[0].lines {
		line := ""
		for column, card := range cards {
			if column > 0 {
				line += gap
			}
			line += card.lines[y]
		}
		row.lines = append(row.lines, cellPad(line, layout.width))
	}
	for column, card := range cards {
		for _, hit := range card.targets {
			hit.X += column * (layout.cardWidth + profileColumnGap)
			row.targets = append(row.targets, hit)
		}
	}
	return row
}

// The same installation shortcut appears in the empty library and above saved cards.
func (m *Model) profilesInstallNotice(width int, empty bool) dashboardBlock {
	var notice dashboardBlock
	message := m.tr("profiles.install_required")
	if empty {
		title := wrapText(m.tr("empty.profiles.none"), width)
		bold := lipgloss.NewStyle().Bold(true)
		for _, line := range strings.Split(title, "\n") {
			notice.lines = append(notice.lines, themed(bold.Render(line), text, bg, false))
		}
	} else {
		for _, line := range strings.Split(wrapText(message, width), "\n") {
			notice.lines = append(notice.lines, themed(line, muted, bg, false))
		}
	}
	if reason := installPlatformReason(m.snapshot, m.locale); reason != "" {
		notice.lines = append(notice.lines, strings.Split(wrapText(themed(reason, warning, bg, false), width), "\n")...)
		return notice
	}
	options := buttonOptions{Kind: buttonPrimary, Surface: bg,
		Focused: m.focus == "profiles.install", Hovered: m.hover == "profiles.install", Disabled: m.quitting, Plain: m.buttonPlain()}
	label := renderButton(m.tr("profiles.go_install"), options)
	if ansi.StringWidth(label) > width {
		label = renderButton(m.tr("profiles.go_install_short"), options)
	}
	button := dashboardBlock{lines: []string{cellCrop(label, width)}}
	if !m.quitting {
		button.targets = []hitRegion{{ID: "profiles.install", W: min(width, ansi.StringWidth(label)), H: 1}}
	}
	if !empty && ansi.StringWidth(message)+1+ansi.StringWidth(label) <= width {
		return joinDashboardBlocks(1, notice, button)
	}
	if empty {
		notice.blank()
	}
	notice.append(button)
	return notice
}

const profileCancelImportID = "profiles.cancel-import"

func (m *Model) profilesToolbar(width int) dashboardBlock {
	var body dashboardBlock
	if m.profilesNeedCore() {
		return m.profilesInstallNotice(width, false)
	}
	input := m.profilesUI.url
	input.Placeholder = m.tr("profiles.url_placeholder")
	importing := m.importingProfile()
	importLabel := m.tr("profiles.add")
	if importing {
		importLabel = m.spinner.View() + " " + m.tr("profiles.importing")
	}
	buttons := []profileButton{{"profiles.add", importLabel, true}, {"profiles.create", m.tr("profiles.create"), false}}
	buttonWidth := 0
	for _, b := range buttons {
		buttonWidth += ansi.StringWidth(m.profileButtonView(b, bg))
	}
	inline := width >= 70
	fieldWidth := min(width, inputImportMaxWidth)
	if inline {
		fieldWidth = min(inputImportMaxWidth, width-buttonWidth-2)
	}
	invalid := m.profilesUI.urlError != "" && m.profilesUI.urlErrorValue == input.Value()
	disabled := m.busy || m.quitting
	cancelLabel := m.tr("profiles.create_cancel")
	actionID, label, kind := "profiles.url.paste", "⎘", buttonIcon
	if importing {
		actionID, label, kind = profileCancelImportID, cancelLabel, buttonText
	}
	action := renderButton(label, buttonOptions{Kind: kind, Surface: bg, Compact: true, Plain: m.buttonPlain(),
		Width: ansi.StringWidth(cancelLabel), Hovered: m.hover == actionID, Focused: m.focus == actionID,
		Disabled: m.quitting || m.busy && !importing})
	var trailing dashboardBlock
	if w := ansi.StringWidth(action); w <= fieldWidth {
		hit := hitRegion{ID: actionID, W: w, H: 1}
		if !importing {
			hit = hit.iconHelp("tooltip.pasteProfile")
		}
		trailing = dashboardBlock{lines: []string{action}, targets: []hitRegion{hit}}
	}
	body = renderInputField(input, inputFieldOptions{ID: "profiles.url", ClearID: "profiles.url.clear", ClearHovered: m.hover == "profiles.url.clear", ClearFocused: m.focus == "profiles.url.clear", Width: fieldWidth, Surface: bg,
		Focused: m.focus == "profiles.url", Hovered: m.hover == "profiles.url", Invalid: invalid,
		Disabled: disabled, Trailing: trailing, TrailingActiveWhenDisabled: importing && !m.quitting})
	if inline {
		x := fieldWidth + 2
		body.lines[1] += themed("  ", text, bg, false)
		for _, b := range buttons {
			options := m.profileButtonOptions(b, bg)
			value := renderButton(b.label, options)
			body.lines[1] += value
			if !options.Disabled && !options.Busy {
				body.targets = append(body.targets, hitRegion{ID: b.id, X: x, Y: 1, W: ansi.StringWidth(value), H: 1})
			}
			x += ansi.StringWidth(value)
		}
		body.lines[1] = cellCrop(body.lines[1], width)
	}
	if m.profilesUI.pasteUnavailable {
		for _, line := range strings.Split(wrapText(m.tr("profiles.clipboard_unavailable"), fieldWidth), "\n") {
			body.lines = append(body.lines, themed(line, muted, bg, false))
		}
	} else if invalid {
		for _, line := range strings.Split(wrapText(clean(m.profilesUI.urlError), fieldWidth), "\n") {
			body.lines = append(body.lines, themed(line, errorColor, bg, false))
		}
	}
	if !inline {
		body.append(m.profileButtons(buttons, width, bg))
	}
	return body
}

type profileButton struct {
	id, label string
	primary   bool
}

func (m *Model) profileButtonView(b profileButton, surface string) string {
	return renderButton(b.label, m.profileButtonOptions(b, surface))
}

func (m *Model) profileButtonOptions(b profileButton, surface string) buttonOptions {
	kind := buttonSecondary
	if b.primary {
		kind = buttonPrimary
	} else if strings.HasPrefix(b.id, "profiles.refresh.") || strings.HasPrefix(b.id, "profiles.validate.") || strings.HasPrefix(b.id, "profiles.menu.") {
		kind = buttonCardIcon
	} else if strings.HasPrefix(b.id, "profile-settings.") {
		kind = buttonText
	} else if strings.HasPrefix(b.id, "profiles.delete.") {
		kind = buttonDanger
	}
	options := buttonOptions{Kind: kind, Surface: surface,
		Focused: m.focus == b.id && b.id != "", Hovered: m.hover == b.id && b.id != "",
		Disabled: b.id == "" || m.busy || m.quitting, Plain: b.id != "" && m.buttonPlain()}
	switch b.id {
	case "profiles.add":
		// MiniDot occupies one cell, followed by a space before the label.
		options.Width = max(ansi.StringWidth(m.tr("profiles.add")), 2+ansi.StringWidth(m.tr("profiles.importing")))
		options.Busy = m.importingProfile()
		options.Disabled = m.quitting || !options.Busy && (m.busy || m.profilesUI.importSource() == "")
	case "profile-create.save":
		options.Busy, options.Disabled = m.busy, m.quitting
	case "profile-create.cancel":
		if m.importingProfile() {
			options.Disabled = m.quitting
		}
	}
	return options
}

func (m *Model) profileFooter(width int, buttons ...profileButton) dashboardBlock {
	var actions []footerButton
	for _, b := range buttons {
		actions = append(actions, modalFooterButton(b.id, b.label, m.profileButtonOptions(b, modalBackground)))
	}
	return renderFooterButtons(width, actions...)
}

func (m *Model) profileButtons(buttons []profileButton, width int, surface string) dashboardBlock {
	body := dashboardBlock{lines: []string{""}}
	x, y := 0, 0
	for _, b := range buttons {
		options := m.profileButtonOptions(b, surface)
		value := renderButton(b.label, options)
		w := min(width, ansi.StringWidth(value))
		if x > 0 && x+w > width {
			body.lines = append(body.lines, "")
			x, y = 0, y+1
		}
		body.lines[y] += cellCrop(value, w)
		if !options.Disabled && !options.Busy {
			body.targets = append(body.targets, hitRegion{ID: b.id, X: x, Y: y, W: w, H: 1})
		}
		x += w
	}
	return body
}

func (m *Model) profileInfo(name string) app.ProfileInfo {
	if info := snapshotProfileDetails(&m.snapshot, name); info != nil {
		return *info
	}
	return app.ProfileInfo{ID: name, Name: name}
}

func snapshotProfileDetails(s *app.Snapshot, id string) *app.ProfileInfo {
	if id == "" {
		return nil
	}
	for i := range s.ProfileDetails {
		if s.ProfileDetails[i].ID == id {
			return &s.ProfileDetails[i]
		}
	}
	return nil
}

func snapshotProfileName(snapshot app.Snapshot, id string, locales ...i18n.Localizer) string {
	if id == "" {
		return dashboardLocale(locales).T("profiles.none_selected")
	}
	if id == snapshot.Applied && snapshot.AppliedName != "" {
		return snapshot.AppliedName
	}
	if info := snapshotProfileDetails(&snapshot, id); info != nil {
		return info.Name
	}
	return id
}

func (m *Model) profileCard(index, width int) dashboardBlock {
	names := m.profiles()
	reason := m.profileFailureLines(m.profileInfo(names[index]), width)
	return m.paintProfileCard(names[index], index, width, len(names) > 1, reason, 0)
}

func (m *Model) paintProfileCard(name string, index, width int, reorderable bool, reason []string, height int) dashboardBlock {
	info := m.profileInfo(name)
	id := fmt.Sprintf("profile.%d", index)
	dragID := fmt.Sprintf("%s%d", profileDragPrefix, index)
	gripID := fmt.Sprintf("%s%d", profileGripPrefix, index)
	actionPrefix := "profiles.refresh."
	if info.ValidationFailure.Code != "" {
		actionPrefix = "profiles.validate."
	}
	refreshID := fmt.Sprintf("%s%d", actionPrefix, index)
	menuID := fmt.Sprintf("profiles.menu.%d", index)
	selected := name == m.snapshot.Applied
	d := m.profilesUI.drag
	dragging := d.active() && d.from == index
	hovered := m.hover == id || m.hover == dragID || m.hover == gripID
	surface := gridCardBackground
	if hovered || m.hover == refreshID || m.hover == menuID || m.focus == id || m.focus == refreshID || m.focus == menuID {
		surface = raised
	}
	inner := max(1, width-3) // One marker cell on the left and two padding cells on the right.
	draggable := reorderable && m.profileDragAvailable()
	controls := m.profileCardControls(refreshID, menuID, width)
	controlViews := make([]string, len(controls))
	controlsWidth := 0
	widths := make(map[string]int, len(controls))
	for i, control := range controls {
		controlViews[i] = m.profileButtonView(control, surface)
		widths[control.label] = ansi.StringWidth(controlViews[i])
		controlsWidth += widths[control.label]
	}
	titleWidth := max(1, inner-controlsWidth)
	prefix, grip := "", ""
	focused := dragging && d.sourceFocused || !dragging && m.focus == id
	if reorderable && titleWidth >= 4 {
		grip = dragGrip(dragging, draggable && !d.active() && hovered, surface, false)
		prefix = cellPad(grip, 1)
	}
	// The cell immediately before the name also separates it from the grip.
	if titleWidth > 1 {
		marker := " "
		if focused {
			marker = themed(iconFocus, focus, surface, false)
		}
		prefix += marker
	}
	nameStart := ansi.StringWidth(prefix)
	label := cellCrop(clean(info.Name), titleWidth-nameStart)
	style, titleSurface := lipgloss.NewStyle().Bold(true), surface
	if dragging {
		titleSurface = selectionBackground
	} else if d.active() && d.to == index {
		style, titleSurface = style.Underline(true), hoverBackground
	}
	title := prefix + themed(style.Render(label), text, titleSurface, false)
	title = cellPad(title, titleWidth)
	for _, control := range controlViews {
		title += control
	}
	status := profileWarning(info, &m.snapshot, m.locale)
	if m.checkingProfile(name) {
		status = m.tr("profiles.validation_running")
	}
	detailInset := strings.Repeat(" ", nameStart)
	titleRow := m.profileCardTopPadding()
	lines := make([]string, titleRow, titleRow+profileCardContentRows)
	lines = append(lines, title)
	details := profileCardDetails(info, time.Now(), m.locale, inner-nameStart, surface, muted, status)
	if titleRow > 0 && status != "" && len(reason) == 0 && ansi.StringWidth(details[1]) == 0 {
		// A standalone warning shares the quota baseline with neighboring cards.
		details[1], details[2] = details[2], ""
	}
	for _, line := range details {
		lines = append(lines, detailInset+line)
	}
	for _, line := range reason {
		lines = append(lines, detailInset+themed(line, warning, surface, false))
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	picture := profileCardSurface(lines, width, surface, selected)
	parent := hitRegion{ID: id, W: width, H: len(picture)}
	var targets []hitRegion
	if draggable && ansi.StringWidth(label) > 0 {
		x := 1 + nameStart
		targets = append(targets, hitRegion{ID: dragID, X: x, Y: titleRow, W: ansi.StringWidth(label), H: 1})
		if grip != "" {
			// Keep the cell between the grip and name in the drag target.
			gripHit := hitRegion{ID: gripID, X: x - 2, Y: titleRow, W: 2, H: 1}.iconHelp("profiles.drag_hint")
			gripHit.tip.owner, gripHit.tip.onFocus = id, false
			targets = append(targets, gripHit)
		}
	}
	return dashboardBlock{lines: picture, targets: append(targets, m.profileCardTargets(parent, controls, widths)...)}
}

func (m *Model) profileCardControls(refreshID, menuID string, width int) []profileButton {
	var controls []profileButton
	if width >= 16 && !m.profilesNeedCore() {
		label := "↻"
		if strings.HasPrefix(refreshID, "profiles.validate.") {
			label = m.tr("profiles.retry")
		}
		controls = append(controls, profileButton{id: refreshID, label: label})
	}
	if width >= 12 {
		controls = append(controls, profileButton{id: menuID, label: "⋯"})
	}
	return controls
}

func (m *Model) profileCardTargets(card hitRegion, controls []profileButton, widths map[string]int) []hitRegion {
	var hits []hitRegion
	if len(controls) > 0 && !m.busy && !m.quitting {
		totalWidth := 0
		for _, control := range controls {
			totalWidth += widths[control.label]
		}
		x := card.X + 1 + max(1, card.W-3-totalWidth)
		y := card.Y + m.profileCardTopPadding()
		for _, control := range controls {
			w := widths[control.label]
			hit := hitRegion{ID: control.id, X: x, Y: y, W: w, H: 1}
			switch control.label {
			case "↻":
				hit = hit.iconHelp("tooltip.refreshProfile")
			case "⋯":
				hit = hit.iconHelp("tooltip.profileMenu")
			}
			hits = append(hits, hit)
			x += w
		}
	}
	// Card controls win hit testing over the containing card.
	return append(hits, card)
}

func profileCardSurface(lines []string, width int, surface string, selected bool) []string {
	marker := " "
	if selected {
		marker = themed("▌", accent, surface, false)
	}
	rows := make([]string, len(lines))
	for i, line := range lines {
		rows[i] = themed(cellPad(marker+cellCrop(line, max(0, width-3)), width), text, surface, false)
	}
	return rows
}
