package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type portsState struct {
	open, cancelling, applied       bool
	kind                            string
	startConflict                   *app.StartPortConflict
	saveWarnings                    []string
	keepAlive                       *keepAliveReview
	access                          accessDraft
	tunOriginal, tunEnabled         bool
	step, focus, returnFocus        string
	controls                        []string
	mixed                           textinput.Model
	current                         app.RuntimeSettings
	plan                            app.RuntimeSettingsPlan
	result                          app.RuntimeSettingsResult
	defaultOriginal, defaultEnabled bool
	bypassOriginal                  string
	copyParent                      *portsState
	copyTarget                      *terminalCopyTarget
	copyAction                      string
	err, refreshError               string
	viewport                        viewport.Model
	bodyBounds                      layout.Region
	reveal                          bool
}

type portsMsg struct {
	id                 uint64
	kind               string
	settings           app.RuntimeSettings
	addresses          []app.BindAddressOption
	auth               app.ProxyAuthSettings
	passwords          map[string]string
	secret, generation string
	plan               app.RuntimeSettingsPlan
	result             app.RuntimeSettingsResult
	snapshot           app.Snapshot
	hasSnapshot        bool
	err                error
	refreshError       error
}

func (p *portsState) reviewExit() string {
	if p.keepAlive != nil {
		return "ports.cancel"
	}
	return "ports.back"
}

func (p *portsState) applyLabel() string {
	if p.keepAlive != nil {
		return "ports.apply_restart"
	}
	if p.plan.RestartRequired {
		return "ports.apply_restart"
	}
	return "ports.apply"
}

func newPortsState() portsState {
	input := textinput.New()
	input.SetVirtualCursor(false)
	input.CharLimit = 16
	components.StyleInput(&input, theme.InputBackground, false)
	view := viewport.New()
	view.SoftWrap = false
	return portsState{mixed: input, focus: "ports.mixed", viewport: view}
}

func (m *Model) openNetworkConfig(kind string) tea.Cmd {
	if kind == "system" && !m.navigationOptions().networkView().CanOpenSettings() {
		return nil
	}
	if !m.snapshot.Installed && kind != "system" {
		m.failure = m.tr("ports.require_install")
		return nil
	}
	p := newPortsState()
	if kind == "terminal" {
		p.defaultOriginal, p.defaultEnabled = m.snapshot.TerminalDefault, m.snapshot.TerminalDefault
	}
	p.kind, p.open, p.returnFocus, p.reveal = kind, true, m.focus, true
	if kind == "system" || kind == "terminal" {
		p.initBypass(m.bypassPreview(p.bypassScope()).Custom)
	}
	if kind == "system" {
		p.step, p.focus = "edit", "ports.cancel"
		m.ports = p
		return nil
	}
	if kind == "tun" {
		p.step, p.focus = "edit", "ports.cancel"
		p.tunOriginal, p.tunEnabled = m.snapshot.TUN, m.snapshot.TUN
		if m.canConfigureHostTUN() {
			p.focus = "tun.policy"
		}
		m.ports = p
		return nil
	}
	m.ports = p
	return m.loadPorts()
}

func (m *Model) loadPorts() tea.Cmd {
	ctx := m.newJob("ports-load")
	id, backend, kind := m.id, m.backend, m.ports.kind
	generation, snapshotSettings := m.snapshot.Generation, m.snapshot.RuntimeSettings
	m.ports.step, m.ports.err, m.ports.cancelling = "loading", "", false
	m.message = m.tr("ports.loading_message")
	return tea.Batch(func() tea.Msg {
		if kind == "auth" {
			users, passwords, err := backend.GetProxyAuthEditor(ctx, snapshotSettings, generation)
			return portsMsg{id: id, kind: "load", auth: users, passwords: passwords, generation: generation, err: err}
		}
		s, err := backend.GetRuntimeSettings(ctx)
		result := portsMsg{id: id, kind: "load", settings: s, generation: generation, err: err}
		if kind == "control" && err == nil {
			result.secret, result.err = backend.GetControllerSecret(ctx, s, generation)
		}
		if kind == "lan" && err == nil {
			result.addresses = backend.BindAddressOptions(ctx)
		}
		return result
	}, m.spinner.Tick)
}

func (m *Model) terminalPortProposal() (app.RuntimeSettings, bool) {
	p := &m.ports
	mixed, err := strconv.Atoi(strings.TrimSpace(p.mixed.Value()))
	// A disabled listener remains a valid original value when saving the new-shell preference.
	if p.kind == "terminal" && err == nil && mixed == 0 && p.current.MixedPort == 0 {
		p.mixed.Err = nil
		return p.current, true
	}
	if err != nil || mixed < 1 || mixed > 65535 {
		return m.invalidPortField("ports.mixed", m.tr("ports.validation.range", m.tr("ports.proxy_port")))
	}
	s := p.current
	s.MixedPort = mixed
	endpoints := s.ListenerEndpoints()
	for i, ep := range endpoints {
		for _, other := range endpoints[:i] {
			if ep.Conflicts(other) {
				return m.invalidPortField("ports.mixed", m.tr("ports.validation.distinct"))
			}
		}
	}
	p.mixed.Err = nil
	return s, true
}

