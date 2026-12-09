package tui

import (
	"fmt"
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestIncrementalListUsesContinuousModalSurface(t *testing.T) {
	for _, palette := range []struct {
		name, surface, selection, addedRule, removed, ruleText, ruleDelete, restoreHover string
	}{
		{preferences.ThemeDark, modalBackground, theme.SelectionBackground, "#2c473c", "#53393f", theme.Foreground, theme.Error, theme.Accent},
		{preferences.ThemeLight, "#f8fafb", theme.MistSelection, "#d8ecdd", "#f6dadd", theme.MistBody, theme.MistRed, theme.MistBlue},
	} {
		for _, category := range []string{"rules", "proxies", "groups"} {
			t.Run(palette.name+"/"+category, func(t *testing.T) {
				m, b := customizationFixtureModel(t)
				m.theme, m.colorProfile, m.noColor = palette.name, colorprofile.TrueColor, false
				// Leave the first source node unreferenced so this case exercises
				// the red deleted row rather than the reference guard.
				b.saved.ProfileOverrideEnabled = true
				b.saved.ProfileOverride = []byte("proxy-groups: [{name: choice, type: select, proxies: [DIRECT]}]\n")
				b.saved.Edits.Rules.Prepend = []string{"DOMAIN,before.example.invalid,DIRECT"}
				b.saved.Edits.Rules.Append = []string{"DOMAIN,after.example.invalid,REJECT"}
				for _, prepend := range []bool{true, false} {
					name := "after"
					if prepend {
						name = "before"
					}
					b.saved.Edits.Proxies = append(b.saved.Edits.Proxies, mihomo.OutboundEdit{
						Name: name, Action: mihomo.OutboundAdd, Prepend: prepend,
						Fields: map[string]any{"type": "socks5", "server": "192.0.2.1", "port": 1080},
					})
					b.saved.Edits.Groups = append(b.saved.Edits.Groups, mihomo.OutboundEdit{
						Name: name + "-group", Action: mihomo.OutboundAdd, Prepend: prepend,
						Fields: map[string]any{"type": "select", "proxies": []any{"DIRECT"}},
					})
				}
				m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 34})
				m = profileMenuRightClick(t, m, "profile.0")
				m, cmd := chooseProfileMenuItem(t, m, "edit-"+category)
				m = acceptCustomizationFixture(t, m, cmd)
				m.focusIncremental(customList)
				m.layout()
				first := findTarget(t, m, customizationAction(0))
				second := findTarget(t, m, customizationAction(1))
				if first.H != 2 || second.H != 2 || second.Y != first.Y+first.H+1 || second.X != first.X || second.W != first.W {
					t.Fatalf("expected two-line items with one non-item row between them: %+v %+v", first, second)
				}
				gapY := first.Y + first.H
				for _, target := range m.targets {
					if target.X <= first.X+2 && first.X+2 < target.X+target.W && target.Y <= gapY && gapY < target.Y+target.H {
						t.Fatalf("list gap unexpectedly hits %+v", target)
					}
				}
				lastIndex := len(m.customizationRows()) - 1
				last := findTarget(t, m, customizationAction(lastIndex))
				const titleColumn = 5
				initial := themeViewCells(m)
				expectThemeColor(t, "added item background", initial.CellAt(last.X+2, last.Y).Style.Bg, palette.addedRule)
				m, _ = update(m, tea.MouseMotionMsg{X: last.X + titleColumn, Y: last.Y})
				screen := themeViewCells(m)
				for y := range 2 {
					expectThemeColor(t, "selected added item stays green", screen.CellAt(first.X+2, first.Y+y).Style.Bg, palette.addedRule)
					expectThemeColor(t, "original item background", screen.CellAt(second.X+2, second.Y+y).Style.Bg, palette.surface)
					expectThemeColor(t, "hovered custom item background", screen.CellAt(last.X+2, last.Y+y).Style.Bg, palette.addedRule)
				}
				expectThemeColor(t, "gap background", screen.CellAt(first.X+2, gapY).Style.Bg, palette.surface)
				expectThemeColor(t, "selected entry number", screen.CellAt(first.X+2, first.Y).Style.Fg, palette.ruleText)
				expectThemeColor(t, "hovered title", screen.CellAt(last.X+titleColumn, last.Y).Style.Fg, palette.ruleText)
				if screen.CellAt(first.X, first.Y).Content != "›" || screen.CellAt(last.X, last.Y).Content == "›" {
					t.Fatal("only the focused selection should show the selection marker")
				}
				actionID := incrementalOutboundActionID
				if category == "rules" {
					actionID = incrementalRuleActionID
				}
				{
					m, _ = update(m, tea.MouseMotionMsg{X: second.X + titleColumn, Y: second.Y})
					ordinary := themeViewCells(m)
					for y := range 2 {
						expectThemeColor(t, "ordinary item background stays neutral on hover", ordinary.CellAt(second.X+titleColumn, second.Y+y).Style.Bg, palette.surface)
					}
					ordinaryRemove := findTarget(t, m, actionID("remove", 1))
					m, _ = update(m, tea.MouseMotionMsg{X: ordinaryRemove.X + 1, Y: ordinaryRemove.Y})
					ordinaryButton := themeViewCells(m)
					expectThemeColor(t, "ordinary row stays neutral under icon hover", ordinaryButton.CellAt(second.X+titleColumn, second.Y).Style.Bg, palette.surface)
					expectThemeColor(t, "ordinary delete icon hover still changes ink", ordinaryButton.CellAt(ordinaryRemove.X+1, ordinaryRemove.Y).Style.Fg, palette.ruleDelete)
					m, _ = update(m, tea.MouseWheelMsg{X: second.X + titleColumn, Y: second.Y, Button: tea.MouseWheelDown})
					selected := themeViewCells(m)
					expectThemeColor(t, "ordinary item uses the same selection background", selected.CellAt(second.X+titleColumn, second.Y).Style.Bg, palette.selection)
					expectThemeColor(t, "selected rule detail remains readable", selected.CellAt(second.X+titleColumn, second.Y+1).Style.Fg, palette.ruleText)
					if selected.CellAt(second.X, second.Y).Content != "›" {
						t.Fatal("scroll selection lost its marker")
					}
					m, _ = click(m, last)
					clicked := themeViewCells(m)
					for y := range 2 {
						expectThemeColor(t, "clicked added row stays green", clicked.CellAt(last.X+titleColumn, last.Y+y).Style.Bg, palette.addedRule)
					}
					if clicked.CellAt(last.X, last.Y).Content != "›" || clicked.CellAt(second.X, second.Y).Content == "›" {
						t.Fatal("clicking an added row did not move the selection marker")
					}

					remove := findTarget(t, m, actionID("remove", lastIndex))
					m, _ = update(m, tea.MouseMotionMsg{X: remove.X + 1, Y: remove.Y})
					action := themeViewCells(m)
					expectThemeColor(t, "added background remains under the hovered delete button", action.CellAt(last.X+titleColumn, last.Y).Style.Bg, palette.addedRule)
					expectThemeColor(t, "delete icon retains its hover color", action.CellAt(remove.X+1, remove.Y).Style.Fg, palette.ruleDelete)

					for _, id := range []string{actionID("relocate", lastIndex), remove.ID} {
						m, _ = update(m, special(tea.KeyTab))
						button := findTarget(t, m, id)
						focused := themeViewCells(m)
						expectThemeColor(t, "focused added row stays green", focused.CellAt(last.X+titleColumn, last.Y).Style.Bg, palette.addedRule)
						expectThemeColor(t, "focused added action keeps the green surface", focused.CellAt(button.X+1, button.Y).Style.Bg, palette.addedRule)
						if focused.CellAt(button.X, button.Y).Content != "›" {
							t.Fatalf("the focused action %s lost its marker", id)
						}
					}

					m, cmd = click(m, findTarget(t, m, actionID("remove", 1)))
					m = acceptCustomizationFixture(t, m, cmd)
					second = findTarget(t, m, customizationAction(1))
					deleted := themeViewCells(m)
					for y := range 2 {
						expectThemeColor(t, "selected deleted row stays red", deleted.CellAt(second.X+titleColumn, second.Y+y).Style.Bg, palette.removed)
					}
					if deleted.CellAt(second.X, second.Y).Content != "›" {
						t.Fatal("the selected deleted row lost its marker")
					}
					restore := findTarget(t, m, actionID("restore", 1))
					m, _ = update(m, special(tea.KeyTab))
					m, _ = update(m, tea.MouseMotionMsg{X: restore.X + 1, Y: restore.Y})
					restoring := themeViewCells(m)
					expectThemeColor(t, "focused restore keeps the red surface", restoring.CellAt(restore.X+1, restore.Y).Style.Bg, palette.removed)
					expectThemeColor(t, "restore hover ink remains visible", restoring.CellAt(restore.X+1, restore.Y).Style.Fg, palette.restoreHover)
					if restoring.CellAt(restore.X, restore.Y).Content != "›" {
						t.Fatal("the focused restore action lost its marker")
					}
					m, cmd = update(m, special(tea.KeyEnter))
					m = acceptCustomizationFixture(t, m, cmd)
					second = findTarget(t, m, customizationAction(1))
					restored := themeViewCells(m)
					expectThemeColor(t, "restored source row uses ordinary selection", restored.CellAt(second.X+titleColumn, second.Y).Style.Bg, palette.selection)
					if restored.CellAt(second.X, second.Y).Content != "›" {
						t.Fatal("the restored row lost its selection marker")
					}
				}
			})
		}
	}
}

