package tui

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func TestLatestSummariesStayInThePanelUntilDismissed(t *testing.T) {
	m := noticeModel()
	m.prepareNotification("profile.refresh", "Refresh profile")
	foreground := m.notification.operation
	n := &m.notification
	n.recordLatestSummary("group-a", "proxies", "First", "")
	first := n.items[0]
	n.recordLatestSummary("group-b", "proxies", "Second", "")
	n.recordLatestSummary("group-a", "proxies", "Updated", "")
	if len(n.items) != 2 || n.items[0].Key != "group-b" {
		t.Fatalf("expected only the latest result per group in arrival order: %+v", n.items)
	}
	latest := n.items[1]
	if latest.ID != first.ID || latest.Operation == first.Operation || latest.Operation == foreground.ID ||
		latest.Kind != "info" || latest.Page != "proxies" || latest.Message != "Updated" || !latest.Silent || n.operation != foreground {
		t.Fatalf("summary replacement changed the foreground operation or lost its identity: %+v", latest)
	}
	if len(notificationLayout(m.dashboardOptions())) != 0 || m.syncNotificationTimers(time.Now()) != nil {
		t.Fatal("panel summaries must not produce a toast or start an expiry timer")
	}
	m.expireNotification(notificationExpiredMsg{id: first.ID, generation: first.generation})
	m.openNotifications(0)
	if !n.panel.open || len(n.items) != 2 {
		t.Fatal("summaries expired before the panel opened")
	}
	m.dismissNotificationID(latest.ID)
	if len(n.items) != 1 || n.items[0].Key != "group-b" || n.dismissedOperation == foreground.ID {
		t.Fatal("dismissing the summary affected another operation")
	}
}

func TestLatestSummariesAllowOptimizedWheelUntilPanelOpens(t *testing.T) {
	for _, m := range []Model{proxyHoverModel(t, 48), rulesMouseModel(t, 48, 160, 45)} {
		t.Run(m.page, func(t *testing.T) {
			m.notification.recordLatestSummary("group", "proxies", "Finished", "")
			g := dashboardGeometry(m.dashboardOptions())
			wheel := tea.MouseWheelMsg{X: g.x + 8, Y: g.y + 10, Button: tea.MouseWheelDown}
			handle := func() bool { return m.updateProxyWheel(wheel) || m.updateRulesMouse(wheel) }
			if !handle() || m.scroll == 0 {
				t.Fatal("a quiet summary disabled optimized scrolling")
			}
			m.openNotifications(0)
			if handle() {
				t.Fatal("optimized scrolling bypassed the open panel")
			}
		})
	}
}

func TestGroupIssueToastHidesWithoutRemovingSummary(t *testing.T) {
	for _, action := range []string{"expiry", "close"} {
		t.Run(action, func(t *testing.T) {
			m := noticeModel()
			n := &m.notification
			n.recordLatestSummary("group", "proxies", "Full summary", "Timeout")
			m.layout()
			now := time.Now()
			if len(n.overlays) != 1 || !n.needsMouseUpdate() || m.syncNotificationTimers(now) == nil {
				t.Fatal("group issue did not show a timed toast")
			}
			item := n.items[0]
			if item.Silent || item.remaining != 4*time.Second || item.toastMessage != "Timeout" {
				t.Fatalf("unexpected issue toast: %+v", item)
			}
			oldTimer := notificationExpiredMsg{id: item.ID, generation: item.generation}
			m.openNotifications(0)
			m.syncNotificationTimers(now.Add(time.Second))
			m.expireNotification(oldTimer)
			if !n.panel.open || n.items[0].Silent || n.items[0].remaining != 3*time.Second {
				t.Fatal("opening the panel did not pause the toast")
			}
			m.notificationAction("notification.panel.close")
			m.layout()
			if m.syncNotificationTimers(now.Add(time.Minute)) == nil {
				t.Fatal("toast timer did not resume")
			}
			closeAction := fmt.Sprintf("notification.close.%d", item.ID)
			m.focus = closeAction
			if action == "close" {
				m.notificationAction(closeAction)
			} else {
				m.expireNotification(notificationExpiredMsg{id: item.ID, generation: n.items[0].generation})
			}
			hidden := noticeByID(t, m, item.ID)
			if !hidden.Silent || hidden.remaining != 0 || !hidden.started.IsZero() || hidden.Message != "Full summary" ||
				n.needsMouseUpdate() || m.focus == closeAction || len(notificationLayout(m.dashboardOptions())) != 0 {
				t.Fatalf("hiding the toast lost the summary or kept the overlay active: %+v", hidden)
			}
			m.openNotifications(0)
			m.notificationAction(fmt.Sprintf("notification.panel.dismiss.%d", item.ID))
			if len(n.items) != 0 || n.panel.open {
				t.Fatal("dismissing the last summary in the panel did not clear it")
			}
		})
	}
}