func (m *Model) preparePorts() tea.Cmd {
	p := &m.ports
	if p.step != "edit" || m.busy || m.quitting {
		return nil
	}
	backend := m.backend
	if p.kind == "terminal" || p.kind == "system" {
		value, err := p.bypassValue()
		if err != nil {
			p.access.sections[bypassSection] = true
			p.focus, p.reveal = bypassField, true
			return nil
		}
		if p.kind == "system" {
			if value != p.bypassOriginal {
				return m.saveSystemBypass(value)
			}
			return nil
		}
	}
	if p.kind == "auth" {
		prefixes, err := m.proxyAuthPrefixes()
		if err != nil {
			p.access.sections[proxyAuthBypass] = true
			p.focus, p.reveal = proxyAuthPrefixes, true
			return nil
		}
		if !m.proxyAuthChanged(prefixes) {
			return nil
		}
		users, valid := m.proxyAuthUsers()
		if !valid {
			return nil
		}
		original := p.access.auth.current
		return m.checkPorts(func(ctx context.Context) (app.RuntimeSettingsPlan, error) {
			return backend.PrepareProxyAuthRules(ctx, original, users, prefixes)
		})
	}
	var settings app.RuntimeSettings
	var valid bool
	if p.accessEditor() {
		settings, valid = m.accessProposal()
	} else {
		settings, valid = m.terminalPortProposal()
	}
	if !valid || settings == p.current && !p.terminalPreferencesChanged() {
		return nil
	}
	p.normalizeProxyZero()
	original := p.current
	terminalOnly, locale := p.kind == "terminal", m.locale
	return m.checkPorts(func(ctx context.Context) (app.RuntimeSettingsPlan, error) {
		plan, err := backend.PrepareRuntimeSettingsEdit(ctx, original, settings)
		// The terminal editor owns only the mixed port. Never let a concurrent
		// controller-port change turn the hidden, loaded value into a proposal.
		if err == nil && terminalOnly && plan.Current.ControllerPort != plan.Proposed.ControllerPort {
			err = errors.New(locale.T("network.terminalConfig.changed"))
		}
		return plan, err
	})
}

func (m *Model) checkPorts(prepare func(context.Context) (app.RuntimeSettingsPlan, error)) tea.Cmd {
	ctx := m.newJob("ports-prepare")
	id, p := m.id, &m.ports
	p.err, p.cancelling = "", false
	p.step, p.focus = "preparing", "ports.cancel"
	p.viewport.GotoTop()
	m.message = m.tr("ports.checking_message")
	return tea.Batch(func() tea.Msg {
		plan, err := prepare(ctx)
		return portsMsg{id: id, kind: "prepare", plan: plan, err: err}
	}, m.spinner.Tick)
}

func (m *Model) applyPorts() tea.Cmd {
	if m.busy || (m.ports.step != "review" && m.ports.step != "preparing") {
		return nil
	}
	ctx := m.newJob("ports-apply")
	id, backend, plan := m.id, m.backend, m.ports.plan
	m.ports.step, m.ports.err, m.ports.cancelling = "applying", "", false
	m.ports.refreshError, m.ports.applied = "", false
	m.ports.focus = "ports.cancel"
	bypass, _ := m.ports.bypassValue() // Checked before entering the review.
	original := app.TerminalPreferences{DefaultEnabled: m.ports.defaultOriginal, Bypass: m.ports.bypassOriginal}
	next := app.TerminalPreferences{DefaultEnabled: m.ports.defaultEnabled, Bypass: bypass}
	m.message = m.tr("ports.applying_message")
	return tea.Batch(func() tea.Msg {
		var result app.RuntimeSettingsResult
		var err error
		if original != next {
			result, err = backend.ApplyTerminalSettings(ctx, plan, original, next)
		} else {
			result, err = backend.ApplyRuntimeSettings(ctx, plan)
		}
		refreshCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
		defer cancel()
		snapshot, refreshError := backend.Snapshot(refreshCtx)
		return portsMsg{id: id, kind: "apply", result: result, snapshot: snapshot, hasSnapshot: refreshError == nil, err: err, refreshError: refreshError}
	}, m.spinner.Tick)
}

func (m *Model) invalidateStaleAccessDraft() bool {
	p := &m.ports
	if (p.kind == "auth" || p.kind == "control") &&
		(!m.snapshot.Installed || p.access.generation != m.snapshot.Generation) {
		p.access, p.plan, p.saveWarnings = accessDraft{}, app.RuntimeSettingsPlan{}, nil
		p.step, p.focus, p.err = "load-error", "ports.retry", m.tr("diagnostic.settings.editChanged")
		return true
	}
	return false
}

