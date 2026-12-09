package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	profilepage "github.com/nelvko/lazyclash/internal/tui/pages/profiles"
)

func TestProfilesGlobalOverrideCardIsTheOnlyConfigurationEntry(t *testing.T) {
	for _, size := range [][2]int{{120, 32}, {80, 24}, {24, 16}} {
		for _, language := range []string{i18n.English, i18n.Chinese} {
			t.Run(fmt.Sprintf("%v/%s", size, language), func(t *testing.T) {
				m, b := customizationFixtureModel(t)
				m.locale = i18n.New(language)
				b.snapshot.ConfigReady = true
				m.adoptSnapshot(b.snapshot)
				m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})

				global := profilepage.GlobalOverrideID
				if header := m.pageHeader(); header.owns(global) ||
					!header.owns("profiles.runtime") || !header.owns("profiles.update-all") {
					t.Fatalf("configuration entries displaced runtime or batch header actions: %v", header.actions)
				}
				grid := m.profileView().Grid(dashboardBodyWidth(m.dashboardOptions()))
				if !slices.Equal(grid.Names, b.snapshot.Profiles) || len(grid.Cards()) != 1 {
					t.Fatalf("configuration card became a subscription: %v", grid.Names)
				}
				assertCustomizationReadingOrder(t, m, []string{global, "profile.0"})
				m.focus = "profiles.create"
				m, _ = update(m, special(tea.KeyDown))
				if m.focus != global {
					t.Fatalf("Down from toolbar landed on %s", m.focus)
				}
				m, _ = update(m, special(tea.KeyTab))
				if m.focus != "profile.0" {
					t.Fatalf("Tab from global landed on %s", m.focus)
				}
				m.focus = global
				m, _ = update(m, special(tea.KeyDown))
				if m.focus != "profile.0" {
					t.Fatalf("Down from configuration landed on %s", m.focus)
				}
				m, _ = update(m, special(tea.KeyUp))
				if m.focus != global {
					t.Fatalf("Up from first subscription landed on %s", m.focus)
				}

				hit := findTarget(t, m, global)
				if _, ok := layout.Clip(hit, 0, 0, size[0], size[1]); !ok {
					t.Fatalf("configuration target not reachable: %+v", hit)
				}
				m, _ = update(m, tea.MouseClickMsg{X: hit.X, Y: hit.Y, Button: tea.MouseRight})
				if m.menu.IsOpen() || m.profilesUI.Drag.Active() {
					t.Fatal("right-clicking configuration acted on a subscription")
				}
				m, cmd := click(m, hit)
				m = acceptCustomizationFixture(t, m, cmd)
				if m.form != customizationForm || m.profileDialogs.customization.page.name != globalOverridePage || b.lastReadID != "" || m.snapshot.Applied != b.snapshot.Applied {
					t.Fatalf("opening global override changed the selected subscription or loaded a subscription editor: %q", b.lastReadID)
				}
				m, _ = update(m, special(tea.KeyEscape))
				if m.form != "" || m.focus != global {
					t.Fatalf("closing global override did not return to its entry: %q / %q", m.form, m.focus)
				}
				findTarget(t, m, global)
			})
		}
	}
}

func TestProfilesWithoutASubscriptionCanStillViewTheRunningConfiguration(t *testing.T) {
	m, backend := customizationFixtureModel(t)
	backend.snapshot.Applied, backend.snapshot.Profiles, backend.snapshot.ProfileDetails = "default", nil, nil
	backend.snapshot.ConfigReady = true
	backend.failProfileRead = true
	m.adoptSnapshot(backend.snapshot)
	m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 32})
	findTarget(t, m, profilepage.GlobalOverrideID)
	if grid := m.profileView().Grid(dashboardBodyWidth(m.dashboardOptions())); len(grid.Cards()) != 0 || len(grid.Names) != 0 {
		t.Fatal("the built-in configuration must not appear as a saved subscription")
	}
	m, cmd := click(m, findTarget(t, m, "profiles.runtime"))
	m, _ = update(m, profileJobMessage(t, cmd))
	if m.form != "runtime-config" || m.snapshot.Applied != "default" || backend.lastReadID != "" || !strings.Contains(ansi.Strip(m.View().Content), "MATCH,DIRECT") {
		t.Fatal("the default runtime configuration did not open independently of a subscription editor")
	}
}
