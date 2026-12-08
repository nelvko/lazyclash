package tui

import (
	"strings"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

const (
	runtimeSearchID = "runtime-config.search"
	runtimeCloseID  = "runtime-config.close"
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
		return nil
	}
	switch k.String() {
	case "esc", "q", "enter", "space", " ":
		m.closeRuntimeConfig()
	case "/", "tab", "shift+tab":
		if v.lines != nil {
			if k.String() == "/" {
				v.input.Reset()
			}
			return v.input.Focus()
		}
	case "n":
		v.jump(1)
	case "N", "shift+n":
		v.jump(-1)
	case "home":
		v.view.SetYOffset(0)
	case "end":
		v.view.SetYOffset(v.view.TotalLineCount())
	default:
		return v.scroll(k)
	}
	return nil
}

func (m *Model) renderRuntimeConfig(base string) (string, []layout.Region) {
	w, h := m.width, m.modalHeight()
	if m.canFloatDocument() {
		w, h = min(112, w-12), min(36, h-4)
	}
	if w < 16 || h < 6 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	inner := w - 2*components.DialogPadding
	v := &m.profileDialogs.runtimeConfig
	v.setSize(inner, h-5)
	surface := m.newModalSurface(w, h)
	title := m.tr("profiles.runtime_title")
	if previewTitle := m.profileDialogs.customization.viewerTitle; previewTitle != "" {
		title = previewTitle
	}
	surface.Put(components.DialogPadding, 1, layout.Crop(title, inner))
	var hits []layout.Region
	focusID := runtimeCloseID
	if v.lines != nil {
		status := ""
		if v.input.Focused() {
			focusID = runtimeSearchID
		} else if len(v.matches) > 0 {
			hit := v.matches[v.current]
			status = m.tr("profiles.runtime_match", v.current+1, len(v.matches), hit.line+1, hit.start+1)
		} else if v.query != "" {
			status = m.tr("profiles.runtime_no_matches")
		}
		status = layout.Crop(status, inner-7)
		fieldWidth := min(inner, components.MaxInputWidth)
		if status != "" {
			fieldWidth = min(fieldWidth, inner-2-ansi.StringWidth(status))
			surface.Put(components.DialogPadding+fieldWidth+2, 2, status)
		}
		v.input.Placeholder = m.tr("profiles.runtime_search")
		field := components.InputField(v.input, components.InputFieldOptions{ID: runtimeSearchID, Width: fieldWidth,
			Surface: modalBackground, Compact: true, Focused: v.input.Focused(), Hovered: m.hover == runtimeSearchID})
		hits = surface.PutBlock(components.DialogPadding, 2, field)
	}
	for i, line := range strings.Split(v.documentView(), "\n") {
		surface.Put(components.DialogPadding, 3+i, line)
	}
	footer := components.FooterButtons(inner, m.modalButton(runtimeCloseID, m.tr("profiles.close"), components.ButtonSecondary, focusID))
	hits = append(hits, surface.PutBlock(components.DialogPadding, h-2, footer)...)
	return surface.Render(base), hits
}
