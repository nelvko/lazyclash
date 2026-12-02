package app

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/service"
)

// Mihomo resolves these paths relative to its stable -d directory. It unlinks
// an existing Unix socket name and serves it without API authentication.
func (a *App) listenerPath(path string) string {
	if path == "" {
		return ""
	}
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	_, _, runtime := a.paths()
	return filepath.Join(runtime, path)
}

func (a *App) controlSocket() string {
	_, _, runtime := a.paths()
	return filepath.Join(runtime, mihomo.ControlSocketName)
}

// Live backends verify kernel socket ownership. In-memory backends do not
// create operating-system listeners or bind real Unix socket paths.
func (a *App) hasLiveListeners() bool {
	switch a.Service.(type) {
	case *service.Systemd, *service.Builtin:
		return true
	}
	return false
}

func (a *App) checkControlSocketLength() error {
	const maxLinuxSocketPath = 107 // sockaddr_un.sun_path also holds the terminating NUL.
	if a.hasLiveListeners() && len(a.controlSocket()) > maxLinuxSocketPath {
		return diagnostic.New("diagnostic.runtime.socketPathLength", "Mihomo control socket path exceeds the Unix socket limit (%d bytes); choose a shorter data directory", maxLinuxSocketPath)
	}
	return nil
}

func (a *App) checkListenerFiles(ctx context.Context, next RuntimeSettings) error {
	if next.HTTPSAddress != "" {
		cert, err := a.readControllerPEM(next.CertificatePath)
		if err != nil {
			return err
		}
		key, err := a.readControllerPEM(next.PrivateKeyPath)
		if err != nil {
			return err
		}
		if _, err := tls.X509KeyPair(cert, key); err != nil {
			return diagnostic.New("diagnostic.settings.tlsKeyPair", "HTTPS requires a matching PEM certificate and private key")
		}
	}
	return a.checkControlSocket(ctx)
}

func (a *App) controlSocketOwner() (int, error) {
	uid := os.Geteuid()
	if s := a.systemService(); s != nil {
		var err error
		uid, _, err = s.Identity()
		if err != nil {
			return 0, err
		}
	}
	socket := a.controlSocket()
	dir, err := os.Lstat(filepath.Dir(socket))
	private := diagnostic.New("diagnostic.settings.socketPrivate", "the Unix socket requires an existing private directory accessible only to the Mihomo account")
	if err != nil || !dir.IsDir() || dir.Mode().Perm() != 0700 {
		return 0, private
	}
	stat, ok := dir.Sys().(*syscall.Stat_t)
	if !ok || int(stat.Uid) != uid {
		return 0, private
	}
	return uid, nil
}

func (a *App) checkControlSocket(ctx context.Context) error {
	_, err := a.inspectControlSocket(ctx, true)
	return err
}

// A returned file describes an owned socket with no listener.
func (a *App) inspectControlSocket(ctx context.Context, allowRunning bool) (os.FileInfo, error) {
	if err := a.checkControlSocketLength(); err != nil {
		return nil, err
	}
	uid, err := a.controlSocketOwner()
	if err != nil {
		return nil, err
	}
	socket := a.controlSocket()
	info, err := os.Lstat(socket)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	occupied := diagnostic.New("diagnostic.settings.socketOccupied", "the Unix socket path already exists and does not belong to this listener")
	if err != nil || info.Mode()&os.ModeSocket == 0 {
		return nil, occupied
	}
	owner, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(owner.Uid) != uid {
		return nil, occupied
	}
	d := net.Dialer{Timeout: 250 * time.Millisecond}
	conn, err := d.DialContext(ctx, "unix", socket)
	if err != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return info, nil
	}
	if err != nil {
		return nil, occupied
	}
	defer conn.Close()
	if !allowRunning {
		return nil, occupied
	}
	status, err := a.Service.Inspect(ctx)
	if err != nil {
		return nil, err
	}
	// The backend's ready hook may still be running after Mihomo binds the socket.
	if (!status.Active && status.State != "activating") || status.PID <= 0 || socketPeerPID(conn.(*net.UnixConn)) != status.PID {
		return nil, occupied
	}
	return nil, nil
}

