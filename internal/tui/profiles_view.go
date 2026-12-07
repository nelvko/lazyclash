package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// Bubbles supplies the URL editor; the responsive card grid is a small custom
// view because a vertical list/table would not preserve its spatial navigation.
func (m *Model) profilesBody(width int) (string, []layout.Region) {
	layout := m.layoutProfiles(width)
	body := m.paintProfiles(layout, 0, layout.total)
	return strings.Join(body.Lines, "\n"), body.Targets
}

func (m *Model) profilesIntro(width int) layout.Block {
	body := m.profilesToolbar(width)
	body.Blank()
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

func (m *Model) paintProfileRow(grid profileGridLayout, first int) layout.Block {
	var cards []layout.Block
	height := grid.card(first).H
	for index := first; index < min(first+grid.columns, len(grid.names)); index++ {
		name := grid.names[index]
		cards = append(cards, m.paintProfileCard(name, index, grid.cardWidth, len(grid.names) > 1, grid.failures[name], height))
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
			hit.X += column * (grid.cardWidth + profileColumnGap)
			row.Targets = append(row.Targets, hit)
		}
	}
	return row
}

// The same installation shortcut appears in the empty library and above saved cards.
func (m *Model) profilesInstallNotice(width int, empty bool) layout.Block {
	var notice layout.Block
	message := m.tr("profiles.install_required")
	if empty {
		title := layout.Wrap(m.tr("empty.profiles.none"), width)
		bold := lipgloss.NewStyle().Bold(true)
		for _, line := range strings.Split(title, "\n") {
			notice.Lines = append(notice.Lines, theme.Render(bold.Render(line), theme.Foreground, theme.Background, false))
		}
	} else {
		for _, line := range strings.Split(layout.Wrap(message, width), "\n") {
			notice.Lines = append(notice.Lines, theme.Render(line, theme.Muted, theme.Background, false))
		}
	}
	if reason := corestatus.InstallIssue(m.snapshot, m.locale); reason != "" {
		notice.Lines = append(notice.Lines, strings.Split(layout.Wrap(theme.Render(reason, theme.Warning, theme.Background, false), width), "\n")...)
		return notice
	}
	options := components.ButtonOptions{Kind: components.ButtonPrimary, Surface: theme.Background,
		Focused: m.focus == "profiles.install", Hovered: m.hover == "profiles.install", Disabled: m.quitting, Plain: m.buttonPlain()}
	label := components.Button(m.tr("profiles.go_install"), options)
	if ansi.StringWidth(label) > width {
		label = components.Button(m.tr("profiles.go_install_short"), options)
	}
	button := layout.Block{Lines: []string{layout.Crop(label, width)}}
	if !m.quitting {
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

const profileCancelImportID = "profiles.cancel-import"

func (m *Model) profilesToolbar(width int) layout.Block {
	var body layout.Block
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
		buttonWidth += ansi.StringWidth(m.profileButtonView(b, theme.Background))
	}
	inline := width >= 70
	fieldWidth := min(width, inputImportMaxWidth)
	if inline {
		fieldWidth = min(inputImportMaxWidth, width-buttonWidth-2)
	}
	invalid := m.profilesUI.urlError != "" && m.profilesUI.urlErrorValue == input.Value()
	disabled := m.busy || m.quitting
	cancelLabel := m.tr("profiles.create_cancel")
	actionID, label, kind := "profiles.url.paste", "⎘", components.ButtonIcon
	if importing {
		actionID, label, kind = profileCancelImportID, cancelLabel, components.ButtonText
	}
	action := components.Button(label, components.ButtonOptions{Kind: kind, Surface: theme.Background, Compact: true, Plain: m.buttonPlain(),
		Width: ansi.StringWidth(cancelLabel), Hovered: m.hover == actionID, Focused: m.focus == actionID,
		Disabled: m.quitting || m.busy && !importing})
	var trailing layout.Block
	if w := ansi.StringWidth(action); w <= fieldWidth {
		hit := layout.Region{ID: actionID, W: w, H: 1}
		if !importing {
			hit = hit.WithTooltip("tooltip.pasteProfile")
		}
		trailing = layout.Block{Lines: []string{action}, Targets: []layout.Region{hit}}
	}
	body = components.InputField(input, components.InputFieldOptions{ID: "profiles.url", ClearID: "profiles.url.clear", ClearHovered: m.hover == "profiles.url.clear", ClearFocused: m.focus == "profiles.url.clear", Width: fieldWidth, Surface: theme.Background,
		Focused: m.focus == "profiles.url", Hovered: m.hover == "profiles.url", Invalid: invalid,
		Disabled: disabled, Trailing: trailing, TrailingActiveWhenDisabled: importing && !m.quitting})
	if inline {
		x := fieldWidth + 2
		body.Lines[1] += theme.Render("  ", theme.Foreground, theme.Background, false)
		for _, b := range buttons {
			options := m.profileButtonOptions(b, theme.Background)
			value := components.Button(b.label, options)
			body.Lines[1] += value
			if !options.Disabled && !options.Busy {
				body.Targets = append(body.Targets, layout.Region{ID: b.id, X: x, Y: 1, W: ansi.StringWidth(value), H: 1})
			}
			x += ansi.StringWidth(value)
		}
		body.Lines[1] = layout.Crop(body.Lines[1], width)
	}
	if m.profilesUI.pasteUnavailable {
		for _, line := range strings.Split(layout.Wrap(m.tr("profiles.clipboard_unavailable"), fieldWidth), "\n") {
			body.Lines = append(body.Lines, theme.Render(line, theme.Muted, theme.Background, false))
		}
	} else if invalid {
		for _, line := range strings.Split(layout.Wrap(layout.Clean(m.profilesUI.urlError), fieldWidth), "\n") {
			body.Lines = append(body.Lines, theme.Render(line, theme.Error, theme.Background, false))
		}
	}
	if !inline {
		body.Append(m.profileButtons(buttons, width, theme.Background))
	}
	return body
}

type profileButton struct {
	id, label string
	primary   bool
}

func (m *Model) profileButtonView(b profileButton, surface string) string {
	return components.Button(b.label, m.profileButtonOptions(b, surface))
}

func (m *Model) profileButtonOptions(b profileButton, surface string) components.ButtonOptions {
	kind := components.ButtonSecondary
	if b.primary {
		kind = components.ButtonPrimary
	} else if strings.HasPrefix(b.id, "profiles.refresh.") || strings.HasPrefix(b.id, "profiles.validate.") || strings.HasPrefix(b.id, "profiles.menu.") {
		kind = components.ButtonCardIcon
	} else if strings.HasPrefix(b.id, "profile-settings.") {
		kind = components.ButtonText
	} else if strings.HasPrefix(b.id, "profiles.delete.") {
		kind = components.ButtonDanger
	}
	options := components.ButtonOptions{Kind: kind, Surface: surface,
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

func (m *Model) profileFooter(width int, buttons ...profileButton) layout.Block {
	var actions []footerButton
	for _, b := range buttons {
		actions = append(actions, modalFooterButton(b.id, b.label, m.profileButtonOptions(b, modalBackground)))
	}
	return renderFooterButtons(width, actions...)
}

func (m *Model) profileButtons(buttons []profileButton, width int, surface string) layout.Block {
	body := layout.Block{Lines: []string{""}}
	x, y := 0, 0
	for _, b := range buttons {
		options := m.profileButtonOptions(b, surface)
		value := components.Button(b.label, options)
		w := min(width, ansi.StringWidth(value))
		if x > 0 && x+w > width {
			body.Lines = append(body.Lines, "")
			x, y = 0, y+1
		}
		body.Lines[y] += layout.Crop(value, w)
		if !options.Disabled && !options.Busy {
			body.Targets = append(body.Targets, layout.Region{ID: b.id, X: x, Y: y, W: w, H: 1})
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

func (m *Model) profileCard(index, width int) layout.Block {
	names := m.profiles()
	reason := m.profileFailureLines(m.profileInfo(names[index]), width)
	return m.paintProfileCard(names[index], index, width, len(names) > 1, reason, 0)
}

func (m *Model) paintProfileCard(name string, index, width int, reorderable bool, reason []string, height int) layout.Block {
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
	surface := theme.GridCardBackground
	if hovered || m.hover == refreshID || m.hover == menuID || m.focus == id || m.focus == refreshID || m.focus == menuID {
		surface = theme.Raised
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
	} else if d.active() && d.to == index {
		style, titleSurface = style.Underline(true), theme.HoverBackground
	}
	title := prefix + theme.Render(style.Render(label), theme.Foreground, titleSurface, false)
	title = layout.Pad(title, titleWidth)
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
	details := profileCardDetails(info, time.Now(), m.locale, inner-nameStart, surface, theme.Muted, status)
	if titleRow > 0 && status != "" && len(reason) == 0 && ansi.StringWidth(details[1]) == 0 {
		// A standalone warning shares the quota baseline with neighboring cards.
		details[1], details[2] = details[2], ""
	}
	for _, line := range details {
		lines = append(lines, detailInset+line)
	}
	for _, line := range reason {
		lines = append(lines, detailInset+theme.Render(line, theme.Warning, surface, false))
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	picture := profileCardSurface(lines, width, surface, selected)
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
	return layout.Block{Lines: picture, Targets: append(targets, m.profileCardTargets(parent, controls, widths)...)}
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

func (m *Model) profileCardTargets(card layout.Region, controls []profileButton, widths map[string]int) []layout.Region {
	var hits []layout.Region
	if len(controls) > 0 && !m.busy && !m.quitting {
		totalWidth := 0
		for _, control := range controls {
			totalWidth += widths[control.label]
		}
		x := card.X + 1 + max(1, card.W-3-totalWidth)
		y := card.Y + m.profileCardTopPadding()
		for _, control := range controls {
			w := widths[control.label]
			hit := layout.Region{ID: control.id, X: x, Y: y, W: w, H: 1}
			switch control.label {
			case "↻":
				hit = hit.WithTooltip("tooltip.refreshProfile")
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

func profileCardSurface(lines []string, width int, surface string, selected bool) []string {
	marker := " "
	if selected {
		marker = theme.Render("▌", theme.Accent, surface, false)
	}
	rows := make([]string, len(lines))
	for i, line := range lines {
		rows[i] = theme.Render(layout.Pad(marker+layout.Crop(line, max(0, width-3)), width), theme.Foreground, surface, false)
	}
	return rows
}