func (m *Model) acceptPorts(msg portsMsg) tea.Cmd {
	if msg.id != m.id || !m.ports.open || msg.kind == "prepare" && m.ports.step != "preparing" {
		return nil
	}
	if m.cancel != nil {
		m.cancel()
	}
	m.busy, m.job = false, ""
	m.message = ""
	p := &m.ports
	if (p.cancelling || m.quitting) && (msg.kind == "load" || msg.kind == "prepare") {
		m.closePorts()
		return nil
	}
	p.cancelling, p.reveal = false, true
	p.err = ""
	if msg.err != nil {
		p.err = layout.Clean(m.localizeError(msg.err))
	}
	if msg.hasSnapshot {
		m.adoptSnapshot(msg.snapshot)
	}
	switch msg.kind {
	case "bypass":
		if msg.refreshError != nil {
			p.err = m.localizeError(errors.Join(msg.err, msg.refreshError))
			return nil
		}
		if msg.err == nil {
			m.closePorts()
			m.message = m.tr("bypass.saved")
		}
	case "load":
		if (p.kind == "auth" || p.kind == "control") && (!m.snapshot.Installed || msg.generation != m.snapshot.Generation || m.quitting || msg.err == nil && p.step != "loading") {
			p.step, p.focus, p.err = "load-error", "ports.retry", m.tr("diagnostic.settings.editChanged")
			return nil
		}
		p.step, p.focus = "edit", p.firstField()
		if msg.err == nil && p.kind == "auth" {
			m.initProxyAuthDraft(msg.auth, msg.passwords)
			p.access.generation = msg.generation
		} else if msg.err == nil {
			p.current = msg.settings
			p.mixed.SetValue(strconv.Itoa(msg.settings.MixedPort))
			if p.accessEditor() {
				m.initAccessDraft()
				if p.kind == "control" {
					p.access.generation, p.access.savedSecret = msg.generation, msg.secret
					p.access.inputs["ports.secret"].SetValue(msg.secret)
				}
			}
			if p.kind == "lan" {
				m.initBindMenu(msg.addresses)
			}
		} else {
			p.step, p.focus = "load-error", "ports.retry"
		}
		for _, area := range p.access.areas {
			if area.Err != nil {
				p.step, p.focus, p.err = "load-error", "ports.retry", m.tr("access.listTooLong")
			}
		}
	case "prepare":
		if m.invalidateStaleAccessDraft() {
			return nil
		}
		if msg.err != nil {
			p.step, p.focus = "edit", p.firstField()
			m.revealControlError(msg.err)
			m.revealProxyBindError(msg.err)
			return nil
		}
		if !msg.plan.Changed && !p.terminalPreferencesChanged() {
			m.closePorts()
			return nil
		}
		p.plan = msg.plan
		p.saveWarnings = settingsSaveWarnings(msg.plan)
		if len(p.saveWarnings) == 0 {
			return m.applyPorts()
		}
		p.step, p.focus = "review", "ports.back"
		p.viewport.GotoTop()
	case "apply":
		p.result, p.step, p.focus = msg.result, "result", "ports.done"
		// Changed is set after the transaction commits. Endpoint publication
		// and the dashboard observation can still fail independently.
		p.applied = msg.err == nil || msg.result.Changed
		if p.applied {
			p.current = msg.result.Settings
			if p.accessEditor() {
				p.access = accessDraft{}
				p.plan = app.RuntimeSettingsPlan{}
			}
			m.message = m.tr("ports.applied")
		} else {
			m.message = m.tr("ports.finished")
		}
		if msg.refreshError != nil {
			p.refreshError = m.tr("ports.refresh_failed") + " " + m.localizeError(msg.refreshError)
		}
		if !msg.hasSnapshot && m.snapshotReady {
			m.markOperationStateUnknown()
		}
		m.notification.operation.Context = m.tr("notification.ports")
		switch p.kind {
		case "auth":
			m.notification.operation.Context = m.tr("settings.proxyAuth")
		case "lan", "rules":
			m.notification.operation.Context = m.tr("access." + p.kind + "Title")
		}
		m.notification.critical = diagnostic.RequiresAttention(msg.err) || msg.refreshError != nil || msg.result.Changed && msg.err != nil
		if (m.notification.critical || m.notification.retainDialog) && (msg.err != nil || msg.refreshError != nil) {
			var summary []string
			if p.applied {
				summary = append(summary, m.message)
			}
			if msg.err != nil {
				reason := p.err
				if p.applied {
					reason = m.tr("ports.endpoint_failed")
				}
				summary = append(summary, reason)
			}
			if msg.refreshError != nil {
				summary = append(summary, m.tr("notification.state_unknown"))
			}
			m.failure = strings.Join(summary, " · ")
			m.notification.details = m.locale.Error(errors.Join(msg.err, msg.refreshError))
		}
		switch {
		case msg.err == nil && msg.refreshError == nil:
			m.closePorts()
		case !p.applied && !m.notification.critical:
			p.step, p.focus = "edit", p.firstField()
			p.plan, p.saveWarnings = app.RuntimeSettingsPlan{}, nil
			m.message = ""
			m.revealControlError(msg.err)
			m.revealProxyBindError(msg.err)
		}
	}
	return nil
}

func (m *Model) closePorts() {
	if m.busy {
		m.cancelTask(false)
		return
	}
	if m.ports.copyParent != nil {
		m.ports = *m.ports.copyParent
		return
	}
	m.ports.open = false
	m.ports.viewport.SetContent("")
	m.ports.startConflict = nil
	m.ports.keepAlive = nil
	m.ports.access = accessDraft{}
	m.ports.plan = app.RuntimeSettingsPlan{}
	m.focus = m.ports.returnFocus
	if m.ports.kind == "system" {
		m.syncNetworkActionFocus()
	} else if !m.snapshot.Installed {
		m.focus = "install"
	} else if m.ports.kind == "activation" || m.ports.kind == "manual" {
		m.syncNetworkActionFocus()
	}
	if m.ports.step == "loading" || m.ports.step == "preparing" {
		m.message = ""
	}
}

