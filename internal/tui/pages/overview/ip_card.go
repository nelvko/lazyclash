package overview

import (
	"cmp"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func overviewIPCard(o View, width int) cardBlock {
	tr := o.Locale.T
	inner := overviewInnerWidth(width)
	available := !o.StateUnavailable && ProxyAvailable(o.Snapshot)
	state := o.ipInfo
	info := state.info
	var updated string
	var notice string
	var fields []overviewField
	switch {
	case !available:
		message := tr("dashboard.ip.unavailable")
		if _, state := o.coreStatus(); state == "OFF" {
			message = tr("dashboard.ip.afterStart")
		}
		notice = theme.Render(message, theme.Muted, theme.Panel, o.Dim)
	case state.failed && !state.loading:
		notice = theme.Render(tr("dashboard.ip.failed"), theme.Warning, theme.Panel, o.Dim)
	case info.IP != "":
		var location []string
		for _, part := range []string{info.Country, info.Region, info.City} {
			if part != "" && !slices.Contains(location, part) {
				location = append(location, part)
			}
		}
		fields = []overviewField{
			{label: tr("dashboard.ip.address"), value: info.IP, color: theme.OverviewAddressColor},
			{label: tr("dashboard.ip.location"), value: cmp.Or(strings.Join(location, " · "), "—")},
			{label: tr("dashboard.ip.isp"), value: cmp.Or(info.ISP, "—")},
			{label: tr("dashboard.ip.asn"), value: cmp.Or(info.ASN, "—")},
		}
		if !state.failed {
			updated = profileview.Age(state.checkedAt, o.Now, o.Locale)
		}
	case state.loading:
		notice = theme.Render(tr("dashboard.ip.loading"), theme.Muted, theme.Panel, o.Dim)
	default:
		notice = theme.Render(tr("dashboard.ip.waiting"), theme.Muted, theme.Panel, o.Dim)
	}
	refresh := overviewControlButton{id: "ip.refresh", label: "↻", enabled: available && !o.Busy}
	if available && state.loading {
		refresh.label = theme.Render(o.probeFrame(), theme.ProxyNodeEmphasizedBlue, theme.Panel, o.Dim)
		// Preserve the focus of a manually refreshed card while its request finishes.
		refresh.enabled = refresh.enabled && o.Focus == refresh.id
		o.Hover = ""
	}
	heading := overviewIPHeading(o, inner, updated, refresh)
	for i, hit := range heading.Targets {
		if hit.ID == refresh.id && refresh.label == "↻" {
			heading.Targets[i] = hit.WithTooltip("header.refresh")
		}
	}
	if notice != "" {
		return overviewEmptyPanel(o, width, heading, overviewTextBlock([]string{notice}, inner), 1)
	}
	columns := 1
	if width >= 44 {
		columns = 2
	}
	lines := overviewFieldGrid(o, fields, inner, columns)
	if height := o.overviewPairedBodyHeight(heading); height > 0 && len(lines) > height {
		// A full-width address fits even unabbreviated IPv6 in the narrowest pair.
		address := fields[0]
		lines = []string{theme.Render(address.label, theme.Muted, theme.Panel, o.Dim), layout.Crop(address.styledValue(o), inner)}
		labelWidth := 0
		for _, field := range fields[1:] {
			labelWidth = max(labelWidth, ansi.StringWidth(field.label))
		}
		for _, field := range fields[1:] {
			label := theme.Render(layout.Pad(field.label, labelWidth+2), theme.Muted, theme.Panel, o.Dim)
			lines = append(lines, label+layout.Crop(field.styledValue(o), inner-labelWidth-2))
		}
	}
	return overviewPanel(o, width, heading, overviewTextBlock(lines, inner), nil)
}

func overviewIPHeading(o View, width int, updated string, refresh overviewControlButton) layout.Block {
	title := overviewHeading(o, o.Locale.T("dashboard.overview.ipInfo"))
	face := overviewButton(o, refresh, components.ButtonCardIcon)
	id := ""
	if refresh.enabled {
		id = refresh.id
	}
	if updated == "" {
		return overviewLabelSlot(o, width, title, face, id, true)
	}
	stamp := theme.Render(updated, theme.Muted, theme.Panel, o.Dim)
	right := stamp + face
	if ansi.StringWidth(right) > width {
		b := overviewLabelSlot(o, width, title, face, id, true)
		b.Append(overviewTextBlock([]string{stamp}, width))
		return b
	}
	// Right-align the timestamp and refresh as a group, but only the button is clickable.
	b := overviewLabelSlot(o, width, title, right, "", true)
	if refresh.enabled {
		w := ansi.StringWidth(face)
		b.Targets = append(b.Targets, layout.Region{ID: id, X: width - w, Y: len(b.Lines) - 1, W: w, H: 1})
	}
	return b
}
