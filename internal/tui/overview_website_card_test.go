package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/service"
)

func TestWebsiteCardShowsPerSiteResultAndActions(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		sites := app.DefaultWebsites()
		sites[2].Name = "状态页面"
		o := dashboardOptions{websites: sites, Locale: i18n.New(language), tooltips: &tooltipState{}, Snapshot: app.Snapshot{
			Installed: true, MixedPort: 7890, Service: service.Status{Active: true, State: "active"},
		}}
		o.websiteTests.rows = map[string]websiteTestRow{
			sites[0].URL: {result: app.WebsiteTestResult{StatusCode: 200, Duration: 123 * time.Millisecond}},
			sites[1].URL: {result: app.WebsiteTestResult{StatusCode: 403, Duration: 37 * time.Millisecond}},
			sites[2].URL: {err: context.DeadlineExceeded},
		}
		for _, width := range []int{72, 64, 52, 44, 24, 16} {
			card := overviewWebsiteCard(o, width)
			view := strings.Join(card.lines, "\n")
			assertCanvas(t, view, width, len(card.lines))
			assertRegions(t, card.targets, width, len(card.lines))
			if !hasAction(card.targets, "website.all") || !hasAction(card.targets, "website.add") {
				t.Fatalf("width %d: missing card actions", width)
			}
			if (strings.Count(view, iconTestAll)+strings.Count(view, o.Locale.T("dashboard.website.all"))) != 1 || strings.Count(view, "＋") != 1 || strings.Contains(view, "⣶") {
				t.Fatalf("width %d: incorrect header or site-name glyphs", width)
			}
			var add, all hitRegion
			for _, hit := range card.targets {
				switch hit.ID {
				case "website.add":
					add = hit
				case "website.all":
					all = hit
				}
			}
			if all.tip.owner != all.ID || !all.tip.onFocus || all.tip.text != o.Locale.T("dashboard.website.allTooltip") {
				t.Fatalf("width %d: missing test-all tooltip on the action: %+v", width, all)
			}
			if width >= 24 && (add.Y != all.Y || add.X+add.W != all.X || all.X+all.W != width-2 || add.W != 5 || all.W < 5) {
				t.Fatalf("width %d: add and test all do not share equal slots at the right edge: add %+v, test all %+v", width, add, all)
			}
			var buttons []hitRegion
			for _, hit := range card.targets {
				if strings.HasPrefix(hit.ID, "website.site.") {
					buttons = append(buttons, hit)
				}
			}
			inner := overviewInnerWidth(width)
			columns := websiteColumns(inner)
			cellWidth := (inner - 2*(columns-1)) / columns
			visible := min(len(sites), websiteCapacity(inner))
			if len(buttons) != visible || hasAction(card.targets, "website.viewAll") != (visible < len(sites)) {
				t.Fatalf("width %d: got %d website buttons", width, len(buttons))
			}
			for i, hit := range buttons {
				site := sites[i]
				name := findTarget(t, Model{targets: card.targets}, overviewWebsiteDragID(site))
				label := ansi.Strip(ansi.Cut(card.lines[name.Y], name.X, name.X+name.W))
				if hit.ID != websiteActionID(site) || hit.Y != name.Y+1 ||
					label != site.Name || hasAction(card.overviewFocusRegions(), name.ID) {
					t.Fatalf("width %d: draggable name %q at %+v, test action %+v", width, label, name, hit)
				}
				tileX := 2 + (i%columns)*(cellWidth+2)
				if name.X != tileX+(cellWidth-ansi.StringWidth(site.Name))/2 || hit.X != tileX+(cellWidth-hit.W)/2 {
					t.Fatalf("width %d: %s name and result are not centered in the %d-cell site tile: name %+v, result %+v", width, site.Name, cellWidth, name, hit)
				}
			}
			a, b := buttons[0], buttons[1]
			switch width {
			case 72:
				c := buttons[2]
				if a.Y != b.Y || b.Y != c.Y || !(a.X < b.X && b.X < c.X) {
					t.Fatalf("wide card should fit all three sites in one row: %+v", buttons)
				}
			case 52:
				c := buttons[2]
				if a.Y != b.Y || c.Y <= a.Y || a.X >= b.X || c.X >= b.X {
					t.Fatalf("medium card should flow into two columns: %+v", buttons)
				}
			case 24, 16:
				if a.Y >= b.Y {
					t.Fatalf("narrow card should stack sites around a shared center: %+v", buttons)
				}
			}
			if width == 24 || width == 72 {
				for i, want := range []string{"123 ms", "37 ms", o.Locale.T("dashboard.website.timeout")}[:visible] {
					hit := buttons[i]
					got := ansi.Strip(ansi.Cut(card.lines[hit.Y], hit.X, hit.X+hit.W))
					if got != want {
						t.Fatalf("%s width %d: %s displays %q, want %q", language, width, sites[i].Name, got, want)
					}
				}
			}
		}

		o.websiteTests.rows[sites[0].URL] = websiteTestRow{err: errors.New("private diagnostic")}
		o.websiteTests.rows[sites[1].URL] = websiteTestRow{result: app.WebsiteTestResult{StatusCode: 503, Duration: 260 * time.Microsecond}}
		delete(o.websiteTests.rows, sites[2].URL)
		card := overviewWebsiteCard(o, 70)
		view := ansi.Strip(strings.Join(card.lines, "\n"))
		for i, want := range []string{o.Locale.T("dashboard.status.failed"), "1 ms", iconTestAll} {
			hit := findTarget(t, Model{targets: card.targets}, websiteActionID(sites[i]))
			if got := ansi.Strip(ansi.Cut(card.lines[hit.Y], hit.X, hit.X+hit.W)); got != want {
				t.Fatalf("site %s displays %q, want %q", sites[i].Name, got, want)
			}
		}
		if strings.Contains(view, "private diagnostic") || strings.Contains(view, "503") {
			t.Fatal("website row exposed a diagnostic or HTTP status")
		}
		o.websiteTests.rows[sites[0].URL] = websiteTestRow{result: app.WebsiteTestResult{StatusCode: 302, Duration: 8 * time.Millisecond}}
		card = overviewWebsiteCard(o, 70)
		redirect := findTarget(t, Model{targets: card.targets}, websiteActionID(sites[0]))
		if got := ansi.Strip(ansi.Cut(card.lines[redirect.Y], redirect.X, redirect.X+redirect.W)); got != "8 ms" {
			t.Fatalf("redirect displayed %q", got)
		}
		o.Snapshot.Service.Active = false
		card = overviewWebsiteCard(o, 70)
		view = ansi.Strip(strings.Join(card.lines, "\n"))
		if len(card.targets) != 1+2*len(sites) || !hasAction(card.targets, "website.add") || strings.Contains(view, " ms") || strings.Count(view, o.Locale.T("dashboard.status.unavailable")) != 3 {
			t.Fatalf("stopped proxy showed the wrong results or actions: %s", view)
		}
		for _, site := range sites {
			if !hasAction(card.targets, overviewWebsiteDragID(site)) || !hasAction(card.targets, websiteActionID(site)) {
				t.Fatalf("stopped proxy lost the name or menu keyboard stop for %v", site)
			}
		}
	}
}