func (m *Model) portsActivate(id string) tea.Cmd {
	if handled, cmd := m.clearInputField(id); handled {
		return cmd
	}
	if m.ports.cancelling && id == "ports.cancel" {
		return nil
	}
	if m.busy {
		if id == "ports.cancel" {
			m.cancelTask(false)
		}
		return nil
	}
	if strings.HasPrefix(id, "bypass.") {
		return m.bypassAction(id)
	}
	if m.ports.startConflict != nil {
		return m.startPortAction(id)
	}
	if m.ports.kind == "copyProxy" && strings.HasPrefix(id, "ports.copyUser.") {
		return m.chooseProxyCopyAccount(id)
	}
	if m.ports.kind == "tun" && strings.HasPrefix(id, "tun.") {
		return m.networkTUNActivate(id)
	}
	if m.ports.accessEditor() && m.ports.step == "edit" {
		p := &m.ports
		if p.copyCredentialField(id) != "" {
			return m.requestAccessCopy(id)
		}
		if p.kind == "auth" && m.activateProxyAuth(id) {
			return nil
		}
		if p.kind == "lan" && p.access.allowLAN && m.activateBindControl(id) {
			return textinput.Blink
		}
		switch id {
		case allowLANID:
			p.access.allowLAN = !p.access.allowLAN
			p.access.bindMenu.dismiss()
			p.focus, p.reveal, p.err = id, true, ""
			return nil
		case randomSecretID:
			if field := p.field("ports.secret"); field != nil {
				field.SetValue(app.NewControllerSecret())
				field.CursorStart()
				p.err, p.plan = "", app.RuntimeSettingsPlan{}
				p.focus, p.reveal = id, true
			}
			return nil
		case controlEnabledID:
			p.access.controlEnabled = !p.access.controlEnabled
			if p.access.controlEnabled && strings.TrimSpace(p.field("ports.address").Value()) == "" && strings.TrimSpace(p.field("ports.https").Value()) == "" {
				p.field("ports.address").SetValue("127.0.0.1:9090")
			}
			p.focus, p.reveal, p.err = id, true, ""
			return nil
		case "ports.copyHTTPControl", "ports.copyHTTPSControl":
			return m.requestAccessCopy(id)
		case "ports.tlsSection", "ports.corsSection", "ports.advancedSection":
			p.access.sections[id] = !p.access.sections[id]
			p.focus, p.reveal = id, true
			return nil
		case "ports.private":
			if p.access.controlEnabled {
				p.access.private = !p.access.private
				p.focus, p.reveal, p.err = id, true, ""
			}
			return nil
		case "ports.rulesReset":
			m.resetNetworkRules()
			return nil
		}
		if area := p.textarea(id); area != nil {
			p.focus, p.reveal = id, true
			return area.Focus()
		}
		if p.field(id) != nil {
			p.focus, p.reveal = id, true
			return textinput.Blink
		}
	}
	switch id {
	case "system.enable", "system.disable", "system.release":
		if m.ports.kind == "system" && !m.ports.bypassChanged() && id == m.navigationOptions().networkView().DesktopAction() {
			m.closePorts()
			return m.systemProxyAction(id == "system.enable")
		}
	case "terminal.settings":
		if m.ports.kind == "manual" {
			return m.openNetworkConfig("terminal")
		}
	case "terminal.default":
		if m.ports.kind == "terminal" && m.ports.step == "edit" {
			m.ports.defaultEnabled = !m.ports.defaultEnabled
		}
	case "terminal.copyCredentialHTTP", "terminal.copyCredentialSOCKS":
		if target, ok := m.terminalCopyTarget(id, &m.ports); ok {
			m.ports.focus, m.ports.err = id, ""
			return m.requestProxyCopy(nil, "", &target)
		}
	case "terminal.viewApply", "terminal.viewRestore", "terminal.copyApply", "terminal.copyRestore", "terminal.copyHTTP", "terminal.copySOCKS":
		if m.ports.kind == "manual" || m.ports.kind == "terminal" && m.ports.step == "edit" && !m.navigationOptions().networkView().HasAutomaticTerminal() {
			if id == "terminal.viewApply" || id == "terminal.viewRestore" {
				return m.viewManualCommand(id)
			}
			if value := m.manualClipboard(id); value != "" {
				return m.notifyCopyRequest(tea.SetClipboard(value), false)
			}
		}
	case "terminal.copyActivation":
		p := &m.ports
		if p.open && (p.kind == "activation" || p.kind == "terminal" && p.step == "edit") {
			if command := networkview.ActivationCommand(m.snapshot.TerminalProxy); command != "" {
				return m.notifyCopyRequest(tea.SetClipboard(command), false)
			}
		}
	case "ports.cancel", "ports.done":
		m.closePorts()
	case "ports.save":
		return m.preparePorts()
	case "ports.apply":
		if m.ports.keepAlive != nil {
			return m.applyReviewedKeepAlive()
		}
		return m.applyPorts()
	case "ports.back":
		m.ports.plan, m.ports.saveWarnings = app.RuntimeSettingsPlan{}, nil
		m.ports.step, m.ports.focus, m.ports.reveal = "edit", m.ports.firstField(), true
		m.ports.viewport.GotoTop()
	case "ports.retry":
		if m.ports.step == "load-error" {
			return m.loadPorts()
		}
		m.ports.step = "edit"
		return m.preparePorts()
	case "ports.mixed":
		m.ports.focus, m.ports.reveal = id, true
		return textinput.Blink
	}
	return nil
}

