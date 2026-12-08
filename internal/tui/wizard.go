package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type wizardStep string

const (
	stepCore       wizardStep = "Core"
	stepRemoveCore wizardStep = "RemoveCore"
	stepVersion    wizardStep = "Version"
	stepConfirm    wizardStep = "Confirm"
	stepInstalling wizardStep = "Installing"
	stepResult     wizardStep = "Result"
)

// These stable state values are independent of the labels shown to the user.
const (
	checkNotTested     = "Not tested"
	checkTesting       = "Testing"
	checkNotApplicable = "Not applicable"
	checkPassed        = "Passed"
	checkFailed        = "Failed"
)

type checkState struct{ Status, Detail string }
type wizardState struct {
	removalTarget                  coreRemovalTarget
	upgrading, upgradeCancelled    bool
	upgradeCheck                   app.CoreUpdateCheck
	updateCheck                    app.CoreUpdateCheck
	upgradeResult                  app.CoreUpgradeResult
	refreshError                   string
	startRequest                   uint64 // Service operation started from this installation result.
	startError                     string
	open, networkOpen, inline      bool
	replacing                      bool
	step                           wizardStep
	cfg, draft                     download.Config
	focus                          string
	controls                       []string
	scroll                         int
	reveal                         bool
	localMode, specific, reinstall bool
	installRequested               bool
	installCancelled               bool // Show the acknowledged cancellation on the inline setup form.
	version, local, prefix, proxy  textinput.Model
	release                        release.Info
	plan                           app.InstallPlan
	result                         app.InstallResult
	progress                       download.Progress
	transfers                      installTransfers
	logs                           []string
	details, cancelling            bool
	err, failedKind, failedStage   string
	returnErr, returnFailed        string
	returnFocus                    string
	resumeVersionCheck             bool
	previewURL, testDetails        bool
	versionTest, fileTest          checkState
	testRelease                    release.Info
	testPending                    int
	cachedRelease                  release.Info
	cachedSelection                string
}

func newWizard() wizardState {
	input := func(hint string) textinput.Model {
		v := textinput.New()
		v.SetVirtualCursor(false)
		v.CharLimit = 8192
		components.StyleInput(&v, theme.InputBackground, false)
		v.Placeholder = hint
		return v
	}
	return wizardState{
		step: stepCore, focus: "continue",
		cfg:     download.Config{Method: download.MethodDirect},
		version: input("v1.19.34"), local: input("/absolute/path/to/mihomo"),
		prefix: input(""), proxy: input("socks5://127.0.0.1:1080"),
	}
}
func (m *Model) selection() string {
	if m.wizard.specific {
		return strings.TrimSpace(m.wizard.version.Value())
	}
	return "latest"
}
func (m *Model) requestInstall() tea.Cmd {
	m.wizard.installCancelled = false
	m.wizard.installRequested = true
	return m.resolveVersion(notificationOperation{Key: "install", Context: m.tr("notification.install")})
}

// A retry keeps the user's selected release and the plan already reviewed.
// InstallCore revalidates that plan under the instance lock on every attempt.
func (m *Model) retryInlineInstall() tea.Cmd {
	w := &m.wizard
	operation := notificationOperation{Key: "install", Context: m.tr("notification.install")}
	switch w.failedKind {
	case "resolve":
		return m.requestInstall()
	case "prepare":
		w.installRequested = true
		w.step = stepVersion
		if m.focus == "setup.retry" {
			m.focus = "setup.install"
		}
		return m.preparePlan(operation)
	case "install":
		return m.installCore(operation)
	}
	if w.installRequested {
		return m.checkInstallVersion(operation)
	}
	return m.checkInstallVersion()
}