func TestIncrementalRuleAddedColorsRespectTerminalProfile(t *testing.T) {
	m, backend := customizationFixtureModel(t)
	backend.saved.Edits.Rules.Append = []string{"DOMAIN,added.example.invalid,REJECT"}
	m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 34})
	m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(backend.snapshot.Applied, "", "rules"))
	m.focusIncremental(customList)
	for _, tc := range []struct {
		name       string
		profile    colorprofile.Profile
		background color.Color
	}{
		{preferences.ThemeDark, colorprofile.ANSI256, ansi.IndexedColor(236)},
		{preferences.ThemeLight, colorprofile.ANSI256, ansi.IndexedColor(194)},
		{preferences.ThemeDark, colorprofile.ANSI, ansi.BasicColor(0)},
		{preferences.ThemeLight, colorprofile.ANSI, ansi.BasicColor(7)},
		{preferences.ThemeDark, colorprofile.ASCII, nil},
	} {
		t.Run(tc.name+"/"+tc.profile.String(), func(t *testing.T) {
			m.theme, m.colorProfile, m.noColor = tc.name, tc.profile, false
			m.hover = ""
			m.layout()
			added := findTarget(t, m, customizationAction(1))
			plain := themeViewCells(m)
			if got := plain.CellAt(added.X+2, added.Y).Style.Bg; got != tc.background {
				t.Fatalf("base added-rule swatch got %v (%T), want %v", got, got, tc.background)
			}
			m, _ = update(m, tea.MouseMotionMsg{X: added.X + 2, Y: added.Y})
			hovered := themeViewCells(m)
			if got := hovered.CellAt(added.X+2, added.Y).Style.Bg; got != tc.background {
				t.Fatalf("hover added-rule swatch got %v (%T), want %v", got, got, tc.background)
			}
			m, _ = click(m, added)
			selected := themeViewCells(m)
			if got := selected.CellAt(added.X+2, added.Y).Style.Bg; got != tc.background ||
				selected.CellAt(added.X, added.Y).Content != "›" {
				t.Fatalf("selection replaced the added background or marker, got %v (%T), want %v", got, got, tc.background)
			}
		})
	}
}

