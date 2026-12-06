package tui

import (
	"image"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

func TestTooltipSurfacePlacement(t *testing.T) {
	m := Model{width: 20, height: 11, colorProfile: colorprofile.ANSI}
	area := hitRegion{X: 2, Y: 1, W: 16, H: 9}
	m.screen = strings.TrimSuffix(strings.Repeat(strings.Repeat(".", m.width)+"\n", m.height), "\n")
	for _, tc := range []struct {
		name   string
		anchor hitRegion
		toast  hitRegion
		want   hitRegion
	}{
		{"center above wide control", hitRegion{X: 6, Y: 5, W: 6, H: 2}, hitRegion{}, hitRegion{X: 5, Y: 2, W: 8, H: 3}},
		{"top left", hitRegion{X: 2, Y: 1, W: 1, H: 1}, hitRegion{}, hitRegion{X: 2, Y: 2, W: 8, H: 3}},
		{"bottom right", hitRegion{X: 17, Y: 9, W: 1, H: 1}, hitRegion{}, hitRegion{X: 10, Y: 6, W: 8, H: 3}},
		{"toast above overlaps centered box", hitRegion{X: 8, Y: 5, W: 1, H: 1}, hitRegion{X: 3, Y: 3, W: 2, H: 1}, hitRegion{X: 4, Y: 6, W: 8, H: 3}},
		{"toast beside box", hitRegion{X: 8, Y: 5, W: 1, H: 1}, hitRegion{X: 12, Y: 3, W: 2, H: 1}, hitRegion{X: 4, Y: 2, W: 8, H: 3}},
		{"toast below", hitRegion{X: 8, Y: 5, W: 1, H: 1}, hitRegion{X: 3, Y: 6, W: 6, H: 1}, hitRegion{X: 4, Y: 2, W: 8, H: 3}},
		{"covered icon", hitRegion{X: 5, Y: 4, W: 1, H: 1}, hitRegion{X: 3, Y: 4, W: 6, H: 1}, hitRegion{}},
		{"outside the body", hitRegion{X: 18, Y: 4, W: 1, H: 1}, hitRegion{}, hitRegion{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var notifications []notificationOverlay
			if tc.toast.W > 0 {
				notifications = []notificationOverlay{{Bounds: tc.toast}}
			}
			screen, bounds := m.renderTooltip("说明", tc.anchor, area, notifications)
			if bounds != tc.want {
				t.Fatalf("expected %+v, got %+v", tc.want, bounds)
			}
			rows := strings.Split(ansi.Strip(screen), "\n")
			for y, row := range rows {
				want := strings.Repeat(".", m.width)
				if y >= bounds.Y && y < bounds.Y+bounds.H {
					box := []string{"┌──────┐", "│ 说明 │", "└──────┘"}[y-bounds.Y]
					want = strings.Repeat(".", bounds.X) + box + strings.Repeat(".", m.width-bounds.X-bounds.W)
				}
				if row != want {
					t.Fatalf("row %d: got %q, want %q", y, row, want)
				}
			}
		})
	}
}

func TestTooltipSurfacePlacementAtName(t *testing.T) {
	m := Model{width: 20, height: 10, colorProfile: colorprofile.TrueColor}
	m.screen = strings.TrimSuffix(strings.Repeat(strings.Repeat(".", m.width)+"\n", m.height), "\n")
	for _, tc := range []struct {
		name            string
		x, y, aboveRows int
		toast           hitRegion
		want            hitRegion
	}{
		{"above the name", 4, 5, 1, hitRegion{}, hitRegion{X: 5, Y: 5, W: 6, H: 1}},
		{"below without free rows above", 4, 5, 0, hitRegion{}, hitRegion{X: 5, Y: 7, W: 6, H: 1}},
		{"below at body top", 4, 1, 1, hitRegion{}, hitRegion{X: 5, Y: 3, W: 6, H: 1}},
		{"below an overlapping toast", 4, 5, 2, hitRegion{X: 5, Y: 5, W: 6, H: 1}, hitRegion{X: 5, Y: 7, W: 6, H: 1}},
		{"clamp at the right edge", 15, 5, 1, hitRegion{}, hitRegion{X: 14, Y: 5, W: 6, H: 1}},
		{"within the body at the bottom", 4, 7, 1, hitRegion{}, hitRegion{X: 5, Y: 7, W: 6, H: 1}},
		{"no room in either direction", 4, 7, 0, hitRegion{}, hitRegion{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			anchor := hitRegion{X: tc.x, Y: tc.y, W: 5, H: 4, tip: tooltipBinding{textAnchor: image.Rect(2, 1, 5, 2), aboveRows: tc.aboveRows}}
			var notifications []notificationOverlay
			if tc.toast.W > 0 {
				notifications = []notificationOverlay{{Bounds: tc.toast}}
			}
			_, bounds := m.renderTooltip("说明", anchor, hitRegion{Y: 2, W: m.width, H: 7}, notifications)
			if bounds != tc.want {
				t.Fatalf("expected %+v, got %+v", tc.want, bounds)
			}
		})
	}
}

func TestTooltipSurfaceClipsBelowWhenTheNameCannotFitAbove(t *testing.T) {
	m := Model{width: 20, height: 8, colorProfile: colorprofile.TrueColor}
	m.screen = strings.TrimSuffix(strings.Repeat(strings.Repeat(".", m.width)+"\n", m.height), "\n")
	anchor := hitRegion{X: 4, Y: 4, W: 5, H: 4, tip: tooltipBinding{textAnchor: image.Rect(2, 1, 5, 2), aboveRows: 2}}
	content := strings.Repeat("香港", 15)
	screen, bounds := m.renderTooltip(content, anchor, hitRegion{W: m.width, H: 7}, nil)
	if bounds.Y != 6 || bounds.H != 1 || !strings.Contains(screen, "…") {
		t.Fatalf("tooltip should use the single row below with a truncation marker: %+v", bounds)
	}
}

func TestTooltipFrameMatchesTerminalPalette(t *testing.T) {
	for _, tc := range []struct {
		name    string
		profile colorprofile.Profile
		noColor bool
		framed  bool
	}{
		{"truecolor", colorprofile.TrueColor, false, false},
		{"256", colorprofile.ANSI256, false, false},
		{"16", colorprofile.ANSI, false, true},
		{"monochrome", colorprofile.ASCII, false, true},
		{"NO_COLOR", colorprofile.TrueColor, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := Model{width: 12, height: 7, colorProfile: tc.profile, noColor: tc.noColor}
			row := themed(strings.Repeat(".", m.width), text, raised, false)
			m.screen = strings.TrimSuffix(strings.Repeat(row+"\n", m.height), "\n")
			// Only a borderless tooltip fits in the single row above the icon.
			anchor := hitRegion{X: 10, Y: 1, W: 1, H: 1}
			var bounds hitRegion
			m.screen, bounds = m.renderTooltip("说明", anchor, hitRegion{W: m.width, H: m.height - 1}, nil)
			want := hitRegion{X: 6, Y: 0, W: 6, H: 1}
			lines := []string{" 说明 "}
			if tc.framed {
				want = hitRegion{X: 4, Y: 2, W: 8, H: 3}
				lines = []string{"┌──────┐", "│ 说明 │", "└──────┘"}
			}
			if bounds != want {
				t.Fatalf("got bounds %+v, want %+v", bounds, want)
			}
			view := m.View().Content
			rows := strings.Split(ansi.Strip(view), "\n")
			for i, line := range lines {
				if got := ansi.Cut(rows[bounds.Y+i], bounds.X, bounds.X+bounds.W); got != line {
					t.Fatalf("row %d: got %q, want %q", i, got, line)
				}
			}
			if !tc.framed {
				cells := uv.NewScreenBuffer(m.width, m.height)
				uv.NewStyledString(view).Draw(cells, cells.Bounds())
				body := cells.CellAt(bounds.X+1, bounds.Y).Style
				padding := cells.CellAt(bounds.X, bounds.Y).Style
				base := cells.CellAt(anchor.X, anchor.Y).Style
				if padding.Bg != body.Bg || terminalContrast(base.Bg, body.Bg) < 1.5 || terminalContrast(body.Fg, body.Bg) < 4.5 {
					t.Fatalf("borderless surface lost its fill or contrast: text %v, fill %v, padding %v, base %v", body.Fg, body.Bg, padding.Bg, base.Bg)
				}
			}
		})
	}
}