// In system scope the manager is root and runtime belongs to the service
// account. Confine data reads and reject devices, pipes and oversized inputs.
func (a *App) readControllerPEM(name string) ([]byte, error) {
	path := a.listenerPath(name)
	var f *os.File
	var err error
	if a.systemService() != nil {
		_, _, data := a.paths()
		relative, pathErr := filepath.Rel(data, path)
		if pathErr != nil || !filepath.IsLocal(relative) {
			return nil, diagnostic.New("diagnostic.settings.systemTLSPath", "put the system controller certificate and private key inside the Mihomo runtime directory")
		}
		root, rootErr := os.OpenRoot(data)
		if rootErr != nil {
			return nil, rootErr
		}
		defer root.Close()
		f, err = root.OpenFile(relative, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	} else {
		f, err = os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	}
	if err != nil {
		return nil, diagnostic.New("diagnostic.settings.tlsFile", "HTTPS certificate and private key must refer to existing regular files")
	}
	defer f.Close()
	const limit = 1 << 20
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, diagnostic.New("diagnostic.settings.tlsFile", "HTTPS certificate and private key must refer to existing regular files")
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit {
		return nil, diagnostic.New("diagnostic.settings.tlsFile", "HTTPS certificate and private key must refer to existing regular files")
	}
	return data, nil
}

func (a *App) listenersReady(ctx context.Context, m manifest, pid int) bool {
	m.Listeners = m.Listeners.SupportedListeners()
	for _, port := range []int{m.Port, m.Listeners.HTTPPort, m.Listeners.SOCKSPort, m.Listeners.RedirPort, m.Listeners.TProxyPort} {
		if port != 0 && a.probeProxyHost(ctx, m.Listeners.ProxyDialHost(), port) != nil {
			return false
		}
	}
	udpReady := a.ProbeUDP
	if udpReady == nil {
		udpReady = processHasUDPListeners
	}
	if !udpReady(pid, []int{m.Port, m.Listeners.SOCKSPort, m.Listeners.TProxyPort}) {
		return false
	}
	if a.hasLiveListeners() && m.Controller != "" && !processOwnsTCPListener(pid, m.Controller) {
		return false
	}
	d := net.Dialer{Timeout: 250 * time.Millisecond}
	if address := m.Listeners.HTTPSAddress; address != "" {
		if a.hasLiveListeners() && !processOwnsTCPListener(pid, address) {
			return false
		}
		target, err := mihomo.ControllerTarget(address)
		if err != nil {
			return false
		}
		// This loopback/local interface check only waits for a TLS handshake.
		// No Authorization header or application data is sent.
		probe, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		conn, err := (&tls.Dialer{NetDialer: &d, Config: &tls.Config{InsecureSkipVerify: true}}).DialContext(probe, "tcp", target)
		cancel()
		if err != nil {
			return false
		}
		_ = conn.Close()
	}
	return true
}

// Check ownership of optional external listeners without sending credentials
// to a TCP port that another process may have acquired since preflight.
func processOwnsTCPListener(pid int, address string) bool {
	bind, err := netip.ParseAddrPort(address)
	if err != nil || pid <= 0 {
		return false
	}
	proc := filepath.Join("/proc", strconv.Itoa(pid))
	local := map[string]string{}
	addr := bind.Addr()
	if addr.Is4() {
		v4 := addr.As4()
		local["tcp"] = procTCPAddress(v4[:], bind.Port())
		if addr.IsUnspecified() {
			addr = netip.IPv6Unspecified() // Go can use a dual-stack wildcard.
		}
	}
	v6 := addr.As16()
	local["tcp6"] = procTCPAddress(v6[:], bind.Port())
	inodes := make(map[string]bool)
	for table, want := range local {
		f, err := os.Open(filepath.Join(proc, "net", table))
		if err != nil {
			continue
		}
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			fields := strings.Fields(scanner.Text())
			if len(fields) > 9 && fields[3] == "0A" && fields[1] == want {
				inodes["socket:["+fields[9]+"]"] = true
			}
		}
		_ = f.Close()
	}
	if len(inodes) == 0 {
		return false
	}
	fds, err := os.ReadDir(filepath.Join(proc, "fd"))
	if err != nil {
		return false
	}
	for _, fd := range fds {
		name, _ := os.Readlink(filepath.Join(proc, "fd", fd.Name()))
		if inodes[name] {
			return true
		}
	}
	return false
}

func procTCPAddress(addr []byte, port uint16) string {
	for offset := 0; offset < len(addr); offset += 4 {
		part := addr[offset : offset+4]
		binary.BigEndian.PutUint32(part, binary.NativeEndian.Uint32(part))
	}
	return fmt.Sprintf("%s:%04X", strings.ToUpper(hex.EncodeToString(addr)), port)
}

// Linux exposes UDP sockets through the process's network namespace. Intersect
// their inodes with its open descriptors so a foreign socket cannot satisfy
// readiness. This works without sending traffic or temporarily binding a port.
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
	proc := filepath.Join("/proc", strconv.Itoa(pid))
	candidates := map[string]int{}
	for _, table := range []string{"udp", "udp6"} {
		f, err := os.Open(filepath.Join(proc, "net", table))
		if err != nil {
			continue
		}
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			fields := strings.Fields(scanner.Text())
			if len(fields) < 10 || fields[3] != "07" {
				continue
			}
			_, hex, ok := strings.Cut(fields[1], ":")
			if !ok {
				continue
			}
			port, err := strconv.ParseUint(hex, 16, 16)
			if err == nil && missing[int(port)] {
				candidates["socket:["+fields[9]+"]"] = int(port)
			}
		}
		_ = f.Close()
	}
	if len(candidates) < len(missing) {
		return false
	}
	fds, err := os.ReadDir(filepath.Join(proc, "fd"))
	if err != nil {
		return false
	}
	for _, fd := range fds {
		name, _ := os.Readlink(filepath.Join(proc, "fd", fd.Name()))
		if port, ok := candidates[name]; ok {
			delete(missing, port)
			if len(missing) == 0 {
				return true
			}
		}
	}
	return false
}
