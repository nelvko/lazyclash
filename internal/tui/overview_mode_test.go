package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func TestOverviewGroupSelectionShowsObservedRoute(t *testing.T) {
	global := controller.Group{Name: "GLOBAL", Type: "Selector", Now: "global-only"}
	auto := controller.Group{Name: "自动", Type: "URLTest", Now: "香港"}
	work := controller.Group{Name: "Work", Type: "Selector", Now: auto.Name}
	o := dashboardOptions{Locale: i18n.New(i18n.Chinese), Snapshot: settingsTestSnapshot()}
	o.Snapshot.Mode.Actual, o.Snapshot.Service.Active = "rule", true
	for _, tc := range []struct {
		name   string
		groups []controller.Group
		want   string
	}{
		{"first group is automatic", []controller.Group{global, auto, work}, "自动 ▾ → 香港"},
		{"first group references another group", []controller.Group{global, work, auto}, "Work ▾ → 自动 → 香港"},
		{"automatic group", []controller.Group{global, auto}, "自动 → 香港"},
		{"only GLOBAL", []controller.Group{global}, o.Locale.T("dashboard.groups.empty")},
		{"empty choice", []controller.Group{{Name: "Work", Type: "Selector"}}, o.Locale.T("proxies.no_selection")},
		{"load balance", []controller.Group{{Name: "Work", Type: "LoadBalance", Now: "misleading-member"}}, o.Locale.T("proxies.distributed")},
		{"relay", []controller.Group{{Name: "Work", Type: "Relay", Now: "misleading-member"}}, o.Locale.T("proxies.distributed")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o.Snapshot.Groups = tc.groups
			card := overviewModeCard(o, 80)
			body := ansi.Strip(strings.Join(card.Lines, "\n"))
			if !strings.Contains(body, tc.want) || strings.Contains(body, "global-only") || strings.Contains(body, "misleading-member") {
				t.Fatalf("unexpected group summary, wanted %q:\n%s", tc.want, body)
			}
		})
	}
}

func TestOverviewGroupSelectionKeepsBothNamesOnNarrowCards(t *testing.T) {
	o := dashboardOptions{Locale: i18n.New(i18n.Chinese), Snapshot: settingsTestSnapshot()}
	o.Snapshot.Mode.Actual, o.Snapshot.Service.Active = "rule", true
	o.Snapshot.Groups = []controller.Group{{Name: "策略组" + strings.Repeat("组", 12), Type: "Selector", Now: "节点" + strings.Repeat("选", 15)}}
	for _, width := range []int{24, 25, 80} {
		card := overviewModeCard(o, width)
		body := ansi.Strip(strings.Join(card.Lines, "\n"))
		assertCanvas(t, body, width, len(card.Lines))
		var names []string
		for _, line := range strings.Split(body, "\n") {
			value := strings.TrimSpace(line)
			if strings.Contains(value, "策略组组") || strings.Contains(value, "节点选") {
				before, _, _ := strings.Cut(line, value)
				if balance := 2*ansi.StringWidth(before) + ansi.StringWidth(value) - width; balance < -1 || balance > 1 {
					t.Fatalf("summary at width %d is off-center: %q", width, line)
				}
			}
			if strings.Contains(value, "策略组组") || strings.Contains(value, "节点选") {
				names = append(names, value)
			}
		}
		if width == 80 {
			if len(names) != 1 || names[0] != o.Snapshot.Groups[0].Name+" → "+o.Snapshot.Groups[0].Now {
				t.Fatalf("wide group summary: %v", names)
			}
		} else if len(names) != 2 || !strings.Contains(names[0], "策略组组") || !strings.Contains(names[1], "节点选") || !strings.HasSuffix(names[0], "…") || !strings.HasSuffix(names[1], "…") {
			t.Fatalf("narrow summary at width %d: %v", width, names)
		}
	}
}

