package tui

import (
	"strings"
	"testing"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestCompactCustomizationDiffDistinguishesScalarsPathsAndCollections(t *testing.T) {
	before := []byte(`allow-lan: true
dns:
  listen: 127.0.0.1:53
  nameserver: [A, B, C]
dns.listen: literal
empty-list: []
empty-map: {}
escape: "first\nsecond"
numbers: true
quoted-arrow: "east → west"
removed: null
unchanged: "true"
`)
	after := []byte(`allow-lan: false
authentication: []
dns:
  listen: ""
  nameserver: [A, D, C]
dns.listen: nested-lookalike
escape: "new\e"
numbers: "true"
quoted-arrow: "north → south"
same-default: null
unchanged: !!str true
`)
	want := `~ allow-lan: true → false
+ authentication: []
~ dns.listen: 127.0.0.1:53 → ""
@@ dns.nameserver @@
-   - B
+   - D
~ "dns.listen": literal → nested-lookalike
- empty-list: []
- empty-map: {}
~ escape: "first\nsecond" → "new\x1b"
~ numbers: true → "true"
~ quoted-arrow: "east → west" → "north → south"
- removed: null
+ same-default: null
`
	text, changes := compactCustomizationDiff(before, after, "unchanged", "rule diff limit")
	if text != want {
		t.Fatalf("compact diff:\n%s\nwant:\n%s", text, want)
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	styled := styleCompactCustomizationDiff(lines, changes)
	for i, line := range lines {
		if got := ansi.Strip(styled[i]); got != line {
			t.Fatalf("styling modified line %d: %q instead of %q", i, got, line)
		}
	}
	const surface = theme.GridCardBackground
	if !strings.Contains(styled[11], theme.Render(`"east → west"`, theme.Error, surface, false)) ||
		!strings.Contains(styled[11], theme.Render(`"north → south"`, theme.Success, surface, false)) {
		t.Fatal("a quoted arrow changed the replacement color boundaries")
	}
	for _, row := range []int{1, 4, 5, 7, 8, 12, 13} {
		ink := theme.Success
		if lines[row][0] == '-' {
			ink = theme.Error
		}
		if got, want := styled[row], theme.Render(lines[row], ink, surface, false); got != want {
			t.Errorf("row %q must use one foreground from sign to value: %q, want %q", lines[row], got, want)
		}
	}
}

func TestCompactCustomizationDiffPaintsNestedWideKeysAndValues(t *testing.T) {
	before := []byte("dns:\n  旧项: old\n  字段: 旧 → 值\n")
	after := []byte("dns:\n  新项: []\n  字段: 新 → 值\n")
	text, replacements := compactCustomizationDiff(before, after, "unchanged", "rule diff limit")
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	styled := styleCompactCustomizationDiff(lines, replacements)
	const surface = theme.GridCardBackground
	wants := map[string]string{
		"+ dns.新项: []":  theme.Render("+ dns.新项: []", theme.Success, surface, false),
		"- dns.旧项: old": theme.Render("- dns.旧项: old", theme.Error, surface, false),
		`~ dns.字段: "旧 → 值" → "新 → 值"`: theme.Render("~ dns.字段: ", theme.Foreground, surface, false) +
			theme.Render(`"旧 → 值"`, theme.Error, surface, false) +
			theme.Render(" → ", theme.Foreground, surface, false) +
			theme.Render(`"新 → 值"`, theme.Success, surface, false),
	}
	for i, line := range lines {
		if got := styled[i]; got != wants[line] {
			t.Errorf("wrong semantic colors for %q: %q", line, got)
		}
		delete(wants, line)
	}
	if len(wants) > 0 {
		t.Fatalf("missing compact rows: %v", wants)
	}
}

func TestCompactCustomizationDiffRemainsSafeAtPreviewLimit(t *testing.T) {
	// A cutoff can split a value containing wide glyphs or omit later
	// replacement rows entirely. Neither should corrupt styling or indexing.
	m, _ := customizationFixtureModel(t)
	before := []byte("a: short\nz: true\n")
	after := []byte("a: " + strings.Repeat("界", 40_000) + "\nz: false\n")
	diff, changes := compactCustomizationDiff(before, after, "unchanged", "rule diff limit")
	lines := strings.Split(m.workspaceInlineText(diff), "\n")
	styled := styleCompactCustomizationDiff(lines, changes)
	if !m.profileDialogs.customization.inlineLimited || len(lines) != 1 || !utf8.ValidString(lines[0]) ||
		ansi.Strip(styled[0]) != lines[0] || !strings.HasPrefix(lines[0], "~ a: short → 界") {
		t.Fatal("the compact diff did not preserve UTF-8 and style at the preview limit")
	}
	if got, changes := compactCustomizationDiff([]byte("rules: [A, B]\n"), []byte("# only formatting\nrules:\n  - A\n  - B\n"), "unchanged", "rule diff limit"); got != "unchanged" || len(changes) != 0 {
		t.Fatalf("format-only difference reported changes: %q", got)
	}
	if got, changes := compactCustomizationDiff([]byte("rules: ["), after, "unchanged", "rule diff limit"); got != "" || len(changes) != 0 {
		t.Fatalf("malformed YAML was rendered as a valid diff: %q", got)
	}
}

func TestProfileWorkspaceExpandsCompactDiffWithSearchAndExactRawAlternative(t *testing.T) {
	for _, tc := range []struct {
		theme, background, foreground, oldInk, newInk string
		lang                                          string
		width, height                                 int
	}{
		{preferences.ThemeDark, theme.GridCardBackground, theme.Foreground, theme.Error, theme.Success, i18n.Chinese, 132, 38},
		{preferences.ThemeLight, theme.MistCard, theme.MistBody, theme.MistRed, theme.MistGreen, i18n.English, 80, 24},
	} {
		t.Run(tc.theme, func(t *testing.T) {
			m := openWorkspaceFooterFixture(t, tc.lang, tc.width, tc.height)
			m.theme, m.colorProfile, m.noColor = tc.theme, colorprofile.TrueColor, false
			c := &m.profileDialogs.customization
			c.draft.Source = []byte("allow-lan: true\ndns: {listen: '127.0.0.1:53'}\nlegacy: true\nrules: [A, B, C]\n")
			c.draft.Effective = []byte("allow-lan: false\nauthentication: []\ndns: {listen: ''}\nrules: [A, D, C]\n")
			m.profileDialogs.customization.fullDiff = true
			m, _ = click(m, findTarget(t, m, customizationPreviewPrefix+"diff"))
			preview := findTarget(t, m, customDocument)
			compact := "~ allow-lan: true → false"
			plain := ansi.Strip(m.View().Content)
			for _, phrase := range []string{compact, "+ authentication: []", `~ dns.listen: 127.0.0.1:53 → ""`, "@@ rules @@"} {
				if !strings.Contains(plain, phrase) {
					t.Fatalf("expected compact workspace preview to display %q:\n%s", phrase, plain)
				}
			}
			if strings.Contains(plain, "@@ allow-lan @@") || strings.Contains(plain, "@@ authentication @@") {
				t.Fatal("raw scalar hunks leaked into the compact preview")
			}
			canvas := themeViewCells(m)
			// The first line starts after the workspace border and line-number gutter.
			base := preview.X + 1 + m.profileDialogs.customization.inline.digits + 3
			for _, x := range []int{preview.X, preview.X + 1, base, base + ansi.StringWidth(compact), preview.X + preview.W - 2} {
				expectThemeColor(t, "compact preview uses one surface", canvas.CellAt(x, preview.Y).Style.Bg, tc.background)
			}
			for _, col := range []int{0, 2, ansi.StringWidth("~ allow-lan: true ")} {
				expectThemeColor(t, "modification marker, field name and arrow stay neutral", canvas.CellAt(base+col, preview.Y).Style.Fg, tc.foreground)
			}
			for _, col := range []int{0, 2, len("+ authentication: ")} {
				expectThemeColor(t, "added row sign, field and value", canvas.CellAt(base+col, preview.Y+1).Style.Fg, tc.newInk)
			}
			for _, col := range []int{0, 2, len("- legacy: ")} {
				expectThemeColor(t, "removed row sign, field and value", canvas.CellAt(base+col, preview.Y+3).Style.Fg, tc.oldInk)
			}
			expectThemeColor(t, "previous value", canvas.CellAt(base+len("~ allow-lan: "), preview.Y).Style.Fg, tc.oldInk)
			expectThemeColor(t, "new value", canvas.CellAt(base+ansi.StringWidth("~ allow-lan: true → "), preview.Y).Style.Fg, tc.newInk)

			wantCompact := strings.Join(m.profileDialogs.customization.inline.lines, "\n")
			m, cmd := click(m, findTarget(t, m, customOpenDocument))
			m, _ = update(m, profileJobMessage(t, cmd))
			v := &m.profileDialogs.runtimeConfig
			if m.form != "runtime-config" || !v.expanded || v.diff == nil || v.diff.raw ||
				strings.Join(v.lines, "\n") != wantCompact || v.view.Width()+v.digits+3 < preview.W-1 || v.view.Height() <= preview.H {
				t.Fatalf("Expand did not show the same compact document in a larger viewport: preview %dx%d, expanded %dx%d",
					preview.W, preview.H, v.view.Width()+v.digits+3, v.view.Height())
			}
			compactMode, rawMode, close := findTarget(t, m, runtimeCompactID), findTarget(t, m, runtimeRawDiffID), findTarget(t, m, runtimeCloseID)
			if compactMode.Y != rawMode.Y || rawMode.Y != close.Y ||
				compactMode.X+compactMode.W != rawMode.X || rawMode.X+rawMode.W >= close.X {
				t.Fatalf("expected left segment pair and a right Close, got %+v/%+v/%+v", compactMode, rawMode, close)
			}
			screen := ansi.Strip(m.View().Content)
			footer := strings.Split(screen, "\n")[compactMode.Y]
			if !strings.Contains(footer, m.tr("customization.workspace.compact_diff")) ||
				!strings.Contains(footer, m.tr("customization.workspace.raw_diff")) {
				t.Fatalf("both modes should be visible without a menu: %q", footer)
			}
			search := findTarget(t, m, runtimeSearchID)
			canvas = themeViewCells(m)
			textCol := search.X + v.digits + 3
			expectThemeColor(t, "expanded previous value", canvas.CellAt(textCol+len("~ allow-lan: "), search.Y+1).Style.Fg, tc.oldInk)
			expectThemeColor(t, "expanded new value", canvas.CellAt(textCol+ansi.StringWidth("~ allow-lan: true → "), search.Y+1).Style.Fg, tc.newInk)
			m, _ = update(m, tea.PasteMsg{Content: "must not write document"})
			if got := strings.Join(m.profileDialogs.runtimeConfig.lines, "\n"); got != wantCompact || m.busy {
				t.Fatal("read-only expanded document accepted paste")
			}

			m, _ = update(m, key("/"))
			m, _ = update(m, tea.PasteMsg{Content: "allow-lan"})
			m, _ = update(m, special(tea.KeyEnter))
			if v := m.profileDialogs.runtimeConfig; v.query != "allow-lan" || len(v.matches) != 1 {
				t.Fatalf("compact diff was not searchable: %q / %d matches", v.query, len(v.matches))
			}
			m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
			if m.profileDialogs.runtimeConfig.diff.focus != runtimeRawDiffID || m.profileDialogs.runtimeConfig.diff.raw {
				t.Fatal("Shift+Tab should focus Raw without changing the selected format")
			}
			m, _ = update(m, special(tea.KeyEnter))
			wantRaw := "@@ allow-lan @@\n- allow-lan: true\n+ allow-lan: false\n" +
				"@@ authentication @@\n+ authentication: []\n@@ dns @@\n-   listen: 127.0.0.1:53\n+   listen: \"\"\n" +
				"@@ legacy @@\n- legacy: true\n@@ rules @@\n-   - B\n+   - D"
			if v := m.profileDialogs.runtimeConfig; !v.diff.raw || v.query != "allow-lan" || len(v.matches) != 3 ||
				strings.Join(v.lines, "\n") != wantRaw {
				t.Fatalf("Raw did not retain the exact diff and reapply the search: %q / %d matches", strings.Join(v.lines, "\n"), len(v.matches))
			}
			m, _ = click(m, findTarget(t, m, runtimeCompactID))
			if v := m.profileDialogs.runtimeConfig; v.diff.raw || v.query != "allow-lan" || len(v.matches) != 1 ||
				strings.Join(v.lines, "\n") != wantCompact {
				t.Fatal("clicking Compact did not restore its representation and search")
			}
			m, _ = update(m, special(tea.KeyEscape))
			if m.form != customizationForm || m.profileDialogs.customization.previewTab != "diff" ||
				m.profileDialogs.customization.page.focus != customOpenDocument || !strings.Contains(ansi.Strip(m.View().Content), compact) {
				t.Fatal("closing the full viewer did not restore the compact workspace and its focus")
			}

			c = &m.profileDialogs.customization
			c.draft.Source = []byte("long: old\n")
			c.draft.Effective = []byte("long: " + strings.Repeat("界", 80) + "\n")
			c.inlineKey = ""
			m, _ = update(m, tea.WindowSizeMsg{Width: 60, Height: 24})
			m, _ = click(m, findTarget(t, m, customDocument))
			m, _ = update(m, special(tea.KeyRight))
			if m.profileDialogs.customization.inline.view.XOffset() == 0 {
				t.Fatal("a long compact scalar line cannot scroll horizontally")
			}
			assertCanvas(t, m.View().Content, 60, 24)
		})
	}
}