func TestIncrementalListFitsLastItemWithoutTrailingGap(t *testing.T) {
	m, b := customizationFixtureModel(t)
	b.saved.Edits.Rules.Prepend = []string{"DOMAIN,first.example.invalid,DIRECT", "DOMAIN,second.example.invalid,DIRECT"}
	b.saved.Edits.Rules.Append = []string{"DOMAIN,last.example.invalid,REJECT"}
	m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage("p-stable-profile-id", "profile-card", "rules"))
	const width = 42
	header, _, _ := m.incrementalListHeader(width)
	headerHeight := len(header.Lines)
	for _, tc := range []struct {
		roomy     bool
		gap       int
		itemLimit int
	}{{true, 1, 2}, {true, 1, 3}, {false, 0, 2}, {false, 0, 3}} {
		t.Run(fmt.Sprintf("wide=%t/items=%d", tc.roomy, tc.itemLimit), func(t *testing.T) {
			firstRow := headerHeight
			if tc.roomy {
				firstRow++ // fixed rule-list separator
			}
			limit := firstRow + tc.itemLimit*2 + (tc.itemLimit-1)*tc.gap
			block := m.incrementalListBlock(width, limit, tc.roomy)
			rows := incrementalListTestRows(block)
			if len(rows) != tc.itemLimit || len(block.Lines) != limit {
				t.Fatalf("exactly %d lines should hold %d items; got %d lines and %d items", limit, tc.itemLimit, len(block.Lines), len(rows))
			}
			for index, row := range rows {
				if row.Y != firstRow+index*(2+tc.gap) || row.H != 2 {
					t.Fatalf("unexpected item region: %+v", row)
				}
			}
		})
	}
}

