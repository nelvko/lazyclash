package tui

import (
	"cmp"
	"crypto/sha256"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

const notificationSuccessDuration = 3 * time.Second

type notificationExpiredMsg struct{ id, generation uint64 }

// Keys identify an operation and resource, never its result text. Hash resources
// so credential-bearing subscription addresses cannot leak into UI identifiers.
func notificationKey(operation, resource string) string {
	return fmt.Sprintf("%s:%x", operation, sha256.Sum256([]byte(resource)))
}

type notificationOperation struct {
	ID                 uint64
	Key, Page, Context string
	Dialog             bool
	Inline             bool
	profileImport      bool // Progress belongs to the import button and saved card.
	standaloneFailure  bool
}

// Notification is one entry; notificationState owns the queue and surfaces.
type Notification struct {
	ID, Operation                        uint64
	Key, Page, Context, Message, Details string
	Kind                                 string
	workspacePage                        string // Scoped to the live subscription increment preview.
	Critical                             bool
	Silent                               bool
	standaloneFailure                    bool
	groupTestIssues                      bool
	showAfter                            time.Time
	generation                           uint64
	remaining                            time.Duration
	started                              time.Time
}

type notificationSource struct {
	id, event        uint64
	message, failure string
	busy             bool
	transient        bool
	informational    bool
	inlineVisible    bool
}

type notificationState struct {
	source                    notificationSource
	operation                 notificationOperation
	items                     []Notification
	nextID, nextOperation     uint64
	dismissedOperation        uint64
	generation                uint64
	details                   string
	critical                  bool
	warning                   bool
	retainDialog              bool
	overlays                  []notificationOverlay
	panel                     notificationPanel
	pointerID                 uint64
	layoutWidth, layoutHeight int
	layoutPage                string
	restoreFocus              string
}

func (m *Model) notificationSource() notificationSource {
	return notificationSource{m.id, m.notification.operation.ID, m.message, m.failure, m.busy, m.messageTransient, m.messageInformational, m.page == "overview" && m.inlineInstallVisible()}
}

func (m *Model) feedbackDialogOpen() bool {
	return m.ports.open || m.wizard.open || m.wizard.networkOpen || m.form != ""
}

func (m *Model) prepareNotification(key, context string) {
	m.startNotification(notificationOperation{Key: key, Context: context})
}

func (m *Model) startNotification(op notificationOperation) {
	n := &m.notification
	n.nextOperation++
	op.ID, op.Page, op.Dialog = n.nextOperation, m.page, m.feedbackDialogOpen()
	n.operation = op
	key := op.Key
	if m.wizard.inline && (key == "check-update" || key == "resolve" || key == "prepare" || key == "install") {
		n.operation.Inline = true
	}
	n.details, n.critical, n.warning = "", false, false
	n.retainDialog = false
	for _, item := range n.items {
		if item.Key == key && item.Critical {
			n.retainDialog = true
			break
		}
	}
}

// Existing notifications survive page changes, later operations and dialogs;
// dialog-owned results are never replayed as global feedback.
func (m *Model) syncNotification() {
	m.discardLeftWorkspaceNotices()
	n := &m.notification
	source := m.notificationSource()
	if source == n.source {
		return
	}
	n.source = source
	op := n.operation
	index := n.itemIndex(op.ID, op.Key)
	if op.profileImport {
		// The button and card own progress. Only publish the final result,
		// including when another dialog is covering the subscriptions page.
		if source.busy || op.ID == n.dismissedOperation || index >= 0 && n.items[index].Operation == op.ID {
			return
		}
	}
	// An already published operation must reach its result even after its owner
	// moves back into view. New ordinary feedback belongs to that owner.
	if op.Inline && source.inlineVisible && !n.critical && index < 0 {
		return
	}
	retain := op.profileImport || n.retainDialog || (n.critical && source.failure != "")
	if ((m.feedbackDialogOpen() || n.operation.Dialog) && !retain) || (source.failure == "" && (source.message == "" || (source.transient && index < 0))) || (source.busy && m.job == "refresh" && index < 0) {
		return
	}
	kind, message := "done", source.message
	if source.busy && m.wizard.readingInstallStatus() {
		kind = "info"
	} else if source.busy {
		kind = "working"
	} else if source.failure != "" {
		kind, message = "error", source.failure
	} else if n.warning {
		kind = "warning"
	} else if source.informational {
		kind = "info"
	}
	if source.busy && op.ID == n.dismissedOperation && op.ID != 0 {
		return
	}
	if op.Page == "" {
		op.Page = m.page
	}
	item := Notification{Operation: op.ID, Key: op.Key, Page: op.Page, Context: op.Context, Message: message, Kind: kind, Critical: n.critical}
	if source.busy && n.retainDialog {
		item.Critical = true
	}
	item.Silent = !item.Critical && !op.profileImport && (kind == "info" && op.Key != settingspage.GeoID || kind == "done" && !op.announcesSuccess(m.page))
	if kind == "working" && !item.Critical {
		item.showAfter = time.Now().Add(500 * time.Millisecond)
		if index >= 0 && n.items[index].Kind == "working" {
			item.showAfter = n.items[index].showAfter
		}
	}
	if kind == "error" {
		item.standaloneFailure = op.standaloneFailure
		item.Details = n.details
	}
	switch kind {
	case "done":
		item.remaining = notificationSuccessDuration
	case "info":
		item.remaining = 4 * time.Second
	}
	n.publish(item, index)
}

// Pointer input must reconcile an open panel, toast visibility and notification timers.
func (n *notificationState) needsMouseUpdate() bool {
	return n.panel.open || slices.ContainsFunc(n.items, func(item Notification) bool {
		return !item.Silent || item.remaining > 0
	})
}

func (n *notificationState) itemIndex(operation uint64, key string) int {
	for i, item := range n.items {
		if operation != 0 && item.Operation == operation {
			return i
		}
		if key != "" && item.Key == key && (item.Kind == "error" || item.Kind == "warning") {
			return i
		}
	}
	return -1
}

// Foreground tasks and independent preference saves share identities, retry
// replacement and expiry. Publishing a background warning never changes the job.
func (n *notificationState) publish(item Notification, index int) {
	n.generation++
	item.generation = n.generation
	if index < 0 {
		n.nextID++
		item.ID = n.nextID
		n.items = append(n.items, item)
	} else {
		item.ID = n.items[index].ID
		// A new operation brings the replacement to the latest position.
		if n.items[index].Operation != item.Operation || item.Kind == "error" && n.items[index].Kind != "error" {
			n.items = append(append(n.items[:index:index], n.items[index+1:]...), item)
		} else {
			n.items[index] = item
		}
	}
}

// Visible cards and quiet records consume their display time. Overflow and
// modal views pause the timer and retain the remaining display time.
func (m *Model) syncNotificationTimers(now time.Time) tea.Cmd {
	n := &m.notification
	if len(n.items) == 0 {
		return nil
	}
	visible := map[uint64]bool{}
	for _, overlay := range n.overlays {
		for _, id := range overlay.IDs {
			visible[id] = true
		}
	}
	if held := m.heldNotification(); held != nil {
		delete(visible, held.itemID)
	}
	obscured := m.notificationsObscured()
	var commands []tea.Cmd
	for i := range n.items {
		item := &n.items[i]
		if item.remaining <= 0 {
			continue
		}
		running := visible[item.ID] || item.Silent && !obscured
		if !running && !item.started.IsZero() {
			item.remaining = max(time.Nanosecond, item.remaining-now.Sub(item.started))
			item.started = time.Time{}
			n.generation++
			item.generation = n.generation
		}
		if running && item.started.IsZero() {
			item.started = now
			n.generation++
			item.generation = n.generation
			id, generation := item.ID, item.generation
			commands = append(commands, tea.Tick(item.remaining, func(time.Time) tea.Msg {
				return notificationExpiredMsg{id: id, generation: generation}
			}))
		}
	}
	return tea.Batch(commands...)
}

func (m *Model) expireNotification(msg notificationExpiredMsg) {
	for _, item := range m.notification.items {
		if item.ID == msg.id && item.generation == msg.generation && !item.started.IsZero() {
			m.dismissNotificationID(item.ID)
			return
		}
	}
}

// A locally visible success still resolves the earlier warning or error.
func (m *Model) resolveNotificationIssue(key string) {
	n := &m.notification
	if index := n.itemIndex(0, key); index >= 0 {
		m.dismissNotificationID(n.items[index].ID)
	}
}

func (m *Model) dismissNotificationID(id uint64) {
	n := &m.notification
	for i, item := range n.items {
		if item.ID != id {
			continue
		}
		n.items = append(n.items[:i:i], n.items[i+1:]...)
		if n.panel.open {
			switch {
			case len(n.items) == 0:
				m.notificationAction("notification.panel.close")
			case n.panel.detailID == id:
				m.notificationAction("notification.panel.close")
			}
		}
		if item.workspacePage != "" {
			c := &m.profileDialogs.customization
			if c.saveNoticeID == id {
				c.saveNoticeID = 0
				if c.page.focus == workspaceSaveCloseID(id) {
					c.page.focus = customIncrementalEdit
				}
			}
		} else if item.Operation == n.operation.ID {
			n.dismissedOperation = item.Operation
			if !m.busy {
				m.message, m.failure = "", ""
				m.messageTransient, m.messageInformational = false, false
			}
			n.source = m.notificationSource()
		}
		break
	}
	n.generation++
	if strings.HasPrefix(m.focus, "notification.") && strings.HasSuffix(m.focus, "."+strconv.FormatUint(id, 10)) {
		m.restoreNotificationFocus()
	}
}

func (m *Model) hasNotificationControl(action string) bool {
	return slices.ContainsFunc(m.targets, func(hit layout.Region) bool { return hit.ID == action })
}

func (m *Model) dismissFocusedNotification() {
	if m.hasNotificationControl(m.focus) {
		switch control, rawID, _ := strings.Cut(strings.TrimPrefix(m.focus, "notification."), "."); control {
		case "close", "details", "cancel":
			if id, err := strconv.ParseUint(rawID, 10, 64); err == nil {
				m.dismissNotificationID(id)
				return
			}
		}
	}
	m.restoreNotificationFocus()
}

func (m *Model) restoreNotificationFocus() {
	m.focus = m.notification.restoreFocus
	if m.focus == "" || strings.HasPrefix(m.focus, "notification.") {
		m.focus = "nav." + m.page
	}
	if !m.sidebarOpen && !sidebarVisible(m.width, m.height) && strings.HasPrefix(m.focus, "nav.") {
		m.focus = "menu"
	}
}

func (m *Model) openNotifications(id uint64) {
	n := &m.notification
	for _, item := range n.items {
		if item.ID == id {
			if !n.panel.open && !strings.HasPrefix(m.focus, "notification.") {
				n.restoreFocus = m.focus
			}
			n.panel.show(id)
			m.focus, m.hover = "notification.panel", ""
			return
		}
	}
}

func (m *Model) notificationAction(action string) bool {
	if !strings.HasPrefix(action, "notification.") {
		return false
	}
	n := &m.notification
	if strings.HasPrefix(action, "notification.cancel.") {
		id, err := strconv.ParseUint(strings.TrimPrefix(action, "notification.cancel."), 10, 64)
		if err == nil && m.busy {
			for _, item := range n.items {
				if item.ID == id && item.Operation == n.operation.ID && item.Kind == "working" {
					m.cancelTask(false)
					break
				}
			}
		}
		return true
	}
	switch action {
	case "notification.panel.close":
		n.panel.dismiss()
		m.restoreNotificationFocus()
	default:
		for _, prefix := range []string{"notification.close.", "notification.details.", "notification.panel.dismiss."} {
			if !strings.HasPrefix(action, prefix) {
				continue
			}
			id, err := strconv.ParseUint(strings.TrimPrefix(action, prefix), 10, 64)
			if err != nil {
				return true
			}
			if prefix == "notification.close." || prefix == "notification.panel.dismiss." {
				m.dismissNotificationID(id)
			} else if m.hasNotificationControl(action) {
				m.openNotifications(id)
			}
			return true
		}
	}
	return true
}

func (m *Model) notificationsObscured() bool {
	return m.notification.panel.open || m.dashboardDimmed() || m.sidebarOpen || m.menu.IsOpen() || (m.page == "connections" && m.connections.detail != nil)
}

func (m *Model) monochrome() bool {
	return m.noColor || m.colorProfile == colorprofile.ASCII || m.colorProfile == colorprofile.NoTTY
}

func (m *Model) heldNotification() *notificationOverlay {
	n := &m.notification
	if m.width != n.layoutWidth || m.height != n.layoutHeight || m.page != n.layoutPage {
		return nil
	}
	for i := range n.overlays {
		card := &n.overlays[i]
		if slices.ContainsFunc(card.Targets, func(target layout.Region) bool {
			return target.ID == m.focus || m.ports.open && target.ID == m.ports.focus ||
				m.form == customizationForm && card.itemID == m.profileDialogs.customization.saveNoticeID &&
					target.ID == m.profileDialogs.customization.page.focus
		}) {
			return card
		}
	}
	for i := range n.overlays {
		if n.overlays[i].itemID == n.pointerID {
			return &n.overlays[i]
		}
	}
	return nil
}

func (m *Model) dashboardOptions() dashboardOptions {
	items := m.notification.items
	if m.notificationsObscured() {
		items = nil
	} else if m.page == "overview" && m.inlineInstallVisible() {
		items = nil
		for _, item := range m.notification.items {
			if item.Operation != m.notification.operation.ID || !m.notification.operation.Inline || item.Critical {
				items = append(items, item)
			}
		}
	}
	// Even before the next reconciliation, scoped preview feedback must
	// never be drawn by the underlying dashboard or included in overflow.
	scoped := func(item Notification) bool { return item.workspacePage != "" }
	if slices.ContainsFunc(items, scoped) {
		items = slices.DeleteFunc(slices.Clone(items), scoped)
	}
	o := dashboardOptions{settingsTab: m.settings.Tab, appSettingsTab: m.settings.AppTab, Locale: m.locale, Width: m.width, Height: m.height, Page: m.page, Busy: m.busy, PlainButtons: m.buttonPlain(), Dim: m.dashboardDimmed(), SidebarOpen: m.sidebarOpen, HideKeyHints: m.keyHints.hidden, Notifications: items, Spinner: m.spinner.View(), LogoFrame: m.logoFrame, LogoIntroFrame: m.logoIntro.frame, InlineInstall: m.page == "overview" && m.inlineInstallVisible()}
	o.heldNotice = m.heldNotification()
	o.clientUpdatePending = m.clientUpdate.request != nil
	o.Snapshot = m.snapshot
	if m.page == "profiles" {
		o.StateUnavailable = !m.snapshotReady || m.snapshotStale
	}
	o.KeyHintsPending = m.keyHints.pending
	if m.busy {
		o.PendingOperation = m.notification.operation.Key
	}
	o.Now = time.Now()
	o.geoMaintenanceBusy = o.PendingOperation == settingspage.GeoID
	if m.settings.Number.ID != "" {
		o.coreNumber = &m.settings.Number
	}
	o.SelectedGroup = cmp.Or(m.overview.Group, m.proxies.ActiveGroup)
	o.LanguagePreference = m.savedLanguage
	o.Theme, o.EffectiveTheme = m.theme, m.effectiveTheme()
	o.StartPage = m.startPage
	o.EditorCommand = m.editorPreference
	o.DownloadMethod = m.wizard.cfg.Method
	o.TrafficHistory, o.TrafficNow = m.runtime.history.Points(), o.Now
	o.overview = m.overview
	if m.page == "overview" && m.overview.ProbesPending() {
		o.probeSpinnerFrame = m.probeSpinner.View()
	}
	o.Monochrome = m.monochrome()
	if m.menu.IsOpen() && m.menu.HasSelect() {
		o.OpenSelect = m.menu.Anchor().ID
	}
	if strings.HasPrefix(o.PendingOperation, "service.") {
		o.CoreAction = strings.TrimPrefix(o.PendingOperation, "service.")
	} else if m.job == "install" && m.wizard.inline && (m.wizard.plan.Operation == "install" || !m.snapshot.Installed) {
		o.CoreAction = "install"
		if m.wizard.readingInstallStatus() {
			o.StateUnavailable = true
		} else if m.wizard.transfers.geoStarted || (m.wizard.plan.Local != "" && m.wizard.progress.Stage == "done") {
			o.CoreAction = "finish-install"
		} else if m.wizard.downloadingCore() && !m.wizard.cancelling {
			o.CoreAction = "download-core"
		}
	}
	if m.page == "rules" || m.page == "logs" {
		g := dashboardGeometry(o)
		rows := m.filterToolbarRows(g.width)
		if g.height >= rows+2 {
			o.BodyTopRows = rows
		}
	}
	if m.page == "proxies" {
		frame := m.proxyFrameFor(o)
		o.BodyRange, o.BodyTopRows = frame.ShowRange(), frame.FixedRows()
	}
	if m.page == "connections" {
		g := dashboardGeometry(o)
		rows := m.connectionToolbarRows(g.width)
		if g.height >= rows+2 {
			o.BodyTopRows = rows
		}
	}
	return o
}