func TestGroupRetrySupersedesOldToastTimer(t *testing.T) {
	m := noticeModel()
	n := &m.notification
	for _, brief := range []string{"Timeout", "Failed", ""} {
		var old notificationExpiredMsg
		if len(n.items) > 0 {
			old = notificationExpiredMsg{id: n.items[0].ID, generation: n.items[0].generation}
		}
		n.recordLatestSummary("group", "proxies", "Current "+brief, brief)
		m.layout()
		m.syncNotificationTimers(time.Now())
		m.expireNotification(old)
		if len(n.items) != 1 || n.items[0].Message != "Current "+brief || n.items[0].Silent != (brief == "") ||
			n.items[0].started.IsZero() != (brief == "") {
			t.Fatalf("an earlier toast affected the latest run %q: %+v", brief, n.items)
		}
	}
}

func TestRoutineSuccessIsQuietButFailuresStillShowImmediately(t *testing.T) {
	m := noticeModel()
	m.begin("Saving theme", "Theme saved", func(context.Context) error { return nil }, notificationOperation{Key: "theme", Context: "Theme"})
	m.syncNotification()
	if len(notificationLayout(m.dashboardOptions())) != 0 {
		t.Fatal("a fast operation flashed a progress toast")
	}
	m, _ = update(m, resultMsg{id: m.id, success: "Theme saved", hasSnapshot: true, snapshot: m.snapshot})
	if len(notificationLayout(m.dashboardOptions())) != 0 || len(m.notification.items) != 1 || !m.notification.items[0].Silent {
		t.Fatal("routine success covered the page instead of remaining quiet")
	}
	item := m.notification.items[0]
	if item.started.IsZero() {
		t.Fatal("quiet success has no expiry and would accumulate indefinitely")
	}
	m.expireNotification(notificationExpiredMsg{id: item.ID, generation: item.generation})
	if len(m.notification.items) != 0 {
		t.Fatal("quiet success did not expire")
	}
	m.begin("Saving theme", "Theme saved", func(context.Context) error { return nil }, notificationOperation{Key: "theme", Context: "Theme"})
	m.syncNotification()
	m, _ = update(m, resultMsg{id: m.id, err: errors.New("fixture apply failed"), hasSnapshot: true, snapshot: m.snapshot})
	if len(notificationLayout(m.dashboardOptions())) == 0 || m.notification.items[0].Kind != "error" || m.notification.items[0].Silent {
		t.Fatal("failure was hidden by the quiet-success policy")
	}
}

func TestLongOperationsRevealProgressWithoutResettingDelay(t *testing.T) {
	m := noticeModel()
	m.begin("Downloading profile", "Profile saved", func(context.Context) error { return nil }, notificationOperation{Key: "profile.refresh:work", Context: "Work profile"})
	m.syncNotification()
	deadline := m.notification.items[0].showAfter
	o := m.dashboardOptions()
	o.Now = deadline.Add(-time.Nanosecond)
	if len(notificationLayout(o)) != 0 {
		t.Fatal("progress appeared before its delay")
	}
	m.message = "Still downloading profile"
	m.syncNotification()
	if m.notification.items[0].showAfter != deadline {
		t.Fatal("a progress update restarted the toast delay")
	}
	o = m.dashboardOptions()
	o.Now = deadline
	if len(notificationLayout(o)) == 0 {
		t.Fatal("long operation lost its progress and cancellation feedback")
	}
}