func (m *Model) resolveVersion(operation ...notificationOperation) tea.Cmd {
	if m.wizard.localMode {
		return m.preparePlan(operation...)
	}
	if m.wizard.specific && strings.TrimSpace(m.wizard.version.Value()) == "" {
		m.wizard.err = m.tr("wizard.version.required")
		return nil
	}
	if !m.wizard.specific && m.wizard.updateCheck.LatestVersion == "" {
		return m.checkInstallVersion(operation...)
	}
	cfg, selection := m.wizard.cfg, m.selection()
	if !m.wizard.specific {
		// Pin the shared version check, never look up mutable latest twice.
		selection = m.wizard.updateCheck.LatestVersion
	}
	ctx := m.newJob("resolve", operation...)
	id := m.id
	backend := m.backend
	m.wizard.err = ""
	m.wizard.failedKind = ""
	m.wizard.release = release.Info{}
	m.wizard.plan = app.InstallPlan{}
	m.message = m.tr("wizard.version.querying")
	return tea.Batch(func() tea.Msg {
		r, err := backend.ResolveRelease(ctx, selection, cfg)
		return wizardMsg{id: id, kind: "resolve", release: r, err: err}
	}, m.spinner.Tick)
}
func (m *Model) preparePlan(operation ...notificationOperation) tea.Cmd {
	ctx := m.newJob("prepare", operation...)
	id := m.id
	backend := m.backend
	release := m.wizard.release
	local := ""
	if m.wizard.localMode {
		local = strings.TrimSpace(m.wizard.local.Value())
	}
	reinstall := m.wizard.reinstall
	m.wizard.err = ""
	m.message = m.tr("wizard.preflight.checking")
	return tea.Batch(func() tea.Msg {
		p, err := backend.PrepareInstall(ctx, release, local, reinstall)
		return wizardMsg{id: id, kind: "prepare", plan: p, err: err}
	}, m.spinner.Tick)
}
func (m *Model) installCore(operation ...notificationOperation) tea.Cmd {
	m.wizard.upgrading = false
	return m.runCoreInstall(operation...)
}

func (m *Model) runCoreInstall(operation ...notificationOperation) tea.Cmd {
	if m.busy {
		return nil
	}
	if !m.wizard.upgrading && m.wizard.plan.BlockedReason != "" {
		m.wizard.err = m.locale.Diagnostic(m.wizard.plan.BlockedReason, m.wizard.plan.BlockedDiagnostic)
		return nil
	}
	ctx := m.newJob("install", operation...)
	id := m.id
	backend := m.backend
	plan, cfg := m.wizard.plan, m.wizard.cfg
	upgrading, check := m.wizard.upgrading, m.wizard.upgradeCheck
	m.wizard.refreshError = ""
	m.wizard.upgradeCancelled = false
	m.wizard.step = stepInstalling
	if m.wizard.inline && m.inlineInstallFocused() {
		// Start at the active transfer. Tab reaches Cancel when the user chooses it.
		m.focus, m.scroll = "content", 0
	}
	m.wizard.cancelling = false
	m.wizard.err = ""
	m.wizard.failedStage = ""
	m.wizard.progress = download.Progress{Stage: "deploy", Detail: "Rechecking installation requirements"}
	m.wizard.transfers = m.wizard.transfers.start(plan, time.Now())
	m.wizard.logs = nil
	m.wizard.scroll = 0
	m.wizard.focus = "cancel"
	m.wizard.reveal = true
	updates := make(chan progressMsg, 32)
	var latestMu sync.Mutex
	latest := progressMsg{id: id, progress: m.wizard.progress, transfers: m.wizard.transfers}
	publish := func() {
		select {
		case updates <- latest:
			return
		default:
		}
		// Keep the newest snapshot even when rendering lags behind the GEO
		// downloads. The reader may have freed a slot since the first select.
		select {
		case <-updates:
		default:
		}
		updates <- latest
	}
	report := func(p download.Progress) {
		latestMu.Lock()
		defer latestMu.Unlock()
		latest.progress = p
		latest.transfers = latest.transfers.observe(p, time.Now())
		publish()
	}
	inline := m.wizard.inline
	run := func() tea.Msg {
		defer close(updates)
		var result app.InstallResult
		var upgraded app.CoreUpgradeResult
		var err error
		kind := "install"
		if upgrading {
			kind = "upgrade"
			upgraded, err = backend.UpgradeCore(ctx, check, cfg, report)
		} else {
			result, err = backend.InstallCore(ctx, plan, cfg, report)
		}
		latestMu.Lock()
		latest.transfers.stopped = time.Now()
		latest.transfers.retryable = err != nil && !errors.Is(err, context.Canceled)
		if inline {
			// The readback can take seconds. Publish the stopped clock before it starts.
			publish()
		}
		finalProgress := latest
		latestMu.Unlock()
		installCommitted := !upgrading && err == nil
		refreshCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
		defer cancel()
		s, se := backend.Snapshot(refreshCtx)
		if se != nil && !upgrading {
			err = errors.Join(err, diagnostic.New("diagnostic.wizard_refresh", "refresh dashboard: %w", se))
		}
		return wizardMsg{id: id, kind: kind, result: result, installCommitted: installCommitted, upgradeResult: upgraded, snapshot: s, hasSnapshot: se == nil, refreshError: se, progress: finalProgress.progress, transfers: finalProgress.transfers, err: err}
	}
	return tea.Batch(run, waitProgress(m.ctx, updates), m.spinner.Tick)
}

