package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/localproxy"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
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

// Desktop publication requires the live binding and access policy. Shell
// integration can use saved values for fields omitted by older control APIs.
// A negative port indicates incomplete evidence, zero a confirmed exclusion.
func (s RuntimeSettings) observedLoopbackPorts(cfg controller.Configuration) (terminal, desktop int) {
	if cfg.MixedPort == nil {
		return -1, -1
	}
	if *cfg.MixedPort == 0 {
		return 0, 0
	}
	s.MixedPort = *cfg.MixedPort
	if cfg.AllowLAN != nil {
		s.AllowLAN = *cfg.AllowLAN
	}
	if cfg.BindAddress != nil {
		s.BindAddress = *cfg.BindAddress
	}
	if cfg.LANAllowedIPs != nil {
		s.LANAllowedIPs = strings.Join(cfg.LANAllowedIPs, "\n")
	}
	if cfg.LANDisallowedIPs != nil {
		s.LANDisallowedIPs = strings.Join(cfg.LANDisallowedIPs, "\n")
	}
	port := s.LoopbackMixedPort()
	if cfg.AllowLAN == nil || cfg.BindAddress == nil || cfg.LANAllowedIPs == nil || cfg.LANDisallowedIPs == nil {
		return port, -1
	}
	return port, port
}

func terminalLoopbackUnavailable() error {
	return diagnostic.New("diagnostic.settings.terminalLoopback", "the mixed proxy binding or access rules exclude 127.0.0.1")
}

func (a *App) proxyNamespace() string {
	hash := sha256.Sum256([]byte(a.Home + "\x00" + a.Name))
	return hex.EncodeToString(hash[:])
}

func (a *App) runningLoopbackPortLocked(ctx context.Context, requireLivePolicy bool) (int, error) {
	if err := a.requireService(); err != nil {
		return 0, err
	}
	manifest, _, err := a.load()
	if err != nil {
		return 0, err
	}
	return a.liveLoopbackPort(ctx, manifest, requireLivePolicy)
}

func (a *App) liveLoopbackPort(ctx context.Context, manifest manifest, requireLivePolicy bool) (int, error) {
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
	cfg, err := a.client(manifest, status.PID).Configuration(ctx)
	if err != nil {
		return 0, err
	}
	port, desktop := manifestSettings(manifest).observedLoopbackPorts(cfg)
	if requireLivePolicy {
		port = desktop
	}
	if cfg.MixedPort == nil || *cfg.MixedPort == 0 || port < 0 {
		return 0, fmt.Errorf("Mihomo did not confirm an active mixed proxy port")
	}
	if port == 0 {
		return 0, terminalLoopbackUnavailable()
	}
	return port, nil
}

var errTerminalAuthRequired = diagnostic.New("diagnostic.settings.terminalAuth", "the local mixed proxy requires a username and password")

// Negotiate SOCKS5 on the mixed port without contacting a destination or sending credentials.
func checkAnonymousListener(ctx context.Context, port int) error {
	ctx, cancel := context.WithTimeout(ctx, 750*time.Millisecond)
	defer cancel()
	invalid := diagnostic.New("diagnostic.runtime.listenerNotReady", "Mihomo mixed proxy listener is not ready")
	dial := net.Dialer{}
	conn, err := dial.DialContext(ctx, "tcp", net.JoinHostPort(localproxy.Host, strconv.Itoa(port)))
	if err != nil {
		return invalid
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return err
	}
	if _, err := conn.Write([]byte{5, 2, 0, 2}); err != nil {
		return invalid
	}
	var method [2]byte
	if _, err := io.ReadFull(conn, method[:]); err != nil || method[0] != 5 {
		return invalid
	}
	switch method[1] {
	case 0:
		return ctx.Err()
	case 2:
		return errTerminalAuthRequired
	default:
		return invalid
	}
}