func TestQuietInformationDoesNotHideAttentionNotifications(t *testing.T) {
	m := noticeModel()
	failed := publishNotice(&m, "service.start", "error", "Start failed")
	m.prepareNotification("profile.cancel", "Cancel")
	m.failure, m.message, m.messageInformational = "", "Cancelled", true
	m.syncNotification()
	layers := notificationLayout(m.dashboardOptions())
	if len(layers) != 1 || len(layers[0].IDs) != 1 || layers[0].IDs[0] != failed {
		t.Fatal("ordinary information displaced the actionable error or added overflow")
	}
	m.prepareNotification("attention", "Action required")
	m.notification.critical = true
	m.message = "Manual follow-up required"
	m.syncNotification()
	if m.notification.items[len(m.notification.items)-1].Silent {
		t.Fatal("explicitly important information was suppressed")
	}
}

func TestNotificationSuccessDeliveryFollowsOperationAndVisibleResult(t *testing.T) {
	for _, tc := range []struct {
		key, origin, page string
		popup             bool
	}{
		{"profile.apply:work", "profiles", "profiles", true},
		{"profile.add:work", "profiles", "overview", true},
		{"profile.create:work", "profiles", "profiles", true},
		{"profile.delete:work", "profiles", "profiles", true},
		{"profile.deactivate:work", "profiles", "profiles", true},
		{"profile.refresh:work", "profiles", "profiles", true},
		{"profile.refresh-all", "profiles", "profiles", true},
		{"service.restart", "overview", "overview", true},
		{"terminal-proxy", "overview", "overview", true},
		{"service.start", "overview", "overview", false},
		{"service.stop", "overview", "settings", true},
		{"tun", "overview", "overview", false},
		{"tun", "overview", "settings", true},
		{"install", "overview", "settings", true},
		{"node.select:group", "proxies", "proxies", false},
		{"mode.direct", "overview", "overview", false},
		{"connections.close-all", "connections", "connections", false},
		{"check-update", "overview", "settings", false},
	} {
		t.Run(tc.key+"/"+tc.page, func(t *testing.T) {
			m := noticeModel()
			m.page = tc.origin
			m.snapshot.Installed = true
			m.wizard.inline = false
			m.begin("Working", "Finished", func(context.Context) error { return nil }, notificationOperation{Key: tc.key})
			m.syncNotification()
			if len(m.notification.items) != 1 {
				t.Fatalf("expected one in-flight operation, got %+v", m.notification.items)
			}
			progress := m.notification.items[0]
			m.page = tc.page
			m, _ = update(m, resultMsg{id: m.id, success: "Finished", snapshot: m.snapshot, hasSnapshot: true})
			if len(m.notification.items) != 1 {
				t.Fatalf("expected one result for %s, got %+v", tc.key, m.notification.items)
			}
			item := m.notification.items[0]
			if item.ID != progress.ID || item.Kind != "done" || item.Silent == tc.popup || item.remaining != 3*time.Second {
				t.Fatalf("unexpected result for %s on %s: %+v", tc.key, tc.page, item)
			}
		})
	}
}

func TestControlNotificationReportsUnconfirmedModeAndShellActivation(t *testing.T) {
	m := noticeModel()
	m.begin("Changing mode", "Mode saved", func(context.Context) error { return nil }, notificationOperation{Key: "mode.direct"})
	snapshot := m.snapshot
	snapshot.Service.Active = true
	snapshot.Mode.Desired, snapshot.Mode.Actual = "direct", "rule"
	m, _ = update(m, resultMsg{id: m.id, success: "Mode saved", snapshot: snapshot, actionSucceeded: true, hasSnapshot: true})
	item := m.notification.items[0]
	if item.Kind != "warning" || item.Silent || item.Message != m.tr("notification.modeUnconfirmed") {
		t.Fatalf("unconfirmed mode: %+v", item)
	}
	m.begin("Updating shell", "Saved", func(context.Context) error { return nil }, notificationOperation{Key: "terminal-proxy"})
	snapshot.TerminalProxy.State = "pending"
	snapshot.TerminalProxy.Pending = true
	snapshot.TerminalProxy.ActivationCommand = "source private-path"
	m, _ = update(m, resultMsg{id: m.id, success: "Saved", snapshot: snapshot, actionSucceeded: true, hasSnapshot: true})
	item = m.notification.items[len(m.notification.items)-1]
	if item.Kind != "warning" || item.Silent || item.Message != m.tr("terminal.savedActivation") || !item.started.IsZero() {
		t.Fatalf("pending shell activation: %+v", item)
	}
}