func TestOverviewGroupTriggerKeepsWrappedPathCentered(t *testing.T) {
	o := dashboardOptions{Locale: i18n.New(i18n.Chinese), Snapshot: settingsTestSnapshot(), SelectedGroup: "工作"}
	o.Snapshot.Mode.Actual, o.Snapshot.Service.Active = "rule", true
	o.Snapshot.Groups = []controller.Group{
		{Name: "工作", Type: "Selector", Now: "自动选择"},
		{Name: "自动选择", Type: "URLTest", Now: "新加坡 02"},
	}
	for _, width := range []int{19, 20, 39, 40, 80} {
		o.Focus, o.Hover, o.OpenDropdown = "", "", ""
		card := overviewModeCard(o, width)
		var trigger layout.Region
		for _, hit := range card.Targets {
			if hit.ID == overviewRouteGroupTarget {
				trigger = hit
			}
		}
		if trigger.W == 0 {
			t.Fatalf("missing group picker at width %d", width)
		}
		for _, line := range card.Lines[trigger.Y:] {
			line = ansi.Strip(line)
			value := strings.TrimSpace(line)
			if value == "" {
				continue
			}
			before, _, _ := strings.Cut(line, value)
			if delta := 2*ansi.StringWidth(before) + ansi.StringWidth(value) - width; delta < -1 || delta > 1 {
				t.Fatalf("width %d: off-center path row %q", width, line)
			}
		}
		for _, state := range []string{"focus", "hover"} {
			o.Focus, o.Hover, o.OpenDropdown = "", "", ""
			want := "工作 ▾"
			switch state {
			case "focus":
				o.Focus, want = overviewRouteGroupTarget, "› 工作 ▾"
			case "hover":
				o.Hover = overviewRouteGroupTarget
			}
			active := overviewModeCard(o, width)
			if len(active.Lines) != len(card.Lines) || !slices.Contains(active.Targets, trigger) {
				t.Fatalf("width %d: %s moved the group picker", width, state)
			}
			got := ansi.Strip(ansi.Cut(active.Lines[trigger.Y], trigger.X, trigger.X+trigger.W))
			if strings.TrimSpace(got) != want {
				t.Fatalf("width %d: %s hit covers %q, want %q", width, state, got, want)
			}
		}
		o.OpenDropdown = overviewRouteGroupTarget
		open := overviewModeCard(o, width)
		plain := ansi.Strip(strings.Join(open.Lines, "\n"))
		if !strings.Contains(plain, "› 工作 ▴") || strings.Contains(plain, "→") || strings.Contains(plain, "新加坡") {
			t.Fatalf("width %d: expanded picker retained its route: %s", width, plain)
		}
		for _, hit := range open.Targets {
			if hit.ID == overviewRouteGroupTarget {
				if delta := 2*hit.X + hit.W - width; delta < -1 || delta > 1 {
					t.Fatalf("width %d: expanded trigger off-center: %+v", width, hit)
				}
				if got := strings.TrimSpace(ansi.Strip(ansi.Cut(open.Lines[hit.Y], hit.X, hit.X+hit.W))); got != "› 工作 ▴" {
					t.Fatalf("width %d: expanded trigger covers %q", width, got)
				}
			}
		}
	}
}

func TestOverviewPairedRouteKeepsModesGroupAndEndpoint(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		o := dashboardOptions{Locale: i18n.New(lang), Snapshot: settingsTestSnapshot(), Height: 32, overviewCardHeight: 9}
		o.Snapshot.Service.Active, o.Snapshot.Service.State = true, "active"
		o.Snapshot.Mode.Desired, o.Snapshot.Mode.Actual = "global", "rule"
		o.Snapshot.Groups = nil
		groups := []string{"Selected Policy", "Primary European Outbound", "Regional Transit Selector",
			"Continental Distribution Pool", "Relay Preference Group", "Primary Regional Provider",
			"Preferred Gateway Group", "Final outbound"}
		for i := range len(groups) - 1 {
			o.Snapshot.Groups = append(o.Snapshot.Groups, controller.Group{Name: groups[i], Now: groups[i+1], Type: "Selector"})
		}
		card := overviewModeCard(o, 44)
		plain := ansi.Strip(strings.Join(card.Lines, "\n"))
		if len(card.Lines) > 9 || !strings.Contains(plain, "…") || !strings.Contains(plain, "Final outbound") {
			t.Fatalf("%s: compact route lost its endpoint:\n%s", lang, plain)
		}
		for _, mode := range []string{"rule", "global", "direct"} {
			if hit := findTarget(t, Model{targets: card.Targets}, "mode."+mode); hit.H != 1 {
				t.Fatalf("%s: expected a single-row mode segment: %+v", lang, hit)
			}
		}
		group := findTarget(t, Model{targets: card.Targets}, overviewRouteGroupTarget)
		if value := ansi.Strip(ansi.Cut(card.Lines[group.Y], group.X, group.X+group.W)); !strings.Contains(value, "Selected Policy ▾") {
			t.Fatalf("%s: group selector covers %q", lang, value)
		}
		o.Snapshot.APIError = "management API error " + strings.Repeat("diagnostic ", 12) + "last detail"
		card = overviewModeCard(o, 44)
		plain = ansi.Strip(strings.Join(card.Lines, "\n"))
		if len(card.Lines) > 9 || !strings.Contains(plain, "management API error") || !strings.Contains(plain, "…") ||
			hasAction(card.Targets, overviewRouteGroupTarget) {
			t.Fatalf("%s: invalid summary for failed observation:\n%s", lang, plain)
		}
		o.overviewCardHeight = 0
		plain = ansi.Strip(strings.Join(overviewModeCard(o, 44).Lines, "\n"))
		if !strings.Contains(plain, "last detail") {
			t.Fatalf("%s: standalone card lost diagnostic detail:\n%s", lang, plain)
		}
	}
}

