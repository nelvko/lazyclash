package tui

import (
	"strings"
	"time"

	"charm.land/bubbles/v2/progress"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/termtext"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// The subscription grid reserves all three detail rows. The overview uses the
// same rows when populated and places its status directly below the name.
func profileCardDetails(info app.ProfileInfo, now time.Time, locale i18n.Localizer, inner int, surface, originColor, status string) [3]string {
	age := profileAge(info.UpdatedAt, now, locale)
	subtitle := strings.TrimSpace(layout.Clean(info.Description))
	if subtitle == "" {
		subtitle = profileOrigin(info, locale)
		if subtitle != "" && info.Kind == "remote" && originColor != theme.Muted {
			subtitle = theme.Render(subtitle, originColor, surface, false)
		}
	}
	metadata := profileCardPair(subtitle, age, inner)
	quota, expiresAt := profileQuotaSummary(info)
	expiry := profileCardExpiry(expiresAt, now, locale)
	// Keep the usage and total intact when the date would displace them.
	// The detail pane always has room for both, on separate rows.
	if quota != "" && ansi.StringWidth(quota)+2+ansi.StringWidth(expiry) > inner {
		expiry = ""
	}
	quotaRow := profileCardPair(quota, expiry, inner)
	footer := theme.Render(layout.Crop(status, inner), theme.Warning, surface, false)
	if q := info.Quota; q != nil && q.TotalBytes > 0 {
		barWidth := inner
		if status != "" {
			barWidth -= ansi.StringWidth(status) + 2
		}
		if barWidth >= 4 {
			bar := progress.New(progress.WithWidth(barWidth), progress.WithoutPercentage(), progress.WithFillCharacters('━', '─'))
			bar.FullColor, bar.EmptyColor = lipgloss.Color(theme.Success), lipgloss.Color(theme.Border)
			graph := bar.ViewAs(float64(q.UsedBytes) / float64(q.TotalBytes))
			if status != "" {
				graph += "  " + footer
			}
			footer = graph
		}
	}
	return [3]string{theme.Render(metadata, theme.Muted, surface, false), theme.Render(quotaRow, theme.Foreground, surface, false), footer}
}

// The right-hand value shares the card controls' right margin.
func profileCardPair(left, right string, width int) string {
	if right == "" {
		return layout.Crop(left, width)
	}
	right = layout.Crop(right, width)
	available := width - ansi.StringWidth(right)
	return layout.Pad(layout.Crop(left, max(0, available-1)), available) + right
}

func profileQuotaSummary(info app.ProfileInfo) (amount string, expiresAt int64) {
	if q := info.Quota; q != nil {
		if q.TotalBytes > 0 {
			amount = termtext.Bytes(q.UsedBytes) + " / " + termtext.Bytes(q.TotalBytes)
		}
		expiresAt = q.ExpiresAt
	}
	return amount, expiresAt
}

func profileCardExpiry(expiresAt int64, now time.Time, locale i18n.Localizer) string {
	if expiresAt <= 0 {
		return ""
	}
	if now.Unix() >= expiresAt {
		return locale.T("profiles.expired")
	}
	return time.Unix(expiresAt, 0).Format(time.DateOnly)
}

func profileWarning(info app.ProfileInfo, snapshot *app.Snapshot, locale i18n.Localizer) string {
	switch {
	case info.ID == snapshot.Applied && (snapshot.ServiceError != "" || (snapshot.Service.Active && snapshot.APIError != "")):
		return locale.T("profiles.selected_unavailable")
	case info.Pending || (info.ID == snapshot.Applied && snapshot.ProfilePending):
		return locale.T("profiles.refresh_failed")
	case info.ValidationFailure.Code != "":
		return locale.T("profiles.validation_failed")
	case !info.Validated:
		return locale.T("profiles.validation_pending")
	default:
		return ""
	}
}

func (m *Model) profileFailureLines(info app.ProfileInfo, width int) []string {
	failure := info.ValidationFailure
	if failure.Code == "" {
		return nil
	}
	return strings.Split(layout.Wrap(m.profileFailureReason(failure), max(1, width-5)), "\n")
}

func (m *Model) profileFailureReason(failure profile.ValidationFailure) string {
	var args []any
	if failure.Field != "" {
		args = append(args, failure.Field)
	}
	if failure.Entry > 0 {
		args = append(args, failure.Entry)
	}
	return layout.Clean(m.tr(failure.Code, args...))
}

func profileAge(updated, now time.Time, locale i18n.Localizer) string {
	if updated.IsZero() {
		return ""
	}
	age := now.Sub(updated)
	switch {
	case age < time.Minute:
		return locale.T("profiles.just_updated")
	case age < time.Hour:
		return locale.T("profiles.updated_minutes", int(age/time.Minute))
	case age < 24*time.Hour:
		return locale.T("profiles.updated_hours", int(age/time.Hour))
	default:
		return locale.T("profiles.updated_days", int(age/(24*time.Hour)))
	}
}

func profileOrigin(info app.ProfileInfo, locale i18n.Localizer) string {
	if info.Kind == "local" {
		return locale.T("profiles.create_local")
	}
	return strings.TrimSpace(layout.Clean(info.Origin))
}