func TestWebsiteHeaderIconsKeepIndependentHoverAndKeyboardStyles(t *testing.T) {
	const width = 60
	o := dashboardOptions{
		Locale: i18n.New(i18n.English), websites: app.DefaultWebsites(), Hover: "website.all", Focus: "website.add",
		Snapshot: app.Snapshot{Installed: true, MixedPort: 7890, Service: service.Status{Active: true, State: "active"}},
	}
	header := overviewWebsiteHeading(o, width)
	add := findTarget(t, Model{targets: header.targets}, "website.add")
	all := findTarget(t, Model{targets: header.targets}, "website.all")
	if add.W != 5 || all.W != ansi.StringWidth(o.Locale.T("dashboard.website.all"))+3 || add.X+add.W != all.X || add.Y != all.Y {
		t.Fatalf("unaligned website header controls: add %+v, test all %+v", add, all)
	}
	screen := uv.NewScreenBuffer(width, len(header.lines))
	uv.NewStyledString(strings.Join(header.lines, "\n")).Draw(screen, screen.Bounds())
	for _, action := range []struct {
		hit          hitRegion
		label, color string
	}{
		{add, "＋", muted}, {all, "T", accent},
	} {
		glyph := screen.CellAt(action.hit.X+2, action.hit.Y)
		if glyph.Content != action.label {
			t.Fatalf("%s glyph is off center: %q", action.hit.ID, glyph.Content)
		}
		expectThemeColor(t, action.hit.ID+" foreground", glyph.Style.Fg, action.color)
		expectThemeColor(t, action.hit.ID+" background", glyph.Style.Bg, panel)
	}
	marker := screen.CellAt(add.X, add.Y)
	if marker.Content != iconFocus || screen.CellAt(all.X, all.Y).Content != " " {
		t.Fatal("mouse hover moved or duplicated the keyboard focus marker")
	}
	expectThemeColor(t, "focus marker", marker.Style.Fg, focus)
}

