package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

func (m *Model) providerSearchFieldWidth(width int) int {
	if m.providers.received && m.providers.snapshot.State == "ready" {
		return searchCountFieldWidth(width, len(m.providers.snapshot.Providers))
	}
	return min(inputFieldMaxWidth, max(1, width))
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

func (m *Model) providersToolbar(width, rows int) dashboardBlock {
	fieldWidth := m.providerSearchFieldWidth(width)
	b := m.searchField("providers.search", m.providerSearchPlaceholder(), m.providers.search, fieldWidth, false)
	count, status := m.providerCount(), m.providersProgress()
	if count != "" && !appendSearchCount(&b, width, fieldWidth, count, modalBackground) {
		if status != "" {
			count += " · " + status
		}
		status = count
	}
	b.lines = append(b.lines, themed(cellCrop(status, width), muted, modalBackground, false))
	b.lines = b.lines[:min(rows, len(b.lines))]
	visible := b.targets[:0]
	for _, target := range b.targets {
		if clipped, ok := clipRegion(target, 0, 0, width, len(b.lines)); ok {
			visible = append(visible, clipped)
		}
	}
	b.targets = visible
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
	options.Dim, options.Disabled = false, !enabled
	update := m.providers.updates[provider.Name]
	options.Busy = update.state == "queued" || update.state == "updating"
	return renderButton(label, options)
}

func (m *Model) providerRows(provider providerRow, width int) []string {
	id := "provider.row." + provider.Name
	surface := modalBackground
	if m.focus == id {
		surface = panel
	}
	if m.hover == id {
		surface = hoverBackground
	}
	marker, nextMarker, markerColor := "  ", "  ", focus
	if m.focus == id {
		marker, nextMarker, markerColor = "› ", "  ", focus
	}
	button := m.providerUpdateButton(provider, width)
	nameWidth := max(0, width-2)
	if button != "" {
		nameWidth = max(0, nameWidth-ansi.StringWidth(button)-1)
	}
	first := themed(marker, markerColor, surface, false) + themed(cellPad(clean(provider.Name), nameWidth), text, surface, false)
	if button != "" {
		first += themed(" ", text, surface, false) + button
	}
	metadata := []string{clean(provider.VehicleType)}
	if provider.Behavior != "" {
		metadata = append(metadata, clean(provider.Behavior))
	}
	if provider.Format != "" {
		metadata = append(metadata, clean(provider.Format))
	}
	metadata = append(metadata, m.tr("providers.entries."+string(m.providers.kind), provider.Count))
	second := strings.Join(metadata, " · ")
	when := m.tr("providers.unknown_time")
	if !provider.UpdatedAt.IsZero() {
		when = provider.UpdatedAt.Local().Format("2006-01-02 15:04:05")
	}
	third, color := m.tr("providers.updated_at", when), muted
	update := m.providers.updates[provider.Name]
	switch update.state {
	case "queued":
		third += " · " + m.tr("providers.queued")
	case "updating":
		third += " · " + m.tr("providers.updating")
	case "success":
		third += " · " + m.tr("providers.success")
		color = success
	case "failed":
		third = m.tr("providers.failed", m.localizeError(update.err))
		color = errorColor
	default:
		if !provider.updateable {
			third += " · " + m.tr("providers.readonly")
		}
	}
	prefix := themed(nextMarker, markerColor, surface, false)
	return []string{
		themed(cellPad(first, width), text, surface, false),
		themed(cellPad(prefix+themed(cellCrop(second, max(0, width-2)), muted, surface, false), width), text, surface, false),
		themed(cellPad(prefix+themed(cellCrop(clean(third), max(0, width-2)), color, surface, false), width), text, surface, false),
	}
}

func (m *Model) providersBodyWindow(width, start, height int) ruleBodyWindow {
	p := m.providers
	list := m.filteredProviders()
	if len(list) == 0 {
		o := emptyStateOptions{Title: m.tr("providers.none." + string(p.kind)), Surface: modalBackground}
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
		return ruleBodyWindow{dashboardBlock: b, total: len(b.lines), prefix: len(b.lines)}
	}
	var b dashboardBlock
	add := func(value, color string) {
		b.lines = append(b.lines, strings.Split(wrapText(themed(clean(value), color, modalBackground, false), max(1, width)), "\n")...)
	}
	if p.err != nil {
		add(m.localizeError(p.err), errorColor)
	} else if p.snapshot.Error != "" {
		add(m.locale.Diagnostic(p.snapshot.Error, p.snapshot.Diagnostic), errorColor)
	}
	prefix := len(b.lines)
	total := prefix + len(list)*4 - 1
	if height < 0 {
		start, height = 0, total
	} else {
		start = max(0, min(start, max(0, total-height)))
	}
	end := min(total, start+height)
	leading := b.lines
	b.lines = nil
	for index := max(0, start); index < min(prefix, end); index++ {
		b.lines = append(b.lines, leading[index])
	}
	for index, provider := range list {
		row := prefix + index*4
		label, enabled := m.providerUpdateLabel(provider)
		if enabled && width >= ansi.StringWidth(label)+8 {
			// Buttons have a two-cell focus gutter and one cell of face padding
			// on either side, in both color and plain modes. Geometry needs no ANSI.
			buttonWidth := ansi.StringWidth(label) + 4
			b.targets = append(b.targets, hitRegion{ID: "provider.update." + provider.Name, X: max(0, width-buttonWidth), Y: row, W: buttonWidth, H: 1})
		}
		b.targets = append(b.targets, hitRegion{ID: "provider.row." + provider.Name, Y: row, W: width, H: 3})
		if row >= end || row+4 <= start {
			continue
		}
		if row+3 > start {
			for offset, line := range m.providerRows(provider, width) {
				if row+offset >= start && row+offset < end {
					b.lines = append(b.lines, line)
				}
			}
		}
		if index < len(list)-1 && row+3 >= start && row+3 < end {
			b.lines = append(b.lines, themed(strings.Repeat("─", max(0, width)), divider, modalBackground, false))
		}
	}
	return ruleBodyWindow{dashboardBlock: b, start: start, total: total, prefix: prefix}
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
func (m *Model) renderProviders(base string) (string, []hitRegion) {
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

func (m *Model) layoutProviderPanel(base string) (string, []hitRegion) {
	p := &m.providers
	w, h := m.width, m.height
	if m.canFloatDocument() {
		w, h = min(96, w-12), min(34, h-4)
	}
	surface := m.newModalSurface(w, h)
	p.bounds = surface.bounds
	p.controls, p.rowTargets = nil, nil
	p.bodyBounds = hitRegion{}
	if w <= 0 || h <= 0 {
		return surface.render(base), nil
	}
	button := func(id, label string, disabled, primary bool) string {
		kind := buttonSecondary
		if primary {
			kind = buttonPrimary
		}
		return renderButton(label, buttonOptions{Kind: kind, Surface: modalBackground, Focused: m.focus == id,
			Hovered: m.hover == id, Disabled: disabled, Plain: m.buttonPlain()})
	}
	close := button("providers.back", m.tr("providers.close"), false, false)
	inner, inset := w-2*modalBodyInset, modalBodyInset
	bodyY, bodyH := 8, h-12
	closeY := h - 2
	var hits []hitRegion
	compact := w < 24 || h < 13 || h < 16 && (p.snapshot.State != "ready" || p.err != nil || p.snapshot.Error != "")
	if compact {
		// Keep the body available for the status and diagnosis near the minimum size.
		inset = min(1, (w-1)/2)
		inner = w - 2*inset
		bodyY, closeY = 1, h-1
		surface.put(inset, 0, cellCrop(m.providerTitle(), inner))
		if h >= 5 && inner >= 10 && p.snapshot.State == "ready" && len(p.snapshot.Providers) > 0 {
			resizeSearchInput(&p.search, searchInputWidth(inner))
			input := p.search
			input.Placeholder = m.providerSearchPlaceholder()
			search := renderInputField(input, inputFieldOptions{
				ID: "providers.search", ClearID: "providers.clear", Width: inner, Surface: modalBackground,
				Compact: true, Focused: m.focus == "providers.search", Hovered: m.hover == "providers.search",
				ClearFocused: m.focus == "providers.clear", ClearHovered: m.hover == "providers.clear",
			})
			surface.put(inset, bodyY, cellCrop(search.lines[0], inner))
			for _, target := range search.targets {
				target.X += inset
				target.Y += bodyY
				hits = append(hits, surface.screen(target))
			}
			bodyY++
		}
		bodyH = max(0, closeY-bodyY)
	} else {
		allEnabled := m.providersCanUpdateAll()
		all := button("providers.all", m.tr("providers.update_all"), !allEnabled, true)
		allWidth := min(inner, ansi.StringWidth(all))
		surface.put(inset, 1, cellCrop(m.providerTitle(), max(1, inner-allWidth-2)))
		surface.put(w-inset-allWidth, 1, cellCrop(all, allWidth))
		if allEnabled {
			hits = append(hits, surface.screen(hitRegion{ID: "providers.all", X: w - inset - allWidth, Y: 1, W: allWidth, H: 1}))
		}
		resizeSearchInput(&p.search, searchInputWidth(m.providerSearchFieldWidth(inner)))
		search := m.providersToolbar(inner, 4)
		for i, line := range search.lines {
			surface.put(inset, 3+i, cellPad(line, inner))
		}
		for _, target := range search.targets {
			target.X += inset
			target.Y += 3
			hits = append(hits, surface.screen(target))
		}
		surface.divider(7)
		surface.divider(h - 4)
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
	p.bodyBounds = surface.screen(hitRegion{X: inset, Y: bodyY, W: inner, H: bodyH})
	resized := p.viewport.Width() != inner || p.viewport.Height() != bodyH
	p.viewport.SetWidth(inner)
	p.viewport.SetHeight(bodyH)
	var doc ruleBodyWindow
	if bodyH > 0 {
		doc = m.providersBodyWindow(inner, 0, -1)
	}
	p.rowTargets = doc.targets
	p.viewport.SetContent(strings.Join(doc.lines, "\n"))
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
		surface.put(inset, bodyY+i, cellPad(line, inner))
	}
	for _, target := range doc.targets {
		target.X += p.bodyBounds.X
		target.Y += p.bodyBounds.Y - p.viewport.YOffset()
		p.controls = append(p.controls, target)
		if clipped, ok := clipRegion(target, p.bodyBounds.X, p.bodyBounds.Y, inner, bodyH); ok {
			hits = append(hits, clipped)
		}
	}
	closeWidth := min(inner, ansi.StringWidth(close))
	surface.put(w-inset-closeWidth, closeY, cellCrop(close, closeWidth))
	closeHit := surface.screen(hitRegion{ID: "providers.back", X: w - inset - closeWidth, Y: closeY, W: closeWidth, H: 1})
	hits, p.controls = append(hits, closeHit), append(p.controls, closeHit)
	if room := inner - closeWidth - 2; !compact && room > 0 {
		surface.put(modalBodyInset, h-2, helpText(m.providersFooterHelp(room), modalBackground, false))
	}
	if bodyH > 0 && p.viewport.TotalLineCount() > bodyH {
		surface.put(w-modalPaddingX, bodyY+bodyH-1, themed("↕", info, modalBackground, false))
	}
	return surface.render(base), hits
}
