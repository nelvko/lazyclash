package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/i18n"
)

func TestOverviewModeTabsCenterLabelsAndAlignIndicators(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, plain := range []bool{false, true} {
			for _, width := range []int{20, 40, 60, 160} {
				t.Run(fmt.Sprintf("%s/plain=%t/width=%d", language, plain, width), func(t *testing.T) {
					o := dashboardOptions{Locale: i18n.New(language), Snapshot: settingsTestSnapshot(), Height: 32, Monochrome: plain, Focus: "mode.global"}
					modeIDs := []string{"mode.rule", "mode.global", "mode.direct"}
					check := func(block dashboardBlock) {
						t.Helper()
						body := strings.Join(block.lines, "\n")
						assertRegions(t, block.targets, width, len(block.lines))
						var previous hitRegion
						var rowStart int
						checkMargin := func(end int) {
							t.Helper()
							if right := width - end; max(rowStart-right, right-rowStart) > 1 {
								t.Fatalf("mode row has uneven left/right margins: %d/%d", rowStart, right)
							}
						}
						for i, id := range modeIDs {
							var current hitRegion
							for _, hit := range block.targets {
								if hit.ID == id {
									current = hit
									break
								}
							}
							if current.ID == "" {
								t.Fatalf("choice %s has no hit region", id)
							}
							painted := settingsPaintedTarget(t, body, block.targets, id)
							label := o.Locale.T("dashboard." + id)
							selected := id == "mode.rule"
							marker := " "
							if id == o.Focus {
								marker = "›"
							} else if plain && selected {
								marker = "*"
							}
							if painted != marker+label || current.W != 1+ansi.StringWidth(label) {
								t.Fatalf("choice face does not match its hit region: %q / %+v", painted, current)
							}
							if plain && current.H != 1 || !plain && current.H != 2 {
								t.Fatalf("unexpected target height for %s: %+v", id, current)
							}
							if !plain {
								indicator := ansi.Strip(ansi.Cut(block.lines[current.Y+1], current.X, current.X+current.W))
								want := strings.Repeat(" ", current.W)
								if selected {
									want = " " + strings.Repeat(textTabUnderline, current.W-1)
								}
								if indicator != want {
									t.Fatalf("indicator for %s must align to label: got %q want %q", id, indicator, want)
								}
							}
							if previous.ID != "" && current.Y == previous.Y && current.X != previous.X+previous.W+textTabGap {
								t.Fatalf("tabs should use the shared gap: %+v / %+v", previous, current)
							}
							if i == 0 || current.Y != previous.Y {
								if i > 0 {
									checkMargin(previous.X + previous.W)
								}
								rowStart = current.X
							}
							previous = current
						}
						checkMargin(previous.X + previous.W)
						assertCanvas(t, body, width, len(block.lines))
					}
					check(overviewModeCard(o, width))
				})
			}
		}
	}
}

func TestOverviewModeTabsDistinguishRunningModeFromFocus(t *testing.T) {
	o := dashboardOptions{Locale: i18n.New(i18n.English), Snapshot: settingsTestSnapshot(), Monochrome: true, Focus: "mode.direct"}
	o.Snapshot.Mode.Desired, o.Snapshot.Mode.Actual = "rule", "global"
	for _, tc := range []struct {
		active bool
		want   string
	}{{true, "mode.global"}, {false, "mode.rule"}} {
		o.Snapshot.Service.Active = tc.active
		card := overviewModeCard(o, 80)
		body := strings.Join(card.lines, "\n")
		for _, id := range []string{"mode.rule", "mode.global", "mode.direct"} {
			face := settingsPaintedTarget(t, body, card.targets, id)
			if strings.HasPrefix(face, "*") != (id == tc.want) || strings.HasPrefix(face, "›") != (id == o.Focus) {
				t.Fatalf("service active=%t: incorrect mode selection or focus on %s: %q", tc.active, id, face)
			}
		}
	}
}

