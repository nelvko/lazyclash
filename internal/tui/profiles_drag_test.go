package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/profile"
	profilepage "github.com/nelvko/lazyclash/internal/tui/pages/profiles"
)

func TestProfileGripTooltipDoesNotRepeatInFooter(t *testing.T) {
	for _, tc := range []struct{ language, tooltip string }{
		{i18n.English, "Drag to reorder"},
		{i18n.Chinese, "拖动排序"},
	} {
		t.Run(tc.language, func(t *testing.T) {
			m := profilesPreview(false)
			m.locale = i18n.New(tc.language)
			m, _ = update(m, tea.WindowSizeMsg{Width: 160, Height: 40})
			screen := func() string { return ansi.Strip(m.View().Content) }
			footer := func() string { return strings.Split(screen(), "\n")[m.height-1] }
			// The footer may regroup Escape with the other keyboard hints.
			dragLabel := func(key string, args ...any) string {
				label, _, _ := strings.Cut(m.tr(key, args...), " · ")
				return label
			}
			assertNoHoverHelp := func() {
				t.Helper()
				if strings.Contains(footer(), tc.tooltip) {
					t.Fatalf("footer repeated idle grip help: %q", footer())
				}
			}

			title := findTarget(t, m, profilepage.DragPrefix+"1")
			m, _ = update(m, tea.MouseMotionMsg{X: title.X, Y: title.Y})
			assertNoHoverHelp()
			grip := findTarget(t, m, profilepage.GripPrefix+"1")
			m, _ = update(m, tea.MouseMotionMsg{X: grip.X, Y: grip.Y})
			if m.tooltip.open != "" || m.tooltip.pointer.ID != grip.ID {
				t.Fatal("the grip tooltip should wait for hover dwell")
			}
			assertNoHoverHelp()
			m, _ = update(m, m.tooltip.generation)
			if m.tooltip.open != grip.ID || m.tooltip.bounds.H == 0 || m.tooltip.pointer.Tooltip.Text != tc.tooltip ||
				strings.Count(screen(), tc.tooltip) != 1 {
				t.Fatalf("expected a single grip-only tooltip, got %+v", m.tooltip)
			}
			assertNoHoverHelp()

			m, _ = update(m, tea.MouseClickMsg{X: grip.X, Y: grip.Y, Button: tea.MouseLeft})
			if !m.profilesUI.Drag.Active() || m.profilesUI.Drag.Moved || m.tooltip.open != "" || strings.Contains(footer(), dragLabel("profiles.dragging")) {
				t.Fatal("pressing without moving should dismiss the tooltip without showing drag instructions")
			}
			for _, drop := range []struct{ id, name, key string }{
				{"profile.0", "Everyday", "profiles.drop_before"},
				{"profile.2", "Travel", "profiles.drop_after"},
			} {
				target := findTarget(t, m, drop.id)
				m, _ = update(m, tea.MouseMotionMsg{X: target.X + target.W/2, Y: target.Y + target.H/2, Button: tea.MouseLeft})
				if want := dragLabel(drop.key, drop.name); !strings.Contains(footer(), want) {
					t.Fatalf("active drag should show %q; footer = %q", want, footer())
				}
			}
			m, _ = update(m, special(tea.KeyEscape))
			if m.profilesUI.Drag.Active() || strings.Contains(footer(), dragLabel("profiles.drop_after", "Travel")) {
				t.Fatal("canceling drag should clear the drop instructions")
			}
		})
	}
}

func TestProfileDragDistinguishesClickFromCancelledDrag(t *testing.T) {
	for _, action := range []string{"click", "grip click", "escape", "return to source", "snapshot reordered"} {
		t.Run(action, func(t *testing.T) {
			m, backend := profileClickModel(t, true, false, false, false)
			backend.snapshot.Profiles = append(backend.snapshot.Profiles, "second")
			m.adoptSnapshot(backend.snapshot)
			m.layout()

			title := findTarget(t, m, profilepage.DragPrefix+"0")
			point := tea.Mouse{X: title.X, Y: title.Y, Button: tea.MouseLeft}
			if action == "grip click" {
				m, _ = update(m, tea.MouseMotionMsg{X: title.X, Y: title.Y})
				grip := findTarget(t, m, profilepage.GripPrefix+"0")
				if grip.X+2 != title.X || grip.Y != title.Y {
					t.Fatalf("grip moved the title or missed its left edge: title=%+v grip=%+v", title, grip)
				}
				point.X = grip.X
			}
			m, cmd := update(m, tea.MouseClickMsg(point))
			if cmd != nil || m.busy || !m.profilesUI.Drag.Active() {
				t.Fatal("press should start a gesture without applying the subscription")
			}
			switch action {
			case "escape":
				m, _ = update(m, key("esc"))
			case "return to source":
				target := findTarget(t, m, profilepage.DragPrefix+"1")
				m, _ = update(m, tea.MouseMotionMsg{X: target.X, Y: target.Y, Button: tea.MouseLeft})
			case "snapshot reordered":
				backend.snapshot.Profiles = slices.Clone(backend.snapshot.Profiles)
				slices.Reverse(backend.snapshot.Profiles)
				m.adoptSnapshot(backend.snapshot)
				m.layout()
				if m.focus != "profile.1" {
					t.Fatalf("focus switched profile identities after the reorder: %q", m.focus)
				}
			}
			m, cmd = update(m, tea.MouseReleaseMsg(point))
			if m.profilesUI.Drag.Active() {
				t.Fatal("release did not clear the gesture")
			}
			if action != "click" {
				if cmd != nil || m.busy || len(backend.calls) != 0 {
					t.Fatal("cancelled drag or grip click triggered a subscription action")
				}
				return
			}
			m = finishProfileJob(t, m, cmd)
			if !slices.Equal(backend.calls, []string{"p-stable-profile-id"}) {
				t.Fatalf("title click should apply once by stable profile ID: %v", backend.calls)
			}
		})
	}
}

