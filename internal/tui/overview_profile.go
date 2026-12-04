package tui

import (
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/app"
)

func overviewProfileActionLabel(s *app.Snapshot) string {
	if s.Applied != "" {
		return "dashboard.overview.profilesAction"
	}
	if hasSavedProfiles(s.Profiles) {
		return "dashboard.profile.choose"
	}
	return "profiles.add_subscription"
}

func overviewProfileCard(o dashboardOptions, width int) dashboardBlock {
	tr := o.Locale.T
	s := &o.Snapshot
	inner := overviewInnerWidth(width)
	action := overviewControlButton{id: "card.profiles", label: tr(overviewProfileActionLabel(s)), enabled: !o.Busy}
	face := overviewButton(o, action, buttonText)
	actionID := ""
	if action.enabled {
		actionID = action.id
	}
	title := tr("dashboard.profile.title")
	if s.Applied == "" {
		heading := overviewTextBlock([]string{overviewHeading(o, title)}, inner)
		var body dashboardBlock
		if hasSavedProfiles(s.Profiles) {
			body = overviewTextBlock([]string{themed(tr("dashboard.profile.unselected"), muted, panel, o.Dim)}, inner)
		}
		overviewControl{face: face, id: actionID}.place(&body, 0, len(body.lines), inner)
		return overviewEmptyPanel(o, width, heading, body, len(body.lines))
	}

	nameWidth := inner
	// Keep a useful name on compact cards even if the action needs its own row.
	if room := inner - ansi.StringWidth(face) - 2; room >= ansi.StringWidth(title) {
		nameWidth = room
	}
	name := cellCrop(clean(snapshotProfileName(*s, s.Applied, o.Locale)), nameWidth)
	heading := overviewLabelSlot(o, inner, overviewHeading(o, name), face, actionID, false)
	var lines []string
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