func (w wizardState) readingInstallStatus() bool {
	return w.step == stepInstalling && !w.transfers.stopped.IsZero()
}
func (m *Model) handleWizardResult(v wizardMsg) tea.Cmd {
	w := &m.wizard
	if v.progress.Stage != "" {
		w.progress = v.progress
		w.transfers = v.transfers
	}
	if v.kind == "upgrade" && v.refreshError != nil {
		w.refreshError = m.tr("core_update.refresh_failed")
	}
	if v.err != nil {
		// A failed startup check was read-only. A check requested by Install
		// can continue that explicit action if the user chooses Retry.
		if !(w.inline && v.kind == "install-check") {
			w.installRequested = false
		}
		w.err = layout.Clean(m.localizeError(v.err))
		if v.kind == "save-network" {
			w.err = m.tr("wizard.preferences_not_saved", w.err)
			if w.inline && !w.networkOpen {
				w.failedKind = v.kind
				return nil
			}
			w.focus, w.reveal = "save-network", true
			return nil
		}
		w.failedKind = v.kind
		if v.kind == "check-update" {
			w.focus = "check-update"
		} else if v.kind == "install-check" || v.kind == "resolve" || v.kind == "prepare" {
			w.focus = "resolve"
			if v.kind == "prepare" {
				w.step, w.plan, w.focus = stepVersion, app.InstallPlan{}, "install"
			}
			if w.localMode {
				w.focus = "local"
			}
			if w.replacing {
				w.focus, w.scroll = "install", 0
			}
		}
		m.message = m.tr("wizard.operation_failed")
		if v.kind == "install" || v.kind == "upgrade" {
			if w.inline && v.kind == "install" {
				var d *diagnostic.Error
				if errors.As(v.err, &d) {
					switch d.Code {
					case "diagnostic.install.preflightChanged", "diagnostic.install.planChanged", "diagnostic.install.localChanged":
						w.failedKind = "prepare"
					}
				}
			}
			w.failedStage = w.progress.Stage
			w.step = stepResult
			w.focus = "retry"
			if v.kind == "upgrade" {
				w.focus, w.cancelling = "check-update", false
				if diagnostic.CancellationOnly(v.err) {
					w.upgradeCancelled = true
					w.err, w.failedKind, w.focus = "", "", "done"
					m.message = m.tr("core_update.cancelled")
				}
			} else if errors.Is(v.err, context.Canceled) {
				w.err = m.tr("wizard.install_cancelled", w.err)
				w.focus = "done"
			}
		}
		w.reveal = true
		return nil
	}
	w.err = ""
	w.failedKind = ""
	switch v.kind {
	case "install-check":
		w.updateCheck = v.updateCheck
		w.focus = "install"
		m.message = m.tr("core_update.checked")
		if w.installRequested {
			return m.resolveVersion(m.notification.operation)
		}
	case "check-update":
		w.upgradeCheck = v.updateCheck
		w.focus = "check-update"
		if m.coreUpgradeAvailable() {
			w.focus = "back"
		}
		m.message = m.tr("core_update.checked")
	case "upgrade":
		w.upgradeResult = v.upgradeResult
		w.step, w.focus, w.cancelling = stepResult, "done", false
		m.message = m.tr("core_update.succeeded")
	case "resolve":
		w.release = v.release
		w.cachedRelease, w.cachedSelection = v.release, m.selection()
		m.message = m.tr("wizard.version_resolved", v.release.Version)
		w.focus = "install"
		if w.installRequested {
			return m.preparePlan(m.notification.operation)
		}
	case "prepare":
		w.plan = v.plan
		w.release = v.plan.Release
		if w.installRequested && !w.replacing && v.plan.BlockedReason == "" && v.plan.ExistingVersion == "" {
			w.installRequested = false
			return m.installCore(m.notification.operation)
		}
		w.installRequested = false
		w.step = stepConfirm
		w.focus = "install"
		if w.replacing || v.plan.BlockedReason != "" || v.plan.ExistingVersion != "" && v.plan.Operation != "use existing" {
			w.focus = "back"
		}
		w.scroll = 0
		m.message = m.tr("wizard.preflight.completed")
	case "install":
		w.result = v.result
		w.step = stepResult
		w.focus = "done"
		w.cancelling = false
		m.message = m.tr("wizard.installed")
		if geo := v.result.GeoData; geo != nil && (geo.Cancelled || len(geo.Failed) > 0 || geo.Warning != "") {
			m.message += " · " + geo.Summary(m.locale)
		}
	case "save-network":
		cfg := w.cfg.WithRoute(w.draft)
		if w.inline && !w.networkOpen {
			w.cfg = cfg
			w.resetDownloadDraft()
			if w.installRequested {
				w.updateCheck = app.CoreUpdateCheck{}
				return m.requestInstall()
			}
			if !w.specific && !w.localMode {
				m.stopInlineVersionCheck()
				return m.checkInstallVersion()
			}
			return nil
		}
		failedLookup := w.returnFailed == "install-check" && w.returnErr != ""
		recheck := failedLookup || w.returnFocus == "method" && w.returnFailed == "" && !w.localMode && !w.specific
		if w.inline && recheck && cfg.Normalized() != w.cfg.Normalized() {
			w.resumeVersionCheck = true
			if failedLookup && m.page == "overview" && m.focus == "setup.method" {
				m.focus = "setup.resolve"
			}
		}
		w.cfg = cfg
		m.message = m.tr("wizard.network.saved")
		return m.closeNetwork()
	}
	w.reveal = true
	return nil
}
func (m *Model) wizardKey(k tea.KeyPressMsg) tea.Cmd {
	key := k.String()
	w := &m.wizard
	if m.job == "save-network" {
		return nil
	}
	if w.replacing && !w.networkOpen && key == "enter" && k.IsRepeat {
		return nil
	}
	if key == "esc" {
		w.installRequested = false
		if m.job == "install" {
			m.cancelTask(false)
			return nil
		}
		return m.wizardActivate("back")
	}
	if key == "tab" || key == "shift+tab" {
		delta := 1
		if key == "shift+tab" {
			delta = -1
		}
		if len(w.controls) > 0 {
			i := slices.Index(w.controls, w.focus)
			if i == -1 && delta < 0 {
				i = 0
			}
			w.focus = w.controls[(i+delta+len(w.controls))%len(w.controls)]
			w.reveal = true
		}
		return textinput.Blink
	}
	if m.wizardInput() != nil {
		if key == "enter" {
			if w.replacing && !w.networkOpen {
				return m.wizardActivate("install")
			}
			return m.wizardActivate(w.focus)
		}
		return m.updateWizardInput(k)
	}

	if w.networkOpen && strings.HasPrefix(w.focus, "method-") && m.navigateDownloadTabs(key) {
		return nil
	}
	if w.focus == replacementSourceID && (key == "up" || key == "down") {
		m.openReplacementSourceMenu()
		return nil
	}
	switch key {
	case "enter", "space", " ":
		return m.wizardActivate(w.focus)
	case "left", "right", "up", "down":
		switch key {
		case "up":
			w.scroll = max(0, w.scroll-1)
		case "down":
			w.scroll++
		}
	case "pgup":
		w.scroll = max(0, w.scroll-max(1, m.height-10))
	case "pgdown":
		w.scroll += max(1, m.height-10)
	case "home":
		w.scroll = 0
	case "end":
		w.scroll = 10000
	}
	return nil
}

