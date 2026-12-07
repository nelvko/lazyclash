package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func (m *Model) providerSearchFieldWidth(width int) int {
	if m.providers.received && m.providers.snapshot.State == "ready" {
		return components.SearchCountFieldWidth(width, len(m.providers.snapshot.Providers))
	}
	return min(components.MaxInputWidth, max(1, width))
}

func (m *Model) providerCount() string {
	p := m.providers
	if !p.received || p.snapshot.State != "ready" {
		return ""
	}
	total := len(p.snapshot.Providers)
	if strings.TrimSpace(p.search.Value()) == "" {
		return m.tr("providers.count", total)
	}
	return m.tr("providers.filtered_count", len(m.filteredProviders()), total)
}

func (m *Model) providersProgress() string {
	p := &m.providers
	if !p.received || p.snapshot.State != "ready" {
		return ""
	}
	var status []string
	if p.pending {
		status = append(status, m.tr("providers.refreshing"))
	}
	if running := p.running(); running > 0 || len(p.queue) > 0 {
		status = append(status, m.tr("providers.progress", running, len(p.queue)))
	}
	return strings.Join(status, " · ")
}

func (m *Model) providersToolbar(width, rows int) layout.Block {
	fieldWidth := m.providerSearchFieldWidth(width)
	b := m.searchField("providers.search", m.providerSearchPlaceholder(), m.providers.search, fieldWidth, false)
	count, status := m.providerCount(), m.providersProgress()
	if count != "" && !components.AppendSearchCount(&b, width, fieldWidth, count, modalBackground) {
		if status != "" {
			count += " · " + status
		}
		status = count
	}
	b.Lines = append(b.Lines, theme.Render(layout.Crop(status, width), theme.Muted, modalBackground, false))
	b.Lines = b.Lines[:min(rows, len(b.Lines))]
	visible := b.Targets[:0]
	for _, target := range b.Targets {
		if clipped, ok := layout.Clip(target, 0, 0, width, len(b.Lines)); ok {
			visible = append(visible, clipped)
		}
	}
	b.Targets = visible
	return b
}

func (m *Model) providerUpdateLabel(provider providerRow) (string, bool) {
	if !provider.updateable {
		return "", false
	}
	label := m.tr("providers.update")
	if strings.EqualFold(provider.VehicleType, "File") {
		label = m.tr("providers.reload")
	}
	update := m.providers.updates[provider.Name]
	busy := update.state == "queued" || update.state == "updating"
	switch update.state {
	case "queued":
		label = m.tr("providers.queued")
	case "updating":
		label = m.tr("providers.updating")
	case "failed":
		label = m.tr("providers.retry")
	}
	return label, !busy && !m.busy && m.providers.active && m.providersVisible()
}

func (m *Model) providerUpdateButton(provider providerRow, width int) string {
	label, enabled := m.providerUpdateLabel(provider)
	// Keep a name cell, the row gutter and the gap beside a complete button.
	// Smaller rows retain keyboard updates instead of an invisible hit target.
	if label == "" || width < ansi.StringWidth(label)+8 {
		return ""
	}
	options := dashboardButtonOptions("provider.update."+provider.Name, m.navigationOptions(), false, modalBackground)
	options.Kind = components.ButtonModalSecondary
	options.Dim, options.Disabled = false, !enabled
	update := m.providers.updates[provider.Name]
	options.Busy = update.state == "queued" || update.state == "updating"
	return components.Button(label, options)
}

