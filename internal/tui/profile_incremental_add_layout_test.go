package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func TestIncrementalAddLayoutUsesLocalizedCellWidths(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		for _, page := range []string{"rules", "proxies", "groups"} {
			t.Run(lang+"/"+page, func(t *testing.T) {
				m, backend := customizationFixtureModel(t)
				m.locale = i18n.New(lang)
				m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(backend.snapshot.Applied, "", page))
				fillIncrementalAddLayoutFixture(&m, page)
				nouns := map[string][2]string{"rules": {"rules", "规则"}, "proxies": {"nodes", "节点"}, "groups": {"groups", "代理组"}}
				noun := nouns[page]
				labels := []string{"⤒ Prepend " + noun[0], "⤓ Append " + noun[0]}
				if lang == i18n.Chinese {
					labels = []string{"⤒ 添加前置" + noun[1], "⤓ 添加后置" + noun[1]}
				}
				ids := []string{incrementalPrepend, incrementalAppend}
				widths := []int{ansi.StringWidth(labels[0]) + 3, ansi.StringWidth(labels[1]) + 3}
				pairWidth := widths[0] + widths[1] + 1
				for _, tc := range []struct {
					width int
					stack bool
				}{{80, false}, {pairWidth, false}, {pairWidth - 1, true}, {min(widths[0], widths[1]), true}} {
					block := m.incrementalAddButtons(tc.width)
					wantRows := 1
					if tc.stack {
						wantRows = 2
					}
					if len(block.Lines) != wantRows || len(block.Targets) != 2 {
						t.Fatalf("width %d, expected %d rows with both buttons: %+v", tc.width, wantRows, block)
					}
					for i, hit := range block.Targets {
						x, y := 0, 0
						if tc.stack {
							y = i
						} else if i == 1 {
							x = widths[0] + 1
						}
						if hit.ID != ids[i] || hit.X != x || hit.Y != y || hit.W != min(widths[i], tc.width) || hit.H != 1 {
							t.Fatalf("width %d: misplaced or stretched button %d: %+v", tc.width, i, hit)
						}
						label := labels[i]
						if hit.W < widths[i] {
							label = layout.Crop(label, hit.W-3)
						}
						button := m.incrementalButton(ids[i], label, components.ButtonModalAccent)
						button.Options.Compact = true
						if face := layout.Slice(block.Lines[y], x, x+hit.W); ansi.Strip(face) != ansi.Strip(components.Button(label, button.Options)) ||
							!strings.Contains(face, components.Button(label, button.Options)) {
							t.Fatalf("width %d: wrong label, button style or hit extent: %q", tc.width, face)
						}
					}
				}
			})
		}
	}
}

func TestVisualAddButtonsStayBelowInputsAndInTabOrder(t *testing.T) {
	for _, tc := range []struct{ menu, fullWidthField, lastField string }{
		{"edit-rules", incrementalRuleContent, incrementalPolicy},
		{"edit-proxies", incrementalLinks, incrementalLinks},
		{"edit-groups", incrementalGroupName, incrementalMembers},
	} {
		t.Run(tc.menu, func(t *testing.T) {
			m, _ := customizationFixtureModel(t)
			m.locale = i18n.New(i18n.Chinese)
			m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
			m = profileMenuRightClick(t, m, "profile.0")
			m, cmd := chooseProfileMenuItem(t, m, tc.menu)
			m = acceptCustomizationFixture(t, m, cmd)
			fillIncrementalAddLayoutFixture(&m, m.profileDialogs.customization.page.name)
			input := findTarget(t, m, tc.fullWidthField)
			last := findTarget(t, m, tc.lastField)
			prepend, appendHit := findTarget(t, m, incrementalPrepend), findTarget(t, m, incrementalAppend)
			if prepend.X != input.X || prepend.Y != last.Y+last.H+1 ||
				appendHit.X != prepend.X+prepend.W+1 || appendHit.Y != prepend.Y {
				t.Fatalf("wide buttons should start at the left just after inputs: %+v %+v vs %+v", prepend, appendHit, last)
			}
			if footer := m.incrementalFooterButtons(); footer[1].Options.Kind != components.ButtonPrimary {
				t.Fatal("Save should remain the primary action")
			}
			m, _ = update(m, tea.WindowSizeMsg{Width: 28, Height: 20})
			prepend, appendHit = findTarget(t, m, incrementalPrepend), findTarget(t, m, incrementalAppend)
			if prepend.X != appendHit.X || appendHit.Y != prepend.Y+1 {
				t.Fatalf("narrow buttons should stack from the same left edge: %+v %+v", prepend, appendHit)
			}
			m.focusIncremental(tc.lastField)
			for _, id := range []string{incrementalPrepend, incrementalAppend, incrementalFilter} {
				m, _ = update(m, special(tea.KeyTab))
				if focus := m.profileDialogs.customization.page.focus; focus != id {
					t.Fatalf("Tab focused %q, expected %q", focus, id)
				}
			}
			m, _ = click(m, otherIncrementalModeTab(t, m))
			focus := m.incrementalFocusOrder()
			if slices.Contains(focus, incrementalPrepend) || slices.Contains(focus, incrementalAppend) {
				t.Fatal("the Advanced editor must not contain the visual add buttons")
			}
		})
	}
}

func fillIncrementalAddLayoutFixture(m *Model, page string) {
	e := &m.profileDialogs.customization.incremental
	switch page {
	case "rules":
		e.rule.SetValue("fixture.example.invalid")
	case "proxies":
		e.links.SetValue("socks5://192.0.2.1:1080#fixture")
	case "groups":
		e.name.SetValue("fixture")
		e.picked = []string{"DIRECT"}
	}
	m.layout()
}
