package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestIncrementalFocusMarkerUsesThemeFocusColor(t *testing.T) {
	for _, palette := range []struct{ name, focus string }{
		{preferences.ThemeDark, theme.Focus},
		{preferences.ThemeLight, theme.MistAmber},
	} {
		for _, category := range []string{"rules", "proxies", "groups"} {
			t.Run(palette.name+"/"+category, func(t *testing.T) {
				m, _ := customizationFixtureModel(t)
				m.theme, m.colorProfile, m.noColor = palette.name, colorprofile.TrueColor, false
				m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
				m = profileMenuRightClick(t, m, "profile.0")
				m, cmd := chooseProfileMenuItem(t, m, "edit-"+category)
				m = acceptCustomizationFixture(t, m, cmd)
				m, _ = click(m, findTarget(t, m, customizationAction(0)))
				check := func(id string, target layout.Region) {
					t.Helper()
					cell := themeViewCells(m).CellAt(target.X, target.Y)
					if cell.Content != components.IconFocus {
						t.Fatalf("%s: missing focus marker; got %q", id, cell.Content)
					}
					if m.noColor {
						if cell.Style.Fg != nil {
							t.Fatalf("%s: visible color in monochrome: %v", id, cell.Style.Fg)
						}
					} else {
						expectThemeColor(t, id+" focus color", cell.Style.Fg, palette.focus)
					}
				}
				for _, noColor := range []bool{false, true} {
					m.noColor = noColor
					row := findTarget(t, m, customizationAction(0))
					count := findTarget(t, m, customList)
					check("selected row", row)
					check("list count", count)
				}
				if category != "groups" {
					return
				}
				m, _ = click(m, findTarget(t, m, incrementalMembers))
				m, _ = update(m, tea.PasteMsg{Content: "second"})
				m, _ = update(m, special(tea.KeyTab))
				if got := m.profileDialogs.customization.page.focus; got != incrementalMemberRows {
					t.Fatalf("Tab should select a member after filtering, got %q", got)
				}
				for _, noColor := range []bool{false, true} {
					m.noColor = noColor
					check("member picker", findTarget(t, m, incrementalMemberPrefix+"second"))
				}
			})
		}
	}
}
