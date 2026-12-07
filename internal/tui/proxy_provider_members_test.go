package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

func TestProxyProviderMemberCardShowsMetadataAndTestsItsNode(t *testing.T) {
	for _, width := range []int{160, 80} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m, original := proxiesModel(t, width, 40)
			backend := &proxyNodeDelayFixture{proxiesPTYBackend: original}
			m.backend = backend
			const group, node = "PROXY", "台湾 / 01"
			m.snapshot.Groups[0].All[1] = node
			m.snapshot.ProxyMembers = controller.ProxyMembers{group: {
				node: {Provider: "remote", Proxy: controller.Proxy{
					Name: node, Type: "WireGuard", UDP: true,
					History: []controller.ProxyHistory{{Time: time.Now(), Delay: 42}},
				}},
			}}
			prepareProxyTestDirectory(&m)
			m.proxies.search.SetValue("wireguard")
			matches := m.proxyMembers(m.snapshot.Groups[0])
			if len(matches) != 1 || matches[0] != 1 {
				t.Fatalf("provider protocol search matched %v", matches)
			}
			m.proxies.search.Reset()
			m.layout()
			card := ansi.Strip(strings.Join(m.proxyNode(0, 1, 45).Lines, "\n"))
			for _, want := range []string{"WireGuard · UDP", " 42   "} {
				if !strings.Contains(card, want) {
					t.Fatalf("provider card missing %q: %q", want, card)
				}
			}
			const delayID = "proxies.delay.0.1"
			if got := m.restoredContentFocus(pageViewState{group: group, node: node, focus: delayID}); got != delayID {
				t.Fatalf("provider delay focus restored to %q", got)
			}
			m, cmd := click(m, findTarget(t, m, delayID))
			defer m.stopProxyTests()
			if cmd == nil {
				t.Fatal("provider test did not start")
			}
			completeProxyNodeFixture(t, &m, backend)
			if len(backend.calls) != 1 || backend.calls[0].group != group || backend.calls[0].node != node || backend.selections != 0 {
				t.Fatalf("unexpected provider actions: %+v, selections=%d", backend.calls, backend.selections)
			}
			if result := m.proxyDelay(group, node).result; result.State != "success" || result.Delay != 57 {
				t.Fatalf("provider measurement was not displayed: %+v", result)
			}
		})
	}
}

func TestProxyProviderMemberDoesNotInheritSameNameGroupOrItsMeasurements(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	const group, node = "PROXY", "AUTO"
	member := controller.ProxyMember{Provider: "first", Proxy: controller.Proxy{Name: node, Type: "Trojan"}}
	m.snapshot.ProxyMembers = controller.ProxyMembers{group: {node: member}}
	if _, found := m.proxyReference(group, node); found {
		t.Fatal("provider member inherited the top-level group's reference")
	}
	if _, found := m.proxyReference("GLOBAL", node); !found {
		t.Fatal("provider member displaced a reference in another group")
	}
	if got := m.restoredContentFocus(pageViewState{group: group, node: node, focus: "proxies.reference.0.0"}); got != "node.0.0" {
		t.Fatalf("obsolete reference focus restored to %q", got)
	}
	prepareProxyTestDirectory(&m)
	path := m.proxyPathKey(group, node)
	nestedPath := m.proxyPathKey("ChatGPT", group)
	setProxyTestMeasurement(t, &m, group, node, controller.ProxyDelay{State: "success", Delay: 30})
	if m.testProxyNode(group, node) == nil {
		t.Fatal("provider member was not independently testable")
	}
	defer m.stopProxyTests()
	late := proxyNodeTestResult(t, &m, group, node, 70)
	member.Provider = "second"
	m.snapshot.ProxyMembers[group][node] = member
	prepareProxyTestDirectory(&m)
	if m.proxyPathKey(group, node) == path || m.proxyPathKey("ChatGPT", group) == nestedPath {
		t.Fatal("source change did not invalidate both direct and indirect routes")
	}
	m.applyProxyDelayUpdates([]app.ProxyDelayRunUpdate{late})
	if result := m.proxyDelay(group, node).result; result.State != "" {
		t.Fatalf("an old provider's result reached a same-name node: %+v", result)
	}
}

func TestProxyProviderGroupTestsEachResolvedNameOnce(t *testing.T) {
	m, original := proxiesModel(t, 160, 40)
	backend := &proxyNodeDelayFixture{proxiesPTYBackend: original}
	m.backend = backend
	const group, node = "PROXY", "Provider node"
	m.snapshot.Groups[0].All = []string{node, node, "HK 01"}
	m.snapshot.ProxyMembers = controller.ProxyMembers{group: {
		node:    {Provider: "remote", Proxy: controller.Proxy{Name: node, Type: "Trojan"}},
		"HK 01": {},
	}}
	prepareProxyTestDirectory(&m)
	cmd := m.testProxyGroup()
	defer m.stopProxyTests()
	if cmd == nil || m.proxies.latency.groups[group].total != 1 {
		t.Fatal("batch did not schedule just the resolved provider node")
	}
	completeProxyNodeFixture(t, &m, backend)
	if len(backend.calls) != 1 || backend.calls[0].group != group || backend.calls[0].node != node {
		t.Fatalf("batch requested unexpected nodes: %+v", backend.calls)
	}
	if m.proxyGroupTesting(group) || m.proxyDelay(group, node).result.Delay != 57 {
		t.Fatal("the batch did not finish with the provider measurement")
	}
}