func TestWebsiteCardCentersOnlySingleRowInFinalBody(t *testing.T) {
	sites := append(app.DefaultWebsites(), app.Website{Name: "Example", URL: "https://example.org/"})
	for _, tc := range []struct {
		name                  string
		width, count, columns int
	}{
		{"three sites beside a tall IP card", 150, 3, 3},
		{"four sites beside a tall IP card", 150, 4, 3},
		{"three sites in two columns", 100, 3, 2},
		{"three sites in a standalone card", 80, 3, 3},
		{"single site below a wrapped header", 24, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := dashboardOptions{websites: sites[:tc.count], Locale: i18n.New(i18n.English),
				Snapshot: app.Snapshot{Installed: true, MixedPort: 7890, Service: service.Status{Active: true, State: "active"}},
				ipInfo:   overviewIPState{info: app.IPInfo{IP: "203.0.113.7", ISP: strings.Repeat("Example Network ", 4)}},
			}
			layout := overviewLayout(o, tc.width)
			card := findTarget(t, Model{targets: layout.cards}, "overview.card.dashboard.website.title")
			controls := Model{targets: layout.targets}
			header := findTarget(t, controls, "website.all")
			if want := card.Y + len(overviewWebsiteHeading(o, overviewInnerWidth(card.W)).lines); header.Y != want {
				t.Fatalf("header action moved to line %d, want %d", header.Y, want)
			}
			bodyStart, bodyEnd := header.Y+2, card.Y+card.H-1
			first := findTarget(t, controls, overviewWebsiteDragID(sites[0]))
			if tc.count <= tc.columns {
				above, below := first.Y-bodyStart, bodyEnd-(first.Y+2)
				if above < 0 || below < 0 || above-below > 1 || below-above > 1 {
					t.Fatalf("single website row has %d body lines above and %d below", above, below)
				}
			} else if first.Y != bodyStart {
				t.Fatalf("two-row grid starts on line %d, want body start %d", first.Y, bodyStart)
			}
			for i, site := range o.websites {
				name := findTarget(t, controls, overviewWebsiteDragID(site))
				result := findTarget(t, controls, websiteActionID(site))
				if name.Y != first.Y+3*(i/tc.columns) || result.Y != name.Y+1 {
					t.Fatalf("unexpected website positions: name %+v, result %+v", name, result)
				}
				nameText := ansi.Strip(ansi.Cut(layout.lines[name.Y], name.X, name.X+name.W))
				resultText := strings.TrimSpace(ansi.Strip(ansi.Cut(layout.lines[result.Y], result.X, result.X+result.W)))
				if nameText != site.Name || resultText != iconTestAll {
					t.Fatalf("%s hit regions contain %q and %q", site.Name, nameText, resultText)
				}
			}
		})
	}
}

func TestStandaloneWebsitePreviewFitsVisibleRows(t *testing.T) {
	m, _ := overviewWebsiteDragModel(t, 12)
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		for _, width := range []int{16, 24, 40, 44, 65, 66, 72} {
			o := m.navigationOptions()
			o.Locale = i18n.New(lang)
			inner := overviewInnerWidth(width)
			columns, capacity := websiteColumns(inner), websiteCapacity(inner)
			for n := 0; n <= len(m.websites); n++ {
				o.websites = m.websites[:n]
				card := overviewWebsiteCard(o, width)
				rows := (min(n, capacity) + columns - 1) / columns
				bodyHeight := rows*3 - 1
				if n == 0 {
					bodyHeight = strings.Count(wrapText(o.Locale.T("dashboard.website.empty"), inner), "\n") + 1
				}
				height := len(overviewWebsiteHeading(o, inner).lines) + 3 + bodyHeight
				if len(card.lines) != height || hasAction(card.targets, "website.viewAll") != (n > capacity) {
					t.Fatalf("%s width %d count %d: want %d lines and overflow only above %d sites", lang, width, n, height, capacity)
				}
				for i, site := range o.websites {
					if hasAction(card.targets, websiteActionID(site)) != (i < capacity) {
						t.Fatalf("wrong visibility for site %d", i)
					}
				}
			}
		}
	}
}