// updateWizardInput handles printable keys, bracketed paste and cursor events
// through the same Bubbles v2 model, preserving draft invalidation semantics.
func (m *Model) updateWizardInput(msg tea.Msg) tea.Cmd {
	if m.job == "save-network" || m.job == "install" || m.busy && m.wizard.replacing && !m.wizard.networkOpen {
		return nil
	}
	input := m.wizardInput()
	if input == nil {
		return nil
	}
	previous := input.Value()
	if !input.Focused() {
		input.Focus()
	}
	var cmd tea.Cmd
	*input, cmd = input.Update(msg)
	if previous != input.Value() {
		w := &m.wizard
		if w.networkOpen || w.focus == "prefix" || w.focus == "proxy-url" {
			switch w.focus {
			case "prefix":
				w.draft.Prefix = input.Value()
			case "proxy-url":
				w.draft.ProxyURL = input.Value()
			}
			m.draftChanged()
			if !w.networkOpen && w.failedKind == "save-network" {
				w.failedKind = ""
			}
		} else {
			w.installRequested = false
			if m.busy {
				m.abortLookup()
			}
			w.release = release.Info{}
			w.plan = app.InstallPlan{}
			w.reinstall = false
			w.err, w.failedKind = "", ""
		}
	}
	return cmd
}

