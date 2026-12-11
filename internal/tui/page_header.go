package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/internal/providers"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	proxies "github.com/nelvko/lazyclash/internal/tui/pages/proxies"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const profileUpdateAllIcon = "↻"
const profileRuntimeIcon = "▤"

type headerAction struct {
	id, label, compact string
	enabled            bool
}

type pageHeader struct {
	coreStatusInBody bool
	summary          string
	compactSummary   string
	titleAction      headerAction
	modes            components.Segmented
	actions          []headerAction
}

func (h pageHeader) owns(id string) bool {
	if id == "" {
		return false
	}
	if h.titleAction.id == id {
		return true
	}
	if h.modes.Contains(id) {
		return true
	}
	for _, action := range h.actions {
		if action.id == id {
			return true
		}
	}
	return false
}

func (h pageHeader) enabled(id string) bool {
	if id == "" {
		return false
	}
	if h.titleAction.id == id {
		return h.titleAction.enabled
	}
	if h.modes.Contains(id) {
		return !h.modes.Disabled
	}
	for _, action := range h.actions {
		if action.id == id {
			return action.enabled
		}
	}
	return false
}

func (m *Model) pageHeader() pageHeader {
	tr := m.tr
	h := pageHeader{}
	switch m.page {
	case "settings":
		if m.settings.Shortcut == "settings.network" {
			h.actions = []headerAction{{"network.returnOverview", tr("dashboard.website.back"), "‹", !m.quitting}}
		}
	case "proxies":
		frame := m.proxyFrame()
		if m.width >= proxies.ModeHeaderMinWidth {
			h.modes = frame.ModeControl()
		}
		if frame.CanCollapseAll() {
			h.titleAction = headerAction{id: "proxies.collapse_all", label: tr("proxies.collapse_all"), enabled: !m.quitting}
		}
		h.actions = append(h.actions, headerAction{"proxies.providers", tr("providers.title.proxies"), "≡", m.canOpenProviders(providers.Proxies)})
	case "profiles":
		if m.snapshot.ConfigReady {
			h.actions = append(h.actions, headerAction{"profiles.runtime", tr("profiles.runtime_title"), profileRuntimeIcon, !m.quitting})
		}
		if profileview.HasSaved(m.snapshot.Profiles) && !m.profilesNeedCore() {
			h.actions = append(h.actions, headerAction{"profiles.update-all", tr("tooltip.updateProfiles"), profileUpdateAllIcon, true})
		}
		if _, ok := m.backend.(customizationBackend); ok && m.snapshotReady {
			h.actions = append(h.actions, headerAction{profileGlobalOverrideAction, tr("customization.global_menu"), tr("customization.scope.global"), !m.quitting})
		}
	case "connections":
		h.summary, h.compactSummary = m.connectionTotals(false), m.connectionTotals(true)
		pause, compact := tr("connections.pause"), "Ⅱ"
		if m.connections.capture.Paused() {
			pause, compact = tr("connections.resume"), "▶"
		}
		bulk := headerAction{"conn.close-all", tr("connections.close_all"), "×", !m.connections.confirming && m.canCloseAllConnections()}
		if m.connections.closedView {
			bulk = headerAction{"conn.clear-history", tr("connections.clear_history"), "⌫", m.canClearConnectionHistory()}
		}
		h.actions = []headerAction{{"conn.pause", pause, compact, m.canPauseConnections()}, bulk}
	case "rules":
		h.actions = []headerAction{{"rules.providers", tr("providers.title.rules"), "≡", m.canOpenProviders(providers.Rules)}}
	case "logs":
		follow, compact := tr("logs.pause_display"), "Ⅱ"
		if m.logs.Paused() {
			follow, compact = tr("logs.resume_display"), "▶"
		}
		h.actions = []headerAction{{"logs.clear", tr("logs.clear"), "×", m.logs.CanClear()}, {"logs.follow", follow, compact, m.logs.CanPause(m.logStreamAvailable())}}
		switch id, label := m.corePageAction(); id {
		case "card.install":
			if !m.snapshotStale && !m.installPlatformUnavailable() {
				h.actions = append(h.actions, headerAction{id, label, "↓", !m.quitting})
			}
		case "core.start":
			if corestatus.ControlIssue(m.snapshot, m.locale) == "" {
				h.actions = append(h.actions, headerAction{id, label, "▶", !m.quitting})
			}
		}
		if m.logs.Paused() && m.logs.FrozenCount() > 0 {
			h.summary = tr("header.paused")
		}
	}
	return h
}

