package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func expectActionFill(t *testing.T, m Model, id, label, fill string) {
	t.Helper()
	r := findTarget(t, m, id)
	canvas := themeViewCells(m)
	expectThemeColor(t, id+" face", canvas.CellAt(r.X+r.W-1, r.Y).Style.Bg, fill)
	row := ansi.Cut(strings.Split(m.screen, "\n")[r.Y], r.X, r.X+r.W)
	if !strings.Contains(ansi.Strip(row), label) {
		t.Errorf("%s face omitted %q: %q", id, label, ansi.Strip(row))
	}
}

func TestDeleteOverrideConfirmationUsesDangerFillWithSafeDefault(t *testing.T) {
	for _, scope := range []string{"global", "subscription"} {
		t.Run(scope, func(t *testing.T) {
			m, b := customizationFixtureModel(t)
			m.noColor, m.colorProfile = false, colorprofile.TrueColor
			saved := []byte("dns: {enable: false}\n")
			var cmd tea.Cmd
			if scope == "global" {
				b.saved.GlobalOverride, b.saved.HasGlobalOverride, b.saved.GlobalOverrideEnabled = saved, true, true
				m, cmd = click(m, findTarget(t, m, profileGlobalOverrideAction))
				m = acceptCustomizationFixture(t, m, cmd)
			} else {
				b.saved.ProfileOverride, b.saved.HasProfileOverride, b.saved.ProfileOverrideEnabled = saved, true, true
				b.getDocument = func(_ context.Context, id string, kind app.ProfileDocumentKind) (app.ProfileDocument, error) {
					return app.ProfileDocument{ID: id, Kind: kind, Bytes: b.saved.ProfileOverride, OverrideEnabled: b.saved.ProfileOverrideEnabled}, nil
				}
				b.saveDocument = func(_ context.Context, doc app.ProfileDocument, raw []byte) error {
					if doc.ID != "p-stable-profile-id" || doc.Kind != app.ProfileOverrides || len(raw) != 0 {
						t.Fatalf("unexpected delete target: %s / %s", doc.ID, doc.Kind)
					}
					b.overrideWrites++
					b.saved.ProfileOverride, b.saved.HasProfileOverride, b.saved.ProfileOverrideEnabled = nil, false, false
					return nil
				}
				m = profileMenuRightClick(t, m, "profile.0")
				m, cmd = chooseProfileMenuItem(t, m, "customize")
				m = acceptCustomizationFixture(t, m, cmd)
				m, _ = clickCustomizationRow(t, m, "profile")
			}

			m.hover = ""
			m.layout()
			expectActionFill(t, m, customOverrideDelete, m.tr("customization.workspace.delete"), theme.Panel)
			m.profileDialogs.customization.dirty = true
			m, cmd = click(m, findTarget(t, m, customOverrideDelete))
			if cmd != nil || m.profileDialogs.customization.page.name == "confirm" || b.overrideWrites != 0 || m.failure != m.tr("customization.finish_draft") {
				t.Fatal("opening confirmation bypassed the unsaved draft guard")
			}
			m.profileDialogs.customization.dirty = false

			m, _ = click(m, findTarget(t, m, customOverrideDelete))
			if c := m.profileDialogs.customization; c.page.name != "confirm" || c.page.focus != customBack {
				t.Fatal("Delete override did not default to Cancel")
			}
			m.hover = ""
			m.layout()
			expectActionFill(t, m, customBack, m.tr("customization.cancel"), theme.ModalButtonSecondaryBackground)
			expectActionFill(t, m, customSave, m.tr("customization.delete"), theme.Error)

			m, cmd = update(m, special(tea.KeyEnter))
			if cmd != nil || b.overrideWrites != 0 || m.profileDialogs.customization.page.name == "confirm" {
				t.Fatal("Enter on default Cancel deleted the override")
			}
			m, _ = click(m, findTarget(t, m, customOverrideDelete))
			m, _ = update(m, special(tea.KeyTab))
			m, cmd = update(m, special(tea.KeyEnter))
			m = acceptCustomizationFixture(t, m, cmd)
			if b.overrideWrites != 1 || hasAction(m.targets, customOverrideDelete) {
				t.Fatal("explicit confirmation did not delete just one override")
			}
		})
	}
}

func TestDiscardCustomizationConfirmationKeepsQuietDangerStyle(t *testing.T) {
	m, _ := customizationFixtureModel(t)
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	m = profileMenuRightClick(t, m, "profile.0")
	m, cmd := chooseProfileMenuItem(t, m, "customize")
	m = acceptCustomizationFixture(t, m, cmd)
	m.profileDialogs.customization.dirty = true
	m, _ = update(m, special(tea.KeyEscape))
	if c := m.profileDialogs.customization; c.page.name != "confirm" || c.page.focus != customBack {
		t.Fatal("dirty edit did not open the confirmation focused on Cancel")
	}
	expectActionFill(t, m, customSave, m.tr("customization.discard"), theme.Panel)
}
