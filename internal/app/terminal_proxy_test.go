package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/shellintegration"
	"github.com/nelvko/lazyclash/internal/store"
	"golang.org/x/sys/unix"
)

func TestTerminalProxyEndpointRequiresOwnedRunningCoreAndObservedPort(t *testing.T) {
	for _, tc := range []struct {
		name, port            string
		active, foreign, want bool
	}{
		{"actual port differs from manifest", `,"mixed-port":18789`, true, false, true},
		{"missing port", "", true, false, false},
		{"disabled mixed listener", `,"mixed-port":0`, true, false, false},
		{"stopped core", `,"mixed-port":18789`, false, false, false},
		{"foreign service", `,"mixed-port":18789`, true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, svc := installedApp(t)
			svc.active = tc.active
			if tc.foreign {
				svc.verifyErr = errors.New("foreign service")
			}
			monitorFixture(t, a, func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprintf(w, `{"mode":"rule","tun":{"enable":false}%s}`, tc.port)
			})
			probed := 0
			a.ProbeProxy = func(_ context.Context, port int) error { probed = port; return nil }
			err := a.locked(t.Context(), func() error {
				e, err := a.terminalEndpointLocked(t.Context())
				if err == nil && (e.Port != 18789 || e.Host != "127.0.0.1" || e.Namespace == "") {
					t.Fatal(e)
				}
				return err
			})
			if (err == nil) != tc.want {
				t.Fatal(err)
			}
			if tc.want && probed != 18789 {
				t.Fatal("manifest port was used instead of actual port", probed)
			}
			if !tc.want && probed != 0 {
				t.Fatal("unverified endpoint probed", probed)
			}
		})
	}
}

// A slow shell-state write must not let another application operation commit
// newer ports before this observation publishes its old port.
func TestTerminalProxyObservationPublishesBeforeReleasingApplicationLock(t *testing.T) {
	cache, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CACHE_HOME", cache)
	state := filepath.Join(cache, "lazyclash", "shell")
	if err := os.MkdirAll(filepath.Join(state, "sessions"), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	unlock, err := store.Lock(ctx, state)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if unlock != nil {
			unlock()
		}
	}()
	a, svc := installedApp(t)
	svc.active = true
	observed := make(chan struct{})
	monitorFixture(t, a, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/configs":
			fmt.Fprint(w, `{"mode":"rule","tun":{"enable":false},"mixed-port":18789}`)
			close(observed)
		case "/proxies":
			fmt.Fprint(w, `{"proxies":{}}`)
		default:
			monitorResponse(w, r, mihomo.ConnectionSnapshot{})
		}
	})
	done := make(chan error, 1)
	go func() { _, err := a.Snapshot(ctx); done <- err }()
	select {
	case <-observed:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	acquired := make(chan struct{})
	writer := make(chan error, 1)
	go func() { writer <- a.locked(ctx, func() error { close(acquired); return nil }) }()
	select {
	case <-acquired:
		t.Fatal("observation released application lock before publishing endpoint")
	case <-time.After(150 * time.Millisecond):
	}
	unlock()
	unlock = nil
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := <-writer; err != nil {
		t.Fatal(err)
	}
}

func pendingTerminalSave(t *testing.T, original bool) []byte {
	t.Helper()
	raw, err := json.Marshal(pending{
		Old: "generations/g-aaaaaaaaaaaaaaaaaaaaaaaa", New: "generations/g-bbbbbbbbbbbbbbbbbbbbbbbb",
		OldGuard: strings.Repeat("a", 64), NewGuard: strings.Repeat("b", 64), PreviousTerminalDefault: &original,
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestNewShellInheritsCommittedDefaultDuringPortSave(t *testing.T) {
	for _, original := range []bool{false, true} {
		t.Run(fmt.Sprint(original), func(t *testing.T) {
			a, _ := installedApp(t)
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			journal := filepath.Join(a.Home, "apply-pending.json")
			unlock, err := store.Lock(ctx, a.Home)
			if err != nil {
				t.Fatal(err)
			}
			defer unlock()
			check := func(want bool) {
				t.Helper()
				if got := a.TerminalDefaultNamespace(ctx) != ""; got != want || ctx.Err() != nil {
					t.Fatalf("new shell inherited enabled=%t, want %t (context %v)", got, want, ctx.Err())
				}
			}
			save := func(value bool) {
				t.Helper()
				if err := a.saveTerminalDefaultLocked(ctx, value); err != nil {
					t.Fatal(err)
				}
			}
			// An unrelated manager holding the lock must not stall attachment.
			save(original)
			check(original)
			raw := pendingTerminalSave(t, original)
			write(t, journal, raw)
			save(!original)
			check(original)
			if err := store.Remove(journal, raw); err != nil {
				t.Fatal(err)
			}
			check(!original)
			save(true)
			write(t, journal, []byte("{"))
			check(false)
		})
	}
}

func TestNewShellNeverAdoptsRepeatedlyRolledBackDefault(t *testing.T) {
	a, _ := installedApp(t)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			if a.TerminalDefaultNamespace(ctx) != "" {
				t.Error("new shell inherited a rolled back default")
				return
			}
		}
	}()
	defer func() { cancel(); <-done }()

	journal := filepath.Join(a.Home, "apply-pending.json")
	raw := pendingTerminalSave(t, false)
	for range 20 {
		if err := store.Replace(journal, raw, nil, 0600); err != nil {
			t.Fatal(err)
		}
		if err := a.saveTerminalDefaultLocked(ctx, true); err != nil {
			t.Fatal(err)
		}
		if err := a.saveTerminalDefaultLocked(ctx, false); err != nil {
			t.Fatal(err)
		}
		if err := store.Remove(journal, raw); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTerminalDefaultProbeYieldsToWriterAndLeavesRecoveryToManager(t *testing.T) {
	a, _ := installedApp(t)
	var shell shellintegration.Manager
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	unlock, err := store.Lock(ctx, a.Home)
	if err != nil {
		t.Fatal(err)
	}
	err = a.ResolveTerminalDefault(ctx, &shell)
	unlock()
	if !errors.Is(err, unix.EWOULDBLOCK) {
		t.Fatalf("busy instance should immediately defer the probe: %v", err)
	}
	// Recovery belongs to explicit management operations.
	journal := filepath.Join(a.Home, "install-pending.json")
	write(t, journal, []byte(`{"ID":"keep"}`))
	if err := a.ResolveTerminalDefault(ctx, &shell); err == nil {
		t.Fatal("default accepted a generation with pending recovery")
	}
	if got := string(read(t, journal)); got != `{"ID":"keep"}` {
		t.Fatalf("prompt changed the installation journal: %s", got)
	}
}
