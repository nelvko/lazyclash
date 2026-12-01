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
	content := overviewTextBlock([]string{overviewHeading(o, cellCrop(clean(name), inner))}, inner)
	heading := overviewLabelControl(o, inner, overviewHeading(o, tr("dashboard.profile.title")), overviewControlButton{
		id: "card.profiles", label: tr("dashboard.overview.profilesAction"), enabled: !o.Busy,
	}, buttonText)
	if s.Applied == "" {
		return overviewEmptyPanel(o, width, heading, content, 1)
	}
	info := snapshotProfileDetails(s, s.Applied)
	now := o.Now
	if now.IsZero() {
		now = time.Now()
	}
	if info != nil {
		if age := profileAge(info.UpdatedAt, now, o.Locale); age != "" {
			overviewTrailingDetail(&content, themed(tr("dashboard.profile.updatedAgo", age), muted, panel, o.Dim), inner)
		}
	}
	var details []string
	switch {
	case !s.ConfigReady:
		details = append(details, themed(tr("dashboard.profile.notApplied"), muted, panel, o.Dim))
	case info != nil:
		if status := profileWarning(*info, s, o.Locale); status != "" {
			details = append(details, themed(status, warning, panel, o.Dim))
		}
	}
	if info != nil {
		quota, expiresAt := profileAllowance(*info)
		if quota != "" {
			details = append(details, themed(tr("dashboard.profile.remaining", quota), text, panel, o.Dim))
			if bar := profileQuotaBar(*info, inner); bar != "" {
				details = append(details, bar)
			}
		} else if source := profileOrigin(*info, o.Locale); source != "" {
			details = append(details, themed(cellCrop(source, inner), muted, panel, o.Dim))
		}
		if expiresAt > 0 && now.Unix() >= expiresAt {
			details = append(details, themed(tr("profiles.expired"), warning, panel, o.Dim))
		}
	}
	content.append(overviewTextBlock(details, inner))
	return overviewPanel(o, width, heading, content, nil)
}

// Add non-interactive metadata without extending the leading control’s hit target.
func overviewTrailingDetail(body *dashboardBlock, detail string, width int) {
	if len(body.lines) == 1 {
		if right := width - ansi.StringWidth(detail); right >= ansi.StringWidth(body.lines[0])+2 {
			body.lines[0] = cellPad(body.lines[0], right) + detail
			return
		}
	}
	body.append(overviewTextBlock([]string{detail}, width))
}
