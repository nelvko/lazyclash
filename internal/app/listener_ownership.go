package app

import (
	"net"
	"net/netip"
	"slices"
	"strconv"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

type processListener struct {
	network string
	address netip.AddrPort
	owned   bool
}

// Go may choose a dual-stack IPv6 socket for the IPv4 wildcard. Explicit
// interface addresses must match exactly, even when a wildcard could accept
// a connection directed to that interface.
func (s processListener) matches(ep mihomo.ListenerEndpoint) bool {
	host, port, err := net.SplitHostPort(ep.Address)
	if err != nil || s.network != ep.Network || port != strconv.Itoa(int(s.address.Port())) {
		return false
	}
	ip := s.address.Addr()
	if host == "" || host == "0.0.0.0" {
		return ip.IsUnspecified()
	}
	want, err := netip.ParseAddr(host)
	return err == nil && ip == want.Unmap()
}

func processOwnsTCPListener(pid int, address string) bool {
	ep := mihomo.ListenerEndpoint{Network: "tcp", Address: address}
	_, port, err := net.SplitHostPort(address)
	if err != nil {
		return false
	}
	n, _ := strconv.Atoi(port)
	listeners, err := processListeners(pid, map[int]bool{n: true})
	return err == nil && slices.ContainsFunc(listeners, func(s processListener) bool { return s.owned && s.matches(ep) })
}

// Redir UDP is optional. Its owned socket can mask whether the new listener
// will bind successfully until Mihomo releases the old one.
func redirOwnsUDPConflict(pid int, old mihomo.ListenerOptions, target mihomo.ListenerEndpoint) bool {
	port := old.SupportedListeners().RedirPort
	redir := mihomo.ListenerEndpoint{Network: "udp", Address: old.ProxyListenAddress(port)}
	if port == 0 || !target.Conflicts(redir) {
		return false
	}
	sockets, err := processListeners(pid, map[int]bool{port: true})
	if err != nil {
		return false
	}
	host, _, _ := net.SplitHostPort(target.Address)
	ip, _ := netip.ParseAddr(host)
	targetIPv4 := host == "" || ip.Unmap().Is4()
	found := false
	for _, socket := range sockets {
		if socket.owned && socket.matches(redir) {
			found = true
		}
		// /proc omits IPV6_V6ONLY. A wildcard in the other family may
		// coexist with the target. Let the actual bind settle that case.
		if !socket.owned && socket.address.Addr().Is4() == targetIPv4 &&
			target.Conflicts(mihomo.ListenerEndpoint{Network: socket.network, Address: socket.address.String()}) {
			return false
		}
	}
	return found
}

func processHasUDPListeners(pid int, ports []int) bool {
	missing := make(map[int]bool)
	for _, port := range ports {
		if port != 0 {
			missing[port] = true
		}
	}
	if len(missing) == 0 {
		return true
	}
	listeners, err := processListeners(pid, missing)
	for _, s := range listeners {
		if s.owned && s.network == "udp" {
			delete(missing, int(s.address.Port()))
		}
	}
	return err == nil && len(missing) == 0
}

func (a *App) confirmListenerSockets(pid int, old, next manifest) error {
	if !a.hasLiveListeners() {
		return nil // The in-memory service has no kernel sockets.
	}
	oldEndpoints := old.Listeners.Endpoints(old.Controller, old.Port)
	required := next.Listeners.Endpoints(next.Controller, next.Port)
	permitted := slices.Clone(required)
	// Mihomo attempts UDP for Redir but supports TCP-only operation. Retire its
	// previous UDP socket when that port is disabled or its bind scope changes.
	oldEndpoints = appendOptionalRedirUDP(oldEndpoints, old.Listeners)
	permitted = appendOptionalRedirUDP(permitted, next.Listeners)
	ports := make(map[int]bool)
	for _, endpoints := range [][]mihomo.ListenerEndpoint{oldEndpoints, required} {
		for _, ep := range endpoints {
			_, port, _ := net.SplitHostPort(ep.Address)
			n, _ := strconv.Atoi(port)
			ports[n] = true
		}
	}
	listeners, err := processListeners(pid, ports)
	if err != nil {
		return diagnostic.New("diagnostic.settings.listenerInspect", "could not inspect the managed Mihomo process sockets: %w", err)
	}
	var missing error
	for _, ep := range required {
		if slices.ContainsFunc(listeners, func(s processListener) bool { return s.owned && s.matches(ep) }) {
			continue
		}
		// Mixed and SOCKS close TCP when their UDP bind fails. Check every
		// missing endpoint for the actual bind error before reporting one
		// that is merely absent. A successful probe does not prove ownership.
		if err := probeListener(ep); err != nil {
			return err
		}
		if missing == nil {
			missing = diagnostic.New("diagnostic.settings.listenerSocketMissing", "the managed Mihomo process does not own the expected %s listener at %s", ep.Network, ep.Address)
		}
	}
	if missing != nil {
		return missing
	}
	for _, s := range listeners {
		if s.owned && slices.ContainsFunc(oldEndpoints, s.matches) && !slices.ContainsFunc(permitted, s.matches) {
			return diagnostic.New("diagnostic.settings.listenerSocketStale", "the managed Mihomo process still owns the previous %s listener at %s", s.network, s.address.String())
		}
	}
	return nil
}

func appendOptionalRedirUDP(endpoints []mihomo.ListenerEndpoint, opts mihomo.ListenerOptions) []mihomo.ListenerEndpoint {
	if opts = opts.SupportedListeners(); opts.RedirPort != 0 {
		return append(endpoints, mihomo.ListenerEndpoint{Network: "udp", Address: opts.ProxyListenAddress(opts.RedirPort)})
	}
	return endpoints
}
