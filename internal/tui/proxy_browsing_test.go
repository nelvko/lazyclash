package tui

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

func TestProxiesRootEnterTogglesAndOOnlyOpens(t *testing.T) {
	for _, width := range []int{80, 160} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m, backend := proxiesModel(t, width, 13)
			for row := range 12 {
				m.snapshot.Groups = append(m.snapshot.Groups, controller.Group{
					Name: fmt.Sprintf("Extra group %02d", row), Type: "Selector", Now: "HK 01", All: []string{"HK 01"},
				})
			}
			setProxyTestGroup(&m, "")
			m.layout()
			m, _ = update(m, special(tea.KeyEnd))
			_, group, _, ok := m.proxyAtFocus()
			if !ok || len(group.All) == 0 || m.scroll == 0 {
				t.Fatalf("fixture did not reach a nonempty, scrolled directory heading: focus=%s group=%s scroll=%d", m.focus, group.Name, m.scroll)
			}
			heading, scroll := m.focus, m.scroll
			m, cmd := update(m, special(tea.KeyRight))
			if cmd != nil || m.focus != heading || m.scroll != scroll || m.proxyGroupExpanded(group.Name) {
				t.Fatal("Right on a root heading changed its disclosure")
			}
			m, cmd = update(m, special(tea.KeyEnter))
			if cmd != nil || !m.proxyGroupExpanded(group.Name) || len(m.proxies.history) != 0 {
				t.Fatal("Enter did not open the root group")
			}
			if m.proxiesNarrow() {
				m, _ = update(m, special(tea.KeyHome))
			}
			if m.focus != heading {
				t.Fatalf("could not reach the expanded heading: focus=%s want=%s", m.focus, heading)
			}
			opened := m.proxyLocation()
			m, cmd = update(m, key("o"))
			if cmd != nil || !reflect.DeepEqual(m.proxyLocation(), opened) {
				t.Fatal("o on an open root heading changed its disclosure or position")
			}
			m, cmd = update(m, special(tea.KeyEnter))
			if cmd != nil || m.proxyGroupExpanded(group.Name) || m.focus != heading {
				t.Fatal("Enter did not close the root group and focus its heading")
			}
			scroll = m.scroll
			m, cmd = update(m, key("o"))
			if cmd != nil || !m.proxyGroupExpanded(group.Name) || len(m.proxies.history) != 0 {
				t.Fatal("o did not open the root group")
			}
			m, cmd = update(m, special(tea.KeyEscape))
			if cmd != nil || m.proxyGroupExpanded(group.Name) || m.focus != heading || m.scroll != scroll || backend.selections != 0 {
				t.Fatalf("Escape did not restore the opening heading and scroll: focus=%s scroll=%d want=%s/%d selections=%d", m.focus, m.scroll, heading, scroll, backend.selections)
			}
			m, _ = update(m, special(tea.KeyLeft))
			if m.focus != heading || m.scroll != scroll {
				t.Fatal("Left moved focus out of the group list")
			}
			m, _ = update(m, special(tea.KeyEscape))
			if m.focus != "nav.proxies" && m.focus != "menu" {
				t.Fatalf("Escape from the collapsed directory did not return to navigation: %s", m.focus)
			}
		})
	}
}

