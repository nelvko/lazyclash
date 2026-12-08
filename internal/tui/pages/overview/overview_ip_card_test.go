package overview

import (
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/spinner"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/netprobe"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestOverviewIPCardShowsExitDetailsAndWrapsIPv6(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		o := View{Locale: i18n.New(language), Snapshot: app.Snapshot{
			Installed: true, MixedPort: 7890, Service: service.Status{Active: true, State: "active"},
		}}
		ip := "2001:db8:1020:3040:5060:7080:90ab:cdef"
		o.ipInfo.info = netprobe.IPInfo{IP: ip, Country: "Japan", Region: "Tokyo", City: "Tokyo",
			ISP: "Example ISP", ASN: "AS64500"}
		card := overviewIPCard(o, 82)
		view := ansi.Strip(strings.Join(card.Lines, "\n"))
		for _, value := range []string{ip, "Japan · Tokyo", "Example ISP", "AS64500", o.Locale.T("dashboard.overview.ipInfo")} {
			if !strings.Contains(view, value) {
				t.Fatalf("%s: missing %s in %s", language, value, view)
			}
		}
		if strings.Contains(view, "Tokyo · Tokyo") || !hasAction(card.Targets, "ip.refresh") {
			t.Fatalf("duplicate location or missing refresh action: %s", view)
		}
		// At this width the address wraps across multiple lines of a single column.
		narrow := overviewIPCard(o, 28)
		assertCanvas(t, strings.Join(narrow.Lines, "\n"), 28, len(narrow.Lines))
		compact := strings.Join(strings.Fields(ansi.Strip(strings.Join(narrow.Lines, "\n"))), "")
		if !strings.Contains(compact, ip) {
			t.Fatalf("narrow card truncated IPv6: %s", compact)
		}
	}
}

func TestPairedIPCardShowsAllFieldsInFiveBodyRows(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		o := View{Locale: i18n.New(language), Snapshot: app.Snapshot{
			Installed: true, MixedPort: 7890, Service: service.Status{Active: true, State: "active"},
		}}
		info := netprobe.IPInfo{IP: "203.0.113.10", Country: "Japan", ISP: "Example", ASN: "AS64500"}
		o.ipInfo.info = info
		original := strings.Join(overviewIPCard(o, 44).Lines, "\n")
		o.overviewCardHeight = overviewSummaryHeight
		if got := strings.Join(overviewIPCard(o, 44).Lines, "\n"); got != original {
			t.Fatal("short fields changed the normal two-column grid")
		}
		info.IP = "2001:0db8:1020:3040:5060:7080:90ab:cdef"
		info.Country = strings.Repeat("地", 30)
		info.ISP = strings.Repeat("Network ", 10)
		o.ipInfo.info = info
		card := overviewIPCard(o, 44)
		assertCanvas(t, strings.Join(card.Lines, "\n"), 44, 9)
		if len(card.Targets) != 1 || card.Targets[0].ID != "ip.refresh" {
			t.Fatalf("unexpected actions in the fixed card: %+v", card.Targets)
		}
		row := func(y int) string { return strings.TrimSpace(ansi.Strip(card.Lines[y])) }
		if row(3) != o.Locale.T("dashboard.ip.address") || row(4) != info.IP {
			t.Fatalf("missing full-width address: %q / %q", row(3), row(4))
		}
		for i, field := range []struct{ label, value string }{
			{"dashboard.ip.location", "地"}, {"dashboard.ip.isp", "Network"}, {"dashboard.ip.asn", info.ASN},
		} {
			line := row(5 + i)
			if !strings.HasPrefix(line, o.Locale.T(field.label)) || !strings.Contains(line, field.value) ||
				strings.HasSuffix(line, "…") != (i < 2) {
				t.Fatalf("missing or incorrectly truncated field on row %d: %q", 5+i, line)
			}
		}
	}
}