func (m *Model) wizardInput() *textinput.Model {
	w := &m.wizard
	if w.networkOpen {
		return w.downloadField(w.focus)
	}
	if w.inline {
		return m.inlineField("setup." + w.focus)
	}
	if w.step != stepVersion {
		return nil
	}
	switch w.focus {
	case "version-input":
		return &w.version
	case "local":
		return &w.local
	}
	return nil
}
func (m *Model) wizardActivate(id string) tea.Cmd {
	if m.wizard.step == stepRemoveCore && !m.wizard.networkOpen {
		return m.coreRemovalAction(id)
	}
	if handled, cmd := m.clearInputField(id); handled {
		return cmd
	}
	if m.wizardControlDisabled(id) {
		return nil
	}
	w := &m.wizard
	if m.job == "install" {
		if id == "cancel" {
			m.cancelTask(false)
		} else if id == "details" {
			w.details = !w.details
		}
		return nil
	}
	if w.networkOpen {
		return m.activateDownloadControl(id)
	}
	switch id {
	case "remove-core":
		if w.open && w.step == stepCore && !m.busy && m.coreRemovalIssue() == "" {
			w.removalTarget = coreRemovalTarget{settings: m.snapshot.RuntimeSettings, serviceName: m.snapshot.ServiceName, scope: m.snapshot.Capabilities.Scope}
			w.step, w.focus, w.scroll, w.reveal = stepRemoveCore, "cancel", 0, true
		}
	case "manual-install":
		if !w.open || w.step != stepCore || m.busy {
			return nil
		}
		return m.beginCoreReplacement(false)
	case replacementSourceID:
		m.openReplacementSourceMenu()
	case "check-update":
		return m.checkCoreUpdate()
	case "upgrade":
		if w.open && w.step == stepCore && !m.busy && m.coreUpgradeAvailable() {
			w.upgrading = true
			return m.runCoreInstall(notificationOperation{Key: "upgrade", Context: m.tr("core_update.title")})
		}
	case "network":
		m.openNetwork()
	case "back", "cancel":
		w.installRequested = false
		focus := "install"
		if m.busy {
			if m.job == "check-update" && w.step == stepCore {
				m.abortLookup()
				w.focus, w.reveal = "check-update", true
				return nil
			}
			m.abortLookup()
		}
		switch {
		case id == "back" && w.step == stepConfirm:
			w.step = stepVersion
			w.reinstall = false
			w.plan = app.InstallPlan{}
		case id == "back" && w.step == stepVersion && m.snapshot.Installed:
			w.step = stepCore
			w.replacing = false
			w.err, w.failedKind = "", ""
			focus = "manual-install"
		case id == "back" && w.step == stepInstalling:
			return nil
		default:
			w.open = false
			m.revealContentFocus()
			return nil
		}
		w.scroll, w.focus, w.reveal = 0, focus, true
	case "local-mode":
		m.stopInlineVersionCheck()
		if m.busy {
			m.abortLookup()
		}
		w.installRequested = false
		w.localMode = !w.localMode
		w.err, w.failedKind = "", ""
		w.release = release.Info{}
		w.plan = app.InstallPlan{}
		if w.localMode {
			w.focus = "local"
			w.local.Focus()
		} else {
			w.focus = "install"
			if !w.specific {
				return m.checkInstallVersion()
			}
		}
		w.reveal = true
	case "version-mode":
		m.stopInlineVersionCheck()
		if m.busy {
			m.abortLookup()
		}
		w.specific = !w.specific
		w.installRequested = false
		w.cachedRelease = release.Info{}
		w.cachedSelection = ""
		w.release = release.Info{}
		w.plan = app.InstallPlan{}
		w.err, w.failedKind = "", ""
		if w.specific {
			w.focus = "version-input"
		} else {
			return m.checkInstallVersion()
		}
		w.reveal = true
	case "version-input", "local":
		return textinput.Blink
	case "resolve", "retry":
		if m.busy {
			return nil
		}
		if w.upgrading {
			return m.checkCoreUpdate()
		}
		if w.inline {
			return m.retryInlineInstall()
		}
		if w.step == stepResult {
			w.step = stepVersion
			w.err = ""
			return m.requestInstall()
		}
		if !w.localMode && !w.specific {
			return m.checkInstallVersion()
		}
		return m.resolveVersion()
	case "reinstall":
		if m.busy || w.step != stepConfirm || w.plan.ExistingVersion == "" || w.plan.ExistingVersion != w.plan.Release.Version {
			return nil
		}
		w.reinstall = !w.reinstall
		w.installRequested = false
		return m.preparePlan()
	case "install":
		if !m.busy {
			if w.step == stepConfirm {
				return m.installCore()
			}
			return m.requestInstall()
		}
	case "details":
		w.details = !w.details
	case "done":
		w.open = false
		if w.upgrading || w.replacing {
			m.revealContentFocus()
		} else {
			m.navigate("overview")
		}

	case "import":
		w.open = false
		m.navigate("profiles")
		return m.openForm()
	}
	return nil
}
func stageLabel(stage string) string {
	switch stage {
	case "query":
		return "Resolving version"
	case "download":
		return "Downloading"
	case "extract":
		return "Extracting and checking archive"
	case "verify":
		return "Checking executable"
	case "deploy":
		return "Deploying"
	case "geodata":
		return "Preparing GeoData"
	case "done":
		return "Completed"
	default:
		return layout.Clean(stage)
	}
}

