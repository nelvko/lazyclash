package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

func TestIncrementalOutboundRowsShareSearchAndRowActions(t *testing.T) {
	for _, page := range []string{"proxies", "groups"} {
		t.Run(page, func(t *testing.T) {
			m, backend := customizationFixtureModel(t)
			m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
			m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(backend.snapshot.Applied, "", page))
			c := &m.profileDialogs.customization
			original := c.outbounds()[0].Target
			m, _ = click(m, findTarget(t, m, customizationAction(0)))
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
			if focus := m.profileDialogs.customization.page.focus; focus != incrementalOutboundActionID("manage", 0) {
				t.Fatalf("Tab should expose row actions, got %q", focus)
			}
			m, _ = update(m, special(tea.KeyTab))
			m, cmd := update(m, special(tea.KeyEnter))
			m = acceptCustomizationFixture(t, m, cmd)
			c = &m.profileDialogs.customization
			if r := c.outbounds()[0]; !r.Removed || r.Target != original || !c.dirty {
				t.Fatalf("existing row should remain in place after removal, got %q removed=%t dirty=%t", r.Target, r.Removed, c.dirty)
			}
			m, cmd = click(m, findTarget(t, m, incrementalOutboundActionID("restore", 0)))
			m = acceptCustomizationFixture(t, m, cmd)
			c = &m.profileDialogs.customization
			if r := c.outbounds()[0]; r.Removed || r.Target != original || c.dirty || backend.saveCount != 0 {
				t.Fatal("restoring the only change should clean the draft without saving")
			}
		})
	}
}

func TestIncrementalOutboundRestoreKeepsExistingGroupEdit(t *testing.T) {
	m, backend := customizationFixtureModel(t)
	backend.saved.Edits.Groups = []mihomo.OutboundEdit{{
		Name: "choice", Action: mihomo.OutboundUpdate, Fields: map[string]any{"name": "改名后的组"},
		Members: mihomo.ListEdits{Remove: []string{"first"}},
	}}
	m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
	m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(backend.snapshot.Applied, "", "groups"))
	m, cmd := click(m, findTarget(t, m, incrementalOutboundActionID("remove", 0)))
	m = acceptCustomizationFixture(t, m, cmd)
	c := &m.profileDialogs.customization
	if len(c.draft.View.Groups) != 0 || c.outbounds()[0].Target != "choice" || c.outbounds()[0].Name != "改名后的组" {
		t.Fatal("removed group must keep its display identity in the editor only")
	}
	m, cmd = click(m, findTarget(t, m, incrementalOutboundActionID("restore", 0)))
	m = acceptCustomizationFixture(t, m, cmd)
	c = &m.profileDialogs.customization
	if c.dirty || len(c.draft.View.Groups) != 1 || !slices.Equal(outboundNames(c.draft.View.Groups[0].Fields["proxies"]), []string{"second"}) {
		t.Fatal("restoring a group must retain its fields and member changes")
	}
}

func TestIncrementalCustomNodeRelocatesByNameAndIsRemovedWithoutTombstone(t *testing.T) {
	m, backend := customizationFixtureModel(t)
	m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
	m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(backend.snapshot.Applied, "", "proxies"))
	m.profileDialogs.customization.incremental.links.SetValue("socks5://127.0.0.1:1082#mine")
	m, cmd := click(m, findTarget(t, m, incrementalPrepend))
	m = acceptCustomizationFixture(t, m, cmd)
	m, cmd = click(m, findTarget(t, m, incrementalOutboundActionID("relocate", 0)))
	m = acceptCustomizationFixture(t, m, cmd)
	c := &m.profileDialogs.customization
	i := c.page.selected
	if i != len(c.outbounds())-1 || c.outbounds()[i].Target != "mine" || c.outbounds()[i].Prepend || !strings.Contains(m.View().Content, "⤒") {
		t.Fatal("moving between positions should keep selection on the same node")
	}
	m, cmd = click(m, findTarget(t, m, incrementalOutboundActionID("remove", i)))
	m = acceptCustomizationFixture(t, m, cmd)
	c = &m.profileDialogs.customization
	if len(c.outbounds()) != 2 || c.dirty || backend.saveCount != 0 {
		t.Fatal("deleting an added node should remove it completely and clean the draft")
	}
}
