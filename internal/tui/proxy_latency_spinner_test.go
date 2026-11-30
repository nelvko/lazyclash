package tui

import (
	"strings"
	"testing"

	"charm.land/bubbles/v2/spinner"
	"github.com/charmbracelet/x/ansi"
)

func visibleProxyDelay(t *testing.T, m Model, id string) string {
	t.Helper()
	hit := findTarget(t, m, id)
	line := strings.Split(m.screen, "\n")[hit.Y]
	return ansi.Strip(ansi.Cut(line, hit.X, hit.X+hit.W))
}

func TestProxyLatencySpinnerStopsWithIndividualRequestAndIgnoresOldRun(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	defer func() { m.stopProxyTests() }()
	const delay = "proxies.delay.0.1"

	idleID := m.proxies.spinner.ID()
	m, cmd := click(m, findTarget(t, m, delay))
	if cmd == nil || m.proxies.spinner.ID() == idleID || !m.proxyTestsRunning() {
		t.Fatal("clicking a node delay did not start a new spinner run")
	}
	initial := visibleProxyDelay(t, m, delay)
	m, cmd = update(m, m.proxies.spinner.Tick())
	advanced := visibleProxyDelay(t, m, delay)
	if cmd == nil || advanced == initial || advanced != m.proxies.spinner.View() {
		t.Fatalf("live test did not repaint and schedule another frame: %q -> %q", initial, advanced)
	}
	stale, ok := cmd().(spinner.TickMsg)
	if !ok || stale.ID != m.proxies.spinner.ID() {
		t.Fatalf("next frame command did not belong to the active proxy spinner: %+v", stale)
	}

	m, _ = update(m, proxyNodeTestMessage(t, m, "PROXY", "HK 01", 57))
	if m.proxyTestsRunning() || visibleProxyDelay(t, m, delay) != "57 ms" {
		t.Fatal("completion did not replace the spinner with the measured delay")
	}
	m, cmd = update(m, stale)
	if cmd != nil || visibleProxyDelay(t, m, delay) != "57 ms" {
		t.Fatal("a tick after completion resumed the animation")
	}

	m, cmd = click(m, findTarget(t, m, delay))
	if cmd == nil || m.proxies.spinner.ID() == stale.ID || !m.proxyTestsRunning() {
		t.Fatal("retest did not start an independent spinner run")
	}
	initial = visibleProxyDelay(t, m, delay)
	m, _ = update(m, stale)
	if got := visibleProxyDelay(t, m, delay); got != initial || got != m.proxies.spinner.View() {
		t.Fatalf("tick from the previous run advanced the new spinner: %q -> %q", initial, got)
	}
}

func TestProxyLatencyGroupSharesSpinnerAndStopsOnCancel(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	defer func() { m.stopProxyTests() }()

	m, cmd := update(m, key("t"))
	if cmd == nil || !m.proxies.testing || !m.proxyTestsRunning() {
		t.Fatal("group test did not start")
	}
	initial := visibleProxyDelay(t, m, "proxies.delay.0.0")
	m, cmd = update(m, m.proxies.spinner.Tick())
	first := visibleProxyDelay(t, m, "proxies.delay.0.0")
	second := visibleProxyDelay(t, m, "proxies.delay.0.1")
	if cmd == nil || first == initial || first != second || first != m.proxies.spinner.View() {
		t.Fatalf("testing nodes did not share the advanced frame: initial=%q first=%q second=%q", initial, first, second)
	}

	oldTick := m.proxies.spinner.Tick()
	m, _ = update(m, key("t"))
	if m.proxies.testing || m.proxyTestsRunning() {
		t.Fatal("cancel did not stop group measurements")
	}
	m, cmd = update(m, oldTick)
	if cmd != nil || visibleProxyDelay(t, m, "proxies.delay.0.0") != iconTestAll {
		t.Fatal("formerly active nodes still animated after group cancellation")
	}
}