func renderPageTitleAction(o dashboardOptions) string {
	action := o.Header.titleAction
	if action.id == "" {
		return ""
	}
	options := dashboardButtonOptions(action.id, o, false, theme.Background)
	options.Kind, options.Compact, options.Disabled = components.ButtonText, true, !action.enabled || o.Busy
	return components.Button(action.label, options)
}

func renderHeaderButton(o dashboardOptions, action headerAction, label string, minWidth int) string {
	options := dashboardButtonOptions(action.id, o, false, theme.Background)
	options.Disabled = !action.enabled || o.Busy
	options.Width = minWidth
	switch action.id {
	case "profiles.runtime", "profiles.update-all":
		label = action.compact
		options.Kind = components.ButtonText
		options.Bold = true
		options.Width = 3
		if o.Width < 36 && o.Header.owns(profileGlobalOverrideAction) {
			options.Kind, options.Width = components.ButtonInlineIcon, 0
		}
	case profileGlobalOverrideAction:
		options.Kind, options.Compact, options.TextColor = components.ButtonText, true, theme.Muted
		label = action.label
		// Reserve room for both one-cell header icons with face padding.
		// Keep this label and its right edge stable whether they are present or not.
		if ansi.StringWidth(label)+3+2*3 > o.Width-4 {
			label = action.compact
		}
	case "card.install", "core.start":
		options.Kind = components.ButtonPrimary
	case "conn.pause", "logs.clear", "logs.follow":
		options.Kind = components.ButtonSubtle
	case "conn.close-all":
		options.Kind = components.ButtonDanger
	}
	return components.Button(label, options)
}

func (action headerAction) target(x, y, width int, compact bool) layout.Region {
	hit := layout.Region{ID: action.id, X: x, Y: y, W: width, H: 1}
	if action.id == profileGlobalOverrideAction {
		hit = hit.WithTooltip("customization.scope.global_description")
		hit.Tooltip.OnFocus = false
	} else if compact || action.id == "profiles.runtime" || action.id == "profiles.update-all" {
		hit.Tooltip = layout.Tooltip{Owner: hit.ID, Text: action.label, OnFocus: true}
	}
	return hit
}

