package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/theme"

	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/components"
)

func TestSettingsDropdownShowsPendingChoiceAcrossColorProfiles(t *testing.T) {
	for _, tc := range []struct {
		name, theme string
		profile     colorprofile.Profile
		wantCursor  bool
	}{
		{"Mist ANSI16", preferences.ThemeLight, colorprofile.ANSI, true},
		{"Mariana ANSI16", preferences.ThemeDark, colorprofile.ANSI, false},
		{"Mist ANSI256", preferences.ThemeLight, colorprofile.ANSI256, true},
		{"Mist truecolor", preferences.ThemeLight, colorprofile.TrueColor, true},
		{"Mist no color", preferences.ThemeLight, colorprofile.ASCII, true},
		{"Mariana truecolor", preferences.ThemeDark, colorprofile.TrueColor, false},
		{"No color", preferences.ThemeDark, colorprofile.ASCII, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
			directionCleanup(t, &m)
			m.theme, m.colorProfile, m.noColor = tc.theme, tc.profile, tc.profile == colorprofile.ASCII
			m.page, m.focus, m.width, m.height = "settings", "settings.language", 120, 32
			m.layout()
			ownerMarker := func() bool {
				trigger := findTarget(t, m, "settings.language")
				line := strings.Split(m.View().Content, "\n")[trigger.Y]
				caption := ansi.Strip(ansi.Cut(line, 0, trigger.X))
				return strings.Contains(strings.Join(strings.Fields(caption), " "), "› "+m.tr("dashboard.language.title"))
			}
			if tc.wantCursor && !ownerMarker() {
				t.Fatal("closed language selector has no keyboard focus marker")
			}
			if tc.theme == preferences.ThemeLight && tc.profile == colorprofile.TrueColor {
				field := findTarget(t, m, "settings.language")
				screen := themeViewCells(m)
				gap := screen.CellAt(field.X-1, field.Y).Style.Bg
				face := screen.CellAt(field.X+components.DropdownGutter, field.Y).Style.Bg
				expectThemeColor(t, "space between setting name and trigger", gap, theme.MistCard)
				if face == nil || rgba(face) == rgba(gap) {
					t.Fatal("keyboard focus merged the dropdown face into its settings card")
				}
			}
			m, _ = update(m, special(tea.KeyEnter))
			if !m.menu.IsOpen() || tc.wantCursor && ownerMarker() {
				t.Fatal("opening the menu did not transfer visible focus to the popup")
			}
			m, _ = update(m, special(tea.KeyHome))
			popupRow := func(index int) string {
				b := m.menu.Bounds()
				row := strings.Split(m.View().Content, "\n")[b.Y+1+index]
				return ansi.Cut(row, b.X, b.X+b.W)
			}
			before := popupRow(1)
			bounds := m.menu.Bounds()
			m, _ = update(m, special(tea.KeyDown))
			after := popupRow(1)
			saved := ansi.Strip(popupRow(0))
			if m.menu.Bounds() != bounds || m.menu.SelectedIndex() != 1 || before == after || strings.Contains(ansi.Strip(after), "›") != tc.wantCursor ||
				strings.Contains(saved, "›") || !strings.Contains(saved, "✓") || strings.Contains(ansi.Strip(after), "✓") {
				t.Fatalf("arrow navigation did not indicate the pending option: before %q, after %q", before, after)
			}
			if tc.theme == preferences.ThemeLight && tc.profile == colorprofile.TrueColor {
				screen := themeViewCells(m)
				frame := screen.CellAt(bounds.X, bounds.Y).Style
				ink := theme.ForegroundForProfile(lipgloss.Color(theme.Border), tc.profile, true)
				if frame.Fg == nil || rgba(frame.Fg) != rgba(ink) {
					t.Fatalf("dropdown edge color %v, want theme border %v", frame.Fg, ink)
				}
			}
			m, _ = update(m, special(tea.KeyEscape))
			if m.menu.IsOpen() || m.focus != "settings.language" || tc.wantCursor && !ownerMarker() {
				t.Fatal("closing the menu did not restore focus to its field")
			}
		})
	}
}

func TestLightSettingsCopyAddressMarksItsRowOnTab(t *testing.T) {
	for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256, colorprofile.ANSI, colorprofile.ASCII} {
		t.Run(profile.String(), func(t *testing.T) {
			b := &fakeBackend{snapshot: settingsTestSnapshot()}
			b.snapshot.RuntimeSettings.ProxyUserCount = 1
			b.snapshot.RuntimeSettings.MixedPort = 7897
			m := focusedPortsEntry(b, 160, 45)
			m.theme, m.colorProfile, m.noColor = preferences.ThemeLight, profile, profile == colorprofile.ASCII
			m.focus = "settings.copyProxyAddress"
			m.revealContentFocus()
			m.layout()
			m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
			if m.focus == "settings.copyProxyAddress" {
				t.Fatal("Shift+Tab did not leave the address action")
			}
			m, _ = update(m, special(tea.KeyTab))
			caption := strings.Join(strings.Fields(ansi.Strip(m.View().Content)), " ")
			if m.focus != "settings.copyProxyAddress" || !strings.Contains(caption, "› "+m.tr("settings.proxyAddress")) {
				t.Fatal("Tab returned to the address action without a visible row marker")
			}
		})
	}
}
