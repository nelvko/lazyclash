package tui

import (
	"context"
	"errors"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diagnostic"
)

type resultMsg struct {
	id          uint64
	snapshot    app.Snapshot
	hasSnapshot bool
	snapshotErr error
	// actionSucceeded tracks the mutation separately from the following read.
	// A refresh failure must not leave a committed creation ready to submit again.
	actionSucceeded   bool
	savedProfile      *app.ProfileSaveResult
	completedImport   *app.ProfileSaveResult
	keepAliveReview   *keepAliveReview
	previousProfile   string
	err               error
	success           string
	transient         bool
	standaloneFailure bool // The summary identifies the failure without an operation label.
}

func (m *Model) snapshotCmd(id uint64, ctx context.Context, initial bool) tea.Cmd {
	backend := m.backend
	var preferencesErr error
	if initial {
		preferencesErr = m.initialPreferencesErr
	}
	return func() tea.Msg {
		s, err := backend.Snapshot(ctx)
		return resultMsg{id: id, snapshot: s, hasSnapshot: err == nil, snapshotErr: err, err: errors.Join(preferencesErr, err), success: "State refreshed", transient: true}
	}
}

func (m *Model) newJob(kind string, operations ...notificationOperation) context.Context {
	if kind == "install" || kind == "ports-apply" || len(operations) > 0 &&
		(strings.HasPrefix(operations[0].Key, "service.") || strings.HasPrefix(operations[0].Key, "mode.")) {
		m.proxies.StopTests()
	}
	m.rules.Stop()
	m.providers.Stop()
	m.stopCoreStatus()
	if m.cancel != nil {
		m.cancel()
	}
	m.id++
	m.opCtx, m.cancel = context.WithCancel(m.ctx)
	m.busy = true
	m.job = kind
	op := notificationOperation{Key: kind}
	if len(operations) > 0 {
		op = operations[0]
	}
	// An automatic wizard phase gets its own cancellable request but keeps
	// the foreground notification of the user action that started the chain.
	if op.ID == 0 || op.ID != m.notification.operation.ID {
		animation := spinner.Dot
		if op.profileImport {
			animation = spinner.MiniDot
		}
		m.spinner = spinner.New(spinner.WithSpinner(animation))
		m.startNotification(op)
	}
	m.failure = ""
	m.messageTransient = false
	m.messageInformational = false
	return m.opCtx
}

func (m *Model) abortLookup() {
	for _, item := range m.notification.items {
		if item.Operation == m.notification.operation.ID && item.Kind == "working" {
			m.dismissNotificationID(item.ID)
			break
		}
	}
	m.message, m.failure = "", ""
	if m.cancel != nil {
		m.cancel()
	}
	m.id++
	m.busy = false
	m.job = ""
	m.wizard.installRequested = false
}

func (m *Model) refresh() tea.Cmd {
	ctx := m.newJob("refresh")
	m.message = m.tr("model.refreshing")
	return tea.Batch(m.snapshotCmd(m.id, ctx, false), m.spinner.Tick)
}

func (m *Model) begin(label, success string, work func(context.Context) error, operations ...notificationOperation) tea.Cmd {
	return m.beginResult(label, func(ctx context.Context) (string, error) {
		if err := work(ctx); err != nil {
			return "", err
		}
		return success, nil
	}, operations...)
}

// work may return both a user-facing summary and an error for partial commits.
func (m *Model) beginResult(label string, work func(context.Context) (string, error), operations ...notificationOperation) tea.Cmd {
	return m.beginAction(label, func(ctx context.Context) resultMsg {
		summary, err := work(ctx)
		return resultMsg{success: summary, err: err}
	}, operations...)
}

func (m *Model) beginAction(label string, work func(context.Context) resultMsg, operations ...notificationOperation) tea.Cmd {
	if len(operations) == 0 {
		operations = []notificationOperation{{Key: "action", Context: label}}
	}
	ctx := m.newJob("action", operations...)
	id := m.id
	backend := m.backend
	previousProfile := m.snapshot.Applied
	m.message = label
	return tea.Batch(func() tea.Msg {
		result := work(ctx)
		result.id, result.previousProfile = id, previousProfile
		result.actionSucceeded = result.err == nil
		if result.savedProfile != nil {
			// The receipt contains the committed card. Publish it before activation
			// or a full state refresh can hold up the import feedback.
			return result
		}
		refreshCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
		defer cancel()
		result.snapshot, result.snapshotErr = backend.Snapshot(refreshCtx)
		result.hasSnapshot = result.snapshotErr == nil
		if result.snapshotErr != nil {
			result.err = errors.Join(result.err, diagnostic.New("diagnostic.refresh_state", "refresh current state: %w", result.snapshotErr))
		}
		return result
	}, m.spinner.Tick)
}

