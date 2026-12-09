package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestIncrementalRuleListDoesNotJumpWhenPreviewAddsStatus(t *testing.T) {
	for _, height := range []int{30, 31, 32, 44} {
		t.Run(fmt.Sprint(height), func(t *testing.T) {
			m, backend := customizationFixtureModel(t)
			var raw strings.Builder
			raw.WriteString("rules:\n  - DOMAIN,first.example.invalid,DIRECT\n")
			for i := range 18 {
				fmt.Fprintf(&raw, "  - DOMAIN,tail-%02d.example.invalid,DIRECT\n", i)
			}
			backend.profileOverride = []byte(raw.String())
			m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: height})
			m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(backend.snapshot.Applied, "", "rules"))
			row := func() int {
				t.Helper()
				for y, line := range strings.Split(ansi.Strip(m.View().Content), "\n") {
					if strings.Contains(line, "first.exam") {
						return y
					}
				}
				t.Fatal("first rule not visible")
				return -1
			}
			start := row()
			for _, action := range []string{"remove", "restore"} {
				var cmd tea.Cmd
				m, cmd = click(m, findTarget(t, m, incrementalRuleActionID(action, 0)))
				if got := row(); !m.busy || got != start {
					t.Fatalf("%s preview: first row moved from %d to %d (busy=%t)", action, start, got, m.busy)
				}
				m = acceptCustomizationFixture(t, m, cmd)
				if got := row(); got != start {
					t.Fatalf("%s finished: first row moved from %d to %d", action, start, got)
				}
			}
		})
	}
}