func TestTooltipSurfaceRewrapsStyledGraphemesOnResize(t *testing.T) {
	content := "\x1b[1m甲乙👩‍💻e\u0301丙丁\x1b[0m"
	m := Model{width: 32, height: 8, colorProfile: colorprofile.TrueColor}
	anchor := hitRegion{X: 3, Y: 1, W: 1, H: 1}
	for _, width := range []int{24, 10} {
		area := hitRegion{X: 3, Y: 1, W: width, H: 6}
		screen, bounds := m.renderTooltip(content, anchor, area, nil)
		if bounds.X != area.X || bounds.Y != anchor.Y+1 || bounds.W > width {
			t.Fatalf("wrapped tooltip %+v should fit below the icon in %+v", bounds, area)
		}
		assertCanvas(t, screen, m.width, m.height)
		cells := uv.NewScreenBuffer(m.width, m.height)
		cells.Method = ansi.GraphemeWidth
		uv.NewStyledString(screen).Draw(cells, cells.Bounds())
		var body strings.Builder
		for y := bounds.Y; y < bounds.Y+bounds.H; y++ {
			for x := bounds.X + 1; x < bounds.X+bounds.W-1; x++ {
				cell := cells.CellAt(x, y)
				if cell.Content == "" || cell.Content == " " {
					continue
				}
				if cell.Style.Attrs&uv.AttrBold == 0 {
					t.Fatalf("style lost at (%d,%d) on width %d: %+v", x, y, width, cell)
				}
				body.WriteString(cell.Content)
			}
		}
		if body.String() != ansi.Strip(content) {
			t.Fatalf("wrapped text at width %d: %q", width, body.String())
		}
	}

	m.width, m.height = 10, 2
	for _, y := range []int{0, 1} {
		anchor := hitRegion{X: 3, Y: y, W: 1, H: 1}
		screen, bounds := m.renderTooltip(content, anchor, hitRegion{W: m.width, H: m.height}, nil)
		assertCanvas(t, screen, m.width, m.height)
		if bounds.H != 1 || bounds.Y == y || !strings.Contains(ansi.Strip(screen), "…") {
			t.Fatalf("expected clipped text in the only free row:\n%s", ansi.Strip(screen))
		}
	}
}
