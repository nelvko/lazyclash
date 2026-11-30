package tui

import (
	"context"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/downloadnet"
	"github.com/nelvko/lazyclash/internal/mihomo"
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
			w.resumeVersionCheck = (w.open || w.inline) && w.err == "" && (w.step == stepVersion || w.step == stepUpdate)
		case "resolve", "prepare":
		default:
			return
		}
		m.abortLookup()
	}
	w.installRequested = false
	w.networkOpen = true
	w.returnFocus, w.returnErr, w.returnFailed = w.focus, w.err, w.failedKind
	w.prefix.Placeholder = m.tr("wizard.network.prefix_placeholder")
	w.resetDownloadDraft()
	w.focus, w.scroll, w.reveal = "method-"+w.draft.Method, 0, true
	w.previewURL, w.failedKind = false, ""
	m.draftChanged()
}

func (w *wizardState) resetDownloadDraft() {
	w.draft = w.cfg.Normalized()
	w.prefix.SetValue(w.draft.Prefix)
	w.proxy.SetValue(w.draft.ProxyURL)
	w.maskProxyCredentials()
}

func (w *wizardState) maskProxyCredentials() {
	w.proxy.EchoMode = textinput.EchoNormal
	if strings.Contains(w.draft.ProxyURL, "@") {
		w.proxy.EchoMode = textinput.EchoPassword
	}
}

func (m *Model) downloadMethods() []string {
	methods := []string{downloadnet.MethodDirect, downloadnet.MethodAccelerated, downloadnet.MethodProxy}
	status, err := downloadnet.EnvironmentStatus()
	if status != "missing" || err != nil || m.wizard.cfg.Method == downloadnet.MethodEnvironment || m.wizard.draft.Method == downloadnet.MethodEnvironment {
		methods = append(methods, downloadnet.MethodEnvironment)
	}
	return methods
}

func (m *Model) selectDownloadMethod(method string) {
	w := &m.wizard
	w.focus = "method-" + method
	if method != w.draft.Method {
		w.draft = w.draft.WithMethod(method)
		if method == downloadnet.MethodAccelerated {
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
	case downloadnet.MethodAccelerated:
		w.focus = "prefix"
	case downloadnet.MethodProxy:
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
	w.focus, w.scroll, w.reveal = w.returnFocus, 0, true
	if m.page == "settings" && m.focus == "network" {
		m.revealContentFocus()
	}
	// Recheck the version if the dialog interrupted its query or a new route
	// was saved after a lookup failure. Installation still needs its own action.
	if w.resumeVersionCheck && !m.quitting {
		w.resumeVersionCheck = false
		if w.updateMode {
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
func (m *Model) fileTestCmd(ctx context.Context, id uint64, r mihomo.Release, cfg downloadnet.Config) tea.Cmd {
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
		status = checkState{Status: checkFailed, Detail: clean(m.localizeError(v.err))}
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
