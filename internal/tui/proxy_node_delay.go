package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

type proxyDelayBackend interface {
	NewProxyDelaySession(context.Context) *app.ProxyDelayScheduler
}

type proxyLatencyState struct {
	session     *app.ProxyDelayScheduler
	directory   *app.ProxyDelayDirectory
	wait        *proxyDelayWait
	running     int
	obsolete    bool
	runs        map[app.ProxyDelayRunID]proxyLatencyRun
	groups      map[string]proxyLatencyGroup
	interactive map[app.ProxyDelayKey]app.ProxyDelayRunID
	pending     map[app.ProxyDelayKey]proxyDelayPending
	samples     map[app.ProxyDelayKey]proxyMeasurement
}

type proxyDelayPending struct {
	states  map[app.ProxyDelayRunID]app.ProxyDelayState
	running int
}

type proxyLatencyRun struct {
	group string
	key   app.ProxyDelayKey
}

type proxyLatencyGroup struct {
	id                 app.ProxyDelayRunID
	completed, total   int
	timeouts, failures int
	testing, canceled  bool
}

type proxyMeasurement struct {
	result controller.ProxyDelay
	last   controller.ProxyDelay
	run    app.ProxyDelayRunID
}

type proxyDelayWait struct {
	cancel context.CancelFunc
}

type proxyDelayWakeMsg struct {
	session *app.ProxyDelayScheduler
	wait    *proxyDelayWait
}

type proxyTestCanceledExpiredMsg struct {
	group string
	id    app.ProxyDelayRunID
}

func (m *Model) proxyTestable(group, node string) bool {
	if m.proxies.latency.obsolete || m.snapshot.ProxyMembersDiagnostic != nil {
		return false
	}
	if directory := m.proxies.latency.directory; directory != nil {
		_, ok := directory.Target(group, node)
		return ok
	}
	return m.proxyRoute(group, node).testable
}

func (m *Model) proxyTestsRunning() bool {
	return m.page == "proxies" && !m.quitting && m.proxies.latency.running > 0
}

func (m *Model) proxyGroupTesting(group string) bool {
	return m.proxies.latency.groups[group].testing
}

func (m *Model) syncProxyDelayDirectory() tea.Cmd {
	p := &m.proxies.latency
	if p.directory != nil || p.obsolete || m.page != "proxies" || m.quitting || m.proxiesDirect() || !m.proxiesReady() {
		return nil
	}
	p.directory = app.NewProxyDelayDirectory(m.snapshot)
	if p.directory.Complete() {
		for key := range p.samples {
			if !p.directory.Contains(key) {
				delete(p.samples, key)
			}
		}
	}
	if p.session != nil {
		directory := p.directory
		p.session.Invalidate(func(target app.ProxyDelayTarget) bool {
			return !directory.Contains(target.Key())
		})
		return m.applyProxyDelayUpdates(p.session.Updates())
	}
	return nil
}

func (m *Model) stopProxyTests() {
	p := &m.proxies.latency
	if p.session != nil && len(p.runs) > 0 {
		for id := range p.runs {
			p.session.Cancel(id)
		}
		p.session.Updates()
	}
	p.runs, p.groups, p.pending, p.interactive = nil, nil, nil, nil
	p.running = 0
	p.stopWait()
}

func (m *Model) closeProxyTests() {
	m.stopProxyTests()
	if session := m.proxies.latency.session; session != nil {
		session.Close()
	}
}

func (m *Model) proxyDelayTarget(group, node string) (app.ProxyDelayTarget, bool) {
	if directory := m.proxies.latency.directory; directory != nil {
		return directory.Target(group, node)
	}
	return app.ProxyDelayTarget{}, false
}

func (m *Model) proxyNodeTestState(group, node string) string {
	target, ok := m.proxyDelayTarget(group, node)
	if !ok {
		return ""
	}
	pending := m.proxies.latency.pending[target.Key()]
	if pending.running > 0 {
		return "testing"
	}
	if len(pending.states) > 0 {
		return "queued"
	}
	return ""
}

