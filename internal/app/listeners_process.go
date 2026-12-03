package app

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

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

// The network tables belong to the PID's network namespace. Only entries
// whose inode also appears among that PID's file descriptors belong to it.
func processListeners(pid int, ports map[int]bool) ([]processListener, error) {
	if pid <= 0 {
		return nil, os.ErrNotExist
	}
	proc := filepath.Join("/proc", strconv.Itoa(pid))
	fdDir := filepath.Join(proc, "fd")
	fds, err := os.ReadDir(fdDir)
	if err != nil {
		return nil, err
	}
	owned := make(map[string]bool)
	for _, fd := range fds {
		target, err := os.Readlink(filepath.Join(fdDir, fd.Name()))
		if errors.Is(err, os.ErrNotExist) {
			continue // A connection can close while listing descriptors.
		}
		if err != nil {
			return nil, err
		}
		if inode, ok := strings.CutPrefix(target, "socket:["); ok {
			owned[strings.TrimSuffix(inode, "]")] = true
		}
	}
	var result []processListener
	for _, table := range []string{"tcp", "tcp6", "udp", "udp6"} {
		file, err := os.Open(filepath.Join(proc, "net", table))
		if errors.Is(err, os.ErrNotExist) && strings.HasSuffix(table, "6") {
			continue // IPv6 tables are absent when the kernel disables IPv6.
		}
		if err != nil {
			return nil, err
		}
		network := strings.TrimSuffix(table, "6")
		state := "0A" // TCP_LISTEN
		if network == "udp" {
			state = "07" // An unconnected, bound UDP socket.
		}
		rows := bufio.NewScanner(file)
		for rows.Scan() {
			fields := strings.Fields(rows.Text())
			if len(fields) < 10 || fields[3] != state {
				continue
			}
			host, portHex, _ := strings.Cut(fields[1], ":")
			port, err := strconv.ParseUint(portHex, 16, 16)
			if err != nil || !ports[int(port)] {
				continue
			}
			raw, err := hex.DecodeString(host)
			if err != nil || (len(raw) != 4 && len(raw) != 16) {
				_ = file.Close()
				return nil, os.ErrInvalid
			}
			for i := 0; i < len(raw); i += 4 {
				binary.BigEndian.PutUint32(raw[i:], binary.NativeEndian.Uint32(raw[i:]))
			}
			ip, _ := netip.AddrFromSlice(raw)
			result = append(result, processListener{network, netip.AddrPortFrom(ip.Unmap(), uint16(port)), owned[fields[9]]})
		}
		_ = file.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return result, nil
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
	for _, ep := range required {
		owned, foreign := false, false
		for _, s := range listeners {
			if s.owned {
				if s.matches(ep) {
					owned = true
					break
				}
			} else if ep.Conflicts(mihomo.ListenerEndpoint{Network: s.network, Address: s.address.String()}) {
				foreign = true
			}
		}
		if !owned {
			if foreign {
				// /proc doesn't report IPV6_V6ONLY. An overlapping wildcard
				// might leave the other family free. Use the actual bind result.
				if err := probeListener(ep); err != nil {
					return err
				}
			}
			return diagnostic.New("diagnostic.settings.listenerSocketMissing", "the managed Mihomo process does not own the expected %s listener at %s", ep.Network, ep.Address)
		}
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
