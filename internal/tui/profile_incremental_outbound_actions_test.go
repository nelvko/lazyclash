package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestIncrementalOutboundRowsShareSearchAndRowActions(t *testing.T) {
	for _, page := range []string{"proxies", "groups"} {
		t.Run(page, func(t *testing.T) {
			m, backend := customizationFixtureModel(t)
			// No group in this fixture uses either source node; exercise true removal.
			backend.saved.ProfileOverrideEnabled = true
			backend.saved.ProfileOverride = []byte("proxy-groups: [{name: choice, type: select, proxies: [DIRECT]}]\n")
			m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
			m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(backend.snapshot.Applied, "", page))
			c := &m.profileDialogs.customization
			row := findTarget(t, m, customizationAction(0))
			line := strings.Split(ansi.Strip(m.View().Content), "\n")[row.Y]
			if !strings.Contains(line, c.outbounds()[0].Name) || strings.Contains(line, "⋯") || !strings.Contains(line, "×") {
				t.Fatalf("expected an outbound row with Delete and no actions menu, got %q", line)
			}
			original := c.outbounds()[0].Name
			m, _ = click(m, row)
			m, _ = update(m, special(tea.KeyEnter))
			if m.profileDialogs.customization.page.name != page {
				t.Fatal("selecting an outbound should not open another page")
			}
			m, _ = update(m, key("/"))
			m, _ = update(m, tea.PasteMsg{Content: "#1"})
			if got := m.filteredIncrementalRows(); !slices.Equal(got, []int{0}) {
				t.Fatalf("search must preserve original indices: %v", got)
			}
			findTarget(t, m, incrementalFilterRegex)
			m, _ = update(m, special(tea.KeyEnter))
			m, _ = update(m, special(tea.KeyTab))
			if focus := m.profileDialogs.customization.page.focus; focus != incrementalOutboundActionID("remove", 0) {
				t.Fatalf("Tab should focus Delete directly, got %q", focus)
			}
			m, cmd := update(m, special(tea.KeyEnter))
			m = acceptCustomizationFixture(t, m, cmd)
			c = &m.profileDialogs.customization
			if r := c.outbounds()[0]; !r.Removed || r.Name != original || !c.dirty {
				t.Fatalf("existing row should remain in place after removal, got %q removed=%t dirty=%t", r.Name, r.Removed, c.dirty)
			}
			m, cmd = click(m, findTarget(t, m, incrementalOutboundActionID("restore", 0)))
			m = acceptCustomizationFixture(t, m, cmd)
			c = &m.profileDialogs.customization
			if r := c.outbounds()[0]; r.Removed || r.Name != original || c.dirty || backend.saveCount != 0 {
				t.Fatal("restoring the only change should clean the draft without saving")
			}
		})
	}
}

func TestIncrementalOutboundRestoreKeepsOriginalGroup(t *testing.T) {
	m, backend := customizationFixtureModel(t)
	m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
	m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(backend.snapshot.Applied, "", "groups"))
	m, cmd := click(m, findTarget(t, m, incrementalOutboundActionID("remove", 0)))
	m = acceptCustomizationFixture(t, m, cmd)
	c := &m.profileDialogs.customization
	if len(c.draft.View.Groups) != 0 || c.outbounds()[0].Name != "choice" || !c.outbounds()[0].Removed {
		t.Fatal("removed group must keep its source position in the editor only")
	}
	m, cmd = click(m, findTarget(t, m, incrementalOutboundActionID("restore", 0)))
	m = acceptCustomizationFixture(t, m, cmd)
	c = &m.profileDialogs.customization
	if c.dirty || len(c.draft.View.Groups) != 1 || !slices.Equal(outboundNames(c.draft.View.Groups[0].Fields["proxies"]), []string{"first", "second"}) {
		t.Fatal("restoring a group must retain the original membership")
	}
}

func TestIncrementalCustomNodeRelocatesByNameAndIsRemovedWithoutTombstone(t *testing.T) {
	m, backend := customizationFixtureModel(t)
	m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
	m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(backend.snapshot.Applied, "", "proxies"))
	m.profileDialogs.customization.incremental.links.SetValue("socks5://127.0.0.1:1082#mine")
	m.layout()
	m, cmd := click(m, findTarget(t, m, incrementalPrepend))
	m = acceptCustomizationFixture(t, m, cmd)
	m, cmd = click(m, findTarget(t, m, incrementalOutboundActionID("relocate", 0)))
	m = acceptCustomizationFixture(t, m, cmd)
	c := &m.profileDialogs.customization
	i := c.page.selected
	if i != len(c.outbounds())-1 || c.outbounds()[i].Name != "mine" || c.outbounds()[i].Prepend || !strings.Contains(m.View().Content, "⤒") {
		t.Fatal("moving between positions should keep selection on the same node")
	}
	m, cmd = click(m, findTarget(t, m, incrementalOutboundActionID("remove", i)))
	m = acceptCustomizationFixture(t, m, cmd)
	c = &m.profileDialogs.customization
	if len(c.outbounds()) != 2 || c.dirty || backend.saveCount != 0 {
		t.Fatal("deleting an added node should remove it completely and clean the draft")
	}
}

func TestVisualNewGroupStillUsesTheMemberPicker(t *testing.T) {
	m, backend := customizationFixtureModel(t)
	m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
	m = profileMenuRightClick(t, m, "profile.0")
	m, cmd := chooseProfileMenuItem(t, m, "edit-groups")
	m = acceptCustomizationFixture(t, m, cmd)
	m, _ = click(m, findTarget(t, m, incrementalGroupName))
	m, _ = update(m, tea.PasteMsg{Content: "New visual group"})
	m, _ = click(m, findTarget(t, m, incrementalMembers))
	m, _ = update(m, tea.PasteMsg{Content: "second"})
	m, _ = click(m, findTarget(t, m, incrementalMemberPrefix+"second"))
	m, _ = click(m, findTarget(t, m, incrementalMemberDone))
	m, cmd = click(m, findTarget(t, m, incrementalPrepend))
	m = acceptCustomizationFixture(t, m, cmd)
	row := m.profileDialogs.customization.outbounds()[0]
	if row.Name != "New visual group" || !row.Prepend || !slices.Equal(outboundNames(row.Fields["proxies"]), []string{"second"}) {
		t.Fatalf("member picker did not populate the new group: %+v", row)
	}
	m, cmd = click(m, findTarget(t, m, customSave))
	m = acceptCustomizationFixture(t, m, cmd)
	if m.form != "" || backend.saveCount != 1 || len(backend.saved.Edits.Groups) != 1 {
		t.Fatal("saving the new group should persist it and close the editor")
	}
}
