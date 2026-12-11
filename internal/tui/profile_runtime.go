package tui

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

const (
	runtimeSearchID  = "runtime-config.search"
	runtimeCloseID   = "runtime-config.close"
	runtimeCompactID = "runtime-config.compact"
	runtimeRawDiffID = "runtime-config.raw-diff"
)

type runtimeConfigLoadedMsg struct {
	request uint64
	view    runtimeConfigViewer
	err     error
}

func (m *Model) openRuntimeConfig() tea.Cmd {
	m.form = "runtime-config"
	m.message = m.tr("profiles.runtime_loading")
	m.profileDialogs.runtimeConfig = runtimeConfigViewer{view: viewport.New()}
	m.profileDialogs.runtimeConfig.view.SetContent(m.message)
	ctx := m.newJob("profiles.runtime", notificationOperation{Key: "profiles.runtime", Context: m.tr("profiles.runtime_read_failed")})
	request, backend := m.id, m.backend
	return func() tea.Msg {
		raw, err := backend.ReadRuntimeConfig(ctx)
		var view runtimeConfigViewer
		if err == nil {
			if ctx.Err() == nil {
				source := strings.TrimSuffix(cleanMultiline(string(raw)), "\n")
				view = newRuntimeConfigViewer(source)
			}
			err = ctx.Err()
		}
		return runtimeConfigLoadedMsg{request, view, err}
	}
}

func (m *Model) acceptRuntimeConfig(msg runtimeConfigLoadedMsg) tea.Cmd {
	if m.form != "runtime-config" || msg.request != m.id {
		return nil
	}
	m.cancel()
	m.busy, m.job, m.message = false, "", ""
	if m.quitting {
		m.closeRuntimeConfig()
		return tea.Quit
	}
	if msg.err != nil {
		m.closeRuntimeConfig()
		m.notification.operation.Dialog = false
		m.failure = m.localizeError(msg.err)
		return nil
	}
	m.resolveNotificationIssue(m.notification.operation.Key)
	m.profileDialogs.runtimeConfig = msg.view
	return nil
}

func (m *Model) closeRuntimeConfig() {
	if m.busy {
		m.abortLookup()
	}
	m.profileDialogs.runtimeConfig = runtimeConfigViewer{}
	if m.customizationBackFromPreview() {
		return
	}
	m.form, m.focus = "", "profiles.runtime"
}

func (m *Model) runtimeConfigKey(k tea.KeyPressMsg) tea.Cmd {
	v := &m.profileDialogs.runtimeConfig
	if v.diff != nil && (k.String() == "tab" || k.String() == "shift+tab") {
		return m.cycleRuntimeDiffFocus(k.String() == "shift+tab")
	}
	if v.input.Focused() {
		switch k.String() {
		case "enter":
			v.search()
		case "esc", "tab", "shift+tab":
			v.input.SetValue(v.query)
			v.input.Blur()
		default:
			return v.updateInput(k)
		}
		if v.diff != nil {
			v.diff.focus = runtimeCloseID
		}
		return nil
	}
	switch k.String() {
	case "esc", "q":
		m.closeRuntimeConfig()
	case "enter", "space", " ":
		if v.diff != nil && runtimeDiffModeID(v.diff.focus) {
			if m.workspaceTargetVisible(v.diff.focus) {
				return m.runtimeConfigClick(v.diff.focus)
			}
			return nil
		}
		m.closeRuntimeConfig()
	case "/", "tab", "shift+tab":
		if v.lines != nil && (v.diff == nil || m.workspaceTargetVisible(runtimeSearchID)) {
			if k.String() == "/" {
				v.input.Reset()
			}
			return m.runtimeConfigClick(runtimeSearchID)
		}
	case "n":
		v.jump(1)
	case "N", "shift+n":
		v.jump(-1)
	case "home":
		v.view.SetYOffset(0)
	case "end":
		v.view.SetYOffset(v.view.TotalLineCount())
	case "left", "right":
		if v.diff != nil && runtimeDiffModeID(v.diff.focus) {
			step := 1
			if k.String() == "left" {
				step = -1
			}
			if id := m.runtimeDiffModeTabs().NextFocus(step); m.workspaceTargetVisible(id) {
				v.diff.focus = id
			}
		} else {
			return v.scroll(k)
		}
	default:
		return v.scroll(k)
	}
	return nil
}

