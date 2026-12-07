package tun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/store"
)

type tunClaim struct {
	Home, Service, Instance, Invocation string
	Resources                           mihomo.TUNResources
	IfIndex                             int
	Alias                               string
	Ready                               bool
	TCPProbe                            tcpProbeResult `json:",omitempty"`
	Rules4, Rules6                      []json.RawMessage
	Routes4, Routes6                    []json.RawMessage
}

func (t Lifecycle) base() string {
	if t.root != "" {
		return t.root
	}
	return "/run/lazyclash"
}

// PrepareRuntime creates the root-owned coordination directory at install time,
// before systemd's filesystem sandbox is established.
func PrepareRuntime() error { return protectedTUNDir("/run/lazyclash") }

func protectedTUNDir(path string) error {
	if err := os.Mkdir(path, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 || !ok || stat.Uid != uint32(os.Geteuid()) {
		return fmt.Errorf("unsafe TUN coordination directory")
	}
	return nil
}

func (t Lifecycle) validate() error {
	privileged := canManage()
	if t.privileged != nil {
		privileged = t.privileged()
	}
	if !privileged {
		return fmt.Errorf("TUN lifecycle requires root on Linux")
	}
	if !filepath.IsAbs(t.Home) || !regexp.MustCompile(`^[a-f0-9]{24}$`).MatchString(t.InstanceID) {
		return fmt.Errorf("invalid TUN installation identity")
	}
	_, err := mihomo.ManagedTUN(t.Name)
	return err
}

func (t Lifecycle) invocationID() (string, error) {
	id := t.invocation
	if id == "" {
		id = os.Getenv("INVOCATION_ID")
	}
	if !regexp.MustCompile(`^[a-f0-9]{32}$`).MatchString(id) {
		return "", fmt.Errorf("TUN lifecycle requires a valid service invocation ID")
	}
	return id, nil
}

func (t Lifecycle) path() (string, error) {
	ns := t.namespace
	if ns == "" {
		var err error
		ns, err = networkNamespace()
		if err != nil {
			return "", err
		}
	}
	if !regexp.MustCompile(`^net:\[[0-9]+\]$`).MatchString(ns) {
		return "", fmt.Errorf("cannot identify network namespace")
	}
	return filepath.Join(t.base(), "netns-"+strings.TrimSuffix(strings.TrimPrefix(ns, "net:["), "]")+".json"), nil
}

func (t Lifecycle) lock(ctx context.Context) (func(), error) {
	if err := t.validate(); err != nil {
		return nil, err
	}
	if err := protectedTUNDir(t.base()); err != nil {
		return nil, err
	}
	return store.Lock(ctx, t.base())
}

func (t Lifecycle) claim() (tunClaim, []byte, error) {
	path, err := t.path()
	if err != nil {
		return tunClaim{}, nil, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return tunClaim{}, nil, err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || !ok || stat.Uid != uint32(os.Geteuid()) {
		return tunClaim{}, nil, fmt.Errorf("unsafe TUN ownership record")
	}
	raw, err := store.Read(path)
	if err != nil {
		return tunClaim{}, nil, err
	}
	var claim tunClaim
	if json.Unmarshal(raw, &claim) != nil || claim.Instance == "" || claim.Service == "" || claim.Invocation == "" {
		return claim, nil, fmt.Errorf("invalid TUN ownership record; administrator inspection required")
	}
	expected, resourceErr := mihomo.ManagedTUN(claim.Service)
	if resourceErr != nil || claim.Resources != expected || !filepath.IsAbs(claim.Home) || !regexp.MustCompile(`^[a-f0-9]{24}$`).MatchString(claim.Instance) || !regexp.MustCompile(`^[a-f0-9]{32}$`).MatchString(claim.Invocation) || claim.IfIndex < 0 || (claim.IfIndex > 0 && claim.Alias != "lazyclash:"+claim.Instance+":"+claim.Invocation) {
		return claim, nil, fmt.Errorf("invalid TUN resource ownership; administrator inspection required")
	}
	return claim, raw, nil
}

func (t Lifecycle) save(c tunClaim, old []byte) error {
	path, err := t.path()
	if err != nil {
		return err
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return store.Replace(path, raw, old, 0600)
}

func (t Lifecycle) ownsInstallation(c tunClaim) bool {
	return c.Instance == t.InstanceID && c.Home == t.Home && c.Service == t.Name
}

func (t Lifecycle) owns(c tunClaim, invocation string) bool {
	return t.ownsInstallation(c) && c.Invocation == invocation
}
