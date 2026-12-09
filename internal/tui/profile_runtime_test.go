package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestRuntimeConfigOpensFromFixedHeaderAndScrollsIndependently(t *testing.T) {
	for _, size := range [][2]int{{40, 12}, {80, 24}, {120, 32}} {
		m := headerModel("profiles", size[0], size[1])
		m.snapshot.ConfigReady = true
		m.snapshot.Service.Active = false
		m.layout()
		header := findTarget(t, m, "profiles.runtime")
		refresh := findTarget(t, m, "profiles.update-all")
		if header.Y != refresh.Y || header.X+header.W > refresh.X || !strings.Contains(headerText(m), profileRuntimeIcon) {
			t.Fatal("runtime viewer must precede update in the fixed header")
		}
		m.focus = refresh.ID
		m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
		if m.focus != header.ID {
			t.Fatal("reverse Tab skipped the viewer")
		}
		m, cmd := update(m, special(tea.KeyEnter))
		if cmd == nil || m.form != "runtime-config" {
			t.Fatal("header did not open the viewer")
		}
		msg := cmd()
		if batch, ok := msg.(tea.BatchMsg); ok {
			msg = batch[0]()
		}
		m, _ = update(m, msg)
		if !strings.Contains(ansi.Strip(m.screen), "mode: rule") || !strings.Contains(m.profileDialogs.runtimeConfig.documentView(), yamlKey+"mode") {
			t.Fatal("highlighted runtime YAML missing from viewer")
		}
		before := m.scroll
		m, _ = update(m, special(tea.KeyEnd))
		if m.scroll != before || !strings.Contains(ansi.Strip(m.screen), "ipv6: true") {
			t.Fatal("End failed to reach the last line independently of the page")
		}
		m, _ = click(m, findTarget(t, m, "runtime-config.close"))
		if m.form != "" || m.focus != header.ID || m.profileDialogs.runtimeConfig.view.GetContent() != "" {
			t.Fatal("closing must release the document and restore header focus")
		}
		m.snapshot.Profiles = nil
		m.layout()
		findTarget(t, m, header.ID)
		_, read := m.profileAction(header.ID)
		late := read()
		m, _ = update(m, special(tea.KeyEscape))
		m, _ = update(m, late)
		if m.busy || m.form != "" || m.profileDialogs.runtimeConfig.view.GetContent() != "" {
			t.Fatal("a cancelled read reopened the viewer")
		}
		m.snapshot.ConfigReady = false
		m.layout()
		if hasAction(m.targets, header.ID) {
			t.Fatal("viewer offered without a deployed configuration")
		}
	}
}

