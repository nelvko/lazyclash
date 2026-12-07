package tui

import (
	"strings"
	"testing"

	"charm.land/bubbles/v2/viewport"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestRuntimeYAMLHighlightingPreservesSourceAndUsesTheme(t *testing.T) {
	source := "# example\n'配置: 键': [true, -12, \"12\", null]\nurl: https://example.invalid:443/a#b  # note\ntext: |-\n  port: 8080 # literal\n  第二行\n\n"
	styled := highlightRuntimeYAML(source)
	if ansi.Strip(styled) != source {
		t.Fatal("highlighting changed the YAML source")
	}
	rows := strings.Split(source, "\n")
	m := Model{width: 72, height: len(rows), screen: styled, colorProfile: colorprofile.TrueColor}
	for _, preference := range []string{preferences.ThemeDark, preferences.ThemeLight} {
		m.theme = preference
		cells := themeViewCells(m)
		for _, tc := range []struct {
			row                int
			value, dark, light string
		}{
			{0, "# example", theme.Muted, theme.MistMuted},
			{1, "键", theme.Accent, theme.MistBlue},
			{1, "true", theme.Warning, theme.MistAmber},
			{1, "-12", theme.Warning, theme.MistAmber},
			{1, "\"12\"", theme.Success, theme.MistGreen},
			{1, "null", theme.Warning, theme.MistAmber},
			{2, "#b", theme.Success, theme.MistGreen},
			{2, "# note", theme.Muted, theme.MistMuted},
			{4, "# literal", theme.Success, theme.MistGreen},
			{5, "第二行", theme.Success, theme.MistGreen},
		} {
			before, _, _ := strings.Cut(rows[tc.row], tc.value)
			want := tc.dark
			if preference == preferences.ThemeLight {
				want = tc.light
			}
			expectThemeColor(t, tc.value, cells.CellAt(ansi.StringWidth(before), tc.row).Style.Fg, want)
		}
	}
	m.noColor = true
	plain := m
	plain.screen = source
	if got := m.View().Content; got != plain.View().Content || strings.ContainsRune(got, '\x1b') {
		t.Fatal("no-color mode must display the original plain text")
	}

	// Begin inside a block scalar with both the first lines and the left
	// edge clipped. The visible content still owns its string color.
	v := viewport.New(viewport.WithWidth(4), viewport.WithHeight(1))
	v.SetContent(styled)
	v.SetYOffset(4)
	v.SetXOffset(8)
	m = Model{width: 4, height: 1, screen: v.View(), theme: preferences.ThemeDark, colorProfile: colorprofile.TrueColor}
	if ansi.Strip(m.screen) != "8080" {
		t.Fatalf("clipped viewport shows %q", ansi.Strip(m.screen))
	}
	expectThemeColor(t, "scrolled block scalar", themeViewCells(m).CellAt(0, 0).Style.Fg, theme.Success)
}

func TestRuntimeYAMLHighlightingFallsBackToSource(t *testing.T) {
	source := "port: 8080\ninvalid: @value"
	if got := highlightRuntimeYAML(source); got != source {
		t.Fatal("a lexer error must leave the whole configuration readable")
	}
}