func TestOverviewReapplyModeRequiresRunningCoreAndModeReadError(t *testing.T) {
	o := dashboardOptions{Snapshot: settingsTestSnapshot()}
	o.Snapshot.Service.Active, o.Snapshot.Service.State = true, "active"
	o.Snapshot.Mode = app.ModeStatus{Desired: "global", Running: true, Error: "Mode read failed"}
	for _, tc := range []struct {
		name string
		edit func(*dashboardOptions)
		want bool
	}{
		{"read failed", func(*dashboardOptions) {}, true},
		{"multiple API reads failed", func(o *dashboardOptions) { o.Snapshot.APIError = "unavailable" }, true},
		{"mode not yet observed", func(o *dashboardOptions) { o.Snapshot.Mode.Error = "" }, false},
		{"observed drift", func(o *dashboardOptions) { o.Snapshot.Mode.Error, o.Snapshot.Mode.Actual = "", "direct" }, false},
		{"other API read failed", func(o *dashboardOptions) { o.Snapshot.Mode.Error, o.Snapshot.APIError = "", "proxy list unavailable" }, false},
		{"stopped", func(o *dashboardOptions) { o.Snapshot.Service.Active = false }, false},
		{"transition", func(o *dashboardOptions) { o.Snapshot.Service.State = "reloading" }, false},
		{"service error", func(o *dashboardOptions) { o.Snapshot.ServiceError = "unavailable" }, false},
		{"unsupported", func(o *dashboardOptions) { o.Snapshot.Capabilities.Runtime.Supported = false }, false},
		{"invalid saved mode", func(o *dashboardOptions) { o.Snapshot.Mode.Desired = "" }, false},
		{"stale", func(o *dashboardOptions) { o.StateUnavailable = true }, false},
		{"busy", func(o *dashboardOptions) { o.Busy = true }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := o
			tc.edit(&state)
			card := overviewModeCard(state, 44)
			if got := hasAction(card.Targets, overviewReapplyMode); got != tc.want {
				t.Fatalf("reapply target=%v, want %v", got, tc.want)
			}
		})
	}
}

func TestOverviewModeReadFailureOnlyShowsSegments(t *testing.T) {
	o := dashboardOptions{Snapshot: settingsTestSnapshot(), Monochrome: true}
	o.Snapshot.Service.Active, o.Snapshot.Service.State = true, "active"
	o.Snapshot.Mode = app.ModeStatus{Desired: "direct", Actual: "global", Running: true, Error: "Mode read failed"}
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		o.Locale = i18n.New(lang)
		for _, width := range []int{20, 40, 72} {
			card := overviewModeCard(o, width)
			if len(card.Targets) != 2 || card.Targets[0].ID != "card.proxies" || card.Targets[1].ID != overviewReapplyMode {
				t.Fatalf("%s/%d: unexpected route actions %+v", lang, width, card.Targets)
			}
			body := strings.Join(card.Lines[card.Targets[0].Y+1:], "\n")
			got := strings.Fields(ansi.Strip(body))
			want := []string{o.Locale.T("dashboard.mode.rule"), o.Locale.T("dashboard.mode.global"), "*" + o.Locale.T("dashboard.mode.direct")}
			if !slices.Equal(got, want) {
				t.Fatalf("%s/%d: card body = %q, want %q", lang, width, got, want)
			}
		}
	}
}
