package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/service"
	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestCoreManagementCardShowsMaintenanceActions(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		o := dashboardOptions{Locale: i18n.New(language), Height: 45, Snapshot: settingsTestSnapshot(), PlainButtons: true}
		o.Snapshot.Capabilities.Scope = "user"
		o.Snapshot.Service.State, o.Snapshot.Service.Active = "active", true
		tr := o.Locale.T
		for _, width := range []int{36, 68} {
			card := settingspage.Core(o.settingsView(), width)
			var rows []string
			for _, line := range card.Lines {
				if fields := strings.Fields(ansi.Strip(line)); len(fields) > 0 {
					rows = append(rows, strings.Join(fields, " "))
				}
			}
			want := []string{
				tr("settings.core"), "Mihomo " + o.Snapshot.Version + " ❯",
				tr("settings.downloadSettings") + " " + tr("wizard.method.direct") + " ❯",
				tr("settings.autostart") + " ██░░░░",
				tr("settings.userService") + " [" + tr("dashboard.action.restart") + "]",
			}
			if !slices.Equal(rows, want) {
				t.Fatalf("%s/%d: unexpected maintenance rows: %q", language, width, rows)
			}
			for _, id := range []string{"install", "network"} {
				link := findTarget(t, Model{targets: card.Targets}, id)
				if link.X != 0 || link.W != width || link.H != 1 {
					t.Fatalf("%s/%d: %s is not a full row: %+v", language, width, id, link)
				}
			}
			restart := findTarget(t, Model{targets: card.Targets}, "restart")
			face := ansi.Strip(ansi.Cut(card.Lines[restart.Y], restart.X, restart.X+restart.W))
			if restart.X+restart.W != width-2 || !strings.Contains(face, tr("dashboard.action.restart")) {
				t.Fatalf("%s/%d: restart target misses its trailing button: %q", language, width, face)
			}
		}

		o.Snapshot.Service.Linger = false
		o.Snapshot.GeoRestartPending = true
		for _, known := range []bool{true, false} {
			o.Snapshot.Service.LingerKnown = known
			card := settingspage.Core(o.settingsView(), 120)
			toggle := findTarget(t, Model{targets: card.Targets}, settingspage.AutostartID)
			hint := "dashboard.settings.lingerDisabled"
			if !known {
				hint = "dashboard.settings.lingerUnknown"
			}
			if !strings.Contains(ansi.Strip(card.Lines[toggle.Y+1]), tr(hint)) {
				t.Fatalf("%s: missing %s under autostart", language, hint)
			}
		}
		o.Snapshot.Capabilities.Scope = "system"
		o.Snapshot.Desired.Known, o.Snapshot.Desired.Autostart = true, true
		card := settingspage.Core(o.settingsView(), 120)
		toggle := findTarget(t, Model{targets: card.Targets}, settingspage.AutostartID)
		if !strings.Contains(ansi.Strip(card.Lines[toggle.Y+1]), tr("diagnostic.snapshot.autostartDrift")) {
			t.Fatalf("%s: missing drift guidance under autostart", language)
		}
		o.Snapshot.Service.EnableState = "unknown"
		if strings.Contains(ansi.Strip(strings.Join(settingspage.Core(o.settingsView(), 120).Lines, "\n")), tr("diagnostic.snapshot.autostartDrift")) {
			t.Fatalf("%s: reported autostart drift without an observed enable state", language)
		}
		restart := findTarget(t, Model{targets: card.Targets}, "restart")
		if !strings.Contains(ansi.Strip(card.Lines[restart.Y]), tr("settings.systemService")) ||
			!strings.Contains(ansi.Strip(card.Lines[restart.Y+1]), tr("settings.geoRestart")) ||
			strings.Contains(ansi.Strip(strings.Join(card.Lines, "\n")), tr("dashboard.settings.lingerUnknown")) {
			t.Fatalf("%s: unexpected system service controls or guidance", language)
		}
	}
}

