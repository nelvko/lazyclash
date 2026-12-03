package tui

import (
	"fmt"
	"strings"
	"testing"

	"charm.land/bubbles/v2/spinner"
	"github.com/charmbracelet/x/ansi"
)

func visibleLatencyLabel(t *testing.T, m Model, id string) string {
	t.Helper()
	hit := findTarget(t, m, id)
	line := strings.Split(m.screen, "\n")[hit.Y]
	return ansi.Strip(ansi.Cut(line, hit.X, hit.X+hit.W))
}

func TestProxyLatencySpinnerStopsWithIndividualRequestAndIgnoresOldRun(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	defer func() { m.stopProxyTests() }()
	const delay = "proxies.delay.0.1"

	idleID := m.latencySpinner.ID()
	m, cmd := click(m, findTarget(t, m, delay))
	if cmd == nil || m.latencySpinner.ID() == idleID || !m.proxyTestsRunning() {
		t.Fatal("clicking a node delay did not start a new spinner run")
	}
	initial := visibleLatencyLabel(t, m, delay)
	m, cmd = update(m, m.latencySpinner.Tick())
	advanced := visibleLatencyLabel(t, m, delay)
	if cmd == nil || advanced == initial || advanced != m.latencySpinner.View() {
		t.Fatalf("live test did not repaint and schedule another frame: %q -> %q", initial, advanced)
	}
	stale, ok := cmd().(spinner.TickMsg)
	if !ok || stale.ID != m.latencySpinner.ID() {
		t.Fatalf("next frame command did not belong to the active proxy spinner: %+v", stale)
	}

	spinnerHit := findTarget(t, m, delay)
	m, _ = update(m, proxyNodeTestMessage(t, m, "PROXY", "HK 01", 57))
	if m.proxyTestsRunning() || visibleLatencyLabel(t, m, delay) != "57" {
		t.Fatal("completion did not replace the spinner with the measured delay")
	}
	firstResultHit := findTarget(t, m, delay)
	if m.focus != delay || firstResultHit.X+firstResultHit.W-1 != spinnerHit.X {
		t.Fatalf("completion changed focus or displaced the last digit: focus=%s spinner=%+v result=%+v", m.focus, spinnerHit, firstResultHit)
	}
	m, cmd = update(m, stale)
	if cmd != nil || visibleLatencyLabel(t, m, delay) != "57" {
		t.Fatal("a tick after completion resumed the animation")
	}

	m, cmd = click(m, findTarget(t, m, delay))
	if cmd == nil || m.latencySpinner.ID() == stale.ID || !m.proxyTestsRunning() {
		t.Fatal("retest did not start an independent spinner run")
	}
	initial = visibleLatencyLabel(t, m, delay)
	m, _ = update(m, stale)
	if got := visibleLatencyLabel(t, m, delay); got != initial || got != m.latencySpinner.View() {
		t.Fatalf("tick from the previous run advanced the new spinner: %q -> %q", initial, got)
	}
	m, _ = update(m, proxyNodeTestMessage(t, m, "PROXY", "HK 01", 427))
	secondResultHit := findTarget(t, m, delay)
	if visibleLatencyLabel(t, m, delay) != "427" || m.focus != delay || secondResultHit.X != firstResultHit.X-1 ||
		secondResultHit.X+secondResultHit.W-1 != spinnerHit.X {
		t.Fatalf("a longer result did not extend left from the spinner: focus=%s spinner=%+v first=%+v second=%+v", m.focus, spinnerHit, firstResultHit, secondResultHit)
	}
}

func TestProxyLatencyGroupSharesSpinnerAndStopsOnCancel(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	defer func() { m.stopProxyTests() }()

	m, cmd := update(m, key("T"))
	if cmd == nil || !m.proxies.testing || !m.proxyTestsRunning() {
		t.Fatal("group test did not start")
	}
	if len(m.proxies.queue) == 0 {
		t.Fatal("group test did not leave any queued nodes")
	}
	queued := m.proxies.queue[0]
	queuedID := fmt.Sprintf("proxies.delay.0.%d", indexOf(m.snapshot.Groups[0].All, queued.node))
	initial := visibleLatencyLabel(t, m, "proxies.delay.0.0")
	m, cmd = update(m, m.latencySpinner.Tick())
	first := visibleLatencyLabel(t, m, "proxies.delay.0.0")
	second := visibleLatencyLabel(t, m, "proxies.delay.0.1")
	queuedFrame := visibleLatencyLabel(t, m, queuedID)
	if cmd == nil || first == initial || first != second || first != queuedFrame || first != m.latencySpinner.View() {
		t.Fatalf("testing and queued nodes did not share the advanced frame: initial=%q first=%q second=%q queued=%q", initial, first, second, queuedFrame)
	}
	queuedHit := findTarget(t, m, queuedID)
	activeHit := findTarget(t, m, "proxies.delay.0.0")
	before := themeViewCells(m)
	expectThemeColor(t, "queued spinner", before.CellAt(queuedHit.X, queuedHit.Y).Style.Fg, muted)
	expectThemeColor(t, "active spinner", before.CellAt(activeHit.X, activeHit.Y).Style.Fg, proxyNodeEmphasizedBlue)
	m, _ = update(m, proxyTestMessage(m, "PROXY", "AUTO", 57))
	if !m.proxies.inflight[proxyResultKey(queued.group, queued.node)] ||
		visibleLatencyLabel(t, m, queuedID) != queuedFrame || findTarget(t, m, queuedID) != queuedHit {
		t.Fatal("queued node changed its spinner frame or position when its test started")
	}
	after := themeViewCells(m)
	expectThemeColor(t, "spinner for newly active node", after.CellAt(queuedHit.X, queuedHit.Y).Style.Fg, proxyNodeEmphasizedBlue)

	oldTick := m.latencySpinner.Tick()
	m, _ = update(m, key("T"))
	if m.proxies.testing || m.proxyTestsRunning() {
		t.Fatal("cancel did not stop group measurements")
	}
	m, cmd = update(m, oldTick)
	if cmd != nil || visibleLatencyLabel(t, m, queuedID) != strings.Repeat(" ", findTarget(t, m, queuedID).W) {
		t.Fatal("formerly active nodes still animated after group cancellation")
	}
}
