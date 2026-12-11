package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/clientrelease"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

func clientUpdateTestModel(t *testing.T, width, height int) Model {
	t.Helper()
	m := New(t.Context(), &fakeBackend{}, nil, i18n.Chinese)
	m.page, m.focus, m.busy, m.snapshotReady = "settings", settingspage.ClientUpdateID, false, true
	m.width, m.height = width, height
	m.layout()
	m.revealContentFocus()
	return m
}

func TestSettingsClientUpdateManualNewer(t *testing.T) {
	for _, width := range []int{118, 80, 24} {
		m := clientUpdateTestModel(t, width, 18)
		times := 0
		expected := clientrelease.Result{
			Status: clientrelease.Newer, Latest: "v1.1.0",
			Notes: strings.Repeat("新功能说明，按官方发布页为准。\n", 8),
			URL:   "https://github.com/nelvko/lazyclash/releases/tag/v1.1.0",
		}
		m.clientUpdate.check = func(ctx context.Context, current string) clientrelease.Result {
			if ctx.Err() != nil || current == "" {
				t.Fatal("missing current version or canceled prematurely")
			}
			times++
			return expected
		}

		m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 18})
		if times != 0 || m.clientUpdate.request != nil {
			t.Fatal("automatic check")
		}
		_, cmd := m.settingsAction(settingspage.ClientUpdateID)
		_, duplicate := m.settingsAction(settingspage.ClientUpdateID)
		if cmd == nil || duplicate != nil || m.busy {
			t.Fatal("manual update should be independent and cannot start twice")
		}
		m, _ = update(m, cmd())
		if m.form != clientUpdateForm || times != 1 || m.clientUpdate.request != nil ||
			m.clientUpdate.focus != clientClose || !strings.Contains(ansi.Strip(m.screen), "v1.1.0") ||
			!strings.Contains(ansi.Strip(m.screen), "新功能说明") {
			t.Fatalf("missing newer release preview at width %d:\n%s", width, ansi.Strip(m.screen))
		}
		if width == 24 {
			if m.clientUpdate.maxScroll == 0 {
				t.Fatal("long notes should scroll on narrow terminals")
			}
			m, _ = update(m, special(tea.KeyEnd))
			if m.clientUpdate.scroll == 0 || m.clientUpdate.scroll != m.clientUpdate.maxScroll {
				t.Fatal("could not scroll to end")
			}
		}
		m, _ = update(m, special(tea.KeyTab))
		if m.clientUpdate.focus != clientCopyLink {
			t.Fatal("Tab did not select the copy control")
		}
		if write := m.clientUpdateKey("enter"); write == nil || write() != tea.SetClipboard(expected.URL)() {
			t.Fatal("copy did not use the official link")
		}
		m, _ = update(m, tea.PasteMsg{Content: "unexpected input"})
		if m.form != clientUpdateForm || m.input.Value() != "" {
			t.Fatal("read-only update dialog accepted paste")
		}
		m, _ = update(m, special(tea.KeyEscape))
		if m.form != "" || m.focus != settingspage.ClientUpdateID {
			t.Fatalf("focus after closing: %s (form %q)", m.focus, m.form)
		}
	}
}

func TestSettingsClientUpdateStatusesDoNotOpenDialog(t *testing.T) {
	for _, test := range []struct {
		status clientrelease.Status
		key    string
		kind   string
	}{
		{clientrelease.NoStableRelease, "no_stable", "info"},
		{clientrelease.NotComparable, "unknown", "info"},
		{clientrelease.Current, "latest", "done"},
		{clientrelease.Ahead, "ahead", "info"},
		{clientrelease.RateLimited, "rate_limit", "warning"},
		{clientrelease.Malformed, "bad_response", "error"},
		{clientrelease.Unavailable, "failed", "error"},
	} {
		m := clientUpdateTestModel(t, 118, 30)
		m.clientUpdate.check = func(context.Context, string) clientrelease.Result {
			return clientrelease.Result{Status: test.status}
		}
		check := m.beginClientUpdate()
		m, _ = update(m, check())
		at := slices.IndexFunc(m.notification.items, func(item Notification) bool { return item.Key == settingspage.ClientUpdateID })
		if m.form != "" || at < 0 {
			t.Fatalf("%s did not produce only a notice", test.key)
		}
		n := m.notification.items[at]
		if n.Message != m.tr("client_update."+test.key) || n.Kind != test.kind {
			t.Fatalf("unexpected %s notice: %+v", test.key, n)
		}
	}
}

func TestSettingsClientUpdateDoesNotInterruptAnotherDialog(t *testing.T) {
	m := clientUpdateTestModel(t, 118, 30)
	m.clientUpdate.check = func(context.Context, string) clientrelease.Result {
		return clientrelease.Result{Status: clientrelease.Newer, Latest: "v9.0.0"}
	}
	cmd := m.beginClientUpdate()
	m.form = "editor-preference"
	m.acceptClientUpdate(cmd().(clientUpdateResult))
	if m.form != "editor-preference" || m.clientUpdate.request != nil {
		t.Fatal("update interrupted another dialog")
	}

	m.form = ""
	cmd = m.beginClientUpdate()
	m.cancelClientUpdate()
	m.acceptClientUpdate(cmd().(clientUpdateResult))
	if m.form != "" {
		t.Fatal("stale response reopened a dialog")
	}
}

func TestSettingsClientUpdatePointerDoesNotActivateVersion(t *testing.T) {
	m := clientUpdateTestModel(t, 118, 32)
	hit := func(id string) layout.Region {
		for _, region := range m.targets {
			if region.ID == id {
				return region
			}
		}
		t.Fatalf("missing target %s", id)
		return layout.Region{}
	}
	trigger := hit(settingspage.ClientUpdateID)
	denied, _ := update(m, tea.MouseClickMsg{Button: tea.MouseLeft, X: trigger.X - 1, Y: trigger.Y})
	if denied.clientUpdate.request != nil || denied.form != "" {
		t.Fatal("passive version area performed an action")
	}
	m.clientUpdate.check = func(context.Context, string) clientrelease.Result {
		return clientrelease.Result{Status: clientrelease.Newer, Latest: "v9.1.0", URL: "https://github.com/nelvko/lazyclash/releases/tag/v9.1.0"}
	}
	m, cmd := click(m, trigger)
	if cmd == nil || m.clientUpdate.request == nil {
		t.Fatal("check button was not activated by mouse")
	}
	m.acceptClientUpdate(clientUpdateResult{request: m.clientUpdate.request, current: "v1.0.0",
		result: m.clientUpdate.check(t.Context(), "v1.0.0")})
	m.layout()
	m, _ = click(m, hit(clientClose))
	if m.form != "" {
		t.Fatal("clicking Close did not dismiss release preview")
	}
}