func TestWebsiteCardScrollsFocusedTestIntoCompactViewport(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		m := themeSample("overview-running")
		m.locale, m.width, m.height, m.snapshot.MixedPort = i18n.New(lang), 40, 16, 7890
		m.websiteTests.rows = map[string]websiteTestRow{}
		for _, site := range app.DefaultWebsites() {
			m.websiteTests.rows[site.URL] = websiteTestRow{result: app.WebsiteTestResult{StatusCode: 403, Duration: 231 * time.Millisecond}}
		}
		m.focus = "overview.card.dashboard.website.title"
		m.revealContentFocus()
		m.layout()
		for _, id := range []string{"website.viewAll", "website.add", "website.all", websiteActionID(app.DefaultWebsites()[0]), websiteActionID(app.DefaultWebsites()[1])} {
			k := special(tea.KeyTab)
			if id == "website.viewAll" {
				k = special(tea.KeyEnter)
			}
			m, _ = update(m, k)
			if m.focus != id || !hasAction(m.targets, id) {
				t.Fatalf("%s: expected visible focus on %s, got %s", lang, id, m.focus)
			}
		}
	}
}

func TestWebsiteResultIsOnlyKeyboardActionAndNeverOverlapsName(t *testing.T) {
	site := app.Website{Name: "X", URL: "https://example.org/"}
	other := app.Website{Name: "Y", URL: "https://other.example/"}
	o := dashboardOptions{Locale: i18n.New(i18n.English), Snapshot: app.Snapshot{
		Installed: true, MixedPort: 7890, Service: service.Status{Active: true, State: "active"},
	}}
	for _, width := range []int{6, 24} {
		o.websites, o.Focus, o.Hover = []app.Website{site}, "", overviewWebsiteDragID(site)
		cell := o.websiteCell(site, width, panel)
		if len(cell.targets) != 2 || cell.targets[0].ID != overviewWebsiteDragID(site) || cell.targets[1].ID != websiteActionID(site) || cell.targets[1].Y != 1 ||
			strings.Contains(ansi.Strip(cell.lines[0]), "⣶") {
			t.Fatalf("width %d: a lone site name must have a separate context-menu target: %+v", width, cell)
		}
		o.websites = []app.Website{site, other}
		o.Focus, o.Hover = websiteActionID(site), ""
		cell = o.websiteCell(site, width, panel)
		name, result := cell.targets[0], cell.targets[1]
		line := ansi.Strip(cell.lines[result.Y])
		label := ansi.Strip(ansi.Cut(line, result.X, result.X+result.W))
		if name.ID != overviewWebsiteDragID(site) || result.ID != o.Focus || regionsOverlap(name, result) || strings.Contains(cell.lines[0], "⣶") ||
			!strings.Contains(ansi.Cut(line, 0, result.X), iconFocus) || label != iconTestAll || result.W != ansi.StringWidth(iconTestAll) {
			t.Fatalf("width %d: name and focused test faces mismatch: %+v", width, cell)
		}
		if stops := cell.overviewFocusRegions(); len(stops) != 1 || stops[0].ID != o.Focus {
			t.Fatalf("width %d: website had extra keyboard stops: %+v", width, stops)
		}
		if width == 24 && (name.W >= width || result.W >= width) {
			t.Fatal("unused cell space was made interactive")
		}
		o.Focus = ""
		idle := o.websiteCell(site, width, panel)
		o.Hover = result.ID
		hovered := o.websiteCell(site, width, panel)
		if hovered.lines[0] != idle.lines[0] || ansi.Strip(hovered.lines[result.Y]) != ansi.Strip(idle.lines[result.Y]) ||
			!slices.Equal(hovered.targets, idle.targets) {
			t.Fatal("hovering a result changed the site's text, focus marker or targets")
		}
	}
}

