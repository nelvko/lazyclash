package tui

import (
	"context"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func (m *Model) openNetwork() {
	w := &m.wizard
	if w.networkOpen || m.quitting {
		return
	}
	w.resumeVersionCheck = false
	if m.busy {
		switch m.job {
		case "check-update":
			w.resumeVersionCheck = (w.open || w.inline) && w.err == "" && (w.step == stepVersion || w.step == stepCore)
		case "resolve", "prepare":
		default:
			return
		}
		m.abortLookup()
	}
	if m.inlineVersionCtx != nil {
		m.stopInlineVersionCheck()
		w.resumeVersionCheck = true
	}
	w.installRequested = false
	w.networkOpen = true
	w.returnFocus, w.returnErr, w.returnFailed = w.focus, w.err, w.failedKind
	w.prefix.Placeholder = m.tr("wizard.network.prefix_placeholder")
	if !(w.inline && w.step == stepVersion && m.page == "overview") {
		w.resetDownloadDraft()
	}
	w.focus, w.scroll, w.reveal = "method-"+w.draft.Method, 0, true
	w.previewURL, w.failedKind = false, ""
	m.draftChanged()
}

func (w *wizardState) resetDownloadDraft() {
	w.draft = w.cfg.Normalized()
	w.prefix.SetValue(w.draft.Prefix)
	w.proxy.SetValue(w.draft.ProxyURL)
}

func (w *wizardState) downloadField(id string) *textinput.Model {
	switch {
	case id == "prefix" && w.draft.Method == download.MethodAccelerated:
		return &w.prefix
	case id == "proxy-url" && w.draft.Method == download.MethodProxy:
		return &w.proxy
	}
	return nil
}

func (m *Model) inlineDownloadRoute() download.Config {
	w := &m.wizard
	if w.draft.Method == "" {
		return w.cfg.Normalized()
	}
	return w.cfg.WithRoute(w.draft)
}

func (m *Model) inlineRouteChanged() bool {
	return m.inlineDownloadRoute() != m.wizard.cfg.Normalized()
}

func (m *Model) focusInlineAddress(id string) tea.Cmd {
	m.wizard.focus, m.focus = id, "setup."+id
	m.revealContentFocus()
	return m.wizard.downloadField(id).Focus()
}

func (m *Model) saveInlineRoute() tea.Cmd {
	cmd := m.saveNetwork()
	if m.wizard.err != "" {
		m.wizard.failedKind = "save-network"
		if field := m.wizard.downloadField(m.wizard.focus); field != nil {
			m.focus = "setup." + m.wizard.focus
			m.revealContentFocus()
		}
	}
	return cmd
}

func (m *Model) downloadMethods() []string {
	methods := []string{download.MethodDirect, download.MethodAccelerated, download.MethodProxy}
	status, err := download.EnvironmentStatus()
	if status != "missing" || err != nil || m.wizard.cfg.Method == download.MethodEnvironment || m.wizard.draft.Method == download.MethodEnvironment {
		methods = append(methods, download.MethodEnvironment)
	}
	return methods
}

func (m *Model) selectDownloadMethod(method string) {
	w := &m.wizard
	w.focus = "method-" + method
	if method != w.draft.Method {
		w.draft = w.draft.WithMethod(method)
		if method == download.MethodAccelerated {
			w.prefix.SetValue(w.draft.Prefix)
		}
		w.previewURL = false
		m.draftChanged()
	}
	w.reveal = true
}

func (m *Model) navigateDownloadTabs(key string) bool {
	methods := m.downloadMethods()
	index := slices.Index(methods, m.wizard.draft.Method)
	switch key {
	case "left":
		index = (index - 1 + len(methods)) % len(methods)
	case "right":
		index = (index + 1) % len(methods)
	case "home":
		index = 0
	case "end":
		index = len(methods) - 1
	default:
		return false
	}
	m.selectDownloadMethod(methods[index])
	return true
}

func (m *Model) activateDownloadControl(id string) tea.Cmd {
	w := &m.wizard
	if method, ok := strings.CutPrefix(id, "method-"); ok {
		if slices.Contains(m.downloadMethods(), method) {
			m.selectDownloadMethod(method)
		}
		return nil
	}
	switch id {
	case "url-preview":
		if err := w.draft.Validate(); err != nil {
			m.downloadFieldError(err)
		} else {
			w.previewURL = !w.previewURL
			w.reveal = true
		}
	case "test-details":
		w.testDetails = !w.testDetails
	case "test":
		if m.job == "network" {
			m.draftChanged()
			return nil
		}
		return m.testNetwork()
	case "save-network":
		return m.saveNetwork()
	case "back":
		return m.closeNetwork()
	case "prefix", "proxy-url":
		if input := m.wizardInput(); input != nil {
			return input.Focus()
		}
	}
	return nil
}

func (m *Model) draftChanged() {
	// The automatic version check uses the saved route. A result from that
	// route must not replace feedback or focus while editing its replacement.
	if m.inlineVersionCtx != nil && m.inlineRouteChanged() {
		m.stopInlineVersionCheck()
	}
	if m.job == "network" {
		m.abortLookup()
	}
	w := &m.wizard
	w.versionTest = checkState{Status: checkNotTested}
	w.fileTest = checkState{Status: checkNotTested}
	w.testDetails, w.testPending = false, 0
	w.err, w.prefix.Err, w.proxy.Err = "", nil, nil
}

func (m *Model) downloadFieldError(err error) {
	w := &m.wizard
	w.err = m.localizeError(err)
	switch w.draft.Method {
	case download.MethodAccelerated:
		w.focus = "prefix"
	case download.MethodProxy:
		w.focus = "proxy-url"
	}
	if input := m.wizardInput(); input != nil {
		input.Err = err
		input.Focus()
	}
	w.reveal = true
}

func (m *Model) saveNetwork() tea.Cmd {
	w := &m.wizard
	cfg := w.cfg.WithRoute(w.draft)
	if err := cfg.ValidateForSave(); err != nil {
		m.downloadFieldError(err)
		return nil
	}
	if m.job == "network" {
		m.draftChanged()
	}
	w.err = ""
	ctx := m.newJob("save-network")
	id, backend := m.id, m.backend
	return tea.Batch(func() tea.Msg {
		err := backend.SaveNetworkPreferences(ctx, cfg)
		return wizardMsg{id: id, kind: "save-network", err: err}
	}, m.spinner.Tick)
}

func (m *Model) closeNetwork() tea.Cmd {
	w := &m.wizard
	if m.job == "network" {
		m.abortLookup()
	}
	w.networkOpen = false
	w.resetDownloadDraft()
	w.err, w.failedKind = w.returnErr, w.returnFailed
	// Closing the editor restores the saved route. Drop any validation error
	// that belonged to the discarded inline address.
	if w.inline && w.failedKind == "save-network" {
		w.err, w.failedKind = "", ""
	}
	w.focus, w.scroll, w.reveal = w.returnFocus, 0, true
	if m.page == "settings" && m.focus == "network" {
		m.revealContentFocus()
	}
	// Recheck the version if the dialog interrupted its query or a new route
	// was saved after a lookup failure. Installation still needs its own action.
	if w.resumeVersionCheck && !m.quitting {
		w.resumeVersionCheck = false
		if w.step == stepCore {
			return m.checkCoreUpdate()
		}
		return m.checkInstallVersion()
	}
	return nil
}

func (m *Model) testNetwork() tea.Cmd {
	w := &m.wizard
	cfg := w.cfg.WithRoute(w.draft)
	if err := cfg.Validate(); err != nil {
		m.downloadFieldError(err)
		return nil
	}
	m.draftChanged()
	ctx := m.newJob("network")
	id := m.id
	backend := m.backend
	selection := m.selection()
	r := w.release
	if r.Asset == "" && w.cachedSelection == selection {
		r = w.cachedRelease
	}
	w.versionTest = checkState{Status: checkTesting}
	w.fileTest = checkState{Status: checkNotApplicable, Detail: m.tr("wizard.network.resolve_file")}
	w.testPending = 1
	w.testRelease = r
	cmds := []tea.Cmd{func() tea.Msg {
		if selection == "latest" {
			check, err := backend.CheckUpdate(ctx, mihomo.ChannelStable, cfg)
			if err != nil {
				return networkMsg{id: id, kind: "version", err: err}
			}
			if check.LatestVersion == "" {
				return networkMsg{id: id, kind: "version", err: diagnostic.New("diagnostic.release.versionChoice", "choose latest or a stable Mihomo version such as v1.19.33")}
			}
			selection = check.LatestVersion
		}
		release, err := backend.ResolveRelease(ctx, selection, cfg)
		return networkMsg{id: id, kind: "version", release: release, err: err}
	}, m.spinner.Tick}
	if r.Asset != "" {
		w.fileTest = checkState{Status: checkTesting}
		w.testPending++
		cmds = append(cmds, m.fileTestCmd(ctx, id, r, cfg))
	}
	return tea.Batch(cmds...)
}
func (m *Model) fileTestCmd(ctx context.Context, id uint64, r release.Info, cfg download.Config) tea.Cmd {
	backend := m.backend
	return func() tea.Msg {
		err := backend.TestReleaseFile(ctx, r, cfg)
		return networkMsg{id: id, kind: "file", release: r, err: err}
	}
}
func (m *Model) handleNetworkResult(v networkMsg) tea.Cmd {
	w := &m.wizard
	w.testPending--
	status := checkState{Status: checkPassed}
	if v.err != nil {
		status = checkState{Status: checkFailed, Detail: layout.Clean(m.localizeError(v.err))}
	}
	var cmd tea.Cmd
	if v.kind == "version" {
		w.versionTest = status
		if v.err == nil {
			w.versionTest.Detail = m.tr("wizard.network.resolved", v.release.Version)
			different := w.testRelease != v.release
			w.testRelease = v.release
			if different || w.fileTest.Status == checkNotApplicable {
				w.fileTest = checkState{Status: checkTesting, Detail: v.release.Asset}
				w.testPending++
				cmd = m.fileTestCmd(m.opCtx, m.id, v.release, w.cfg.WithRoute(w.draft))
			}
		}
	} else if v.release == w.testRelease {
		if v.err == nil {
			status.Detail = v.release.Asset
		} else {
			status.Detail = m.tr("wizard.network.asset", v.release.Asset, status.Detail)
		}
		w.fileTest = status
	}
	if w.testPending <= 0 {
		m.busy = false
		m.job = ""
		if m.cancel != nil {
			m.cancel()
		}
		w.testDetails = w.versionTest.Status == checkFailed || w.fileTest.Status == checkFailed
		m.message = m.tr("wizard.network.completed")
	}
	return cmd
}

type networkMsg struct {
	id      uint64
	kind    string
	release release.Info
	err     error
}