func (m *Model) cancelTask(quit bool) {
	if m.wizard.readingInstallStatus() && m.job == "install" {
		m.quitting = m.quitting || quit
		return
	}
	m.providers.Stop()
	m.rules.Stop()
	if quit {
		m.proxies.CloseTests()
		m.stopRuntime()
	}
	m.stopCoreStatus()
	if m.cancel != nil {
		m.cancel()
	}
	m.quitting = m.quitting || quit
	m.wizard.installRequested = false
	m.message = m.tr("model.canceling")
	if m.job == "install" {
		m.wizard.cancelling = true
		m.wizard.progress.Detail = "Waiting for safe cleanup before leaving"
	}
	if m.ports.open {
		m.ports.cancelling = true
	}
}

func (m *Model) acceptActionResult(v resultMsg) (tea.Cmd, bool) {
	m.connections.finishCloseRequest(v)
	if v.id != m.id || !m.busy && (v.savedProfile != nil || m.notification.operation.profileImport) {
		return nil, true
	}
	if v.completedImport != nil || strings.HasPrefix(m.notification.operation.Key, "profile.validate:") {
		// Discard a background observation made before the validation
		// result or selection was saved.
		m.stopCoreStatus()
	}
	if v.id == 1 {
		m.logoIntro.loaded = true
		if v.err != nil {
			m.logoIntro.used = true
		}
	}
	startCancelled := m.opCtx != nil && m.opCtx.Err() != nil
	if !m.snapshotReady && v.snapshotErr != nil {
		m.snapshotReadError = v.snapshotErr
	}
	if m.cancel != nil {
		m.cancel()
	}
	m.busy = false
	m.job = ""
	if m.proxies.PendingGroup != "" && !v.hasSnapshot {
		v.success = ""
	}
	if v.actionSucceeded && v.err == nil && v.hasSnapshot {
		v.success, m.notification.warning = m.controlCompletion(v)
	}
	m.proxies.PendingGroup, m.proxies.PendingNode = "", ""
	if v.hasSnapshot {
		m.adoptSnapshot(v.snapshot)
	}
	m.finishProfileInput(v)
	m.messageInformational = false
	if v.err != nil {
		m.notification.details = m.locale.Error(v.err)
		m.notification.operation.standaloneFailure = v.standaloneFailure
		m.notification.critical = diagnostic.RequiresAttention(v.err)
		if !v.hasSnapshot && m.notification.operation.Key != "refresh" && m.snapshotReady {
			m.markOperationStateUnknown()
		}
		m.failure = m.localizeError(v.err)
		m.message = m.tr("model.failed")
		if v.success != "" && !v.transient {
			// The mutation may have committed even when the subsequent observation failed.
			m.message = v.success
			if v.actionSucceeded {
				combined := v.success + " · " + m.failure
				if ansi.StringWidth(combined) <= 200 {
					m.failure = combined
				} else {
					m.failure = m.tr("feedback.refresh_failed", v.success)
				}
			} else {
				m.failure = v.success
			}
		}
		if diagnostic.CancellationOnly(v.err) {
			m.message = m.tr("model.canceled")
			if !v.transient && v.success != "" {
				m.message += " · " + v.success
			}
			m.messageInformational = true
			m.failure = ""
		}
	} else {
		m.message = v.success
		m.messageTransient = v.transient
		m.failure = ""
	}
	if v.err == nil && v.keepAliveReview != nil {
		m.reviewKeepAliveChange(v.keepAliveReview, startCancelled)
	}
	m.finishProfileSelection(v)
	m.finishImportFailure(v)
	if !m.handleStartPortResult(v, startCancelled) {
		m.finishInstallStart(v)
	}
	if m.quitting && !m.keyHints.pending {
		return tea.Quit, true
	}
	if v.savedProfile != nil {
		return m.finishProfileSave(*v.savedProfile, startCancelled), false
	}
	return nil, false
}

func (m *Model) finishJob(id uint64) bool {
	if id != m.id {
		return false
	}
	if m.cancel != nil {
		m.cancel()
	}
	m.busy, m.job = false, ""
	return true
}
