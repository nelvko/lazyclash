package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	rulepage "github.com/nelvko/lazyclash/internal/tui/pages/rules"
)

func (m *Model) rulesView() rulepage.View {
	o := m.dashboardOptions()
	g := dashboardGeometry(o)
	return m.ruleFrame(g.width, g.height, o.BodyTopRows)
}

func (m *Model) ruleFrame(width, height, fixedRows int) rulepage.View {
	empty, known := m.coreEmptyState()
	return rulepage.View{
		Model: &m.rules, Locale: m.locale, Controls: m.searchControls(),
		Width: width, Height: height, FixedRows: fixedRows,
		Idle: m.coreListIdle(), Busy: m.busy, Quitting: m.quitting,
		CoreEmpty: empty, HasCoreEmpty: known,
		CanOpenProxy: func(name string) bool {
			_, ok := m.ruleProxyGroup(name)
			return ok
		},
	}
}

func (m *Model) rulesVisible() bool {
	return m.page == "rules" && !m.providers.open && !m.busy && !m.quitting && !m.ports.open && !m.wizard.open && !m.wizard.networkOpen && m.form == "" && m.ctx.Err() == nil
}

func (m *Model) syncRules() tea.Cmd {
	if !m.rulesVisible() {
		m.rules.Stop()
		return nil
	}
	return m.rules.Sync(m.ctx, rulepage.SourceOf(m.snapshot), m.backend.Rules)
}

func (m *Model) acceptRules(result rulepage.ReadResult) bool {
	if !m.rules.Accept(result, rulepage.SourceOf(m.snapshot)) {
		return false
	}
	m.reconcileRules()
	return true
}

func (m *Model) reconcileRules() {
	id, moved := m.rules.Reconcile(m.coreListIdle())
	if m.page != "rules" || !strings.HasPrefix(m.focus, "rule.") {
		return
	}
	previous := m.focus
	if id == "" {
		m.focus = "content"
		return
	}
	m.focus = id
	if previous != id || moved {
		m.revealRule()
	}
}

func (m *Model) revealRule() {
	if hit, ok := m.rulesView().SelectedRegion(); ok {
		m.revealBodyTarget(hit)
	}
}

func (m *Model) applyRuleAction(action rulepage.Action) tea.Cmd {
	switch {
	case action.Providers:
		return m.openProviders(providerRules)
	case action.ProxyRule != "":
		m.openRuleProxy(action.ProxyRule)
	case action.Retry:
		m.rules.ResetRead()
		return m.syncRules()
	case action.Cycle != 0:
		m.cycleFocus(action.Cycle)
	}
	if action.Focus != "" {
		m.focus = action.Focus
	}
	if action.Top {
		m.scroll = 0
	}
	if action.Reconcile {
		m.reconcileRules()
	}
	if action.Reveal {
		m.revealRule()
	}
	return action.Cmd
}

func (m *Model) selectRule(id string) (controller.Rule, bool) {
	rule, ok := m.rules.Select(id, m.coreListIdle())
	if ok {
		m.focus = rulepage.ID(rule)
	}
	return rule, ok
}
func (m *Model) ruleProxyGroup(name string) (int, bool) {
	if name == "" || m.busy || m.quitting || m.proxiesDirect() || !m.proxiesReady() {
		return 0, false
	}
	index, _, found := m.proxyGroup(name)
	return index, found
}

func (m *Model) openRuleProxy(ruleID string) {
	rule, found := m.selectRule(ruleID)
	if !found {
		return
	}
	index, found := m.ruleProxyGroup(rule.Proxy)
	if !found {
		return
	}
	m.browsePage("proxies")
	m.closeAllProxySearches()
	if !m.proxyGroupInMode(rule.Proxy) {
		// A rule link starts its own reference path. Esc returns to the
		// directory in this mode, even if a different child was open before.
		directory := m.proxyLocation()
		if len(m.proxies.history) > 0 {
			directory = m.proxies.history[0]
		} else if state := m.pageViews["proxies"]; state.focus != "" {
			directory.focus, directory.identity, directory.scroll = state.focus, state, state.scroll
		}
		directory.ruleLinkReturn = true
		m.proxies.history = []proxyLocation{directory}
	} else {
		m.proxies.history = nil
	}
	m.locateProxyGroup(index)
}