func TestBuiltinSettingsShowReadOnlyAutostart(t *testing.T) {
	for _, language := range []string{i18n.Chinese, i18n.English} {
		s := settingsTestSnapshot()
		s.Capabilities.Backend, s.Capabilities.Scope = service.BuiltinBackend, "user"
		s.Capabilities.Autostart = app.Capability{}
		s.Service.LingerKnown = false
		m := ready(&fakeBackend{snapshot: s})
		m.page, m.locale = "settings", i18n.New(language)
		card := settingspage.Core(m.navigationOptions().settingsView(), 80)
		body := ansi.Strip(strings.Join(card.Lines, "\n"))
		for _, field := range []string{m.tr("runtime.backend.builtin"), m.tr("settings.autostart"), m.tr("dashboard.status.unsupported")} {
			if !strings.Contains(body, field) {
				t.Errorf("%s: missing %q in %s", language, field, body)
			}
		}
		if strings.Contains(body, "systemd") || strings.Contains(strings.ToLower(body), "linger") ||
			hasAction(card.Targets, settingspage.AutostartID) || m.activate(settingspage.AutostartID) != nil || m.busy {
			t.Fatalf("%s: builtin autostart exposed an action or systemd guidance: %s", language, body)
		}
	}
}

func TestCoreManagementCardUnavailableActions(t *testing.T) {
	o := dashboardOptions{Locale: i18n.New(i18n.English), Snapshot: settingsTestSnapshot(), Busy: true}
	if len(settingspage.Core(o.settingsView(), 68).Targets) != 0 {
		t.Fatal("busy card exposes an actionable control")
	}
	o.Busy, o.Snapshot.Installed = false, false
	card := settingspage.Core(o.settingsView(), 36)
	if len(card.Targets) != 2 || card.Targets[0].ID != "install" || card.Targets[1].ID != "network" {
		t.Fatal("first install should be followed by download settings")
	}
	o.StateUnavailable = true
	if targets := settingspage.Core(o.settingsView(), 36).Targets; len(targets) != 1 || targets[0].ID != "network" {
		t.Fatal("an unavailable snapshot should only allow editing download settings")
	}
}

func TestSettingsHighlightsRestartOnlyWhenGeoDataNeedsItAndRestartIsAvailable(t *testing.T) {
	const width = 80
	for _, tc := range []struct {
		name, state, dark, light string
		pending, busy, enabled   bool
	}{
		{"routine", "active", theme.ButtonSecondaryBackground, "#bbcddc", false, false, true},
		{"restart required", "active", theme.PrimaryButtonBackground, theme.MistBlue, true, false, true},
		{"busy", "active", theme.Raised, "#f8fafb", true, true, false},
		{"service transition", "activating", theme.Raised, "#f8fafb", true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := dashboardOptions{Locale: i18n.New(i18n.English), Snapshot: settingsTestSnapshot(), Busy: tc.busy}
			o.Snapshot.Service.State, o.Snapshot.GeoRestartPending = tc.state, tc.pending
			card := settingspage.Core(o.settingsView(), width)
			body := strings.Join(card.Lines, "\n")
			if hasAction(card.Targets, "restart") != tc.enabled || strings.Contains(ansi.Strip(body), o.Locale.T("settings.geoRestart")) != tc.pending {
				t.Fatalf("restart action or pending hint changed: %s", ansi.Strip(body))
			}
			x, y := -1, -1
			for row, line := range card.Lines {
				plain := ansi.Strip(line)
				if start := strings.Index(plain, o.Locale.T("dashboard.action.restart")); start >= 0 {
					x, y = ansi.StringWidth(plain[:start]), row
					break
				}
			}
			if x < 0 {
				t.Fatal("restart button was not rendered")
			}
			for _, palette := range []struct {
				light bool
				want  string
			}{{false, tc.dark}, {true, tc.light}} {
				canvas := uv.NewScreenBuffer(width, len(card.Lines))
				uv.NewStyledString(theme.Adapt(body, colorprofile.TrueColor, palette.light)).Draw(canvas, canvas.Bounds())
				expectThemeColor(t, "restart face", canvas.CellAt(x, y).Style.Bg, palette.want)
			}
		})
	}
}