func (m *Model) updatePortsInput(msg tea.Msg) tea.Cmd {
	if m.busy || m.ports.step != "edit" {
		return nil
	}
	if area := m.ports.textarea(m.ports.focus); area != nil {
		p := &m.ports
		// Bubbles clamps pasted text to 10,000 lines. Decline the whole
		// paste instead of applying a silently truncated access policy.
		if paste, ok := msg.(tea.PasteMsg); ok && area.LineCount()-strings.Count(area.SelectedText(), "\n")+strings.Count(paste.Content, "\n") > 10000 {
			p.err = m.tr("access.listTooLong")
			return nil
		}
		before := area.Value()
		var cmd tea.Cmd
		*area, cmd = area.Update(msg)
		if area.Value() != before {
			p.err, p.reveal = "", true
		}
		return cmd
	}
	input := m.ports.field(m.ports.focus)
	if input == nil {
		return nil
	}
	before := input.Value()
	position := input.Position()
	var cmd tea.Cmd
	*input, cmd = input.Update(msg)
	// The wildcard is a complete address. Typing or pasting into it starts
	// a new address, including when Bubbles delivers a clipboard paste.
	if m.ports.focus == bindAddressID && before == "*" && len(input.Value()) > 1 {
		if position == 0 {
			input.SetValue(strings.TrimSuffix(input.Value(), "*"))
		} else {
			input.SetValue(strings.TrimPrefix(input.Value(), "*"))
		}
		input.CursorEnd()
	}
	if input.Value() != before {
		if m.ports.focus == bindAddressID {
			m.ports.access.bindMenu.dismiss()
		}
		input.Err, m.ports.err, m.ports.plan = nil, "", app.RuntimeSettingsPlan{}
		if m.ports.focus == m.ports.access.bindField {
			m.ports.access.bindField, m.ports.access.bindMessage = "", ""
		}
		m.ports.reveal = true
	}
	return cmd
}

func (p *portsState) hasFieldTooltips() bool {
	return p.open && (p.kind == "proxy" || p.kind == "control" || p.kind == "lan") && p.step == "edit"
}

func (p *portsState) editingText() bool {
	return p.step == "edit" && (p.field(p.focus) != nil || p.textarea(p.focus) != nil)
}

func (m *Model) portsKey(k tea.KeyPressMsg) tea.Cmd {
	if strings.HasPrefix(m.ports.focus, "notification.close.") {
		switch k.String() {
		case "enter", "space", " ", "esc":
			m.notificationAction(m.ports.focus)
			return nil
		}
	}
	p := &m.ports
	if m.busy {
		if k.String() == "esc" {
			m.cancelTask(false)
		}
		return nil
	}
	key := k.String()
	if p.kind != "" && key != "esc" && len(p.controls) == 0 {
		return nil
	}
	if (p.focus == controlEnabledID || p.focus == allowLANID) && (key == "enter" || key == "space" || key == " ") {
		if !k.IsRepeat {
			return m.portsActivate(p.focus)
		}
		return nil
	}
	if p.kind == "lan" && p.step == "edit" && m.bindMenuKey(key) {
		return nil
	}
	if p.textarea(p.focus) != nil && p.step == "edit" && (key == "enter" || key == "up" || key == "down") {
		return m.updatePortsInput(k)
	}
	if p.kind != "" {
		switch key {
		case "down":
			key = "tab"
		case "up":
			key = "shift+tab"
		case "space", " ", "left", "right":
			if p.focus == bypassSection || p.focus == "terminal.default" || p.focus == "tun.policy" || p.focus == "ports.private" || strings.HasSuffix(p.focus, "Section") {
				return m.portsActivate(p.focus)
			}
		}
	}
	switch key {
	case "esc":
		if p.startConflict != nil && p.step == "edit" {
			return m.startPortAction("ports.back")
		}
		if p.step == "review" {
			return m.portsActivate(p.reviewExit())
		}
		m.closePorts()
	case "tab", "shift+tab":
		p.normalizeProxyZero()
		index := 0
		for i, id := range p.controls {
			if id == p.focus {
				index = i
			}
		}
		if len(p.controls) > 0 {
			delta := 1
			if key == "shift+tab" {
				delta = -1
			}
			p.focus = p.controls[(index+delta+len(p.controls))%len(p.controls)]
			p.reveal = true
		}
	case "enter":
		if k.IsRepeat {
			return nil
		}
		if p.startConflict != nil {
			if p.step == "edit" && p.focus == "ports.mixed" {
				return m.startPortAction("ports.start")
			}
		}
		if p.step == "edit" && p.field(p.focus) != nil {
			return m.preparePorts()
		}
		return m.portsActivate(p.focus)
	case "pgup", "pgdown":
		p.viewport, _ = p.viewport.Update(k)
	default:
		return m.updatePortsInput(k)
	}
	return nil
}

func (m *Model) portsMouse(event tea.MouseMsg) tea.Cmd {
	k := event.Mouse()
	if _, wheel := event.(tea.MouseWheelMsg); wheel {
		if m.notification.covers(k.X, k.Y) {
			return nil
		}
		pointer := layout.Region{X: k.X, Y: k.Y, W: 1, H: 1}
		vertical := k.Button == tea.MouseWheelUp || k.Button == tea.MouseWheelDown
		if menu := &m.ports.access.bindMenu; menu.open && vertical && layout.Overlap(pointer, menu.bounds) {
			step := 1
			if k.Button == tea.MouseWheelUp {
				step = -1
			}
			menu.move(step)
			m.ports.reveal = true
			return nil
		}
		m.ports.viewport, _ = m.ports.viewport.Update(event)
		return nil
	}
	m.hover = ""
	for _, hit := range m.targets {
		if k.X < hit.X || k.X >= hit.X+hit.W || k.Y < hit.Y || k.Y >= hit.Y+hit.H {
			continue
		}
		m.hover = hit.ID
		if hit.TooltipOnly() {
			return nil
		}
		if _, clicked := event.(tea.MouseClickMsg); clicked && k.Button == tea.MouseLeft {
			if m.notificationAction(hit.ID) {
				return nil
			}
			if m.ports.access.bindMenu.open && hit.ID != bindAddressID && hit.ID != bindMenuID && !strings.HasPrefix(hit.ID, bindOptionPrefix) {
				m.ports.access.bindMenu.dismiss()
			}
			if hit.ID != m.ports.focus {
				m.ports.normalizeProxyZero()
			}
			if handled, cmd := m.clearInputField(hit.ID); handled {
				return cmd
			}
			m.ports.focus = hit.ID
			return m.portsActivate(hit.ID)
		}
		break
	}
	return nil
}