func TestIncrementalRuleFilterUsesUnlabeledSharedInput(t *testing.T) {
	for _, tc := range []struct {
		name          string
		width, height int
	}{
		{"visual split", 128, 36},
		{"visual stacked", 80, 24},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, backend := customizationFixtureModel(t)
			m.locale = i18n.New(i18n.Chinese)
			backend.saved.Edits.Rules.Prepend = []string{"DOMAIN,alpha.example.invalid,DIRECT", "DOMAIN,beta.example.invalid,REJECT"}
			m, _ = update(m, tea.WindowSizeMsg{Width: tc.width, Height: tc.height})
			m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(backend.snapshot.Applied, "", "rules"))
			// The stacked list is below the form and may start offscreen.
			if tc.width < 100 {
				m.focusIncremental(incrementalFilter)
				m.layout()
			}
			field := findTarget(t, m, incrementalFilter)
			body := ansi.Strip(m.View().Content)
			lines := strings.Split(body, "\n")
			line := layout.Slice(lines[field.Y+1], field.X, field.X+field.W)
			if field.H != 3 || field.W > components.MaxInputWidth || field.InputWidth != components.InputFieldTextWidth(field.W, 9, true) ||
				!strings.HasPrefix(layout.Slice(lines[field.Y], field.X, field.X+1), "╭") || !strings.HasPrefix(line, "│ 筛选条件") ||
				!strings.Contains(line, " Aa ab .*") || m.profileDialogs.customization.incremental.filter.Placeholder != m.tr("rules.search_placeholder") ||
				strings.Contains(body, m.incrementalLabel("filter")) {
				t.Fatalf("expected the full shared search input without a caption: %+v, %q", field, line)
			}
			count := findTarget(t, m, customList)
			if count.X < field.X+field.W || strings.TrimSpace(layout.Slice(lines[count.Y], count.X, count.X+count.W)) != "3" {
				t.Fatalf("unfiltered total belongs outside the frame: field %+v, count %+v", field, count)
			}
			m, _ = click(m, field)
			m, _ = update(m, tea.PasteMsg{Content: "beta"})
			field = findTarget(t, m, incrementalFilter)
			cursor := m.View().Cursor
			if c := &m.profileDialogs.customization; c.page.focus != incrementalFilter || c.incremental.filter.Value() != "beta" ||
				cursor == nil || cursor.X != field.X+2+len("beta") || cursor.Y != field.Y+1 {
				t.Fatalf("the filter did not retain mouse focus, input and its cursor: %+v", cursor)
			}
			m, _ = update(m, special(tea.KeyEnter))
			if c := &m.profileDialogs.customization; c.page.focus != customList || c.page.selected != 1 || m.View().Cursor != nil ||
				!hasAction(m.targets, customizationAction(1)) || hasAction(m.targets, customizationAction(0)) {
				t.Fatal("Enter should focus the only filtered rule and hide the input cursor")
			}
		})
	}
}

func TestIncrementalListFilterKeepsOriginalNumberAndColumn(t *testing.T) {
	m, b := customizationFixtureModel(t)
	for i := 1; i <= 98; i++ {
		b.saved.Edits.Rules.Prepend = append(b.saved.Edits.Rules.Prepend, fmt.Sprintf("DOMAIN,rule-%02d.example.invalid,DIRECT", i))
	}
	b.saved.Edits.Rules.Append = []string{"DOMAIN,tail.example.invalid,REJECT"}
	m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage("p-stable-profile-id", "profile-card", "rules"))
	m.focusIncremental(customList)
	for _, tc := range []struct {
		query, title, leading, policy string
		originalIndex                 int
	}{
		{"", "rule-01.example.invalid", "›   1  ", "DIRECT", 0},
		{"rule-12.example", "rule-12.example.invalid", "›  12  ", "DIRECT", 11},
		{"tail.example", "tail.example.invalid", "› 100  ", "REJECT", 99},
	} {
		m.profileDialogs.customization.incremental.filter.SetValue(tc.query)
		block := m.incrementalListBlock(88, 22, true)
		rows := incrementalListTestRows(block)
		if len(rows) == 0 || rows[0].ID != customizationAction(tc.originalIndex) || tc.query != "" && len(rows) != 1 {
			t.Fatalf("filter %q lost original item identity: %+v", tc.query, rows)
		}
		if line := ansi.Strip(block.Lines[rows[0].Y]); !strings.HasPrefix(line, tc.leading+tc.title) || !strings.Contains(line, "  "+tc.policy+"  ") {
			t.Fatalf("misplaced number or title after filter %q: %q", tc.query, line)
		}
		if line := strings.TrimRight(layout.Slice(ansi.Strip(block.Lines[rows[0].Y+1]), 0, rows[0].W), " "); line != strings.Repeat(" ", len([]rune(tc.leading)))+"DOMAIN" {
			t.Fatalf("rule type should begin directly below the title: %q", line)
		}
	}
}

