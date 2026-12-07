package app

import (
	"context"
	"time"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

func proxyRuntimeError(s RuntimeSnapshot) error {
	if s.State == "stopped" {
		return diagnostic.New("diagnostic.runtime.delayNotRunning", "Mihomo is not running; start it before testing proxy delay")
	}
	return runtimeError(s)
}

func readProxyMembers(ctx context.Context, client controller.Client, proxies map[string]controller.Proxy) (controller.ProxyMembers, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	providers, err := client.ProxyProviders(ctx)
	if err != nil {
		return nil, err
	}
	return controller.ResolveProxyMembers(proxies, providers), nil
}

func proxyNodeUnavailable() error {
	return diagnostic.New("diagnostic.api.nodeUnavailable", "the group or node is no longer available")
}