func (m *Model) providerRows(provider providerRow, width int) []string {
	id := "provider.row." + provider.Name
	surface := modalBackground
	if m.focus == id {
		surface = theme.Panel
	}
	if m.hover == id {
		surface = theme.HoverBackground
	}
	marker, nextMarker, markerColor := "  ", "  ", theme.Focus
	if m.focus == id {
		marker, nextMarker, markerColor = "› ", "  ", theme.Focus
	}
	button := m.providerUpdateButton(provider, width)
	nameWidth := max(0, width-2)
	if button != "" {
		nameWidth = max(0, nameWidth-ansi.StringWidth(button)-1)
	}
	first := theme.Render(marker, markerColor, surface, false) + theme.Render(layout.Pad(layout.Clean(provider.Name), nameWidth), theme.Foreground, surface, false)
	if button != "" {
		first += theme.Render(" ", theme.Foreground, surface, false) + button
	}
	metadata := []string{layout.Clean(provider.VehicleType)}
	if provider.Behavior != "" {
		metadata = append(metadata, layout.Clean(provider.Behavior))
	}
	if provider.Format != "" {
		metadata = append(metadata, layout.Clean(provider.Format))
	}
	metadata = append(metadata, m.tr("providers.entries."+string(m.providers.kind), provider.Count))
	second := strings.Join(metadata, " · ")
	when := m.tr("providers.unknown_time")
	if !provider.UpdatedAt.IsZero() {
		when = provider.UpdatedAt.Local().Format("2006-01-02 15:04:05")
	}
	third, color := m.tr("providers.updated_at", when), theme.Muted
	update := m.providers.updates[provider.Name]
	switch update.state {
	case "queued":
		third += " · " + m.tr("providers.queued")
	case "updating":
		third += " · " + m.tr("providers.updating")
	case "success":
		third += " · " + m.tr("providers.success")
		color = theme.Success
	case "failed":
		third = m.tr("providers.failed", m.localizeError(update.err))
		color = theme.Error
	default:
		if !provider.updateable {
			third += " · " + m.tr("providers.readonly")
		}
	}
	prefix := theme.Render(nextMarker, markerColor, surface, false)
	return []string{
		theme.Render(layout.Pad(first, width), theme.Foreground, surface, false),
		theme.Render(layout.Pad(prefix+theme.Render(layout.Crop(second, max(0, width-2)), theme.Muted, surface, false), width), theme.Foreground, surface, false),
		theme.Render(layout.Pad(prefix+theme.Render(layout.Crop(layout.Clean(third), max(0, width-2)), color, surface, false), width), theme.Foreground, surface, false),
	}
}

type providerBodyWindow struct {
	layout.Block
	start, total, prefix int
}

func (m *Model) providersBodyWindow(width, start, height int) providerBodyWindow {
	p := m.providers
	list := m.filteredProviders()
	if len(list) == 0 {
		o := components.EmptyStateOptions{Title: m.tr("providers.none." + string(p.kind)), Surface: modalBackground}
		switch {
		case !m.providersSupported(p.kind):
			o.Title = m.tr("providers.unsupported")
		case !p.received:
			o.Title = m.tr("providers.loading")
		case p.snapshot.State == "stopped" || p.snapshot.State == "uninstalled":
			o.Title = m.tr("providers.core_idle." + string(p.kind))
		case p.snapshot.State == "unsupported":
			o.Title = m.tr("providers.unsupported")
		case p.err != nil || p.snapshot.Error != "" || p.snapshot.State != "ready":
			o.Title, o.Error = m.tr("empty.providers.read_failed"), true
			o.Detail = m.locale.Diagnostic(p.snapshot.Error, p.snapshot.Diagnostic)
			if p.err != nil {
				o.Detail = m.localizeError(p.err)
			}
			if o.Detail == "" {
				o.Detail = m.tr("providers.unavailable")
			}
			o.ActionID, o.ActionLabel = "providers.reload", m.tr("providers.retry")
			o.ActionKind = components.ButtonModalSecondary
			o.InlineAction, o.Disabled = true, p.pending || !p.active
		case len(p.snapshot.Providers) > 0:
			o.Title = m.tr("providers.no_matches." + string(p.kind))
		}
		if height < 0 {
			height = p.bodyBounds.H
			if height <= 0 {
				h := m.height
				if m.width >= 110 && h >= 30 {
					h = min(34, h-4)
				}
				height = max(1, h-12)
			}
		}
		b := m.emptyState(width, height, o)
		return providerBodyWindow{Block: b, total: len(b.Lines), prefix: len(b.Lines)}
	}
	var b layout.Block
	add := func(value, color string) {
		b.Lines = append(b.Lines, strings.Split(layout.Wrap(theme.Render(layout.Clean(value), color, modalBackground, false), max(1, width)), "\n")...)
	}
	if p.err != nil {
		add(m.localizeError(p.err), theme.Error)
	} else if p.snapshot.Error != "" {
		add(m.locale.Diagnostic(p.snapshot.Error, p.snapshot.Diagnostic), theme.Error)
	}
	prefix := len(b.Lines)
	total := prefix + len(list)*4 - 1
	if height < 0 {
		start, height = 0, total
	} else {
		start = max(0, min(start, max(0, total-height)))
	}
	end := min(total, start+height)
	leading := b.Lines
	b.Lines = nil
	for index := max(0, start); index < min(prefix, end); index++ {
		b.Lines = append(b.Lines, leading[index])
	}
	for index, provider := range list {
		row := prefix + index*4
		label, enabled := m.providerUpdateLabel(provider)
		if enabled && width >= ansi.StringWidth(label)+8 {
			// Buttons have a two-cell focus gutter and one cell of face padding
			// on either side, in both color and plain modes. Geometry needs no ANSI.
			buttonWidth := ansi.StringWidth(label) + 4
			b.Targets = append(b.Targets, layout.Region{ID: "provider.update." + provider.Name, X: max(0, width-buttonWidth), Y: row, W: buttonWidth, H: 1})
		}
		b.Targets = append(b.Targets, layout.Region{ID: "provider.row." + provider.Name, Y: row, W: width, H: 3})
		if row >= end || row+4 <= start {
			continue
		}
		if row+3 > start {
			for offset, line := range m.providerRows(provider, width) {
				if row+offset >= start && row+offset < end {
					b.Lines = append(b.Lines, line)
				}
			}
		}
		if index < len(list)-1 && row+3 >= start && row+3 < end {
			b.Lines = append(b.Lines, theme.Render(strings.Repeat("─", max(0, width)), theme.Divider, modalBackground, false))
		}
	}
	return providerBodyWindow{Block: b, start: start, total: total, prefix: prefix}
}

