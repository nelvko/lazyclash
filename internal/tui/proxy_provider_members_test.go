package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

func TestProxyProviderMemberCardShowsMetadataAndTestsItsNode(t *testing.T) {
	for _, width := range []int{160, 80} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m, original := proxiesModel(t, width, 40)
			backend := &proxyNodeDelayFixture{proxiesPTYBackend: original}
			m.backend = backend
			const group, node = "PROXY", "台湾 / 01"
			m.snapshot.Groups[0].All[1] = node
			m.snapshot.ProxyMembers = mihomo.ProxyMembers{group: {
				node: {Provider: "remote", Proxy: mihomo.Proxy{
					Name: node, Type: "WireGuard", UDP: true,
					History: []mihomo.ProxyHistory{{Time: time.Now(), Delay: 42}},
				}},
			}}
			m.proxies.search.SetValue("wireguard")
			matches := m.proxyMembers(m.snapshot.Groups[0])
			if len(matches) != 1 || matches[0] != 1 {
				t.Fatalf("provider protocol search matched %v", matches)
			}
			m.proxies.search.Reset()
			m.layout()
			card := ansi.Strip(strings.Join(m.proxyNode(0, 1, 45).lines, "\n"))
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
			m, _ = update(m, runProxyNodeDelayCommand(t, cmd))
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
	member := mihomo.ProxyMember{Provider: "first", Proxy: mihomo.Proxy{Name: node, Type: "Trojan"}}
	m.snapshot.ProxyMembers = mihomo.ProxyMembers{group: {node: member}}
	if _, found := m.proxyReference(group, node); found {
		t.Fatal("provider member inherited the top-level group's reference")
	}
	if _, found := m.proxyReference("GLOBAL", node); !found {
		t.Fatal("provider member displaced a reference in another group")
	}
	if got := m.restoredContentFocus(pageViewState{group: group, node: node, focus: "proxies.reference.0.0"}); got != "node.0.0" {
		t.Fatalf("obsolete reference focus restored to %q", got)
	}
	key := proxyResultKey(group, node)
	path := m.proxyPathKey(group, node)
	nestedPath := m.proxyPathKey("ChatGPT", group)
	m.proxies.results[key] = proxyMeasurement{result: mihomo.ProxyDelay{State: "success", Delay: 30}, path: path}
	if m.testProxyNode(group, node) == nil {
		t.Fatal("provider member was not independently testable")
	}
	defer m.stopProxyTests()
	late := proxyNodeTestMessage(t, m, group, node, 70)
	member.Provider = "second"
	m.snapshot.ProxyMembers[group][node] = member
	m.syncProxies()
	if m.proxyPathKey(group, node) == path || m.proxyPathKey("ChatGPT", group) == nestedPath {
		t.Fatal("source change did not invalidate both direct and indirect routes")
	}
	m, _ = update(m, late)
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
	m.snapshot.ProxyMembers = mihomo.ProxyMembers{group: {
		node:    {Provider: "remote", Proxy: mihomo.Proxy{Name: node, Type: "Trojan"}},
		"HK 01": {},
	}}
	cmd := m.testProxyGroup()
	defer m.stopProxyTests()
	if cmd == nil || m.proxies.total != 1 || len(m.proxies.inflight) != 1 || len(m.proxies.queue) != 0 {
		t.Fatalf("batch did not schedule just the resolved provider node: %+v", m.proxies)
	}
	msg, ok := cmd().(proxyDelayMsg)
	if !ok || len(backend.calls) != 1 || backend.calls[0].group != group || backend.calls[0].node != node {
		t.Fatalf("batch requested unexpected nodes: %+v", backend.calls)
	}
	m.acceptProxyDelay(msg)
	if m.proxies.testing || m.proxies.completed != 1 || m.proxyDelay(group, node).result.Delay != 57 {
		t.Fatal("the batch did not finish with the provider measurement")
	}
}