func TestProfileGripAndFocusKeepTitleInPlace(t *testing.T) {
	for _, size := range [][2]int{{160, 40}, {80, 24}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m := profilesPreview(false)
			m.width, m.height, m.focus = size[0], size[1], "profiles.url"
			info := &m.snapshot.ProfileDetails[1]
			info.Description, info.Kind, info.Origin = "", "remote", "subscription.example"
			info.Quota = &profile.Quota{UsedBytes: 25, TotalBytes: 100}
			m.layout()
			title := findTarget(t, m, profilepage.DragPrefix+"0")
			card := findTarget(t, m, "profile.0")
			assertTitle := func(prefix string) {
				t.Helper()
				name := findTarget(t, m, title.ID)
				if name != title {
					t.Fatalf("title moved: before=%+v after=%+v", title, name)
				}
				rows := strings.Split(ansi.Strip(m.screen), "\n")
				want := prefix + info.Name
				if got := ansi.Cut(rows[title.Y], card.X, title.X+title.W); got != want {
					t.Fatalf("title with leading controls = %q, want %q", got, want)
				}
				for offset, text := range []string{info.Origin, "25 B / 100 B"} {
					row := rows[title.Y+1+offset]
					if got := ansi.Cut(row, card.X, title.X+len(text)); got != "▌  "+text {
						t.Fatalf("card row %d does not start at the title column: %q", offset+1, got)
					}
				}
			}
			assertTitle("▌  ")
			body := tea.Mouse{X: title.X, Y: title.Y + 1}
			m, _ = update(m, tea.MouseMotionMsg(body))
			assertTitle("▌⠿ ")
			body.Button = tea.MouseLeft
			if handled, _ := m.profileDragMouse(tea.MouseClickMsg(body)); handled || m.profilesUI.Drag.Active() {
				t.Fatal("hovering the card body made it a drag target")
			}
			for _, control := range []string{"profiles.refresh.0", "profiles.menu.0", "profiles.url"} {
				hit := findTarget(t, m, control)
				m, _ = update(m, tea.MouseMotionMsg{X: hit.X, Y: hit.Y})
				assertTitle("▌  ")
				if hasAction(m.targets, profilepage.GripPrefix+"0") {
					t.Fatalf("hidden grip retained its hit region over %s", control)
				}
			}
			m, _ = update(m, tea.MouseMotionMsg{X: title.X, Y: title.Y})
			assertTitle("▌⠿ ")
			grip := findTarget(t, m, profilepage.GripPrefix+"0")
			if grip.X != title.X-2 || grip.Y != title.Y || grip.W != 2 {
				t.Fatalf("grip hit must cover its glyph and spacer: %+v", grip)
			}
			m, _ = update(m, tea.MouseMotionMsg{X: title.X - 1, Y: title.Y})
			assertTitle("▌⠿ ")
			m, _ = update(m, tea.MouseMotionMsg{X: grip.X, Y: grip.Y})
			assertTitle("▌⠿ ")
			m.focus = "profile.0"
			m.layout()
			assertTitle("▌⠿›")
			field := findTarget(t, m, "profiles.url")
			m, _ = update(m, tea.MouseMotionMsg{X: field.X, Y: field.Y})
			assertTitle("▌ ›")
			m, _ = update(m, tea.MouseMotionMsg{X: title.X, Y: title.Y + 1})
			assertTitle("▌⠿›")
			m, _ = update(m, tea.MouseMotionMsg{X: title.X, Y: title.Y})
			m, _ = update(m, tea.MouseClickMsg{X: grip.X, Y: grip.Y, Button: tea.MouseLeft})
			assertTitle("▌⠿›")
		})
	}
}