func TestWebsiteResultHoverPreservesSemanticColors(t *testing.T) {
	site := app.DefaultWebsites()[0]
	id := websiteActionID(site)
	for _, state := range []struct {
		name, label, color string
		row                websiteTestRow
		unavailable        bool
	}{
		{name: "unmeasured", label: iconTestAll, color: muted},
		{name: "fast", label: "499 ms", color: success, row: websiteTestRow{result: app.WebsiteTestResult{StatusCode: 200, Duration: 500*time.Millisecond - time.Nanosecond}}},
		{name: "slow threshold", label: "500 ms", color: websiteSlowLatency, row: websiteTestRow{result: app.WebsiteTestResult{StatusCode: 200, Duration: 500 * time.Millisecond}}},
		{name: "slow", label: "501 ms", color: websiteSlowLatency, row: websiteTestRow{result: app.WebsiteTestResult{StatusCode: 403, Duration: 501 * time.Millisecond}}},
		{name: "four digits", label: "1123 ms", color: websiteSlowLatency, row: websiteTestRow{result: app.WebsiteTestResult{StatusCode: 200, Duration: 1123 * time.Millisecond}}},
		{name: "timeout", label: "超时", color: errorColor, row: websiteTestRow{err: context.DeadlineExceeded}},
		{name: "failed", label: "失败", color: errorColor, row: websiteTestRow{err: errors.New("proxy authentication required")}},
		{name: "queued", label: spinner.MiniDot.Frames[0], color: muted, row: websiteTestRow{queued: true}},
		{name: "active", label: spinner.MiniDot.Frames[0], color: proxyNodeEmphasizedBlue, row: websiteTestRow{cancel: func() {}}},
		{name: "unavailable", label: "不可用", color: muted, unavailable: true},
	} {
		for _, interaction := range []struct{ name, hover, focus string }{
			{"idle", "", ""}, {"hover", id, ""}, {"focus", "", id}, {"focus and hover", id, id},
		} {
			t.Run(state.name+"/"+interaction.name, func(t *testing.T) {
				o := dashboardOptions{Locale: i18n.New(i18n.Chinese), Focus: interaction.focus, Hover: interaction.hover,
					Snapshot:         app.Snapshot{Installed: true, MixedPort: 7890, Service: service.Status{Active: true, State: "active"}},
					StateUnavailable: state.unavailable}
				o.websiteTests.rows = map[string]websiteTestRow{site.URL: state.row}
				const width = 24
				cell := o.websiteCell(site, width, panel)
				hit := findTarget(t, Model{targets: cell.targets}, id)
				line := cell.lines[hit.Y]
				if state.row.pending() {
					o.Busy = true
					if busy := o.websiteCell(site, width, panel); busy.lines[1] != line || len(busy.targets) != 0 {
						t.Fatal("a separate operation should preserve the pending status and block interaction")
					}
				}
				plain := ansi.Strip(line)
				if wantFocus := interaction.focus == id; strings.Contains(plain, iconFocus) != wantFocus ||
					ansi.Strip(ansi.Cut(line, hit.X, hit.X+hit.W)) != state.label || hit.W != ansi.StringWidth(state.label) {
					t.Fatalf("wrong result text, focus marker or hit area: %q %+v", plain, hit)
				}
				if hit.X != (width-hit.W)/2 {
					t.Fatalf("result is not centered in its tile: %q %+v", plain, hit)
				}
				screen := uv.NewScreenBuffer(width, 1)
				uv.NewStyledString(line).Draw(screen, screen.Bounds())
				if interaction.focus == id {
					const focusX = 7
					marker := screen.CellAt(focusX, 0)
					if marker.Content != iconFocus || focusX >= hit.X {
						t.Fatalf("focus marker must stay at column %d, to the left of the status: %q", focusX, plain)
					}
					expectThemeColor(t, "focus marker", marker.Style.Fg, focus)
				}
				wantColor := state.color
				switch {
				case state.label == iconTestAll && interaction.hover == id:
					wantColor = accent
				case state.unavailable && interaction.focus != id:
					wantColor = disabled
				}
				for x := 0; x < screen.Width(); x++ {
					cell := screen.CellAt(x, 0)
					if cell.Content == "" {
						continue // Second terminal cell of a wide glyph.
					}
					expectThemeColor(t, "face background", cell.Style.Bg, panel)
					if hit.X <= x && x < hit.X+hit.W {
						expectThemeColor(t, "result foreground", cell.Style.Fg, wantColor)
					}
					if cell.Style.Underline != uv.UnderlineNone {
						t.Fatalf("unexpected underline at column %d", x)
					}
				}
			})
		}
	}
}