func (m *Model) portsDocument(width int) (wizardDocument, []wizardButton, string) {
	p := &m.ports
	if p.kind == "manual" {
		return m.manualTerminalDocument(width)
	}
	if p.kind == "tun" {
		return m.networkTUNDocument(width)
	}
	d := wizardDocument{locale: m.locale, width: width, hover: m.hover, plain: m.buttonPlain(), busy: m.busy}
	if p.startConflict != nil {
		buttons := m.startPortDocument(&d)
		return d, buttons, ""
	}
	if p.kind == "system" {
		buttons := m.systemProxyDocument(&d)
		return d, buttons, ""
	}
	if p.kind == "activation" {
		buttons := m.terminalActivationDocument(&d)
		return d, buttons, ""
	}
	buttons := []wizardButton{{"ports.cancel", m.tr("ports.cancel")}}
	if p.kind == "copyProxy" {
		m.proxyCopyAccounts(&d)
		return d, buttons, ""
	}
	if p.keepAlive != nil {
		d.pair(m.tr(p.keepAlive.setting), m.keepAliveReviewValue(p.keepAlive))
		d.space()
		d.line(theme.Render(m.tr("ports.restart_warning"), theme.Warning, modalBackground, false))
		buttons = append(buttons, wizardButton{"ports.apply", m.tr(p.applyLabel())})
		return d, buttons, m.tr("ports.reviewed")
	}
	subtitle := m.tr("ports.edit")
	switch p.step {
	case "loading":
		subtitle = m.tr("ports.loading")
		d.line(m.spinner.View() + m.tr("ports.loading_current"))
	case "preparing":
		subtitle = m.tr("ports.checking")
		d.label(m.tr("ports.checking_title"))
		if p.accessEditor() {
			d.line(m.spinner.View() + m.tr("ports.checking_detail"))
			break
		}
		d.pair(m.tr("ports.proxy_port"), p.mixed.Value())
		d.line(m.spinner.View() + m.tr("ports.checking_detail"))
	case "edit":
		if p.accessEditor() {
			d.hover = ""
			if p.kind == "proxy" {
				_, reviewable := m.proxyPortProposal()
				d.disabled = func(id string) bool { return id == "ports.save" && !reviewable }
			}
			m.accessEdit(&d)
			if p.kind == "rules" {
				buttons = append(buttons, wizardButton{"ports.rulesReset", m.tr("access.rulesReset")})
			}
		} else {
			m.terminalConfigFields(&d)
			subtitle = ""
			d.disabled = func(id string) bool {
				_, err := p.bypassValue()
				return id == "ports.save" && (!p.terminalDraftChanged() || err != nil)
			}
		}
		buttons = append(buttons, wizardButton{"ports.save", m.tr("profile_settings.save")})
	case "review":
		subtitle = m.tr("ports.confirmSave")
		for _, key := range p.saveWarnings {
			d.line(theme.Render(m.tr(key), theme.Warning, modalBackground, false))
		}
		if !p.plan.Active {
			d.line(m.tr("ports.stopped_boundary"))
		}
		d.space()
		if slices.Contains(p.saveWarnings, "ports.openLAN") {
			m.reviewLANExposure(&d)
			d.space()
		}
		d.label(m.tr("ports.reviewed"))
		if p.accessEditor() {
			m.accessReview(&d)
		} else {
			if p.plan.Current.MixedPort != p.plan.Proposed.MixedPort {
				d.pair(m.tr("ports.proxy_port"), fmt.Sprintf("%d → %d", p.plan.Current.MixedPort, p.plan.Proposed.MixedPort))
			}
			if p.defaultOriginal != p.defaultEnabled {
				d.pair(m.tr("network.terminalConfig.default"), m.terminalDefaultLabel(p.defaultEnabled))
			}
			if p.bypassChanged() {
				value, _ := p.bypassValue()
				d.pair(m.tr("bypass.effective"), m.snapshot.TerminalBypass.Effective(p.bypassScope(), value))
			}
		}
		buttons = []wizardButton{{"ports.back", m.tr("ports.back_edit")}, {"ports.apply", m.tr(p.applyLabel())}}
	case "applying":
		subtitle = m.tr("ports.applying")
		d.label(m.tr("ports.applying_title"))
		if p.cancelling {
			d.line(theme.Render(m.tr("ports.restoring"), theme.Warning, modalBackground, false))
		} else {
			d.line(m.spinner.View() + m.tr("ports.updating"))
		}
		d.line(m.tr("ports.cancel_boundary"))
	case "result":
		subtitle = m.tr("ports.result")
		buttons = []wizardButton{{"ports.done", m.tr("ports.done")}}
		if p.applied {
			d.line(theme.Render(m.tr("ports.applied"), theme.Success, modalBackground, false))
			if !p.accessEditor() {
				d.pair(m.tr("ports.proxy_port"), strconv.Itoa(p.result.Settings.MixedPort))
			}
			switch {
			case p.result.Restarted:
				d.line(m.tr("ports.restarted"))
			case p.result.HotApplied:
				d.line(m.tr("ports.hot_applied"))
			case !p.plan.Changed && p.defaultOriginal != p.defaultEnabled:
				d.pair(m.tr("network.terminalConfig.default"), m.terminalDefaultLabel(p.defaultEnabled))
			case !p.plan.Changed && p.bypassChanged():
				d.line(m.tr("bypass.saved"))
			case p.kind == "control" && p.result.Changed && p.result.Settings.ExternalControlPaused:
				d.line(m.tr("access.pausedChanges"))
			case p.result.Changed:
				d.line(m.tr("ports.stopped"))
			default:
				d.line(m.tr("ports.unchanged"))
			}
		} else {
			d.line(theme.Render(m.tr("ports.incomplete"), theme.Error, modalBackground, false))
			d.line(m.tr("ports.retry_boundary"))
			buttons = append(buttons, wizardButton{"ports.retry", m.tr("ports.retry")})
		}
		if p.refreshError != "" {
			d.line(theme.Render(p.refreshError, theme.Warning, modalBackground, false))
		}
	case "load-error":
		subtitle = m.tr("ports.unavailable")
		d.line(m.tr("ports.settings_unavailable"))
		buttons = append(buttons, wizardButton{"ports.retry", m.tr("ports.retry")})
	}
	if p.cancelling && p.step != "applying" {
		d.line(theme.Render(m.tr("ports.cancelling"), theme.Warning, modalBackground, false))
	}
	return d, buttons, subtitle
}

