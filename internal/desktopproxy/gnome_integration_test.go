package desktopproxy

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"reflect"
	"runtime"
	"testing"
	"time"
)

// Run with LAZYCLASH_TEST_DESKTOP_PROXY=session in a disposable user's GNOME
// login, or "isolated" to start a private bus and database without a login.
func TestGnomeSessionIntegration(t *testing.T) {
	mode := os.Getenv("LAZYCLASH_TEST_DESKTOP_PROXY")
	if runtime.GOOS != "linux" || mode != "session" && mode != "isolated" {
		t.Skip("requires an explicitly selected Linux desktop test environment")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	var m manager
	if mode == "session" {
		var err error
		m, err = current(ctx)
		if err != nil {
			t.Fatalf("GNOME local session: %v", err)
		}
	}
	m.dir = t.TempDir()
	if mode == "isolated" && os.Getenv("LAZYCLASH_PRIVATE_DCONF") == "" {
		home := t.TempDir()
		cmd := exec.CommandContext(ctx, "/usr/bin/dbus-run-session", "--", os.Args[0],
			"-test.run", "^TestGnomeSessionIntegration$", "-test.v")
		cmd.Env = []string{"HOME=" + home, "XDG_RUNTIME_DIR=" + home, "XDG_CONFIG_HOME=" + home + "/config",
			"XDG_CURRENT_DESKTOP=GNOME", "PATH=/usr/bin:/bin", "LAZYCLASH_TEST_DESKTOP_PROXY=isolated",
			"LAZYCLASH_PRIVATE_DCONF=1"}
		out, err := cmd.CombinedOutput()
		t.Logf("%s", out)
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	if mode == "isolated" {
		m.backend = func(ctx context.Context, req *change) (snapshot, error) {
			return invokeGio(ctx, os.Environ(), req)
		}
	}
	original, err := m.backend(ctx, nil)
	if err != nil || !canTakeOver(original) {
		t.Fatalf("requires writable GNOME/dconf and an inactive disposable proxy configuration: %v", err)
	}
	// The explicit integration test owns this disposable configuration,
	// including the one external edit deliberately introduced below.
	defer func() {
		live, err := m.backend(ctx, nil)
		if err == nil && !sameOverrides(original, live) {
			err = m.replace(ctx, live, original)
		}
		if err != nil {
			t.Errorf("restoring disposable settings: %v", err)
		}
	}()

	const resolver = `
import json
from gi.repository import Gio
r = Gio.ProxyResolver.get_default()
uris = ["http://desktop-test.invalid", "https://desktop-test.invalid", "ssh://desktop-test.invalid",
        "ftp://desktop-test.invalid", "http://localhost", "http://127.0.0.1", "https://[::1]"]
print(json.dumps([r.lookup(uri, None)[0] for uri in uris]))
`
	checkResolution := func(port int) {
		t.Helper()
		out, err := exec.CommandContext(ctx, "/usr/bin/python3", "-I", "-c", resolver).Output()
		var got []string
		if err != nil || json.Unmarshal(out, &got) != nil {
			t.Fatalf("GIO client could not resolve test URIs: %v", err)
		}
		want := []string{"direct://", "direct://", "direct://", "direct://", "direct://", "direct://", "direct://"}
		if port != 0 {
			http := fmt.Sprintf("http://127.0.0.1:%d", port)
			socks := fmt.Sprintf("socks5://127.0.0.1:%d", port)
			want[0], want[1], want[2], want[3] = http, http, socks, socks
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("GIO proxy resolution did not match the requested proxy and bypass at port %d", port)
		}
		t.Logf("independent GIO client confirmed HTTP, HTTPS, SSH, FTP and all three loopback exceptions at port %d", port)
	}
	set := func(port int, automatic bool) {
		t.Helper()
		if err := m.update(ctx, "integration-test", port, []string{"localhost", "127.0.0.1", "::1"}, automatic); err != nil {
			t.Fatal(err)
		}
	}
	set(18431, false)
	checkResolution(18431)
	set(18432, true)
	checkResolution(18432)
	set(0, false)
	checkResolution(0)
	live, err := m.backend(ctx, nil)
	if err != nil || !reflect.DeepEqual(original, live) {
		t.Fatal("disable did not restore inherited and user-set values")
	}

	set(18431, false)
	live, err = m.backend(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	external := maps.Clone(live)
	external["http.host"] = field{"externally-managed.invalid", true}
	if err := m.replace(ctx, live, external); err != nil {
		t.Fatal(err)
	}
	set(18432, true)
	set(0, false)
	live, err = m.backend(ctx, nil)
	if err != nil || !reflect.DeepEqual(external, live) {
		t.Fatal("lazyClash replaced an external edit")
	}
	t.Log("external edit survived port reconciliation and release")
}