func TestIncrementalRulePoliciesShareTheRowCenter(t *testing.T) {
	const (
		addedTitle    = "added.example.invalid"
		originalTitle = "original.example.invalid"
		removedTitle  = "removed.example.invalid"
		longPolicy    = "这是一个很长的节点策略分组名称"
		removed       = "DOMAIN," + removedTitle + ",REJECT"
	)
	m, b := customizationFixtureModel(t)
	b.saved.ProfileOverride = []byte("rules:\n  - DOMAIN," + originalTitle + ",代理\n  - " + removed + "\n")
	b.saved.HasProfileOverride, b.saved.ProfileOverrideEnabled = true, true
	b.saved.Edits.Rules = mihomo.RuleEdits{
		Prepend: []string{"DOMAIN," + addedTitle + "," + longPolicy},
		Remove:  []string{removed},
	}
	m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(b.snapshot.Applied, "", "rules"))
	for _, tc := range []struct {
		width, centerTwice, titleWidth int
		longName, removedName          string
	}{
		{88, 88, 24, "这是一个很长的节点…", "REJECT"},
		{48, 50, 13, "这是一个很…", "REJECT"},
		{34, 45, 13, "这是一…", "REJECT"},
		{24, 32, 8, "这…", "REJ…"},
	} {
		t.Run(fmt.Sprintf("width=%d", tc.width), func(t *testing.T) {
			block := m.incrementalListBlock(tc.width, 22, tc.width > 40)
			rows := incrementalListTestRows(block)
			if len(rows) != 3 {
				t.Fatalf("want added, original and removed rows, got %+v", rows)
			}
			for index, row := range rows {
				const titleX = 5
				title := []string{addedTitle, originalTitle, removedTitle}[index]
				policy := []string{tc.longName, "代理", tc.removedName}[index]
				actions := []string{" ⤓  × ", "    × ", "    ↶ "}[index]
				first := ansi.Strip(block.Lines[row.Y])
				second := ansi.Strip(block.Lines[row.Y+1])
				policyByte := strings.Index(first, policy)
				if policyByte < 0 || !strings.HasSuffix(first, actions) || ansi.StringWidth(first) != tc.width {
					t.Fatalf("row %d lost its policy, trailing actions or width: %q", index, first)
				}
				if center := 2*ansi.StringWidth(first[:policyByte]) + ansi.StringWidth(policy); center < tc.centerTwice-1 || center > tc.centerTwice+1 {
					t.Fatalf("policy %q center at %g, want %g ± 0.5 cells: %q", policy, float64(center)/2, float64(tc.centerTwice)/2, first)
				}
				if got := strings.TrimRight(layout.Slice(first, titleX, titleX+tc.titleWidth), " "); got != layout.Crop(title, tc.titleWidth) {
					t.Fatalf("rule title lost usable cells: %q", first)
				}
				if strings.TrimRight(second, " ") != strings.Repeat(" ", titleX)+"DOMAIN" {
					t.Fatalf("rule type shifted away from the title column: %q", second)
				}
			}
		})
	}
}

