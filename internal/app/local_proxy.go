package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/netip"
	"strings"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/localproxy"
)

// LoopbackMixedPort checks the IPv4 loopback binding and source rules for the
// local mixed endpoint. Clients supply credentials separately when required.
func (s RuntimeSettings) LoopbackMixedPort() int {
	if s.ProxyDialHost() != localproxy.Host {
		return 0
	}
	loopback := netip.MustParseAddr(localproxy.Host)
	contains := func(networks string) bool {
		for _, network := range strings.Fields(networks) {
			if prefix, err := netip.ParsePrefix(network); err == nil && prefix.Contains(loopback) {
				return true
			}
		}
		return false
	}
	if !contains(s.LANAllowedIPs) || contains(s.LANDisallowedIPs) {
		return 0
	}
	return s.MixedPort
}

func terminalLoopbackUnavailable() error {
	return diagnostic.New("diagnostic.settings.terminalLoopback", "the mixed proxy binding or access rules exclude 127.0.0.1")
}

func (a *App) proxyNamespace() string {
	hash := sha256.Sum256([]byte(a.Home + "\x00" + a.Name))
	return hex.EncodeToString(hash[:])
}

func (a *App) runningLoopbackPortLocked(ctx context.Context) (int, error) {
	if err := a.requireService(); err != nil {
		return 0, err
	}
	manifest, _, err := a.load()
	if err != nil {
		return 0, err
	}
	bin, config, data := a.paths()
	if err := a.Service.Verify(ctx, bin, config, data); err != nil {
		return 0, err
	}
	status, err := a.Service.Inspect(ctx)
	if err != nil {
		return 0, err
	}
	if !status.Active {
		return 0, fmt.Errorf("start Mihomo before enabling a local proxy")
	}
	cfg, err := a.client(manifest).Configuration(ctx)
	if err != nil {
		return 0, err
	}
	if cfg.MixedPort == nil || *cfg.MixedPort == 0 {
		return 0, fmt.Errorf("Mihomo did not confirm an active mixed proxy port")
	}
	runtime := manifestSettings(manifest)
	runtime.MixedPort = *cfg.MixedPort
	if runtime.LoopbackMixedPort() == 0 {
		return 0, terminalLoopbackUnavailable()
	}
	return *cfg.MixedPort, nil
}