func (m *Model) runtimeConfigClick(id string) tea.Cmd {
	v := &m.profileDialogs.runtimeConfig
	switch id {
	case runtimeSearchID:
		if v.diff != nil {
			v.diff.focus = runtimeSearchID
		}
		return v.input.Focus()
	case runtimeCompactID, runtimeRawDiffID:
		v.selectDiffMode(id == runtimeRawDiffID)
	case runtimeCloseID:
		m.closeRuntimeConfig()
	}
	return nil
}

func (m *Model) cycleRuntimeDiffFocus(reverse bool) tea.Cmd {
	v := &m.profileDialogs.runtimeConfig
	order := []string{runtimeSearchID, runtimeCompactID, runtimeRawDiffID, runtimeCloseID}
	order = slices.DeleteFunc(order, func(id string) bool { return !m.workspaceTargetVisible(id) })
	if len(order) == 0 {
		return nil
	}
	i := slices.Index(order, v.diff.focus)
	if reverse {
		if i == -1 {
			i = 0
		}
		i = (i - 1 + len(order)) % len(order)
	} else {
		i = (i + 1) % len(order)
	}
	v.diff.focus = order[i]
	if v.diff.focus == runtimeSearchID {
		return v.input.Focus()
	}
	if v.input.Focused() {
		v.input.SetValue(v.query)
		v.input.Blur()
	}
	return nil
}

func runtimeDiffModeID(id string) bool {
	return id == runtimeCompactID || id == runtimeRawDiffID
}

func (m *Model) runtimeDiffModeTabs() components.Segmented {
	v := &m.profileDialogs.runtimeConfig
	selected := runtimeCompactID
	if v.diff.raw {
		selected = runtimeRawDiffID
	}
	return components.Segmented{
		Items: []components.Segment{
			{ID: runtimeCompactID, Label: m.tr("customization.workspace.compact_diff")},
			{ID: runtimeRawDiffID, Label: m.tr("customization.workspace.raw_diff")},
		},
		Selected: selected, Focused: v.diff.focus, Hovered: m.hover, Plain: m.buttonPlain(),
	}
}

func (m *Model) renderRuntimeConfig(base string) (string, []layout.Region) {
	w, h := m.width, m.modalHeight()
	v := &m.profileDialogs.runtimeConfig
	if m.canFloatDocument() && !v.expanded {
		w, h = min(112, w-12), min(36, h-4)
	}
	if w < 16 || h < 6 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	inner := w - 2*components.DialogPadding
	focusID := runtimeCloseID
	if v.diff != nil {
		focusID = v.diff.focus
	}
	if v.input.Focused() {
		focusID = runtimeSearchID
	}
	close := m.modalButton(runtimeCloseID, m.tr("profiles.close"), components.ButtonSecondary, focusID)
	var modes layout.Block
	if v.diff != nil {
		modes = m.runtimeDiffModeTabs().Layout(inner)
	}
	footer := splitWorkspaceFooter(inner, modes, close)
	footerY := h - 1 - len(footer.Lines)
	if footerY <= 3 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	v.setSize(inner, footerY-3)
	surface := m.newModalSurface(w, h)
	title := m.tr("profiles.runtime_title")
	if previewTitle := m.profileDialogs.customization.viewerTitle; previewTitle != "" {
		title = previewTitle
	}
	surface.Put(components.DialogPadding, 1, layout.Crop(title, inner))
	var hits []layout.Region
	if v.lines != nil {
		status := ""
		if !v.input.Focused() && len(v.matches) > 0 {
			hit := v.matches[v.current]
			status = m.tr("profiles.runtime_match", v.current+1, len(v.matches), hit.line+1, hit.start+1)
		} else if !v.input.Focused() && v.query != "" {
			status = m.tr("profiles.runtime_no_matches")
		}
		status = layout.Crop(status, inner-7)
		fieldWidth := min(inner, components.MaxInputWidth)
		if status != "" {
			fieldWidth = min(fieldWidth, inner-2-ansi.StringWidth(status))
			surface.Put(components.DialogPadding+fieldWidth+2, 2, status)
		}
		v.input.Placeholder = m.tr("profiles.runtime_search")
		field := components.Input(v.input, components.InputOptions{ID: runtimeSearchID, Width: fieldWidth,
			Surface: modalBackground, Compact: true, Focused: v.input.Focused(), Hovered: m.hover == runtimeSearchID})
		hits = surface.PutBlock(components.DialogPadding, 2, field)
	}
	for i, line := range strings.Split(v.documentView(), "\n") {
		surface.Put(components.DialogPadding, 3+i, line)
	}
	hits = append(hits, surface.PutBlock(components.DialogPadding, footerY, footer)...)
	return surface.Render(base), hits
}