func TestWebsiteUntestedLightningHighlightsOnlyUnderPointer(t *testing.T) {
	for _, surface := range []struct {
		name, background string
		openList         bool
	}{
		{"overview card", panel, false},
		{"all sites", modalBackground, true},
	} {
		t.Run(surface.name, func(t *testing.T) {
			m, _ := overviewWebsiteDragModel(t, 8)
			m.colorProfile, m.theme, m.noColor = colorprofile.TrueColor, app.ThemeDark, false
			if surface.openList {
				m.activate("website.viewAll")
				if m.form != "website-list" {
					t.Fatal("all sites did not open")
				}
			}
			m.layout()
			hit := findTarget(t, m, websiteActionID(m.websites[0]))
			check := func(want string) {
				t.Helper()
				screen := themeViewCells(m)
				cell := screen.CellAt(hit.X, hit.Y)
				if cell.Content != iconTestAll {
					t.Fatalf("result glyph = %q, want %q", cell.Content, iconTestAll)
				}
				expectThemeColor(t, "result foreground", cell.Style.Fg, want)
				expectThemeColor(t, "result background", cell.Style.Bg, surface.background)
			}
			check(muted)
			m, _ = update(m, tea.MouseMotionMsg{X: hit.X, Y: hit.Y})
			check(accent)
			m, _ = update(m, tea.MouseMotionMsg{X: hit.X + hit.W, Y: hit.Y})
			check(muted)
		})
	}
}

func TestWebsiteNameHoverExtendsItsMouseTargetToTheGrip(t *testing.T) {
	sites := app.DefaultWebsites()
	for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ASCII} {
		o := dashboardOptions{websites: sites, Locale: i18n.New(i18n.Chinese), Monochrome: profile == colorprofile.ASCII}
		idle := o.websiteCell(sites[0], 24, panel)
		name, result := idle.targets[0], idle.targets[1]
		o.Hover = name.ID
		hovered := o.websiteCell(sites[0], 24, panel)
		hit := findTarget(t, Model{targets: hovered.targets}, name.ID)
		line := terminalTheme(hovered.lines[0], profile)
		if hit.X != name.X-2 || hit.X+hit.W != name.X+name.W || hit.Y != name.Y || hit.H != name.H ||
			ansi.Strip(ansi.Cut(line, hit.X, hit.X+hit.W)) != "⣶ "+sites[0].Name {
			t.Fatalf("%v: visible grip, space and name must share one mouse target: %+v", profile, hit)
		}
		if profile == colorprofile.TrueColor && !strings.Contains(line, themed("⣶", muted, panel, false)) {
			t.Fatal("the idle hover grip should use the muted color")
		}
		screen := uv.NewScreenBuffer(24, 2)
		uv.NewStyledString(terminalTheme(idle.lines[0], profile)+"\n"+line).Draw(screen, screen.Bounds())
		for x := name.X; x < name.X+name.W; x++ {
			if screen.CellAt(x, 0).Style.Attrs&uv.AttrBold != 0 {
				t.Fatalf("%v: idle site name is bold at column %d", profile, x)
			}
			if !screen.CellAt(x, 0).Equal(screen.CellAt(x, 1)) {
				t.Fatalf("%v: hovering changed the site name at column %d", profile, x)
			}
		}
		if len(hovered.targets) != len(idle.targets) || !slices.Contains(hovered.targets, result) ||
			!slices.Equal(hovered.overviewFocusRegions(), idle.overviewFocusRegions()) || hovered.lines[result.Y] != idle.lines[result.Y] {
			t.Fatal("hovering the name changed its keyboard stop or test result")
		}
		o.Busy = true
		busy := o.websiteCell(sites[0], 24, panel)
		if strings.Contains(busy.lines[0], "⣶") || hasAction(busy.targets, name.ID) {
			t.Fatal("a busy card offered drag interaction")
		}
	}
}

func TestWebsiteGripNeedsRoomForItsSpacer(t *testing.T) {
	sites := app.DefaultWebsites()
	for _, width := range []int{3, 4, 5} {
		o := dashboardOptions{websites: sites}
		name := overviewWebsiteDragID(sites[0])
		idle := o.websiteCell(sites[0], width, panel)
		o.Hover = name
		hovered := o.websiteCell(sites[0], width, panel)
		if width < 5 {
			if !slices.Equal(hovered.lines, idle.lines) || !slices.Equal(hovered.targets, idle.targets) {
				t.Fatalf("width %d: showing the grip without a spacer changed the name or its target", width)
			}
			continue
		}
		if label := ansi.Strip(hovered.lines[0]); !strings.HasPrefix(label, "⣶ ") {
			t.Fatalf("width %d: grip and spacer missing from %q", width, label)
		}
	}
}

