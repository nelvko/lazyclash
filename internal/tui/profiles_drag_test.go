package tui

import (
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestProfileDragDistinguishesClickFromCancelledDrag(t *testing.T) {
	for _, action := range []string{"click", "grip click", "escape", "return to source", "snapshot reordered"} {
		t.Run(action, func(t *testing.T) {
			m, backend := profileClickModel(t, true, false, false, false)
			backend.snapshot.Profiles = append(backend.snapshot.Profiles, "second")
			m.adoptSnapshot(backend.snapshot)
			m.layout()

			title := findTarget(t, m, profileDragPrefix+"0")
			point := tea.Mouse{X: title.X, Y: title.Y, Button: tea.MouseLeft}
			if action == "grip click" {
				m, _ = update(m, tea.MouseMotionMsg{X: title.X, Y: title.Y})
				grip := findTarget(t, m, profileGripPrefix+"0")
				if grip.X+1 != title.X || grip.Y != title.Y {
					t.Fatalf("grip moved the title or missed its left edge: title=%+v grip=%+v", title, grip)
				}
				point.X = grip.X
			}
			m, cmd := update(m, tea.MouseClickMsg(point))
			if cmd != nil || m.busy || !m.profilesUI.drag.active() {
				t.Fatal("press should start a gesture without applying the subscription")
			}
			switch action {
			case "escape":
				m, _ = update(m, key("esc"))
			case "return to source":
				target := findTarget(t, m, profileDragPrefix+"1")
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
			if m.profilesUI.drag.active() {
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
