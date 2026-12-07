package tun

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os/exec"
	"strconv"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/nelvko/lazyclash/internal/procnet"
	"github.com/nelvko/lazyclash/internal/service/internal/syscmd"
)

func probeTCP(ctx context.Context, device string, index, pid int) tcpProbeResult {
	local := tunIPv4Address(device, index)
	if !local.IsValid() {
		return ""
	}
	peer := local.Next()
	dialer := net.Dialer{
		Timeout:   800 * time.Millisecond,
		LocalAddr: &net.TCPAddr{IP: local.AsSlice()},
		Control: func(_, _ string, socket syscall.RawConn) error {
			var bindErr error
			if err := socket.Control(func(fd uintptr) {
				bindErr = unix.BindToDevice(int(fd), device)
			}); err != nil {
				return err
			}
			return bindErr
		},
	}
	// Mihomo hijacks TCP DNS at the TUN peer. A handshake exercises the
	// mixed stack's local TCP listener without issuing a DNS query.
	started := time.Now()
	conn, err := dialer.DialContext(ctx, "tcp4", netip.AddrPortFrom(peer, 53).String())
	if err == nil {
		_ = conn.Close()
		return ""
	}
	var netErr net.Error
	timedOut := errors.As(err, &netErr) && netErr.Timeout()
	if ctx.Err() != nil || !timedOut && !errors.Is(err, syscall.ECONNREFUSED) {
		return ""
	}
	if recentlyBlockedByUFW(ctx, device, local, peer, pid, started) {
		return tcpProbeUFW
	}
	return tcpProbeFailed
}

func tunIPv4Address(device string, index int) netip.Addr {
	link, err := net.InterfaceByName(device)
	if err != nil || link.Index != index || link.Flags&net.FlagUp == 0 {
		return netip.Addr{}
	}
	addresses, err := link.Addrs()
	if err != nil {
		return netip.Addr{}
	}
	for _, address := range addresses {
		prefix, err := netip.ParsePrefix(address.String())
		local := prefix.Addr()
		// The managed TUN uses a /30. Keep the peer within that subnet
		// and skip its broadcast address.
		if err == nil && local.Is4() && local.IsGlobalUnicast() && prefix.Bits() == 30 && prefix.Contains(local.Next().Next()) {
			return local
		}
	}
	return netip.Addr{}
}

func recentlyBlockedByUFW(ctx context.Context, device string, local, peer netip.Addr, pid int, started time.Time) bool {
	journalctl, err := syscmd.LookPath("journalctl")
	if err != nil {
		return false
	}
	listeners, err := procnet.Listeners(pid, nil)
	if err != nil {
		return false
	}
	ports := make(map[string]bool)
	for _, socket := range listeners {
		if socket.Owned && socket.Network == "tcp" && socket.Address.Addr() == local {
			ports[strconv.Itoa(int(socket.Address.Port()))] = true
		}
	}
	if len(ports) == 0 {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 600*time.Millisecond)
	defer cancel()
	since := fmt.Sprintf("@%d.%06d", started.Unix(), started.Nanosecond()/1000)
	cmd := exec.CommandContext(ctx, journalctl, "--dmesg", "--no-pager", "--output=cat", "--lines=64",
		"--since="+since, "--grep=\\[UFW BLOCK\\]")
	cmd.Env = []string{"PATH=/usr/sbin:/sbin:/usr/bin:/bin", "HOME=/", "LANG=C"}
	out, err := cmd.Output()
	return err == nil && hasUFWBlock(string(out), device, peer.String(), local.String(), ports)
}
