package profileview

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
func Details(info app.ProfileInfo, now time.Time, locale i18n.Localizer, inner int, surface, originColor, status string) [3]string {
	age := Age(info.UpdatedAt, now, locale)
	subtitle := strings.TrimSpace(layout.Clean(info.Description))
	if subtitle == "" {
		subtitle = Origin(info, locale)
		if subtitle != "" && info.Kind == "remote" && originColor != theme.Muted {
			subtitle = theme.Render(subtitle, originColor, surface, false)
		}
	}
	metadata := layout.Pair(subtitle, age, inner)
	quota, expiresAt := Quota(info)
	expiry := Expiry(expiresAt, now, locale)
	// Keep the usage and total intact when the date would displace them.
	// The detail pane always has room for both, on separate rows.
	if quota != "" && ansi.StringWidth(quota)+2+ansi.StringWidth(expiry) > inner {
		expiry = ""
	}
	quotaRow := layout.Pair(quota, expiry, inner)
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

func Quota(info app.ProfileInfo) (amount string, expiresAt int64) {
	if q := info.Quota; q != nil {
		if q.TotalBytes > 0 {
			amount = termtext.Bytes(q.UsedBytes) + " / " + termtext.Bytes(q.TotalBytes)
		}
		expiresAt = q.ExpiresAt
	}
	return amount, expiresAt
}

func Expiry(expiresAt int64, now time.Time, locale i18n.Localizer) string {
	if expiresAt <= 0 {
		return ""
	}
	if now.Unix() >= expiresAt {
		return locale.T("profiles.expired")
	}
	return time.Unix(expiresAt, 0).Format(time.DateOnly)
}

func Warning(info app.ProfileInfo, snapshot *app.Snapshot, locale i18n.Localizer) string {
	label, _ := CardStatus(info, snapshot, locale)
	return label
}

// CardStatus identifies the existing diagnostics notice without confusing it
// with precedence warnings such as a failed validation or an unavailable core.
func CardStatus(info app.ProfileInfo, snapshot *app.Snapshot, locale i18n.Localizer) (label string, diagnostics bool) {
	switch {
	case info.ID == snapshot.Applied && (snapshot.ServiceError != "" || (snapshot.Service.Active && snapshot.APIError != "")):
		return locale.T("profiles.selected_unavailable"), false
	case info.Pending || (info.ID == snapshot.Applied && snapshot.ProfilePending):
		return locale.T("profiles.refresh_failed"), false
	case info.ValidationFailure.Code != "":
		return locale.T("profiles.validation_failed"), false
	case info.EditNotices > 0:
		return locale.T("customization.card_notices", info.EditNotices), true
	case !info.Validated:
		return locale.T("profiles.validation_pending"), false
	default:
		return "", false
	}
}

func FailureLines(info app.ProfileInfo, width int, locale i18n.Localizer) []string {
	failure := info.ValidationFailure
	if failure.Code == "" {
		return nil
	}
	return strings.Split(layout.Wrap(FailureReason(locale, failure), max(1, width-5)), "\n")
}

func FailureReason(locale i18n.Localizer, failure profile.ValidationFailure) string {
	var args []any
	if failure.Field != "" {
		args = append(args, failure.Field)
	}
	if failure.Entry > 0 {
		args = append(args, failure.Entry)
	}
	return layout.Clean(locale.T(failure.Code, args...))
}

func Age(updated, now time.Time, locale i18n.Localizer) string {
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

func Origin(info app.ProfileInfo, locale i18n.Localizer) string {
	if info.Kind == "local" {
		return locale.T("profiles.create_local")
	}
	return strings.TrimSpace(layout.Clean(info.Origin))
}

func Find(s *app.Snapshot, id string) *app.ProfileInfo {
	if id == "" {
		return nil
	}
	for i := range s.ProfileDetails {
		if s.ProfileDetails[i].ID == id {
			return &s.ProfileDetails[i]
		}
	}
	return nil
}

func Name(snapshot app.Snapshot, id string, locales ...i18n.Localizer) string {
	if id == "" {
		var locale i18n.Localizer
		if len(locales) > 0 {
			locale = locales[0]
		}
		return locale.T("profiles.none_selected")
	}
	if id == snapshot.Applied && snapshot.AppliedName != "" {
		return snapshot.AppliedName
	}
	if info := Find(&snapshot, id); info != nil {
		return info.Name
	}
	return id
}

func IDs(ids []string) []string {
	var p []string
	seen := map[string]bool{"default": true}
	for _, n := range ids {
		if !seen[n] {
			p = append(p, n)
			seen[n] = true
		}
	}
	return p
}

func Info(s *app.Snapshot, id string) app.ProfileInfo {
	if info := Find(s, id); info != nil {
		return *info
	}
	return app.ProfileInfo{ID: id, Name: id}
}

func HasSaved(ids []string) bool {
	for _, id := range ids {
		if id != "default" {
			return true
		}
	}
	return false
}
