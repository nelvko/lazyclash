package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
)

func TestProfileFormCancellationLeavesNoFeedback(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		m, _ := profileClickModel(t, true, true, false, false)
		m.locale = i18n.New(language)
		m.openForm()
		m.failure = "old validation failure"
		m, _ = update(m, special(tea.KeyEscape))
		if m.form != "" || m.failure != "" || m.message != "" || len(m.notification.items) != 0 {
			t.Fatalf("%s: closing an unsubmitted form kept feedback", language)
		}
	}
}

func TestProfileMenuLanguagesKeepActionsAndDisabledState(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		m, _ := profileClickModel(t, true, true, false, false)
		m.locale = i18n.New(language)
		items := m.profileMenuItems("p-stable-profile-id")
		want := []string{"apply", "edit-config", "edit-config-external", "edit-rules", "edit-proxies", "edit-groups", "customize", "refresh", "settings", "delete"}
		if len(items) != len(want) {
			t.Fatalf("%s: actions=%+v", language, items)
		}
		for index, id := range want {
			if items[index].ID != id || items[index].DisabledReason != "" || items[index].Danger != (id == "delete") {
				t.Fatalf("%s: action changed: %+v", language, items[index])
			}
		}
		if items[0].Label != m.tr("profile_menu.use") || items[len(items)-2].Label != m.tr("profile_menu.settings") {
			t.Fatal("menu labels did not follow current language")
		}
		m.snapshot.Applied = "p-stable-profile-id"
		items = m.profileMenuItems("p-stable-profile-id")
		if items[0].ID == "apply" || items[len(items)-1].DisabledReason != "" {
			t.Fatalf("%s: disabled explanations not localized", language)
		}
		m.snapshot.ProfileDetails[1].Pending = true
		items = m.profileMenuItems("p-stable-profile-id")
		if items[0].ID != "edit-config" {
			t.Fatalf("%s: failed source update offered a stale apply action", language)
		}
	}
}

func TestProfileMenuLanguageUpdatesPreserveIdentityAndCanvas(t *testing.T) {
	for _, size := range [][2]int{{160, 40}, {80, 24}, {30, 10}, {8, 4}, {1, 1}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m, _ := profileClickModel(t, true, true, false, false)
			m.menu.Show(m.profileMenuItems("p-stable-profile-id"), size[0]-1, size[1]-1)
			selectProfileMenuItem(t, &m, "settings")
			m.locale = i18n.New(i18n.Chinese)
			m.menu.SetItems(m.profileMenuItems("p-stable-profile-id"))
			if m.menu.Items()[m.menu.SelectedIndex()].ID != "settings" {
				t.Fatal("language changed the selected action identity")
			}
			view := m.menu.View("", size[0], size[1], size[1], false)
			assertCanvas(t, view, size[0], size[1])
			if size[0] >= 30 && !strings.Contains(ansi.Strip(view), "设置") {
				t.Fatalf("Chinese menu action missing: %s", view)
			}
			if m.menu.Items()[m.menu.SelectedIndex()].Label != "设置…" {
				t.Fatal("menu still holds an English label")
			}
		})
	}
}
