package tui

import (
	"strings"
	"testing"

	"charm.land/bubbles/v2/viewport"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/app"
)

func TestRuntimeYAMLHighlightingPreservesSourceAndUsesTheme(t *testing.T) {
	source := "# example\n'配置: 键': [true, -12, \"12\", null]\nurl: https://example.invalid:443/a#b  # note\ntext: |-\n  port: 8080 # literal\n  第二行\n\n"
	styled := highlightRuntimeYAML(source)
	if ansi.Strip(styled) != source {
		t.Fatal("highlighting changed the YAML source")
	}
	rows := strings.Split(source, "\n")
	m := Model{width: 72, height: len(rows), screen: styled, colorProfile: colorprofile.TrueColor}
	for _, theme := range []string{app.ThemeDark, app.ThemeLight} {
		m.theme = theme
		cells := themeViewCells(m)
		for _, tc := range []struct {
			row                int
			value, dark, light string
		}{
			{0, "# example", muted, mistMuted},
			{1, "键", accent, mistBlue},
			{1, "true", warning, mistAmber},
			{1, "-12", warning, mistAmber},
			{1, "\"12\"", success, mistGreen},
			{1, "null", warning, mistAmber},
			{2, "#b", success, mistGreen},
			{2, "# note", muted, mistMuted},
			{4, "# literal", success, mistGreen},
			{5, "第二行", success, mistGreen},
		} {
			before, _, _ := strings.Cut(rows[tc.row], tc.value)
			want := tc.dark
			if theme == app.ThemeLight {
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
	m = Model{width: 4, height: 1, screen: v.View(), theme: app.ThemeDark, colorProfile: colorprofile.TrueColor}
	if ansi.Strip(m.screen) != "8080" {
		t.Fatalf("clipped viewport shows %q", ansi.Strip(m.screen))
	}
	expectThemeColor(t, "scrolled block scalar", themeViewCells(m).CellAt(0, 0).Style.Fg, success)
}

func TestRuntimeYAMLHighlightingFallsBackToSource(t *testing.T) {
	source := "port: 8080\ninvalid: @value"
	if got := highlightRuntimeYAML(source); got != source {
		t.Fatal("a lexer error must leave the whole configuration readable")
	}
}
