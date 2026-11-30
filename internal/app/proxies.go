package app

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

// TestProxyDelay checks live membership and ownership, then lets the core test
// the member outside the app lock so service actions and cancellation can run.
func (a *App) TestProxyDelay(ctx context.Context, group, node string) (mihomo.ProxyDelay, error) {
	ctx, cancel := context.WithTimeout(ctx, 9*time.Second)
	defer cancel()
	var before RuntimeSnapshot
	var client mihomo.Client
	var identity, generation string
	err := a.locked(ctx, func() error {
		var err error
		before, client, identity, err = a.inspectRuntimeLocked(ctx)
		if err == nil && before.State == "ready" {
			_, generation, err = a.load()
		}
		return err
	})
	if err != nil {
		return mihomo.ProxyDelay{}, err
	}
	if before.State != "ready" {
		return mihomo.ProxyDelay{}, proxyRuntimeError(before)
	}
	proxies, err := client.Proxies(ctx)
	if err != nil {
		return mihomo.ProxyDelay{}, err
	}
	if g := proxies[group]; !g.IsGroup() || !slices.Contains(g.All, node) {
		return mihomo.ProxyDelay{}, proxyNodeUnavailable()
	}
	members, err := readProxyMembers(ctx, client, proxies)
	if err != nil {
		return mihomo.ProxyDelay{}, err
	}
	member, err := testableProxy(proxies, members, group, node)
	if err != nil {
		return mihomo.ProxyDelay{}, err
	}
	var result mihomo.ProxyDelay
	var queryErr error
	if member.Provider != "" {
		result, queryErr = client.TestProviderProxyDelay(ctx, member.Provider, node)
	} else {
		result, queryErr = client.TestProxyDelay(ctx, node)
	}
	if ctx.Err() != nil {
		return mihomo.ProxyDelay{}, ctx.Err()
	}
	err = a.locked(ctx, func() error {
		current, _, currentID, err := a.inspectRuntimeLocked(ctx)
		if err != nil {
			return err
		}
		if current.State != "ready" {
			return proxyRuntimeError(current)
		}
		_, currentGeneration, err := a.load()
		if err != nil {
			return err
		}
		if currentID != identity || generation != currentGeneration || before.Service.PID != current.Service.PID {
			return diagnostic.New("diagnostic.runtime.delayCoreChanged", "core changed during the delay test; retry after it is ready")
		}
		return queryErr
	})
	if err != nil {
		return mihomo.ProxyDelay{}, err
	}
	return result, nil
}

func proxyRuntimeError(s RuntimeSnapshot) error {
	if s.State == "stopped" {
		return diagnostic.New("diagnostic.runtime.delayNotRunning", "Mihomo is not running; start it before testing proxy delay")
	}
	return runtimeError(s)
}

func readProxyMembers(ctx context.Context, client mihomo.Client, proxies map[string]mihomo.Proxy) (mihomo.ProxyMembers, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	providers, err := client.ProxyProviders(ctx)
	if err != nil {
		return nil, err
	}
	return mihomo.ResolveProxyMembers(proxies, providers), nil
}

func proxyNodeUnavailable() error {
	return diagnostic.New("diagnostic.api.nodeUnavailable", "the group or node is no longer available")
}

func testableProxy(proxies map[string]mihomo.Proxy, members mihomo.ProxyMembers, group, node string) (mihomo.ProxyMember, error) {
	target, exists := members.Lookup(proxies, group, node)
	if !exists {
		return mihomo.ProxyMember{}, proxyNodeUnavailable()
	}
	seen := make(map[string]bool)
	member := target
	for {
		p := member.Proxy
		switch strings.ToLower(p.Type) {
		case "direct", "reject", "rejectdrop", "loadbalance", "relay":
			return mihomo.ProxyMember{}, diagnostic.New("diagnostic.api.delayUnsupported", "this proxy does not have a single testable outbound route")
		}
		if !p.IsGroup() {
			return target, nil
		}
		if seen[node] || p.Now == "" || !slices.Contains(p.All, p.Now) {
			return mihomo.ProxyMember{}, proxyNodeUnavailable()
		}
		seen[node] = true
		group, node = node, p.Now
		member, exists = members.Lookup(proxies, group, node)
		if !exists {
			return mihomo.ProxyMember{}, proxyNodeUnavailable()
		}
	}
}