func TestProxiesEnterSelectsTheFocusedMemberAndOBrowsesTheReference(t *testing.T) {
	for _, width := range []int{80, 160} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m, backend := proxiesModel(t, width, 32)
			const parent, child = 2, 5 // ChatGPT and Japan
			backend.snapshot.Groups[parent].Now = "PROXY"
			m.snapshot.Groups[parent].Now = "PROXY"
			setProxyTestGroup(&m, "ChatGPT")
			m.focus = "node.2.1"
			m.rememberPageView()
			m.revealContentFocus()
			m.layout()
			m, cmd := update(m, special(tea.KeyEnter))
			if cmd == nil || !m.busy || m.proxies.pendingGroup != "ChatGPT" || m.proxies.pendingNode != "Japan" ||
				m.snapshot.Groups[parent].Now != "PROXY" || len(m.proxies.history) != 0 {
				t.Fatal("Enter on the reference did not submit the parent group's selection")
			}
			m, _ = update(m, actionCmd(t, cmd)())
			if m.snapshot.Groups[parent].Now != "Japan" || m.snapshot.Groups[child].Now != "JP 01" || backend.selections != 1 {
				t.Fatal("confirmation did not update exactly the parent Selector")
			}
			m, cmd = update(m, key("o"))
			if cmd != nil || m.busy || !reflect.DeepEqual(m.visibleProxyGroups(), []int{child}) ||
				m.focus != "node.5.0" || backend.selections != 1 {
				t.Fatalf("o did not open only the referenced group at its current member: focus=%s groups=%v", m.focus, m.visibleProxyGroups())
			}
			m, _ = update(m, special(tea.KeyHome))
			m, cmd = update(m, special(tea.KeyEnter))
			if cmd != nil || m.focus != "group.5" || !reflect.DeepEqual(m.visibleProxyGroups(), []int{child}) {
				t.Fatal("Enter on the nested heading changed the nested view")
			}
			m.focus = "node.5.1"
			m.rememberPageView()
			m, cmd = update(m, key("o"))
			if cmd != nil || m.focus != "node.5.1" || len(m.proxies.history) != 1 || backend.selections != 1 {
				t.Fatal("o on a leaf was treated as selection or navigation")
			}
			m, cmd = update(m, special(tea.KeyEnter))
			if cmd == nil || m.proxies.pendingGroup != "Japan" || m.proxies.pendingNode != "JP 02" || m.snapshot.Groups[child].Now != "JP 01" {
				t.Fatal("Enter did not submit the nested Selector member without optimistic selection")
			}
			m, _ = update(m, actionCmd(t, cmd)())
			if m.snapshot.Groups[parent].Now != "Japan" || m.snapshot.Groups[child].Now != "JP 02" || backend.selections != 2 {
				t.Fatal("confirmation did not update exactly the nested Selector")
			}
			m, cmd = update(m, special(tea.KeyEscape))
			if cmd != nil || m.focus != "node.2.1" || len(m.proxies.history) != 0 || backend.selections != 2 {
				t.Fatalf("Escape did not return to the source reference: focus=%s history=%d", m.focus, len(m.proxies.history))
			}
		})
	}
}

func TestProxiesAutomaticReferencesBrowseWithoutSelectingAndRestoreScroll(t *testing.T) {
	for _, width := range []int{80, 160} {
		for _, policy := range []string{"URLTest", "Fallback", "LoadBalance", "Relay"} {
			t.Run(fmt.Sprintf("%d/%s", width, policy), func(t *testing.T) {
				m, backend := proxiesModel(t, width, 15)
				for _, i := range []int{0, 1} {
					group := &m.snapshot.Groups[i]
					group.All = nil
					for n := range 24 {
						group.All = append(group.All, fmt.Sprintf("leaf %02d", n))
					}
					group.Now = group.All[0]
				}
				m.snapshot.Groups[0].All = append(m.snapshot.Groups[0].All, "AUTO")
				m.snapshot.Groups[1].All = append(m.snapshot.Groups[1].All, "Japan")
				m.snapshot.Groups[1].Type = policy
				m.focus = "node.0.24"
				m.rememberPageView()
				m.revealContentFocus()
				m.layout()
				parent := m.proxyLocation()
				m, cmd := update(m, key("o"))
				if cmd != nil || !reflect.DeepEqual(m.visibleProxyGroups(), []int{1}) || parent.scroll == 0 {
					t.Fatalf("fixture did not enter from a scrolled parent: scroll=%d groups=%v", parent.scroll, m.visibleProxyGroups())
				}
				m, _ = update(m, special(tea.KeyEnd))
				middle := m.proxyLocation()
				if middle.focus != "node.1.24" || middle.scroll == 0 {
					t.Fatalf("fixture did not reach the scrolled nested reference: focus=%s scroll=%d", middle.focus, middle.scroll)
				}
				m, cmd = update(m, special(tea.KeyEnter))
				if cmd != nil || m.busy || !reflect.DeepEqual(m.proxyLocation(), middle) || len(m.proxies.history) != 1 {
					t.Fatal("Enter on an automatic group's reference changed selection or entered the reference")
				}
				m, cmd = update(m, key("o"))
				if cmd != nil || !reflect.DeepEqual(m.visibleProxyGroups(), []int{5}) || len(m.proxies.history) != 2 {
					t.Fatalf("o did not browse only the second reference: groups=%v history=%d", m.visibleProxyGroups(), len(m.proxies.history))
				}
				for _, want := range []proxyLocation{middle, parent} {
					m, cmd = update(m, special(tea.KeyEscape))
					if cmd != nil || !reflect.DeepEqual(m.proxyLocation(), want) || backend.selections != 0 {
						t.Fatalf("Escape did not restore focus and exact scroll without selecting: got=%+v want=%+v", m.proxyLocation(), want)
					}
				}
			})
		}
	}
}