func TestRuntimeConfigSearchKeepsYAMLColorsAndMovesBetweenOccurrences(t *testing.T) {
	source := "mode: rule\n# mode: rule · mode: rule\n" + strings.Repeat("# filler\n", 28) + "other: 'MODE: RULE'"
	m := headerModel("profiles", 80, 24)
	m.form = "runtime-config"
	m.profileDialogs.runtimeConfig = newRuntimeConfigViewer(source)
	m.theme, m.colorProfile, m.noColor = preferences.ThemeDark, colorprofile.TrueColor, false
	m.layout()
	m, _ = update(m, key("/"))
	if cursor := m.View().Cursor; cursor == nil || cursor.Y != findTarget(t, m, runtimeSearchID).Y {
		t.Fatal("slash did not focus the search field")
	}
	m, _ = update(m, tea.PasteMsg{Content: "mode: rule"})
	m, _ = update(m, special(tea.KeyEnter))
	checkHit := func(index int, status string) {
		t.Helper()
		v := m.profileDialogs.runtimeConfig
		if v.current != index || len(v.matches) != 3 || v.input.Focused() || !strings.Contains(ansi.Strip(m.screen), status) {
			t.Fatalf("current = %d of %d, want %s", v.current+1, len(v.matches), status)
		}
	}
	checkHit(0, "1/3 · Ln 1, Col 1")
	lines := strings.Split(ansi.Strip(m.screen), "\n")
	row := slices.IndexFunc(lines, func(line string) bool { return strings.Contains(line, "1 › mode: rule") })
	if row < 0 {
		t.Fatal("current hit missing from the numbered document")
	}
	col := strings.Index(lines[row], "mode: rule")
	// The gutter uses a multibyte marker, so convert the prefix to cells.
	col = ansi.StringWidth(lines[row][:col])
	screen := themeViewCells(m)
	for _, check := range []struct {
		offset int
		fg     string
	}{{0, theme.Accent}, {4, theme.Foreground}, {6, theme.Success}} {
		cell := screen.CellAt(col+check.offset, row)
		expectThemeColor(t, "YAML foreground inside current hit", cell.Style.Fg, check.fg)
		expectThemeColor(t, "current hit background", cell.Style.Bg, theme.ButtonSelectedBackground)
		if cell.Style.Underline != uv.UnderlineSingle {
			t.Fatal("current hit lost its underline at a syntax boundary")
		}
	}
	expectThemeColor(t, "other hit", screen.CellAt(col+2, row+1).Style.Bg, theme.SelectionBackground)
	expectThemeColor(t, "gap between matches", screen.CellAt(col+12, row+1).Style.Bg, theme.YAMLEditorBackground)
	m, _ = update(m, key("n"))
	checkHit(1, "2/3 · Ln 2, Col 3")
	m, _ = update(m, key("n"))
	checkHit(2, "3/3 · Ln 2, Col 16")
	screen = themeViewCells(m)
	previous, current := screen.CellAt(col+2, row+1), screen.CellAt(col+15, row+1)
	expectThemeColor(t, "selected comment occurrence", current.Style.Fg, theme.Muted)
	expectThemeColor(t, "previous occurrence background", previous.Style.Bg, theme.SelectionBackground)
	if current.Style.Underline != uv.UnderlineSingle || previous.Style.Underline == uv.UnderlineSingle {
		t.Fatal("the underline did not follow the jump within the comment")
	}
	m, _ = update(m, key("n"))
	checkHit(0, "1/3 · Ln 1, Col 1")
	m, _ = update(m, key("N"))
	checkHit(2, "3/3 · Ln 2, Col 16")

	// A fresh draft accepts viewer shortcuts as literal text. Cancelling
	// restores the committed query and its selected occurrence.
	m, _ = update(m, key("/"))
	for _, char := range []string{"?", "n", "N", "/", "q", " "} {
		m, _ = update(m, key(char))
	}
	if m.profileDialogs.runtimeConfig.input.Value() != "?nN/q " || m.tooltip.open != "" {
		t.Fatal("the viewer intercepted keys intended for search")
	}
	m, _ = update(m, special(tea.KeyEscape))
	checkHit(2, "3/3 · Ln 2, Col 16")
	if m.profileDialogs.runtimeConfig.input.Value() != "mode: rule" {
		t.Fatal("Escape did not restore the previous search")
	}
	m, _ = update(m, key("/"))
	m, _ = update(m, tea.PasteMsg{Content: "38;2;"})
	m, _ = update(m, special(tea.KeyEnter))
	m, _ = update(m, key("N"))
	if len(m.profileDialogs.runtimeConfig.matches) != 0 || !strings.Contains(ansi.Strip(m.screen), "No matches") {
		t.Fatal("a search matched an ANSI sequence or lost its empty result")
	}
	m, _ = update(m, key("/"))
	m, _ = update(m, special(tea.KeyEnter))
	if m.profileDialogs.runtimeConfig.query != "" || strings.Contains(ansi.Strip(m.screen), "No matches") {
		t.Fatal("empty search did not clear the query")
	}
	m, _ = click(m, findTarget(t, m, runtimeSearchID))
	m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	m, _ = update(m, special(tea.KeyEnter))
	if v := m.profileDialogs.runtimeConfig; m.form != "" || v.lines != nil || v.matches != nil || v.input.Value() != "" {
		t.Fatal("closing the viewer retained search or source data")
	}
}

