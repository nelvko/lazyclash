package components

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func selectMenuItems() []MenuItem {
	return []MenuItem{{ID: "all", Label: "All"}, {ID: "info", Label: "Info"}, {ID: "warn", Label: "Warn"}, {ID: "error", Label: "Error"}}
}

func TestSelectMenuKeepsCurrentCheckIndependentFromPendingChoice(t *testing.T) {
	items := selectMenuItems()
	var menu Menu
	(Select{Items: items, Value: "info"}).Show(&menu, layout.Region{X: 10, Y: 4, W: 8, H: 1})
	if menu.selected != 1 || !menu.items[1].Checked || items[1].Checked {
		t.Fatal("selection did not focus and check a copied current item")
	}
	menu.Key(menuSpecial(tea.KeyDown))
	for _, mono := range []bool{false, true} {
		view := ansi.Strip(menu.View("", 80, 24, 23, mono))
		cursor := " "
		if mono {
			cursor = "›"
		}
		if menu.selected != 2 || !strings.Contains(view, "│ Info  ✓ │") || !strings.Contains(view, "│"+cursor+"Warn    │") {
			t.Fatalf("moving the cursor changed the current value or lost pending focus:\n%s", view)
		}
	}
	if result := menu.Key(menuSpecial(tea.KeyEnter)); result.Action != "warn" || !result.Closed || menu.open {
		t.Fatalf("confirming did not return the pending value: %+v", result)
	}
}

func TestSelectTriggerAndPopupShareGeometry(t *testing.T) {
	d := Select{Items: []MenuItem{{ID: "auto", Label: "Auto"}, {ID: "en", Label: "English"}, {ID: "zh", Label: "简体中文"}}}
	for i, language := range d.Items {
		d.Value = language.ID
		for _, expanded := range []bool{false, true} {
			value, hit := d.Render("language", ButtonOptions{Focused: true, Surface: theme.Panel}, expanded, 0)
			plain := ansi.Strip(value)
			arrow := "▾"
			if expanded {
				arrow = "▴"
			}
			if hit.W != 14 || ansi.StringWidth(plain) != hit.W || !strings.HasPrefix(ansi.Cut(plain, SelectGutter, hit.W), " "+language.Label) ||
				!strings.HasSuffix(plain, " "+arrow+" ") || strings.Contains(plain, "›") == expanded {
				t.Fatalf("unexpected trigger for %s, expanded=%v: %q", language.ID, expanded, plain)
			}
			for _, right := range []bool{false, true} {
				hit.X, hit.Y, hit.SelectRight = 8, 3, right
				var menu Menu
				d.Show(&menu, hit)
				view := ansi.Strip(menu.View("", 80, 24, 23, true))
				row := strings.Split(view, "\n")[menu.OptionRegion(i).Y]
				if menu.bounds.X != hit.X+1 || menu.bounds.W != 14 || !strings.HasPrefix(ansi.Cut(row, hit.X+3, 80), language.Label) {
					t.Fatalf("popup lost label alignment: %+v vs %+v\n%s", menu.bounds, hit, row)
				}
			}
		}
	}
	for _, right := range []bool{false, true} {
		hit := layout.Region{X: 24, W: 8, SelectRight: right}
		x, w, _ := d.popupGeometry(hit, 80)
		if right && x+w != hit.X+hit.W || !right && x != hit.X+SelectGutter-1 {
			t.Fatalf("popup missed clipped trigger: right=%v x=%d w=%d", right, x, w)
		}
	}
}

func TestSelectFieldLabelAlignsWithFramedPopup(t *testing.T) {
	const width = 17
	for _, alwaysMarkCursor := range []bool{false, true} {
		for _, markCursor := range []bool{false, true} {
			d := Select{FieldFace: true, ShowCursor: alwaysMarkCursor, MatchFieldWidth: true, Value: "selected", Items: []MenuItem{{ID: "selected", Label: "简体中文"}}}
			inset := 2
			if alwaysMarkCursor {
				inset++
			}
			for _, expanded := range []bool{false, true} {
				face, hit := d.Render("field", ButtonOptions{Focused: true, Plain: markCursor}, expanded, width)
				if hit.W != width || !strings.HasPrefix(ansi.Strip(ansi.Cut(face, inset, width)), "简体中文") ||
					strings.Contains(face, "›") == expanded {
					t.Fatalf("field shifted its label or lost the focus slot: %q", ansi.Strip(face))
				}
				hit.X, hit.Y = 8, 3
				var menu Menu
				d.Show(&menu, hit)
				view := ansi.Strip(menu.View("", 80, 24, 23, markCursor))
				row := strings.Split(view, "\n")[menu.OptionRegion(0).Y]
				if menu.bounds.X != hit.X || menu.bounds.W != hit.W ||
					!strings.HasPrefix(ansi.Cut(row, hit.X+inset, 80), "简体中文") || !strings.Contains(row, "✓") {
					t.Fatalf("expanded field shifted its label or lost the check: %q", row)
				}
			}
		}
	}
}

func TestSelectNarrowFacesKeepTheirArrow(t *testing.T) {
	for _, field := range []bool{false, true} {
		d := Select{Value: "跨区域的长节点名字", FieldFace: field, ShowCursor: true}
		for width := 1; width <= 12; width++ {
			for _, expanded := range []bool{false, true} {
				face, hit := d.Render("field", ButtonOptions{}, expanded, width)
				arrow := "▾"
				if expanded {
					arrow = "▴"
				}
				if hit.W > width || hit.W != ansi.StringWidth(face) || !strings.Contains(face, arrow) {
					t.Fatalf("field=%t width=%d: trigger lost its arrow or escaped the row: %q (hit %+v)", field, width, ansi.Strip(face), hit)
				}
				if hit.W >= 5 && ansi.Strip(ansi.Cut(face, hit.W-2, hit.W-1)) != arrow {
					t.Fatalf("field=%t width=%d: arrow did not stay in its own right-aligned cell: %q", field, width, ansi.Strip(face))
				}
			}
		}
	}
}