func TestWebsiteDragPreviewAndDropTargetsIncludeUnavailableResults(t *testing.T) {
	sites := app.DefaultWebsites()
	o := dashboardOptions{Locale: i18n.New(i18n.English), websites: sites}
	neutral := overviewWebsiteCard(o, 48)
	o.websiteDrag.source, o.websiteDrag.neighbor = sites[0], sites[1]
	for _, after := range []bool{false, true} {
		o.websiteDrag.after = after
		card := overviewWebsiteCard(o, 48)
		screen := uv.NewScreenBuffer(48, len(card.lines))
		uv.NewStyledString(strings.Join(card.lines, "\n")).Draw(screen, screen.Bounds())
		for i, site := range sites {
			name := findTarget(t, Model{targets: neutral.targets}, overviewWebsiteDragID(site))
			result := findTarget(t, Model{targets: card.targets}, websiteActionID(site))
			got := ansi.Strip(ansi.Cut(card.lines[name.Y], name.X, name.X+name.W))
			if got != site.Name || result.Y != name.Y+1 || !strings.Contains(ansi.Strip(card.lines[result.Y]), o.Locale.T("dashboard.status.unavailable")) {
				t.Fatalf("name or disabled drop row misplaced: %q, %+v", got, result)
			}
			plainName := ansi.Cut(neutral.lines[name.Y], name.X, name.X+name.W)
			dragName := ansi.Cut(card.lines[name.Y], name.X, name.X+name.W)
			if bold := screen.CellAt(name.X, name.Y).Style.Attrs&uv.AttrBold != 0; bold != (site == o.websiteDrag.source) {
				t.Fatalf("drag preview for %s: bold=%t", site.Name, bold)
			}
			if (plainName != dragName) != (i < 2) {
				t.Fatalf("incorrect drag emphasis for %s", site.Name)
			}
		}
	}
}

func TestWebsiteDragMarkersPointIntoTheTargetWithoutMovingControls(t *testing.T) {
	defaults := app.DefaultWebsites()
	sites := []app.Website{
		{Name: strings.Repeat("长站名", 10), URL: "https://long.example/"},
		{Name: "gpt", URL: "https://gpt.example/"}, defaults[2],
		defaults[0], defaults[1], {Name: "京东", URL: "https://jd.example/"},
	}
	for _, tc := range []struct {
		name            string
		width, from, to int
		direction       string
	}{
		{"pressed name", 72, 2, 2, ""},
		{"right toward GitHub", 52, 2, 3, "→"},
		{"left toward Cloudflare", 52, 3, 2, "←"},
		{"left toward clipped Chinese name", 52, 1, 0, "←"},
		{"down to next row", 72, 1, 4, "↓"},
		{"up to previous row", 72, 4, 1, "↑"},
		{"down and left from Cloudflare to Google under gpt", 72, 2, 4, "↙"},
		{"down and right to Google", 72, 0, 4, "↘"},
		{"up and left to clipped Chinese name", 72, 4, 0, "↖"},
		{"up and right to Cloudflare", 72, 4, 2, "↗"},
		{"up past a compact result", 10, 1, 0, "↑"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := dashboardOptions{Locale: i18n.New(i18n.Chinese), websites: sites}
			idle := overviewWebsiteCard(o, tc.width)
			source, target := sites[tc.from], sites[tc.to]
			o.Hover = overviewWebsiteDragID(sites[1])
			o.websiteDrag = overviewWebsiteDragState{source: source, neighbor: target, direction: tc.direction}
			card := overviewWebsiteCard(o, tc.width)
			view := strings.Join(card.lines, "\n")
			assertCanvas(t, view, tc.width, len(idle.lines))
			assertRegions(t, card.targets, tc.width, len(card.lines))
			for _, hit := range idle.targets {
				wantHit := hit
				if hit.ID == overviewWebsiteDragID(source) {
					wantHit.X -= 2
					wantHit.W += 2
				}
				if !slices.Contains(card.targets, wantHit) {
					t.Fatalf("dragging misplaced an existing control: %+v", wantHit)
				}
				got := ansi.Strip(ansi.Cut(card.lines[hit.Y], hit.X, hit.X+hit.W))
				want := ansi.Strip(ansi.Cut(idle.lines[hit.Y], hit.X, hit.X+hit.W))
				if got != want {
					t.Fatalf("%s now displays %q, want %q", hit.ID, got, want)
				}
			}
			m := Model{targets: card.targets}
			wantGrips := 0
			if hasAction(card.targets, overviewWebsiteDragID(source)) {
				wantGrips = 1
				name := findTarget(t, m, overviewWebsiteDragID(source))
				if grip := ansi.Strip(ansi.Cut(card.lines[name.Y], name.X, name.X+2)); grip != "⣶ " {
					t.Fatalf("source grip = %q", grip)
				}
			}
			if strings.Count(view, "⣶") != wantGrips {
				t.Fatal("only the visible drag source should show a grip")
			}
			if tc.direction == "" {
				if strings.ContainsAny(view, "←→↑↓↖↗↙↘") || len(card.targets) != len(idle.targets) {
					t.Fatal("stationary press added an arrow or a drop target")
				}
				return
			}
			name := findTarget(t, m, overviewWebsiteDragID(target))
			dropID := overviewWebsiteDropPrefix + target.URL
			if hasAction(card.overviewFocusRegions(), dropID) || strings.Count(view, tc.direction) != 1 {
				t.Fatalf("expected one visible %s and no keyboard stop for it", tc.direction)
			}
			var arrow hitRegion
			for y, line := range card.lines {
				if before, _, ok := strings.Cut(ansi.Strip(line), tc.direction); ok {
					arrow = hitRegion{X: ansi.StringWidth(before), Y: y, W: 1, H: 1}
					break
				}
			}
			if !slices.ContainsFunc(card.targets, func(hit hitRegion) bool {
				return hit.ID == dropID && regionsOverlap(hit, arrow)
			}) {
				t.Fatalf("%s at %+v did not accept drops onto %s", tc.direction, arrow, target.Name)
			}
			wantY := name.Y
			switch tc.direction {
			case "↓", "↘", "↙":
				wantY = name.Y - 1
			case "↑", "↗", "↖":
				for _, result := range idle.targets {
					if result.ID == websiteActionID(target) {
						wantY = max(wantY, result.Y+result.H)
					}
				}
			}
			var minX, maxX int
			switch tc.direction {
			case "→":
				minX, maxX = name.X-2, name.X-2
			case "←":
				minX, maxX = name.X+name.W+1, name.X+name.W+1
			case "↘", "↗":
				minX, maxX = name.X-1, name.X-1
			case "↙", "↖":
				minX, maxX = name.X+name.W, name.X+name.W
			case "↓", "↑":
				minX, maxX = name.X, name.X+name.W-1
			}
			if arrow.Y != wantY || arrow.X < minX || arrow.X > maxX {
				t.Fatalf("%s at (%d,%d), want x between %d and %d on row %d facing %s",
					tc.direction, arrow.X, arrow.Y, minX, maxX, wantY, target.Name)
			}
		})
	}
}