func TestRuntimeConfigGutterAndSearchAtLongLineEnd(t *testing.T) {
	source := strings.Repeat("# short\n", 100) + "label: " + strings.Repeat("界", 50) + "e\u0301[.]"
	v := newRuntimeConfigViewer(source)
	v.setSize(31, 2)
	if line := strings.Split(v.documentView(), "\n")[0]; !strings.HasPrefix(ansi.Strip(line), "  1 │ # short") {
		t.Fatal("line numbers did not reserve three digits from the first row")
	}
	v.input.SetValue("[.]")
	v.search()
	if v.current != 0 || len(v.matches) != 1 || v.matches[0] != (runtimeConfigMatch{100, 108, 111}) {
		t.Fatalf("literal match after wide and combining characters = %v", v.matches)
	}
	line := strings.Split(v.documentView(), "\n")[1]
	if plain := ansi.Strip(line); !strings.HasPrefix(plain, "101 › ") || !strings.Contains(plain, "[.]") {
		t.Fatalf("rightmost match did not scroll into view with fixed gutter: %q", plain)
	}
	v.view.ScrollRight(1000)
	if line := strings.Split(ansi.Strip(v.documentView()), "\n")[1]; !strings.HasSuffix(line, "[.]") || ansi.StringWidth(line) != 31 {
		t.Fatalf("the gutter clipped the end of the longest line: %q", line)
	}
	v.input.SetValue("\u0301")
	v.search()
	if len(v.matches) != 1 || v.matches[0] != (runtimeConfigMatch{100, 107, 108}) {
		t.Fatalf("partial grapheme did not select its whole cell: %v", v.matches)
	}
	v.input.SetValue("101")
	v.search()
	if len(v.matches) != 0 {
		t.Fatal("search included the gutter")
	}
	v.input.SetValue("# short")
	v.search()
	v.jump(1)
	if v.view.YOffset() != 0 || v.view.XOffset() != 0 {
		t.Fatal("wrapping to the first hit did not restore both scroll axes")
	}
}

func TestRuntimeConfigNavigationAfterManualScrolling(t *testing.T) {
	m := headerModel("profiles", 40, 12)
	m.form = "runtime-config"
	pad := strings.Repeat("# padding\n", 20)
	m.profileDialogs.runtimeConfig = newRuntimeConfigViewer("hit: hit\n" + pad + "wide: " + strings.Repeat("界", 24) + "hit\n" + pad + "last: hit\n" + pad)
	m.layout()
	m, _ = update(m, special(tea.KeyEnd))
	m, _ = update(m, key("/"))
	m, _ = update(m, tea.PasteMsg{Content: "hit"})
	m, _ = update(m, special(tea.KeyEnter))
	check := func(index int, fragment string) {
		t.Helper()
		v := &m.profileDialogs.runtimeConfig
		if len(v.matches) != 4 || v.current != index || !strings.Contains(ansi.Strip(v.documentView()), fragment) {
			t.Fatalf("expected hit %d with %q visible, got hit %d at offsets (%d,%d)", index+1, fragment, v.current+1, v.view.XOffset(), v.view.YOffset())
		}
	}
	check(0, "1 › hit: hit") // Every match was above the viewport when the query was submitted.
	m, _ = update(m, key("n"))
	check(1, "1 › hit: hit")
	m, _ = update(m, tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	m, _ = update(m, special(tea.KeyEnd))
	m, _ = update(m, key("n"))
	check(2, "界hit")
	if m.profileDialogs.runtimeConfig.view.XOffset() == 0 {
		t.Fatal("the native jump did not reveal the match beyond the right edge")
	}
	m, _ = update(m, special(tea.KeyHome))
	m, _ = update(m, key("N"))
	check(1, "1 › hit: hit")
	m, _ = update(m, key("N"))
	check(0, "1 › hit: hit")
	m, _ = update(m, key("N"))
	check(3, "43 › last: hit")
}