func (m *Model) openManagementWizard(local bool) tea.Cmd {
	m.wizard.inline = false
	m.wizard.open = true
	m.wizard.networkOpen = false
	m.wizard.replacing = false
	m.wizard.step = stepCore
	m.wizard.err = ""
	m.wizard.failedKind = ""
	m.wizard.failedStage = ""
	m.wizard.localMode = local
	m.wizard.specific = false
	m.wizard.reinstall = false
	m.wizard.installRequested = false
	m.wizard.release = release.Info{}
	m.wizard.plan = app.InstallPlan{}
	m.wizard.upgrading, m.wizard.upgradeCancelled = false, false
	m.wizard.upgradeCheck = app.CoreUpdateCheck{}
	m.wizard.updateCheck = app.CoreUpdateCheck{}
	m.wizard.refreshError = ""
	m.wizard.cancelling = false
	m.wizard.scroll = 0
	m.wizard.focus = "check-update"
	if !m.snapshot.Installed || local {
		m.wizard.step = stepVersion
		m.wizard.focus = "install"
	}
	if local {
		m.wizard.focus = "local"
		m.wizard.local.Focus()
	}
	m.failure = ""
	m.wizard.reveal = true
	if local {
		if m.snapshot.Installed {
			return m.beginCoreReplacement(true)
		}
		return textinput.Blink
	}
	if !m.snapshot.Installed {
		return m.checkInstallVersion()
	}
	return nil
}
