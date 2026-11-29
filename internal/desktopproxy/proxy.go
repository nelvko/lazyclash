// Package desktopproxy manages the manual proxy in the caller's local GNOME login.
package desktopproxy

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/nelvko/lazyclash/internal/localproxy"
	"github.com/nelvko/lazyclash/internal/store"
)

// Status describes desktop settings, independently of the core's availability.
type Status struct {
	Available bool   `json:"available"`
	Owned     bool   `json:"owned"`
	Applied   bool   `json:"applied"`
	Conflict  bool   `json:"conflict"`
	Port      int    `json:"port,omitempty"`
	Detail    string `json:"detail,omitempty"`
}

type journal struct {
	Owner    string   `json:"owner"`
	Original snapshot `json:"original"`
	Bypass   []string `json:"bypass"`
	Port     int      `json:"port"`
	// During a port change either complete GSettings transaction may be live.
	Previous int `json:"previous_port,omitempty"`
}

type manager struct {
	dir     string
	backend func(context.Context, *change) (snapshot, error)
}

func current(ctx context.Context) (manager, error) {
	if CurrentDesktop(ctx) != "gnome" {
		return manager{}, errUnavailable
	}
	account, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil || !filepath.IsAbs(account.HomeDir) || os.Getenv("HOME") != account.HomeDir {
		return manager{}, errUnavailable
	}
	dir := filepath.Join(account.HomeDir, ".config")
	if custom := os.Getenv("XDG_CONFIG_HOME"); custom != "" && custom != dir {
		return manager{}, errUnavailable
	}
	// The dconf writer runs on this account's bus. Only use its ordinary
	// database and one ownership journal shared by all lazyclash instances.
	return manager{filepath.Join(dir, "lazyclash", "desktop-proxy"), runGnome}, nil
}

func Inspect(ctx context.Context, owner string) (Status, error) {
	m, err := current(ctx)
	if errors.Is(err, errUnavailable) {
		return Status{}, nil
	}
	if err != nil {
		return Status{}, err
	}
	return m.inspect(ctx, owner)
}

func (m manager) inspect(ctx context.Context, owner string) (Status, error) {
	unlock, err := store.ReadLock(ctx, m.dir)
	if err != nil {
		return Status{}, err
	}
	defer unlock()
	record, _, recordErr := m.load()
	live, err := m.backend(ctx, nil)
	if errors.Is(err, errUnavailable) && (record == nil || record.Owner != owner) {
		return Status{}, nil
	}
	if err != nil {
		return Status{}, err
	}
	if recordErr != nil {
		return Status{Available: true}, recordErr
	}
	return record.status(live, owner), nil
}

