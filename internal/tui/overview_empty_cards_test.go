package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/service"
)

func TestOverviewEmptyMessagesCenterWithinTheirFinalCardBodies(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{152, 72, 24} {
			t.Run(fmt.Sprintf("%s/%d", language, width), func(t *testing.T) {
				o := dashboardOptions{Locale: i18n.New(language), Snapshot: app.Snapshot{
					Installed: true, Service: service.Status{State: "inactive"},
				}}
				layout := overviewLayout(o, width)
				batch := o.Locale.T("dashboard.website.all")
				if width == 24 {
					batch = iconTestAll
				}
				for _, tc := range []struct{ title, headerAction, message string }{
					{"dashboard.profile.title", "›", "profiles.none_selected"},
					{"dashboard.website.title", batch, "dashboard.website.empty"},
					{"dashboard.overview.ipInfo", "↻", "dashboard.ip.afterStart"},
				} {
					card := findTarget(t, Model{targets: layout.cards}, "overview.card."+tc.title)
					var rows []string
					for _, line := range layout.lines[card.Y : card.Y+card.H] {
						rows = append(rows, ansi.Strip(ansi.Cut(line, card.X, card.X+card.W)))
					}
					if !strings.HasPrefix(rows[1], "  "+o.Locale.T(tc.title)) {
						t.Errorf("%s title moved: %q", tc.title, rows[1])
					}
					headerEnd := 1
					for headerEnd < len(rows) && !strings.Contains(rows[headerEnd], tc.headerAction) {
						headerEnd++
					}
					if headerEnd+2 >= len(rows)-1 || width >= 72 && headerEnd != 1 {
						t.Fatalf("%s missing or misplaced header action %q: %q", tc.title, tc.headerAction, rows)
					}
					// The header separator and the bottom perimeter are outside the body.
					assertCenteredCardMessage(t, rows[headerEnd+2:len(rows)-1], o.Locale.T(tc.message))
				}
			})
		}
	}
}

func assertCenteredCardMessage(t *testing.T, body []string, want string) {
	t.Helper()
	first, last := -1, -1
	var message strings.Builder
	for y, line := range body {
		row := ansi.Strip(line)
		if strings.TrimSpace(row) == "" {
			continue
		}
		if first == -1 {
			first = y
		}
		last = y
		left := len(row) - len(strings.TrimLeft(row, " "))
		right := len(row) - len(strings.TrimRight(row, " "))
		if max(left-right, right-left) > 1 {
			t.Errorf("%q has %d/%d cells beside its message: %q", want, left, right, row)
		}
		message.WriteString(strings.Join(strings.Fields(row), ""))
	}
	if message.String() != strings.Join(strings.Fields(want), "") {
		t.Errorf("body = %q, want %q", message.String(), want)
	}
	if below := len(body) - 1 - last; max(first-below, below-first) > 1 {
		t.Errorf("%q has %d/%d lines above/below its message", want, first, below)
	}
}
