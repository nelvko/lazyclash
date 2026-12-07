package tui

import (
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func overviewProfileActionLabel(s *app.Snapshot) string {
	if s.Applied != "" {
		return "dashboard.overview.profilesAction"
	}
	if profileview.HasSaved(s.Profiles) {
		return "dashboard.profile.choose"
	}
	return "profiles.add_subscription"
}

func overviewProfileCard(o dashboardOptions, width int) cardBlock {
	tr := o.Locale.T
	s := &o.Snapshot
	inner := overviewInnerWidth(width)
	action := overviewControlButton{id: "card.profiles", label: tr(overviewProfileActionLabel(s)), enabled: !o.Busy}
	face := overviewButton(o, action, components.ButtonText)
	actionID := ""
	if action.enabled {
		actionID = action.id
	}
	title := tr("dashboard.profile.title")
	if s.Applied == "" {
		heading := overviewTextBlock([]string{overviewHeading(o, title)}, inner)
		var body layout.Block
		if profileview.HasSaved(s.Profiles) {
			body = overviewTextBlock([]string{theme.Render(tr("dashboard.profile.unselected"), theme.Muted, theme.Panel, o.Dim)}, inner)
		}
		overviewControl{face: face, id: actionID}.place(&body, 0, len(body.Lines), inner)
		return overviewEmptyPanel(o, width, heading, body, len(body.Lines))
	}

	nameWidth := inner
	// Keep a useful name on compact cards even if the action needs its own row.
	if room := inner - ansi.StringWidth(face) - 2; room >= ansi.StringWidth(title) {
		nameWidth = room
	}
	name := layout.Crop(layout.Clean(profileview.Name(*s, s.Applied, o.Locale)), nameWidth)
	heading := overviewLabelSlot(o, inner, overviewHeading(o, name), face, actionID, false)
	var lines []string
	info := profileview.Find(s, s.Applied)
	switch {
	case !s.ConfigReady:
		lines = append(lines, theme.Render(tr("dashboard.profile.notApplied"), theme.Muted, theme.Panel, o.Dim))
	case info != nil:
		if status := profileview.Warning(*info, s, o.Locale); status != "" {
			lines = append(lines, theme.Render(status, theme.Warning, theme.Panel, o.Dim))
		}
	}
	content := overviewTextBlock(lines, inner)
	if info != nil {
		now := o.Now
		if now.IsZero() {
			now = time.Now()
		}
		for _, row := range profileview.Details(*info, now, o.Locale, inner, theme.Panel, theme.OverviewAddressColor, "") {
			if ansi.StringWidth(row) > 0 {
				content.Lines = append(content.Lines, row)
			}
		}
	}
	return overviewPanel(o, width, heading, content, nil)
}