func (m manager) load() (*journal, []byte, error) {
	raw, err := store.Read(filepath.Join(m.dir, "gnome.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var j journal
	if json.Unmarshal(raw, &j) != nil || j.Owner == "" || j.Port < 1 || j.Port > 65535 ||
		j.Previous < 0 || j.Previous > 65535 || !canTakeOver(j.Original) {
		return nil, nil, errors.New("invalid GNOME proxy ownership record")
	}
	return &j, raw, nil
}

func canTakeOver(s snapshot) bool {
	if len(s) != 12 || s["mode"].Value != "none" {
		return false
	}
	for _, key := range []string{"use-same-proxy", "http.use-authentication"} {
		if _, ok := s[key].Value.(bool); !ok {
			return false
		}
	}
	// A dormant profile can still contain credentials in a malformed host.
	// Keep URLs and userinfo out of the private recovery record.
	for _, scheme := range []string{"http", "https", "ftp", "socks"} {
		port, ok := s[scheme+".port"].Value.(float64)
		if !ok || port < 0 || port > 65535 || float64(int(port)) != port {
			return false
		}
		host, ok := s[scheme+".host"].Value.(string)
		if !ok || strings.ContainsAny(host, "@/\\\r\n") {
			return false
		}
	}
	hosts, ok := s["ignore-hosts"].Value.([]any)
	if !ok {
		return false
	}
	for _, entry := range hosts {
		host, ok := entry.(string)
		if !ok || strings.Contains(host, "@") || strings.Contains(host, "://") {
			return false
		}
	}
	return true
}

func (j *journal) target(port int) snapshot {
	hosts := slices.Clone(j.Original["ignore-hosts"].Value.([]any))
	for _, host := range j.Bypass {
		if !slices.Contains(hosts, any(host)) {
			hosts = append(hosts, host)
		}
	}
	target := snapshot{"mode": {"manual", true}, "ignore-hosts": {hosts, true},
		"use-same-proxy": {false, true}, "http.use-authentication": {false, true}}
	for _, scheme := range []string{"http", "https", "socks"} {
		target[scheme+".host"] = field{localproxy.Host, true}
		target[scheme+".port"] = field{float64(port), true} // encoding/json decodes numbers as float64.
	}
	// GNOME's FTP-specific setting requests an FTP proxy protocol. Mihomo
	// serves HTTP and SOCKS, so let FTP use the SOCKS fallback as well.
	target["ftp.host"], target["ftp.port"] = field{"", true}, field{float64(0), true}
	return target
}

// After resetting a key its inherited default may have changed since takeover.
func sameOverrides(a, b snapshot) bool {
	if len(a) != len(b) {
		return false
	}
	for key, old := range a {
		cur, ok := b[key]
		if !ok || cur.User != old.User || cur.User && !reflect.DeepEqual(cur.Value, old.Value) {
			return false
		}
	}
	return true
}

func (j *journal) status(live snapshot, owner string) Status {
	s := Status{Available: true}
	switch {
	case j == nil:
		s.Conflict = !canTakeOver(live)
	case j.Owner != owner:
		s.Conflict = true
	default:
		s.Owned = true
		for _, port := range []int{j.Port, j.Previous} {
			if port > 0 && reflect.DeepEqual(live, j.target(port)) {
				s.Applied, s.Port = true, port
				return s
			}
		}
		s.Conflict = !sameOverrides(j.Original, live) || !canTakeOver(live)
	}
	if s.Conflict {
		s.Detail = "desktop proxy settings are managed elsewhere or have changed"
	}
	return s
}

// Set explicitly enables the proxy or releases ownership (port zero).
func Set(ctx context.Context, owner string, port int, bypass []string) error {
	m, err := current(ctx)
	if err != nil {
		return err
	}
	return m.update(ctx, owner, port, bypass, false)
}

// Reconcile updates only an unchanged, currently applied proxy owned by this
// instance. The ownership check and update are serialized with explicit Set.
func Reconcile(ctx context.Context, owner string, port int, bypass []string) error {
	m, err := current(ctx)
	if errors.Is(err, errUnavailable) {
		return nil
	}
	if err != nil {
		return err
	}
	return m.update(ctx, owner, port, bypass, true)
}

func (m manager) update(ctx context.Context, owner string, port int, bypass []string, automatic bool) error {
	if owner == "" || port < 0 || port > 65535 {
		return errors.New("invalid desktop proxy owner or port")
	}
	path := filepath.Join(m.dir, "gnome.json")
	if automatic {
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			return nil
		} else if err != nil {
			return err
		}
	}
	// Explicit acquisition may start with no record. Check writability before
	// creating any files. Automatic updates only visit an existing record.
	if !automatic {
		if _, err := m.backend(ctx, nil); err != nil {
			return err
		}
	}
	unlock, err := store.Lock(ctx, m.dir)
	if err != nil {
		return err
	}
	defer unlock()
	record, raw, err := m.load()
	if err != nil {
		return err
	}
	if automatic && (record == nil || record.Owner != owner) {
		return nil
	}
	live, err := m.backend(ctx, nil)
	if err != nil {
		return err
	}
	status := record.status(live, owner)
	if automatic && !status.Applied {
		return nil
	}
	if port == 0 {
		if !status.Owned {
			return nil
		}
		if status.Applied {
			if err := m.replace(ctx, live, record.Original); err != nil {
				return err
			}
		}
		// An external change relinquishes the entire group. Restoring even
		// individually unchanged fields could break the new configuration.
		return store.Remove(path, raw)
	}
	if status.Conflict {
		return errChanged
	}
	if record == nil {
		record = &journal{Owner: owner, Original: live, Bypass: slices.Clone(bypass)}
	}
	if !status.Applied || status.Port != port {
		record.Previous, record.Port = status.Port, port
		pending, err := json.Marshal(record)
		if err != nil {
			return err
		}
		if err := store.Replace(path, pending, raw, 0600); err != nil {
			return err
		}
		raw = pending
		if err := m.replace(ctx, live, record.target(port)); err != nil {
			return err
		}
	}
	if record.Previous == 0 {
		return nil
	}
	record.Previous, record.Port = 0, port
	done, err := json.Marshal(record)
	if err != nil {
		return err
	}
	return store.Replace(path, done, raw, 0600)
}

func (m manager) replace(ctx context.Context, before, after snapshot) error {
	// Compare all managed fields again in the writer, immediately before apply.
	if _, err := m.backend(ctx, &change{before, after}); err != nil {
		return err
	}
	live, err := m.backend(ctx, nil)
	if err != nil {
		return err
	}
	if !sameOverrides(after, live) {
		return errors.New("GNOME did not confirm the requested proxy settings")
	}
	return nil
}