func TestProxiesEscapeRevealsFocusAfterLayoutChanges(t *testing.T) {
	longParent := func(t *testing.T) Model {
		t.Helper()
		m, _ := proxiesModel(t, 160, 15)
		parent := &m.snapshot.Groups[0]
		parent.All = nil
		for i := range 60 {
			parent.All = append(parent.All, fmt.Sprintf("leaf %02d", i))
		}
		parent.Now = parent.All[0]
		parent.All = append(parent.All, "AUTO")
		return m
	}

	t.Run("nested return after resize", func(t *testing.T) {
		m := longParent(t)
		const reference = "node.0.60"
		m.focus = reference
		m.rememberPageView()
		m.revealContentFocus()
		m.layout()
		m, _ = update(m, key("o"))
		if m.proxies.activeGroup != "AUTO" || len(m.proxies.history) != 1 {
			t.Fatal("fixture did not enter the referenced group")
		}
		m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 15})
		m, _ = update(m, special(tea.KeyEscape))
		if m.focus != reference || !hasAction(m.targets, reference) {
			t.Fatalf("return did not reveal the reference in the narrower grid: focus=%s scroll=%d", m.focus, m.scroll)
		}
	})

	t.Run("root collapse after opening preceding group", func(t *testing.T) {
		m := longParent(t)
		setProxyTestGroup(&m, "")
		m.layout()
		m, _ = update(m, special(tea.KeyDown))
		m, _ = update(m, key("o"))
		m, _ = update(m, special(tea.KeyUp))
		m, _ = update(m, key("o"))
		if !m.proxyGroupExpanded("PROXY") || !m.proxyGroupExpanded("AUTO") {
			t.Fatal("fixture did not open both root groups")
		}
		const heading = "group.1"
		for i := 0; i < len(m.snapshot.Groups[0].All) && m.focus != heading; i++ {
			m, _ = update(m, special(tea.KeyDown))
		}
		if m.focus != heading || m.scroll == 0 {
			t.Fatalf("fixture did not reach the shifted heading: focus=%s scroll=%d", m.focus, m.scroll)
		}
		m, _ = update(m, special(tea.KeyEscape))
		if m.focus != heading || !hasAction(m.targets, heading) || m.proxyGroupExpanded("AUTO") {
			t.Fatalf("closing the group did not leave its heading visible: focus=%s scroll=%d", m.focus, m.scroll)
		}
	})
}