// Shared by the page header and update-all action guards.
func (m *Model) providersCanUpdateAll() bool {
	if !m.providersVisible() || !m.providers.active || !m.providers.received || m.providers.snapshot.State != "ready" || m.providers.running() > 0 || len(m.providers.queue) > 0 {
		return false
	}
	for _, provider := range m.providers.snapshot.Providers {
		update := m.providers.updates[provider.Name]
		if provider.updateable && update.state != "queued" && update.state != "updating" {
			return true
		}
	}
	return false
}

// The provider viewport is separate from the effective-rule list underneath it.
func (m *Model) renderProviders(base string) (string, []layout.Region) {
	view, hits := m.layoutProviderPanel(base)
	p := &m.providers
	if p.open && len(p.controls) > 0 && !p.hasControl(m.focus) {
		// A resize or fresh observation can remove the focused editor or retry.
		p.search.Blur()
		p.editing = false
		m.focus = "providers.back"
		switch {
		case p.hasControl("providers.reload"):
			m.focus = "providers.reload"
		case p.hasControl("providers.search"):
			m.focus = "providers.search"
		}
		return m.layoutProviderPanel(base)
	}
	return view, hits
}

func (m *Model) layoutProviderPanel(base string) (string, []layout.Region) {
	p := &m.providers
	w, h := m.width, m.modalHeight()
	if m.canFloatDocument() {
		w, h = min(96, w-12), min(34, h-4)
	}
	surface := m.newModalSurface(w, h)
	p.bounds = surface.bounds
	p.controls, p.rowTargets = nil, nil
	p.bodyBounds = layout.Region{}
	if w <= 0 || h <= 0 {
		return surface.render(base), nil
	}
	inner, inset := w-2*modalBodyInset, modalBodyInset
	bodyY, bodyH := 8, h-11
	closeY := h - 2
	var hits []layout.Region
	compact := w < 24 || h < 12 || h < 15 && (p.snapshot.State != "ready" || p.err != nil || p.snapshot.Error != "")
	if compact {
		// Keep the body available for the status and diagnosis near the minimum size.
		inset = min(1, (w-1)/2)
		inner = w - 2*inset
		bodyY, closeY = 1, h-1
		surface.put(inset, 0, layout.Crop(m.providerTitle(), inner))
		if h >= 5 && inner >= 10 && p.snapshot.State == "ready" && len(p.snapshot.Providers) > 0 {
			components.ResizeInput(&p.search, components.SearchInputWidth(inner))
			input := p.search
			input.Placeholder = m.providerSearchPlaceholder()
			search := components.InputField(input, components.InputFieldOptions{
				ID: "providers.search", ClearID: "providers.clear", Width: inner, Surface: modalBackground,
				Compact: true, Focused: m.focus == "providers.search", Hovered: m.hover == "providers.search",
				ClearFocused: m.focus == "providers.clear", ClearHovered: m.hover == "providers.clear",
			})
			surface.put(inset, bodyY, layout.Crop(search.Lines[0], inner))
			for _, target := range search.Targets {
				target.X += inset
				target.Y += bodyY
				hits = append(hits, surface.screen(target))
			}
			bodyY++
		}
		bodyH = max(0, closeY-bodyY)
	} else {
		allEnabled := m.providersCanUpdateAll()
		all := components.Button(m.tr("providers.update_all"), components.ButtonOptions{Kind: components.ButtonPrimary, Surface: modalBackground,
			Focused: m.focus == "providers.all", Hovered: m.hover == "providers.all", Disabled: !allEnabled, Plain: m.buttonPlain()})
		allWidth := min(inner, ansi.StringWidth(all))
		surface.put(inset, 1, layout.Crop(m.providerTitle(), max(1, inner-allWidth-2)))
		surface.put(w-inset-allWidth, 1, layout.Crop(all, allWidth))
		if allEnabled {
			hits = append(hits, surface.screen(layout.Region{ID: "providers.all", X: w - inset - allWidth, Y: 1, W: allWidth, H: 1}))
		}
		components.ResizeInput(&p.search, components.SearchInputWidth(m.providerSearchFieldWidth(inner)))
		search := m.providersToolbar(inner, 4)
		for i, line := range search.Lines {
			surface.put(inset, 3+i, layout.Pad(line, inner))
		}
		for _, target := range search.Targets {
			target.X += inset
			target.Y += 3
			hits = append(hits, surface.screen(target))
		}
		surface.divider(7)
		surface.divider(h - 3)
	}
	// Mouse hits put the nested clear button first. Keyboard visits the editor first.
	for _, hit := range hits {
		if hit.ID != "providers.clear" {
			p.controls = append(p.controls, hit)
		}
	}
	for _, hit := range hits {
		if hit.ID == "providers.clear" {
			p.controls = append(p.controls, hit)
		}
	}
	p.bodyBounds = surface.screen(layout.Region{X: inset, Y: bodyY, W: inner, H: bodyH})
	resized := p.viewport.Width() != inner || p.viewport.Height() != bodyH
	p.viewport.SetWidth(inner)
	p.viewport.SetHeight(bodyH)
	var doc providerBodyWindow
	if bodyH > 0 {
		doc = m.providersBodyWindow(inner, 0, -1)
	}
	p.rowTargets = doc.Targets
	p.viewport.SetContent(strings.Join(doc.Lines, "\n"))
	if len(m.filteredProviders()) == 0 {
		p.viewport.GotoTop()
	}
	if resized && (strings.HasPrefix(m.focus, "provider.row.") || strings.HasPrefix(m.focus, "provider.update.")) {
		m.revealProvider()
	}
	for i, line := range strings.Split(p.viewport.View(), "\n") {
		if i >= bodyH {
			break
		}
		surface.put(inset, bodyY+i, layout.Pad(line, inner))
	}
	for _, target := range doc.Targets {
		target.X += p.bodyBounds.X
		target.Y += p.bodyBounds.Y - p.viewport.YOffset()
		p.controls = append(p.controls, target)
		if clipped, ok := layout.Clip(target, p.bodyBounds.X, p.bodyBounds.Y, inner, bodyH); ok {
			hits = append(hits, clipped)
		}
	}
	back := m.modalButton("providers.back", m.tr("providers.close"), components.ButtonSecondary, m.focus)
	closeHits := surface.putBlock(inset, closeY, renderFooterButtons(inner, back))
	hits, p.controls = append(hits, closeHits...), append(p.controls, closeHits...)
	if bodyH > 0 && p.viewport.TotalLineCount() > bodyH {
		surface.put(w-modalPaddingX, bodyY+bodyH-1, theme.Render("↕", theme.Info, modalBackground, false))
	}
	return surface.render(base), hits
}