// If Tab would have reached the zero's clear button, that control disappears
// along with the value. Skip it in this same navigation event.
func (p *portsState) normalizeProxyZero() {
	if p.kind != "proxy" || p.step != "edit" {
		return
	}
	if input := p.field(p.focus); input != nil {
		raw := strings.TrimSpace(input.Value())
		if raw != "" && strings.Trim(raw, "0") == "" {
			input.SetValue("")
			p.controls = slices.DeleteFunc(p.controls, func(id string) bool { return id == p.focus+".clear" })
		}
	}
}

func (m *Model) renderPorts(base string) (string, []layout.Region) {
	if m.ports.copyParent != nil && !m.ports.copyTarget.current(m, m.ports.copyParent) {
		m.ports = *m.ports.copyParent
	}
	p := &m.ports
	if p.step == "edit" || p.step == "review" {
		m.invalidateStaleAccessDraft()
	}
	p.access.bindMenu.bounds = layout.Region{}
	p.bodyBounds = layout.Region{}
	w, h := m.width, m.modalHeight()
	modal := m.canFloatDocument()
	access := p.accessEditor() || p.kind == "copyProxy" || p.keepAlive != nil
	if p.kind != "" {
		// Network configurations float over the entire dashboard, including
		// the sidebar. Even the narrow layout keeps a visible gutter.
		modal = true
		preferredWidth := min(66, max(34, w*3/5))
		if access {
			preferredWidth = 78
			if p.kind == "auth" || p.kind == "control" {
				preferredWidth = 90
			}
			if p.kind == "copyProxy" {
				preferredWidth = 48
			}
			if p.kind == "proxy" || p.kind == "rules" {
				preferredWidth = 66
			}
			if p.kind == "lan" && p.step == "edit" {
				preferredWidth = p.bindDialogWidth()
			}
		}
		if p.kind == "activation" {
			command := networkview.ActivationCommand(m.snapshot.TerminalProxy)
			preferredWidth = max(preferredWidth, min(80, ansi.StringWidth(layout.Clean(command))+2*components.DialogInset))
		}
		w = min(preferredWidth, max(0, w-4))
		h = m.height - 2
	} else if modal {
		w, h = min(78, w-12), h-4
	}
	if w < 20 || h < 10 {
		p.controls = nil
		label := m.resizeDialogMessage()
		if m.busy {
			label = m.tr("ports.loading_message")
			if p.cancelling {
				label = m.tr("model.canceling")
			}
		}
		if p.kind == "" {
			return m.renderModalNotice(label)
		}
		label = layout.Crop(label, max(1, m.width-2))
		surface := m.newModalSurface(ansi.StringWidth(label), 1)
		surface.Put(0, 0, label)
		return surface.Render(base), nil
	}
	inset := components.DialogInset
	if p.kind == "proxy" && w < 54 {
		inset = components.DialogPadding
	}
	if w < 34 {
		inset = 1
	}
	inner := w - 2*inset
	doc, buttons, subtitle := m.portsDocument(inner)
	if !m.busy && p.reconcileNetworkFocus(doc, buttons) {
		doc, buttons, subtitle = m.portsDocument(inner)
	}
	if p.kind == "tun" && len(buttons) == 1 || p.kind == "activation" && len(doc.targets) == 0 {
		p.focus = buttons[0].ID
	}
	p.controls = nil
	keyboardTargets := doc.targets
	if (p.kind == "lan" || p.kind == "terminal") && p.step == "edit" {
		// The input frame follows its nested clear and picker targets for mouse
		// hit testing. Keyboard traversal follows their positions on screen.
		keyboardTargets = slices.Clone(doc.targets)
		slices.SortStableFunc(keyboardTargets, func(a, b layout.Region) int {
			if a.Y != b.Y {
				return a.Y - b.Y
			}
			return a.X - b.X
		})
	}
	for _, hit := range keyboardTargets {
		if !hit.TooltipOnly() && !strings.HasPrefix(hit.ID, bindOptionPrefix) {
			p.controls = append(p.controls, hit.ID)
		}
	}
	var actions []components.FooterButton
	for _, button := range buttons {
		blocked := m.busy && button.ID != "ports.cancel" || p.cancelling && button.ID == "ports.cancel" || doc.disabled != nil && doc.disabled(button.ID)
		primary := button.ID == "ports.start" || p.kind == "system" && button.ID != "ports.cancel" || button.ID == "tun.save" || button.ID == "ports.save" || button.ID == "ports.apply" || button.ID == "ports.retry" || button.ID == "ports.done" && p.applied
		kind := components.ButtonSecondary
		if button.ID == "ports.apply" {
			kind = components.ButtonDangerConfirm
		} else if primary {
			kind = components.ButtonPrimary
		} else if strings.HasPrefix(button.ID, "terminal.copy") || button.ID == "ports.rulesReset" {
			kind = components.ButtonText
		}
		actions = append(actions, components.ModalFooterButton(button.ID, button.Label, components.ButtonOptions{Kind: kind,
			Compact: p.kind == "rules" && inner < 40,
			Focused: p.focus == button.ID, Hovered: !access && m.hover == button.ID,
			Disabled: blocked && !m.busy, Busy: blocked && m.busy, Plain: m.buttonPlain()}))
	}
	footer := components.FooterButtons(inner, actions...)
	for _, hit := range footer.Targets {
		p.controls = append(p.controls, hit.ID)
	}
	bodyY := 5
	if access {
		bodyY = 4
		if h < 24 {
			bodyY = 3
		}
	} else if p.kind == "activation" || p.startConflict != nil || (p.kind == "terminal" || p.kind == "system") && p.step == "edit" {
		bodyY = 3
	} else if h < 30 {
		bodyY = 2
	}
	var errors []string
	if p.err != "" {
		errors = strings.Split(layout.Wrap(p.err, inner), "\n")
	}
	if modal {
		h = min(h, bodyY+len(doc.lines)+len(errors)+len(footer.Lines)+2)
	}
	footerY := h - len(footer.Lines) - 1
	// Validation stays next to the fixed actions instead of disappearing below
	// the editor. Keep at least a complete field in the scrolling body; unusually
	// long diagnostics also remain available in full at the end of that body.
	errorHeight := min(len(errors), max(1, (footerY-bodyY-1)/2))
	if len(errors) > errorHeight {
		doc.space()
		doc.line(theme.Render(p.err, theme.Error, modalBackground, false))
		errors = append([]string(nil), errors[:errorHeight]...)
		errors[len(errors)-1] = layout.Crop(errors[len(errors)-1], max(1, inner-2)) + " …"
	}
	errorY := footerY - 1 - errorHeight
	bodyH := max(1, errorY-bodyY)
	p.viewport.SetWidth(inner)
	p.viewport.SetHeight(bodyH)
	p.viewport.SetContentLines(doc.lines)
	if p.reveal {
		for _, hit := range doc.targets {
			if hit.ID == strings.TrimSuffix(p.focus, ".clear") {
				// Keep the field and any wrapped feedback visible together.
				top, bottom := max(0, hit.Y-1), hit.Y+hit.H
				bottom = max(bottom, min(doc.focusedRowEnd, hit.Y+bodyH))
				if hit.ID == bindAddressID && p.access.bindMenu.open {
					// On very short screens prioritize the whole highlighted option.
					bottom = max(bottom, doc.focusedRowEnd)
				}
				if top < p.viewport.YOffset() {
					p.viewport.SetYOffset(top)
				}
				if bottom > p.viewport.YOffset()+bodyH {
					p.viewport.SetYOffset(bottom - bodyH)
				}
			}
		}
		p.reveal = false
	}
	p.viewport.SetYOffset(p.viewport.YOffset())
	surface := m.newModalSurface(w, h)
	title := "ports.title"
	if p.startConflict != nil {
		title = "ports.startConflict.title"
	} else if p.kind == "keepalive" {
		title = "settings.keepAliveRestartTitle"
	} else if p.kind == "activation" {
		title = "terminal.activationTitle"
	} else if access {
		title = "access." + p.kind + "Title"
	} else if p.kind != "" {
		title = "network." + p.kind + "Config.title"
	}
	if access {
		if p.step == "edit" {
			subtitle = ""
		}
		accessHeader(surface, m.tr(title), subtitle, inset)
	} else {
		surface.Put(inset, 1, layout.Crop(m.tr(title), inner))
		if bodyY == 5 {
			surface.Put(inset, 2, theme.Render(subtitle, theme.Muted, modalBackground, false))
			surface.Divider(3)
		}
	}
	var hits []layout.Region
	for i, line := range strings.Split(p.viewport.View(), "\n") {
		if i >= bodyH {
			break
		}
		surface.Put(inset, i+bodyY, layout.Pad(line, inner))
	}
	body := surface.Screen(layout.Region{X: inset, Y: bodyY, W: inner, H: bodyH})
	p.bodyBounds = body
	screenBodyHit := func(hit layout.Region) (layout.Region, bool) {
		hit.X += body.X
		hit.Y += body.Y - p.viewport.YOffset()
		if clipped, ok := layout.Clip(hit, body.X, body.Y, body.W, body.H); ok {
			return clipped, true
		}
		return layout.Region{}, false
	}
	p.access.bindMenu.bounds, _ = screenBodyHit(doc.optionList)
	for _, hit := range doc.targets {
		if clipped, ok := screenBodyHit(hit); ok {
			hits = append(hits, clipped)
		} else if hit.Tooltip.Owner != "" && hit.Tooltip.Owner == p.focus {
			m.tooltip.offscreen = hit
		}
	}
	for i, line := range errors {
		surface.Put(inset, errorY+i, theme.Render(layout.Pad(line, inner), theme.Error, modalBackground, false))
	}
	surface.Divider(footerY - 1)
	hits = append(hits, surface.PutBlock(inset, footerY, footer)...)
	if len(doc.lines) > bodyH {
		surface.Put(w-inset, bodyY+bodyH-1, theme.Render("↕", theme.Info, modalBackground, false))
	}
	return surface.Render(base), hits
}