func TestIncrementalListKeepsCompoundAndUnknownRulesIntact(t *testing.T) {
	m, _ := customizationFixtureModel(t)
	m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage("p-stable-profile-id", "profile-card", "rules"))
	for _, tc := range []struct{ rule, title, detail, policy string }{
		{"MATCH,DIRECT", m.incrementalLabel("fallback"), "MATCH", "DIRECT"},
		{"PROCESS-NAME,fixture,DIRECT", "fixture", "PROCESS-NAME", "DIRECT"},
		{"SRC-IP-CIDR,192.0.2.0/24,DIRECT", "192.0.2.0/24", "SRC-IP-CIDR", "DIRECT"},
		{"AND,((DOMAIN,example.invalid),(NETWORK,tcp)),DIRECT", "AND,((DOMAIN,example.invalid),(NETWORK,tcp)),DIRECT", "AND", ""},
		{"DOMAIN-REGEX,^a{1,2}$,DIRECT", "DOMAIN-REGEX,^a{1,2}$,DIRECT", "DOMAIN-REGEX", ""},
		{"UNKNOWN,selector,DIRECT", "UNKNOWN,selector,DIRECT", "UNKNOWN", ""},
		{"IP-CIDR,192.0.2.0/24,DIRECT,no-resolve", "192.0.2.0/24", "IP-CIDR  ·  no-resolve", "DIRECT"},
	} {
		title, detail, policy := m.incrementalRuleColumns(tc.rule)
		if title != tc.title || detail != tc.detail || policy != tc.policy {
			t.Errorf("rule %q rendered as %q / %q / %q, want %q / %q / %q", tc.rule, title, detail, policy, tc.title, tc.detail, tc.policy)
		}
	}
}

func TestIncrementalListRuleActionsUseStableTrailingSlots(t *testing.T) {
	m, b := customizationFixtureModel(t)
	m.noColor = true
	b.saved.Edits.Rules.Prepend = []string{"DOMAIN,my-before.example.invalid,DIRECT"}
	b.saved.Edits.Rules.Append = []string{"DOMAIN,my-after.example.invalid,REJECT"}
	m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage("p-stable-profile-id", "profile-card", "rules"))
	m.profileDialogs.customization.page.focus = incrementalRuleActionID("relocate", 0)
	for _, width := range []int{24, 48} {
		block := m.incrementalListBlock(width, 22, width > 40)
		rows := incrementalListTestRows(block)
		if len(rows) != 3 {
			t.Fatalf("width %d: want three rows, got %+v", width, rows)
		}
		for index, row := range rows {
			prefix := []string{"›⤓ ", "   ", " ⤒ "}[index]
			if line := ansi.Strip(block.Lines[row.Y]); !strings.HasSuffix(line, prefix+" × ") || ansi.StringWidth(line) != width {
				t.Fatalf("width %d item %d: unstable action slots: %q", width, index, line)
			}
			for _, tc := range []struct {
				action int
				id     string
			}{
				{width - 5, incrementalRuleActionID("relocate", index)},
				{width - 2, incrementalRuleActionID("remove", index)},
			} {
				want := tc.id
				if index == 1 && tc.action == width-5 {
					want = row.ID // Missing move slot does not add another hit target.
				}
				hit := ""
				for _, target := range block.Targets {
					if target.Y <= row.Y && row.Y < target.Y+target.H && target.X <= tc.action && tc.action < target.X+target.W {
						if target.ID == tc.id && (target.X != tc.action-1 || target.W != 3 || target.H != 1) {
							t.Fatalf("width %d: expected a centered one-cell icon in a three-cell target: %+v", width, target)
						}
						hit = target.ID
						break
					}
				}
				if hit != want {
					t.Fatalf("width %d: point (%d,%d) hits %q, want %q", width, tc.action, row.Y, hit, want)
				}
			}
		}
	}
}

func incrementalListTestRows(block layout.Block) []layout.Region {
	var rows []layout.Region
	for _, target := range block.Targets {
		if strings.HasPrefix(target.ID, "customization.row.") {
			rows = append(rows, target)
		}
	}
	return rows
}

func TestIncrementalListNavigationKeepsUncoloredSelection(t *testing.T) {
	m, b := customizationFixtureModel(t)
	m.noColor = true
	b.saved.Edits.Rules.Prepend = []string{"DOMAIN,fixture.example.invalid,DIRECT"}
	b.saved.Edits.Rules.Append = []string{"DOMAIN,another.example.invalid,REJECT"}
	m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 24})
	m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage("p-stable-profile-id", "profile-card", "rules"))
	m.focusIncremental(customList)
	m.layout()
	m, _ = update(m, special(tea.KeyDown))
	second := findTarget(t, m, customizationAction(1))
	m, _ = update(m, tea.MouseWheelMsg{X: second.X + 2, Y: second.Y + 1, Button: tea.MouseWheelDown})
	for _, index := range []int{2, 1} {
		target := findTarget(t, m, customizationAction(index))
		screen := themeViewCells(m)
		if marker := screen.CellAt(target.X, target.Y); marker.Content != "›" || marker.Style.Bg != nil {
			t.Fatalf("uncolored selection lost its marker on item %d", index)
		}
		m, _ = update(m, special(tea.KeyUp))
	}
}