func TestWebsiteNamesAndResultsShowTheirOwnFooterActions(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		m := themeSample("overview-running")
		m.locale, m.width, m.height, m.snapshot.MixedPort = i18n.New(lang), 160, 60, 7890
		site, neighbor := m.websites[0], m.websites[1]
		m.focus = websiteActionID(site)
		m.layout()
		check := func(terms ...string) {
			t.Helper()
			footer := strings.Split(ansi.Strip(m.screen), "\n")[m.height-1]
			for _, s := range terms {
				if !strings.Contains(footer, s) {
					t.Fatalf("%s: missing %q in %q", lang, s, footer)
				}
			}
			if strings.Contains(footer, site.URL) {
				t.Fatal("footer printed the target address")
			}
		}
		check("Enter "+m.tr("dashboard.website.testSite", site.Name), m.tr("dashboard.website.menuKey"))
		name := findTarget(t, m, overviewWebsiteDragID(site))
		m, _ = update(m, tea.MouseMotionMsg{X: name.X, Y: name.Y})
		check(m.tr("dashboard.website.dragName"), m.tr("dashboard.website.contextMenu"))
		result := findTarget(t, m, websiteActionID(site))
		m, _ = update(m, tea.MouseMotionMsg{X: result.X, Y: result.Y})
		check(m.tr("dashboard.website.clickTest", site.Name), m.tr("dashboard.website.menuKey"))
		m.snapshot.Service.Active = false
		m.layout()
		check(m.tr("dashboard.website.menuKey"))
		if strings.Contains(m.contextHelp(), m.tr("dashboard.website.testSite", site.Name)) || m.activate(websiteActionID(site)) != nil {
			t.Fatal("inactive proxy offered a website test")
		}
		m.websiteDrag.source = site
		m.hover, m.focus = "website.viewAll", "website.viewAll"
		m.layout()
		check(strings.Split(m.tr("dashboard.website.dragging"), " · ")...)
		m.websiteDrag.neighbor, m.websiteDrag.after = neighbor, true
		m.layout()
		check(strings.Split(m.tr("dashboard.website.dropAfter", neighbor.Name), " · ")...)
	}
}