func (m *Model) proxyDelay(group, node string) proxyMeasurement {
	directory := m.proxies.latency.directory
	if m.snapshot.ProxyMembersDiagnostic != nil || directory != nil && !directory.Complete() {
		return proxyMeasurement{}
	}
	if target, ok := m.proxyDelayTarget(group, node); ok {
		if sample, found := m.proxies.latency.samples[target.Key()]; found {
			return sample
		}
	}
	return m.proxyDelayHistory(group, node)
}

func (m *Model) proxyDelayHistory(group, node string) proxyMeasurement {
	member, _ := m.proxyMember(group, node)
	history := member.Proxy.History
	// The core history for a group does not identify the path it measured.
	if member.Proxy.IsGroup() || len(history) == 0 {
		return proxyMeasurement{}
	}
	latest := history[len(history)-1]
	sample := proxyMeasurement{result: controller.ProxyDelay{State: "failed", Delay: latest.Delay, Time: latest.Time}}
	if latest.Delay > 0 {
		sample.result.State = "success"
	}
	for i := len(history) - 1; i >= 0; i-- {
		if observed := history[i]; observed.Delay > 0 {
			sample.last = controller.ProxyDelay{State: "success", Delay: observed.Delay, Time: observed.Time}
			break
		}
	}
	return sample
}

func (m *Model) testProxyNode(group, node string) tea.Cmd {
	if m.page != "proxies" || m.proxiesDirect() || !m.proxiesReady() || m.busy || m.quitting {
		return nil
	}
	if _, ok := m.backend.(proxyDelayBackend); !ok {
		return nil
	}
	directoryUpdate := m.syncProxyDelayDirectory()
	target, ok := m.proxyDelayTarget(group, node)
	if !ok || m.proxies.latency.interactive[target.Key()] != 0 {
		return directoryUpdate
	}
	return tea.Batch(directoryUpdate, m.startProxyDelay("", []app.ProxyDelayTarget{target}, true))
}

func (m *Model) testProxyGroup() tea.Cmd {
	if m.page != "proxies" || m.proxiesDirect() || !m.proxiesReady() || m.busy || m.quitting {
		return nil
	}
	if _, ok := m.backend.(proxyDelayBackend); !ok {
		return nil
	}
	gi, group, _, ok := m.proxyAtFocus()
	if !ok {
		return nil
	}
	p := &m.proxies.latency
	if run := p.groups[group.Name]; run.testing {
		p.session.Cancel(run.id)
		return m.applyProxyDelayUpdates(p.session.Updates())
	}
	directoryUpdate := m.syncProxyDelayDirectory()
	if p.directory == nil {
		return directoryUpdate
	}
	targets := p.directory.Group(group.Name)
	if len(targets) == 0 {
		return directoryUpdate
	}
	if !m.proxyGroupExpanded(group.Name) {
		m.openRootProxyGroup(gi)
	}
	return tea.Batch(directoryUpdate, m.startProxyDelay(group.Name, targets, false))
}

func (m *Model) startProxyDelay(group string, targets []app.ProxyDelayTarget, interactive bool) tea.Cmd {
	p := &m.proxies.latency
	if p.session == nil {
		p.session = m.backend.(proxyDelayBackend).NewProxyDelaySession(m.ctx)
	}
	id, err := p.session.Start(targets, interactive)
	if err != nil {
		m.reportProxyDelayError(err)
		return nil
	}
	if p.runs == nil {
		p.runs = make(map[app.ProxyDelayRunID]proxyLatencyRun)
		p.groups = make(map[string]proxyLatencyGroup)
		p.interactive = make(map[app.ProxyDelayKey]app.ProxyDelayRunID)
		p.pending = make(map[app.ProxyDelayKey]proxyDelayPending)
	}
	if interactive {
		key := targets[0].Key()
		p.runs[id] = proxyLatencyRun{key: key}
		p.interactive[key] = id
	} else {
		p.runs[id] = proxyLatencyRun{group: group}
		p.groups[group] = proxyLatencyGroup{id: id, total: len(targets), testing: true}
	}
	return tea.Batch(m.applyProxyDelayUpdates(p.session.Updates()), m.waitProxyDelay())
}