func TestProxyModeSelectionShowsSavedPreferenceAndObservedMismatch(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		m, _ := proxiesModel(t, 160, 40)
		m.locale, m.noColor = i18n.New(language), true
		m.snapshot.Mode.Desired, m.snapshot.Mode.Actual = "rule", "global"
		m.focus = "mode.global"
		block := m.proxyModeTabs().layout(80)
		body := strings.Join(block.lines, "\n")
		for _, mode := range []string{"rule", "global", "direct"} {
			painted := settingsPaintedTarget(t, body, block.targets, "mode."+mode)
			if strings.HasPrefix(painted, "*") != (mode == "rule") {
				t.Fatalf("%s: mode selection did not reflect the saved preference: %q", language, painted)
			}
			if strings.HasPrefix(painted, "›") != (mode == "global") {
				t.Fatalf("%s: mode focus was not independent of selection: %q", language, painted)
			}
		}
		body, _ = m.proxiesBody(120)
		if !strings.Contains(ansi.Strip(body), m.tr("dashboard.settings.actualMode", m.tr("dashboard.mode.global"))) {
			t.Fatal("saved mode selection hid the different running mode")
		}
		m.snapshot.Mode.Error = "mode observation failed"
		body, _ = m.proxiesBody(120)
		if !strings.Contains(ansi.Strip(body), m.tr("dashboard.settings.actualMode", m.tr("dashboard.status.unknown"))) {
			t.Fatal("failed mode observation was presented as a known running mode")
		}
	}
}

func TestBusyModeControlsKeepSelectionWithoutHitRegions(t *testing.T) {
	o := dashboardOptions{Locale: i18n.New(i18n.English), Snapshot: settingsTestSnapshot(), Busy: true, Monochrome: true}
	overview := overviewModeCard(o, 80)
	if len(overview.targets) != 0 || strings.Count(ansi.Strip(strings.Join(overview.lines, "\n")), "*") != 1 {
		t.Fatal("busy overview mode controls lost their saved selection or retained actionable targets")
	}
	m, _ := proxiesModel(t, 160, 40)
	m.noColor, m.busy = true, true
	block := m.proxyModeTabs().layout(80)
	if len(block.targets) != 0 || strings.Count(ansi.Strip(strings.Join(block.lines, "\n")), "*") != 1 {
		t.Fatal("busy proxy mode controls lost their saved selection or retained actionable targets")
	}
}

func TestNarrowRulesFiltersKeepEveryLabelAndStableHitRegions(t *testing.T) {
	filters := []struct{ id, label string }{
		{"rules.case", "Aa"}, {"rules.word", "ab"}, {"rules.regex", ".*"},
	}
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{34, 40} {
			for _, plain := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/width=%d/plain=%t", language, width, plain), func(t *testing.T) {
					m := longRedesignedRules(t, width, 32)
					m.locale, m.noColor = i18n.New(language), plain
					m.layout()
					baseline := make(map[string]hitRegion)
					for _, filter := range filters {
						baseline[filter.id] = findTarget(t, m, filter.id)
					}
					for _, selected := range []bool{false, true} {
						m.rules.caseSensitive, m.rules.wholeWord, m.rules.regex = selected, selected, selected
						for _, focused := range filters {
							m.focus, m.hover = focused.id, focused.id
							m.layout()
							for _, filter := range filters {
								hit := findTarget(t, m, filter.id)
								if hit != baseline[filter.id] {
									t.Fatalf("selection or focus moved %s: %+v to %+v", filter.id, baseline[filter.id], hit)
								}
								painted := settingsPaintedTarget(t, m.screen, m.targets, filter.id)
								if !strings.Contains(painted, filter.label) {
									t.Fatalf("visible filter %s lost label %q: %q", filter.id, filter.label, painted)
								}
							}
							assertCanvas(t, m.screen, width, 32)
							assertRegions(t, m.targets, width, 32)
						}
					}
				})
			}
		}
	}
}