func TestProxiesEscapeRestoresSearchResultBeforeEndingSearch(t *testing.T) {
	m, backend := proxiesModel(t, 160, 28)
	directory := m.proxyLocation()
	m, _ = update(m, key("/"))
	m, _ = update(m, tea.PasteMsg{Content: "AUTO"})
	m, _ = update(m, special(tea.KeyEnter))
	result := m.proxyLocation()
	if result.focus != "node.0.0" || m.proxies.searchReturn == nil {
		t.Fatalf("fixture did not focus the matching reference: focus=%s", result.focus)
	}
	m, _ = update(m, key("o"))
	if !reflect.DeepEqual(m.visibleProxyGroups(), []int{1}) || len(m.proxies.history) != 1 || m.proxies.searchReturn != nil {
		t.Fatal("search result did not open the referenced group")
	}
	child := m.proxyLocation()
	m, _ = update(m, key("/"))
	m, _ = update(m, tea.PasteMsg{Content: "HK 02"})
	m, _ = update(m, special(tea.KeyEnter))
	if m.proxies.search.Value() != "HK 02" || m.proxies.searchReturn == nil {
		t.Fatal("the child did not start its own search")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.proxies.searchReturn != nil || !reflect.DeepEqual(m.proxyLocation(), child) || len(m.proxies.history) != 1 {
		t.Fatalf("closing the child search changed the reference location: location=%+v history=%+v", m.proxyLocation(), m.proxies.history)
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.proxies.search.Value() != "AUTO" || !reflect.DeepEqual(m.proxyLocation(), result) || len(m.proxies.history) != 0 {
		t.Fatalf("Escape skipped the search result: location=%+v query=%q", m.proxyLocation(), m.proxySearchQuery())
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.proxies.searchReturn != nil || !reflect.DeepEqual(m.proxyLocation(), directory) || backend.selections != 0 {
		t.Fatalf("second Escape did not restore the original directory: location=%+v", m.proxyLocation())
	}
}

func TestProxiesSearchKeepsFocusedMemberWhenInventoryReorders(t *testing.T) {
	m, backend := proxiesModel(t, 160, 28)
	m, _ = update(m, key("/"))
	m, _ = update(m, tea.PasteMsg{Content: "HK"})
	m, _ = update(m, special(tea.KeyEnter))
	m.focus = "node.0.1"
	m.layout()

	members := slices.Clone(backend.snapshot.Groups[0].All)
	members[1], members[2] = members[2], members[1]
	backend.snapshot.Groups[0].All = members
	m, _ = update(m, m.snapshotCmd(m.id, t.Context(), false)())
	if m.focus != "node.0.2" {
		t.Fatalf("focus followed the old search result index: %s", m.focus)
	}
	_, cmd := update(m, special(tea.KeyEnter))
	if cmd == nil {
		t.Fatal("reordered node could not be selected")
	}
	actionCmd(t, cmd)()
	if backend.snapshot.Groups[0].Now != "HK 01" {
		t.Fatalf("Enter selected a different member after reorder: %s", backend.snapshot.Groups[0].Now)
	}
}

func TestProxiesRemovedNestedGroupReturnsToAnAvailableAncestor(t *testing.T) {
	for _, test := range []struct {
		name            string
		removed         []string
		group, focus    string
		nestedViewDepth int
	}{
		{name: "target removed", removed: []string{"Japan"}, group: "AUTO", focus: "node.1.4", nestedViewDepth: 1},
		{name: "target and parent removed", removed: []string{"Japan", "AUTO"}, group: "PROXY", focus: "node.0.0"},
	} {
		t.Run(test.name, func(t *testing.T) {
			m, backend := proxiesModel(t, 160, 32)
			backend.snapshot.Groups[1].All = append(backend.snapshot.Groups[1].All, "Japan")
			m.snapshot.Groups[1].All = append(m.snapshot.Groups[1].All, "Japan")
			m.focus = "node.0.0"
			m.rememberPageView()
			m, _ = update(m, key("o"))
			m.focus = "node.1.4"
			m.rememberPageView()
			m, _ = update(m, key("o"))
			if m.proxies.activeGroup != "Japan" || len(m.proxies.history) != 2 {
				t.Fatal("fixture did not enter the second reference")
			}
			backend.snapshot.Groups = slices.DeleteFunc(backend.snapshot.Groups, func(group controller.Group) bool {
				return slices.Contains(test.removed, group.Name)
			})
			for _, group := range test.removed {
				delete(backend.snapshot.Proxies, group)
			}
			m, _ = update(m, m.snapshotCmd(m.id, t.Context(), false)())
			if m.proxies.activeGroup != test.group || m.focus != test.focus || len(m.proxies.history) != test.nestedViewDepth || backend.selections != 0 {
				t.Fatalf("inventory refresh failed to return to the available source: group=%s focus=%s history=%d", m.proxies.activeGroup, m.focus, len(m.proxies.history))
			}
		})
	}
}

type proxyUnconfirmedSelectionBackend struct {
	*proxiesPTYBackend
	refreshErr error
}

func (*proxyUnconfirmedSelectionBackend) Select(context.Context, string, string) error { return nil }

func (b *proxyUnconfirmedSelectionBackend) Snapshot(ctx context.Context) (app.Snapshot, error) {
	if b.refreshErr != nil {
		return app.Snapshot{}, b.refreshErr
	}
	return b.proxiesPTYBackend.Snapshot(ctx)
}

func TestProxiesNestedSelectionNeedsBackendConfirmation(t *testing.T) {
	for _, test := range []struct {
		name, now     string
		reject, stale bool
		refreshErr    error
	}{
		{name: "API rejected a stale member", reject: true, stale: true},
		{name: "API accepted without observing the selection"},
		{name: "observed selection is no longer a member", now: "JP 02", stale: true},
		{name: "observation failed after API accepted", refreshErr: errors.New("fixture readback failed")},
	} {
		t.Run(test.name, func(t *testing.T) {
			m, backend := proxiesModel(t, 160, 32)
			setProxyTestGroup(&m, "ChatGPT")
			m.focus = "node.2.1"
			m.rememberPageView()
			m.revealContentFocus()
			m.layout()
			m, _ = update(m, key("o"))
			if m.focus != "node.5.0" || len(m.proxies.history) != 1 {
				t.Fatal("fixture did not open the nested Selector")
			}
			if test.stale {
				backend.snapshot.Groups[5].All = []string{"JP 01", "DIRECT"}
			}
			if !test.reject {
				m.backend = &proxyUnconfirmedSelectionBackend{proxiesPTYBackend: backend, refreshErr: test.refreshErr}
			}
			if test.now != "" {
				backend.snapshot.Groups[5].Now = test.now
			}
			m.focus = "node.5.1"
			m.rememberPageView()
			m, cmd := update(m, special(tea.KeyEnter))
			if cmd == nil || m.proxies.pendingGroup != "Japan" || m.proxies.pendingNode != "JP 02" || m.snapshot.Groups[5].Now != "JP 01" {
				t.Fatal("fixture did not submit a pending selection through the normal command")
			}
			m, _ = update(m, actionCmd(t, cmd)())
			if m.busy || m.proxies.pendingNode != "" || m.message == m.tr("model.node_selected") ||
				m.failure == "" && !m.notification.warning || backend.selections != 0 {
				t.Fatalf("unconfirmed selection reported success: message=%q failure=%q warning=%t", m.message, m.failure, m.notification.warning)
			}
			if test.refreshErr != nil {
				if len(m.snapshot.Groups) != 0 {
					t.Fatal("unreadable selection still presented proxy inventory as known")
				}
			} else if _, child, ok := m.proxyGroup("Japan"); !ok || child.Now != backend.snapshot.Groups[5].Now || len(m.proxies.history) != 1 {
				t.Fatalf("refresh lost the nested context or synthesized a selection: got=%q want=%q history=%d", child.Now, backend.snapshot.Groups[5].Now, len(m.proxies.history))
			}
		})
	}
}