func (p *proxyLatencyState) stopWait() {
	if p.wait != nil {
		p.wait.cancel()
		p.wait = nil
	}
}

func (m *Model) waitProxyDelay() tea.Cmd {
	p := &m.proxies.latency
	if p.wait != nil || len(p.runs) == 0 {
		return nil
	}
	ctx, cancel := context.WithCancel(m.ctx)
	p.wait = &proxyDelayWait{cancel}
	wait, session := p.wait, p.session
	return func() tea.Msg {
		select {
		case <-ctx.Done():
			return nil
		case _, ok := <-session.Wake():
			if !ok {
				return nil
			}
		}
		// Coalesce fast node results into one terminal update without moving the
		// sort order or delaying admission and the initial progress indicator.
		timer := time.NewTimer(45 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
		case <-timer.C:
		}
		// A replaced waiter may already have consumed a wake for the next run.
		return proxyDelayWakeMsg{session, wait}
	}
}

func (m *Model) acceptProxyDelayWake(msg proxyDelayWakeMsg) tea.Cmd {
	p := &m.proxies.latency
	if p.session != msg.session {
		return nil
	}
	if p.wait == msg.wait {
		p.stopWait()
	}
	return tea.Batch(m.applyProxyDelayUpdates(p.session.Updates()), m.waitProxyDelay())
}

func (m *Model) applyProxyDelayUpdates(updates []app.ProxyDelayRunUpdate) tea.Cmd {
	p := &m.proxies.latency
	var cmds []tea.Cmd
	var controllerErr error
	refreshNeeded := false
	for _, update := range updates {
		run, ok := p.runs[update.ID]
		if !ok {
			continue
		}
		group := p.groups[run.group]
		canceled := 0
		for _, target := range update.Targets {
			m.applyProxyDelayTarget(update.ID, target)
			switch target.State {
			case app.ProxyDelayTimeout:
				group.timeouts++
			case app.ProxyDelayFailed:
				group.failures++
			case app.ProxyDelayCancelled:
				canceled++
				if target.Err != nil && !errors.Is(target.Err, context.Canceled) {
					refreshNeeded = true
				}
			}
		}
		if update.Err != nil {
			controllerErr = update.Err
		}
		if run.group != "" {
			group.total = update.Total
			if update.Cancelled {
				// Completion immediately before cancellation can be coalesced
				// with the newly canceled targets in this update.
				group.completed = max(group.completed, update.Completed-canceled)
			} else {
				group.completed = update.Completed
			}
			group.testing, group.canceled = !update.Done, update.Cancelled && update.Err == nil
			p.groups[run.group] = group
			if group.canceled {
				name, id := run.group, update.ID
				cmds = append(cmds, tea.Tick(2*time.Second, func(time.Time) tea.Msg {
					return proxyTestCanceledExpiredMsg{group: name, id: id}
				}))
			} else if update.Done && update.Err == nil {
				m.notifyProxyTestIssues(run.group, group)
			}
		}
		if update.Done {
			delete(p.runs, update.ID)
			if run.group == "" {
				delete(p.interactive, run.key)
			}
		}
	}
	if len(p.runs) == 0 {
		p.stopWait()
	}
	if controllerErr != nil {
		m.reportProxyDelayError(controllerErr)
		refreshNeeded = true
	}
	if refreshNeeded {
		if m.statusCancel == nil && !m.busy {
			cmds = append(cmds, m.refreshCoreStatus())
		} else {
			m.runtime.refreshNeeded = true
		}
	}
	return tea.Batch(cmds...)
}