func TestSelectMenuCancellationAndPointerMovementDoNotCommit(t *testing.T) {
	for _, close := range []string{"esc", "tab", "outside"} {
		t.Run(close, func(t *testing.T) {
			var menu Menu
			(Select{Items: selectMenuItems(), Value: "info"}).Show(&menu, layout.Region{X: 10, Y: 4, W: 8, H: 1})
			menu.View("", 80, 24, 23, false)
			pointer := menuRowClick(menu, 3, tea.MouseLeft)
			for _, event := range []tea.MouseMsg{tea.MouseMotionMsg(pointer), tea.MouseReleaseMsg(pointer), tea.MouseWheelMsg{X: pointer.X, Y: pointer.Y, Button: tea.MouseWheelUp}} {
				if result := menu.Mouse(event); result != (MenuResult{}) || !menu.open || !menu.items[1].Checked || menu.items[menu.selected].Checked {
					t.Fatalf("pointer navigation committed a pending choice: %+v", result)
				}
			}
			var result MenuResult
			if close == "outside" {
				result = menu.Mouse(tea.MouseClickMsg{X: 79, Y: 23, Button: tea.MouseLeft})
			} else {
				result = menu.Key(menuKey(close))
			}
			if result.Action != "" || !result.Closed || menu.open || !menu.items[1].Checked {
				t.Fatalf("cancel committed or changed the current value: %+v", result)
			}
		})
	}
}

func TestSelectMenuAnchorsBelowOrAboveWithoutMovingPage(t *testing.T) {
	const width, height = 80, 24
	footer := layout.Pad("Ctrl+T Hide bar · q Quit", width)
	base := strings.Repeat(strings.Repeat(" ", width)+"\n", height-1) + footer
	for _, anchor := range []layout.Region{{X: 10, Y: 4, W: 8, H: 1}, {X: 72, Y: 20, W: 8, H: 1}} {
		var menu Menu
		(Select{Items: selectMenuItems(), Value: "error"}).Show(&menu, anchor)
		view := menu.View(base, width, height, height-1, false)
		assertMenuCanvas(t, view, width, height)
		if anchor.Y < 10 && menu.bounds.Y != anchor.Y+anchor.H {
			t.Fatalf("menu did not open below its trigger: %+v", menu.bounds)
		}
		if anchor.Y > 10 && menu.bounds.Y+menu.bounds.H > anchor.Y {
			t.Fatalf("menu did not flip above the low trigger: %+v", menu.bounds)
		}
		if got := strings.Split(view, "\n")[height-1]; got != footer {
			t.Fatal("selection popup changed the footer")
		}
		for y, row := range strings.Split(view, "\n") {
			if y < menu.bounds.Y || y >= menu.bounds.Y+menu.bounds.H {
				if row != strings.Split(base, "\n")[y] {
					t.Fatalf("popup changed page row %d outside its bounds", y)
				}
			}
		}
	}
}

func TestSelectMenuResizeKeepsCurrentAndCursorVisible(t *testing.T) {
	var menu Menu
	(Select{Items: selectMenuItems(), Value: "info"}).Show(&menu, layout.Region{X: 70, Y: 20, W: 8, H: 1})
	menu.Key(menuSpecial(tea.KeyEnd))
	for _, size := range [][2]int{{80, 24}, {40, 16}, {24, 7}, {8, 4}, {3, 2}, {1, 1}, {80, 24}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			menu.SetAnchor(layout.Region{X: size[0] - 8, Y: size[1] / 2, W: 8, H: 1})
			view := menu.View("", size[0], size[1], size[1], false)
			assertMenuCanvas(t, view, size[0], size[1])
			bounds := menu.bounds
			if bounds.X < 0 || bounds.Y < 0 || bounds.X+bounds.W > size[0] || bounds.Y+bounds.H > size[1] {
				t.Fatalf("resized menu left the terminal: %+v", bounds)
			}
			rows := bounds.H
			if menu.framed {
				rows -= 2
			}
			if menu.selected != 3 || !menu.items[1].Checked || menu.selected < menu.offset || menu.selected >= menu.offset+rows {
				t.Fatalf("resize lost current or pending choice: selected=%d offset=%d rows=%d", menu.selected, menu.offset, rows)
			}
			if size[0] >= 8 && !strings.Contains(ansi.Strip(view), "Err") {
				t.Fatalf("resize hid the pending last value:\n%s", ansi.Strip(view))
			}
			click := menuRowClick(menu, menu.selected-menu.offset, tea.MouseLeft)
			copy := menu
			if result := copy.Mouse(click); result.Action != "error" || !result.Closed {
				t.Fatalf("resized pending value was not clickable: %+v", result)
			}
		})
	}
}

func TestSelectMenuUnavailableCurrentFallsBackToAvailableCursor(t *testing.T) {
	items := selectMenuItems()
	items[1].DisabledReason = "Unavailable"
	var menu Menu
	(Select{Items: items, Value: "info"}).Show(&menu, layout.Region{H: 1})
	if menu.selected != 0 || !menu.items[1].Checked {
		t.Fatal("disabled current value became actionable or lost its check")
	}
	(Select{Items: nil, Value: "info"}).Show(&menu, layout.Region{H: 1})
	if menu.open {
		t.Fatal("empty selection menu opened")
	}
}