func TestOverviewIPHeaderShowsSuccessfulAgeOutsideRefreshTarget(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		o := View{Locale: i18n.New(lang), Now: time.Now(), Snapshot: app.Snapshot{
			Installed: true, MixedPort: 7890, Service: service.Status{Active: true, State: "active"},
		}}
		o.ipInfo = ipState{info: netprobe.IPInfo{IP: "198.51.100.1"}, checkedAt: o.Now.Add(-3 * time.Minute)}
		updated := o.Locale.T("profiles.updated_minutes", 3)
		for _, width := range []int{66, 44, 30, 18} {
			card := overviewIPCard(o, width)
			view := strings.Join(card.Lines, "\n")
			assertCanvas(t, view, width, len(card.Lines))
			if !strings.Contains(ansi.Strip(view), updated) || len(card.Targets) != 1 {
				t.Fatalf("%s, width %d: missing time or refresh target in %s", lang, width, ansi.Strip(view))
			}
			hit := card.Targets[0]
			action := strings.TrimSpace(ansi.Strip(ansi.Cut(card.Lines[hit.Y], hit.X, hit.X+hit.W)))
			if hit.ID != "ip.refresh" || action != "↻" || hit.X+hit.W != width-2 {
				t.Fatalf("%s, width %d: incorrect refresh hit area %q at %+v", lang, width, action, hit)
			}
			line := ansi.Strip(card.Lines[hit.Y])
			title := o.Locale.T("dashboard.overview.ipInfo")
			if width >= 44 && (hit.Y != 1 || !strings.HasPrefix(strings.TrimSpace(line), title)) {
				t.Fatalf("expected the time and icon beside the title at width %d: %q", width, line)
			}
			if group := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), title)); group != updated+"  ↻" {
				t.Fatalf("%s, width %d: unexpected time and refresh icon %q", lang, width, group)
			}
			waiting := o
			waiting.ipInfo.loading, waiting.Focus = true, hit.ID
			waiting.probeSpinnerFrame = spinner.MiniDot.Frames[1]
			card = overviewIPCard(waiting, width)
			loadingHit := findTarget(t, card.Targets, hit.ID)
			loadingView := ansi.Strip(strings.Join(card.Lines, "\n"))
			if loadingHit.X != hit.X || loadingHit.Y != hit.Y || loadingHit.W != hit.W ||
				!strings.Contains(loadingView, updated+"› "+waiting.probeSpinnerFrame) ||
				!strings.Contains(loadingView, o.ipInfo.info.IP) {
				t.Fatalf("%s, width %d: refresh displaced the button or lost the previous result in %s", lang, width, loadingView)
			}
		}
		o.ipInfo.checkedAt, o.ipInfo.failed = o.Now, true
		failure := overviewIPCard(o, 66)
		if strings.Contains(ansi.Strip(strings.Join(failure.Lines, "\n")), o.Locale.T("profiles.just_updated")) {
			t.Fatal("a failed lookup claimed a successful update")
		}
	}
}

func TestOverviewIPCardReflectsLookupState(t *testing.T) {
	const width = 44
	for _, tc := range []struct {
		name, message, serviceState                   string
		unavailable, loading, failed, focused, target bool
		iconColor                                     string
	}{
		{name: "core stopped", serviceState: "inactive", message: "dashboard.ip.afterStart"},
		{name: "snapshot unavailable", serviceState: "inactive", unavailable: true, message: "dashboard.ip.unavailable"},
		{name: "stopping", serviceState: "deactivating", message: "dashboard.ip.unavailable"},
		{name: "service failed", serviceState: "failed", message: "dashboard.ip.unavailable"},
		{name: "waiting", message: "dashboard.ip.waiting", serviceState: "active", target: true, iconColor: theme.Accent},
		{name: "unfocused request", message: "dashboard.ip.loading", serviceState: "active", loading: true, iconColor: theme.ProxyNodeEmphasizedBlue},
		{name: "focused request", message: "dashboard.ip.loading", serviceState: "active", loading: true, focused: true, target: true, iconColor: theme.ProxyNodeEmphasizedBlue},
		{name: "failed", message: "dashboard.ip.failed", serviceState: "active", failed: true, target: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			active := tc.serviceState == "active"
			o := View{StateUnavailable: tc.unavailable, Hover: "ip.refresh", Snapshot: app.Snapshot{
				Installed: true, MixedPort: 7890, Service: service.Status{Active: active, State: tc.serviceState},
			}, Model: Model{ipInfo: ipState{loading: tc.loading, failed: tc.failed}}}
			if !active || tc.failed {
				o.ipInfo.info = netprobe.IPInfo{IP: "198.51.100.7"}
			}
			if tc.focused {
				o.Focus = "ip.refresh"
			}
			card := overviewIPCard(o, width)
			view := ansi.Strip(strings.Join(card.Lines, "\n"))
			icon := "↻"
			if tc.loading {
				icon = spinner.MiniDot.Frames[0]
			}
			if !strings.HasSuffix(strings.TrimSpace(ansi.Strip(card.Lines[1])), icon) {
				t.Fatalf("missing %s icon in header %q", icon, ansi.Strip(card.Lines[1]))
			}
			if tc.iconColor != "" {
				screen := uv.NewScreenBuffer(width, 1)
				uv.NewStyledString(card.Lines[1]).Draw(screen, screen.Bounds())
				iconX := width - 4
				glyph := screen.CellAt(iconX, 0)
				expectThemeColor(t, "IP action foreground", glyph.Style.Fg, tc.iconColor)
				expectThemeColor(t, "IP action background", glyph.Style.Bg, theme.Panel)
				if tc.loading {
					paddingColor := theme.Disabled
					if tc.focused {
						paddingColor = theme.Muted
					}
					expectThemeColor(t, "IP action padding", screen.CellAt(iconX+1, 0).Style.Fg, paddingColor)
				}
				if tc.focused {
					marker := screen.CellAt(iconX-2, 0)
					if marker.Content != components.IconFocus {
						t.Fatalf("missing focus marker during request: %q", marker.Content)
					}
					expectThemeColor(t, "IP focus marker", marker.Style.Fg, theme.Focus)
				}
			}
			if !strings.Contains(view, o.Locale.T(tc.message)) || strings.Contains(view, "198.51.100.7") || hasAction(card.Targets, "ip.refresh") != tc.target {
				t.Fatalf("incorrect lookup state or action in %s", view)
			}
			assertCenteredCardMessage(t, card.Lines[3:len(card.Lines)-1], o.Locale.T(tc.message))
		})
	}
}