func (m *Model) applyProxyDelayTarget(id app.ProxyDelayRunID, update app.ProxyDelayTargetUpdate) {
	p := &m.proxies.latency
	key := update.Target.Key()
	pending := p.pending[key]
	previouslyRunning := pending.states[id] == app.ProxyDelayRunning
	if previouslyRunning {
		pending.running--
		p.running--
	}
	switch update.State {
	case app.ProxyDelayQueued, app.ProxyDelayRunning:
		if pending.states == nil {
			pending.states = make(map[app.ProxyDelayRunID]app.ProxyDelayState)
		}
		pending.states[id] = update.State
		if update.State == app.ProxyDelayRunning {
			pending.running++
			p.running++
		}
		p.pending[key] = pending
		return
	default:
		delete(pending.states, id)
		if len(pending.states) == 0 {
			delete(p.pending, key)
		} else {
			p.pending[key] = pending
		}
	}
	if p.directory == nil || !p.directory.Contains(key) {
		return
	}
	result := update.Result
	switch update.State {
	case app.ProxyDelaySuccess:
		result.State = "success"
	case app.ProxyDelayTimeout:
		result.State = "timeout"
	case app.ProxyDelayFailed:
		result.State = "failed"
	case app.ProxyDelayError:
		result.State = "error"
	default:
		// Cancellation and obsolete targets do not replace a sample.
		return
	}
	if p.samples == nil {
		p.samples = make(map[app.ProxyDelayKey]proxyMeasurement)
	}
	sample := p.samples[key]
	if !result.Time.IsZero() && result.Time.Before(sample.result.Time) ||
		id < sample.run && (result.Time.IsZero() || result.Time.Equal(sample.result.Time)) {
		return
	}
	if sample.last.Delay == 0 {
		sample.last = m.proxyDelayHistory(update.Target.Group, update.Target.Name).last
	}
	if result.State == "success" {
		sample.last = result
	}
	sample.result, sample.run = result, id
	p.samples[key] = sample
}

func (m *Model) expireProxyTestCanceled(msg proxyTestCanceledExpiredMsg) {
	p := &m.proxies.latency
	if group := p.groups[msg.group]; group.id == msg.id && group.canceled {
		delete(p.groups, msg.group)
	}
}

func (m *Model) reportProxyDelayError(err error) {
	n := &m.notification
	key := "proxy.test.error"
	index := slices.IndexFunc(n.items, func(item notificationItem) bool { return item.Key == key })
	n.nextOperation++
	n.publish(notificationItem{
		Operation: n.nextOperation, Key: key, Page: "proxies", Kind: "error",
		Message: m.localizeError(err), remaining: 4 * time.Second,
	}, index)
}

func (m *Model) notifyProxyTestIssues(name string, group proxyLatencyGroup) {
	key := notificationKey("proxy.group-test", m.snapshot.Applied+"\x00"+name)
	n := &m.notification
	index := slices.IndexFunc(n.items, func(item notificationItem) bool { return item.Key == key })
	if group.total == 0 || group.timeouts+group.failures != group.total {
		if index >= 0 {
			m.dismissNotificationID(n.items[index].ID)
		}
		return
	}
	var issues []string
	if group.timeouts > 0 {
		issues = append(issues, m.tr("proxies.test.timeouts", group.timeouts))
	}
	if group.failures > 0 {
		issues = append(issues, m.tr("proxies.test.failures", group.failures))
	}
	n.nextOperation++
	n.publish(notificationItem{
		Operation: n.nextOperation, Key: key, Page: "proxies", Kind: "info", groupTestIssues: true,
		Message:   m.tr("proxies.test.no_latency", layout.Clean(name)) + "\n" + strings.Join(issues, " · "),
		remaining: 4 * time.Second,
	}, index)
}
