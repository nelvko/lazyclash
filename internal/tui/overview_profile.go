package tui

import (
	"time"

	"github.com/charmbracelet/x/ansi"
)

func overviewProfileCard(o dashboardOptions, width int) dashboardBlock {
	tr := o.Locale.T
	s := &o.Snapshot
	inner := overviewInnerWidth(width)
	name := snapshotProfileName(*s, s.Applied, o.Locale)
	lines := []string{overviewHeading(o, clean(name))}
	heading := overviewLabelControl(o, inner, overviewHeading(o, tr("dashboard.profile.title")), overviewControlButton{
		id: "card.profiles", label: tr("dashboard.overview.profilesAction"), enabled: !o.Busy,
	}, buttonText)
	if s.Applied == "" {
		return overviewEmptyPanel(o, width, heading, overviewTextBlock(lines, inner), 1)
	}
	info := snapshotProfileDetails(s, s.Applied)
	switch {
	case !s.ConfigReady:
		lines = append(lines, themed(tr("dashboard.profile.notApplied"), muted, panel, o.Dim))
	case info != nil:
		if status := profileWarning(*info, s, o.Locale); status != "" {
			lines = append(lines, themed(status, warning, panel, o.Dim))
		}
	}
	content := overviewTextBlock(lines, inner)
	if info != nil {
		now := o.Now
		if now.IsZero() {
			now = time.Now()
		}
		for _, row := range profileCardDetails(*info, now, o.Locale, inner, panel, overviewAddressColor, "") {
			if ansi.StringWidth(row) > 0 {
				content.lines = append(content.lines, row)
			}
		}
	}
	return overviewPanel(o, width, heading, content, nil)
}
