package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/service"
)

func TestModalFooterFitsWholeGroupOrStacksAllButtons(t *testing.T) {
	buttons := []footerButton{
		{"cancel", "取消", buttonOptions{Focused: true, Plain: true}},
		{"test", "Test", buttonOptions{Disabled: true, Plain: true, Width: 8}},
		{"save", "保存", buttonOptions{Kind: buttonPrimary, Plain: true}},
	}
	// Natural widths are 8, 12 (reserved label width) and 8 terminal cells.
	for _, width := range []int{40, 28, 27, 10} {
		block := renderFooterButtons(width, buttons...)
		if len(block.targets) != 2 || block.targets[0].ID != "cancel" || block.targets[1].ID != "save" {
			t.Fatalf("width %d: disabled action acquired a target: %+v", width, block.targets)
		}
		cancel, save := block.targets[0], block.targets[1]
		if width >= 28 {
			if len(block.lines) != 1 || cancel.X != width-28 || save.X+save.W != width {
				t.Fatalf("width %d: misplaced single row: %+v", width, block.targets)
			}
		} else {
			w := min(12, width)
			if len(block.lines) != 3 || cancel.Y != 0 || save.Y != 2 || cancel.X != width-w || save.X != cancel.X || cancel.W != w || save.W != w {
				t.Fatalf("width %d: expected a right-aligned column: %+v", width, block.targets)
			}
		}
		for _, line := range block.lines {
			if ansi.StringWidth(line) != width {
				t.Fatalf("width %d: footer line uses %d cells", width, ansi.StringWidth(line))
			}
		}
		for _, hit := range block.targets {
			cellText := ansi.Strip(ansi.Cut(block.lines[hit.Y], hit.X, hit.X+hit.W))
			if !strings.Contains(cellText, map[string]string{"cancel": "取消", "save": "保存"}[hit.ID]) {
				t.Fatalf("width %d: target %s covers %q", width, hit.ID, cellText)
			}
		}
	}
}

func TestCloseAllKeepsBothButtonsAt24Columns(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		t.Run(lang, func(t *testing.T) {
			m := connectionsModel(t, &fakeBackend{})
			m.locale = i18n.New(lang)
			m, _ = click(m, findTarget(t, m, "conn.close-all"))
			m, _ = update(m, tea.WindowSizeMsg{Width: 24, Height: 18})
			cancel, confirm := findTarget(t, m, "conn.cancel"), findTarget(t, m, "conn.confirm")
			if m.focus != cancel.ID || cancel.X != confirm.X || cancel.W != confirm.W || cancel.Y+1 != confirm.Y || confirm.X+confirm.W != 21 {
				t.Fatalf("unexpected narrow confirmation: %+v %+v, focus %s", cancel, confirm, m.focus)
			}
			rows := strings.Split(ansi.Strip(m.screen), "\n")
			if !strings.Contains(ansi.Cut(rows[cancel.Y], cancel.X, cancel.X+cancel.W), m.tr("connections.cancel")) ||
				!strings.Contains(ansi.Cut(rows[confirm.Y], confirm.X, confirm.X+confirm.W), m.tr("connections.close_all")) {
				t.Fatal("a visible action lost its label")
			}
			m, _ = update(m, special(tea.KeyTab))
			if m.focus != confirm.ID {
				t.Fatal("Tab did not reach the lower action")
			}
			m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
			m, _ = update(m, special(tea.KeyEnter))
			if m.connections.confirming || m.busy {
				t.Fatal("Shift+Tab then Enter should cancel")
			}
		})
	}
}

func TestPortReviewCanReturnToEditingAt24Columns(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		t.Run(lang, func(t *testing.T) {
			m := portsModel(t, &fakeBackend{snapshot: app.Snapshot{Installed: true, Service: service.Status{Active: true}}})
			m.locale = i18n.New(lang)
			m = reviewPorts(t, m)
			m, _ = update(m, tea.WindowSizeMsg{Width: 24, Height: 18})
			cancel, back, apply := findTarget(t, m, "ports.cancel"), findTarget(t, m, "ports.back"), findTarget(t, m, "ports.apply")
			if m.ports.focus != cancel.ID || back.Y != cancel.Y+1 || apply.Y != back.Y+1 ||
				cancel.X != back.X || back.X != apply.X || cancel.W != back.W || back.W != apply.W {
				t.Fatalf("unexpected review order: %+v %+v %+v, focus %s", cancel, back, apply, m.ports.focus)
			}
			m, _ = click(m, back)
			if m.ports.step != "edit" || m.ports.mixed.Value() != "18080" || m.busy {
				t.Fatal("clicking Back to edit lost or submitted the draft")
			}
			findTarget(t, m, "ports.review")
		})
	}
}
