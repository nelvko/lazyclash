package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestIncrementalMemberFieldKeepsChevronAndSharesTheTypeFieldEdge(t *testing.T) {
	m, _ := customizationFixtureModel(t)
	m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
	m = profileMenuRightClick(t, m, "profile.0")
	m, cmd := chooseProfileMenuItem(t, m, "edit-groups")
	m = acceptCustomizationFixture(t, m, cmd)
	// A value wider than the field must truncate before the chevron cell.
	selection := []string{strings.Repeat("很长的节点名", 20)}
	m.profileDialogs.customization.incremental.picked = slices.Clone(selection)
	m.layout()
	check := func(arrow string) {
		t.Helper()
		members, groupType := findTarget(t, m, incrementalMembers), findTarget(t, m, incrementalGroupType)
		right := members.X + members.W
		if right != groupType.X+groupType.W {
			t.Fatalf("member and type fields end in different columns: %+v vs %+v", members, groupType)
		}
		row := strings.Split(m.View().Content, "\n")[members.Y]
		if cell := ansi.Strip(ansi.Cut(row, right-2, right-1)); cell != arrow {
			t.Fatalf("expected %s in the member field chevron slot, got %q", arrow, cell)
		}
		if !slices.Equal(m.profileDialogs.customization.incremental.picked, selection) {
			t.Fatal("opening or closing the picker edited its selections")
		}
	}
	check("▾")
	m, _ = click(m, findTarget(t, m, incrementalMembers))
	check("▴")
	m, _ = click(m, findTarget(t, m, incrementalMemberDone))
	check("▾")
}