// On small terminals actions get their own header row. They remain outside the
// scrolling body, with compact labels when the full labels do not fit.
func renderPageHeader(o dashboardOptions, g dashboardLayout, titleX, titleWidth int) (string, int, int, []layout.Region) {
	h := o.Header
	if modes := h.modes.Layout(g.headerWidth); len(modes.Lines) > 0 {
		return renderProxyModeHeader(o, g, titleX+titleWidth+2, modes)
	}
	y, left := g.headerY, titleX+titleWidth+2
	if o.Width < 70 && o.Page != "overview" {
		y, left = g.headerY+1, g.headerX
	}
	right := g.headerX + g.headerWidth
	available := max(0, right-left)
	// Keep the neighboring action in place even when translated labels
	// for Pause and Resume occupy different numbers of cells.
	pauseWidth := 0
	if h.owns("conn.pause") {
		pauseWidth = max(ansi.StringWidth(o.Locale.T("connections.pause")), ansi.StringWidth(o.Locale.T("connections.resume")))
	} else if h.owns("logs.follow") {
		pauseWidth = max(ansi.StringWidth(o.Locale.T("logs.pause_display")), ansi.StringWidth(o.Locale.T("logs.resume_display")))
	}
	squeeze := false
	compactLabels := false
	buttons := func(compact bool) ([]string, int) {
		compactLabels = compact
		var values []string
		total := 0
		for _, action := range h.actions {
			label := action.label
			if compact {
				label = action.compact
			}
			if squeeze && ansi.StringWidth(label) > 1 {
				label = string([]rune(label)[0])
			}
			minWidth := 0
			if !compact && (action.id == "conn.pause" || action.id == "logs.follow") {
				minWidth = pauseWidth
			}
			value := renderHeaderButton(o, action, label, minWidth)
			values = append(values, value)
			total += ansi.StringWidth(value)
		}
		return values, total
	}
	values, width := buttons(false)
	if width > available {
		values, width = buttons(true)
	}
	if width > available {
		squeeze = true
		values, width = buttons(true)
	}
	for width > available && len(h.actions) > 1 {
		h.actions = h.actions[1:]
		values, width = buttons(true)
	}
	if h.compactSummary != "" && ansi.StringWidth(h.summary)+width+2 > available {
		h.summary = h.compactSummary
		if ansi.StringWidth(h.summary)+width+2 > available {
			values, width = buttons(true)
		}
	}
	var hits []layout.Region
	x := max(left, right-width)
	for i, action := range h.actions {
		w := ansi.StringWidth(values[i])
		if action.enabled && !o.Busy {
			hits = append(hits, action.target(x, y, w, compactLabels))
		}
		x += w
	}
	value := strings.Join(values, "")
	if h.summary != "" {
		summaryWidth := available - width
		if width > 0 {
			summaryWidth -= 2
		}
		if summaryWidth >= ansi.StringWidth(h.summary) {
			prefix := theme.Render(h.summary, theme.Muted, theme.Background, o.Dim)
			if width > 0 {
				prefix += theme.Render("  ", theme.Foreground, theme.Background, o.Dim)
			}
			value = prefix + value
		}
	}
	return value, max(left, right-ansi.StringWidth(value)), y, hits
}

// Align the mode choices and provider action at the right, with a fixed gap
// between the two groups. Smaller terminals use a dedicated header row.
func renderProxyModeHeader(o dashboardOptions, g dashboardLayout, left int, modes layout.Block) (string, int, int, []layout.Region) {
	h := o.Header
	compactLabels := false
	renderActions := func(compact bool) []string {
		compactLabels = compact
		var values []string
		for _, action := range h.actions {
			label := action.label
			if compact {
				label = action.compact
			}
			values = append(values, renderHeaderButton(o, action, label, 0))
		}
		return values
	}
	actions := renderActions(false)
	modeWidth := ansi.StringWidth(modes.Lines[0])
	actionWidth := ansi.StringWidth(strings.Join(actions, ""))
	y, right := g.headerY, g.headerX+g.headerWidth
	gap := 4
	if g.headerHeight == g.headerY+1 && modeWidth+gap+actionWidth > right-left {
		// A short header has no spare action row. Compact the labels before
		// wrapping, so the controls cannot land on its separator or body.
		actions = renderActions(true)
		actionWidth = ansi.StringWidth(strings.Join(actions, ""))
	}
	if modeWidth+gap+actionWidth > right-left {
		y, left = g.headerY+1, g.headerX
	}
	if modeWidth+gap+actionWidth > right-left {
		actions = renderActions(true)
		actionWidth = ansi.StringWidth(strings.Join(actions, ""))
	}
	left = max(left, right-modeWidth-gap-actionWidth)
	hits := modes.Targets
	for i := range hits {
		hits[i].X += left
		hits[i].Y += y
	}
	x := left + modeWidth + gap
	for i, action := range h.actions {
		w := ansi.StringWidth(actions[i])
		if action.enabled && !o.Busy {
			hits = append(hits, action.target(x, y, w, compactLabels))
		}
		x += w
	}
	modes.Lines[0] += theme.Render(strings.Repeat(" ", gap), theme.Foreground, theme.Background, o.Dim) + strings.Join(actions, "")
	return strings.Join(modes.Lines, "\n"), left, y, hits
}
