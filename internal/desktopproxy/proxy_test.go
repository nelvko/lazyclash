package desktopproxy

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

type fakeDesktop struct {
	live        snapshot
	beforeWrite func()
	afterWrite  func()
}

func newFake(t *testing.T) (manager, *fakeDesktop) {
	t.Helper()
	s := snapshot{"mode": {"none", false}, "ignore-hosts": {[]any{"corp.invalid"}, true},
		"use-same-proxy": {true, false}, "http.use-authentication": {true, true}}
	for _, scheme := range []string{"http", "https", "ftp", "socks"} {
		s[scheme+".host"], s[scheme+".port"] = field{"", false}, field{float64(0), false}
	}
	s["http.host"], s["http.port"] = field{"old.invalid", true}, field{float64(8123), true}
	f := &fakeDesktop{live: s}
	m := manager{dir: filepath.Join(t.TempDir(), "desktop-proxy"), desktop: "GNOME", desktopSettings: gsettingsBackend("gnome")}
	m.access = f.backend
	return m, f
}

func (f *fakeDesktop) backend(ctx context.Context, req *change) (snapshot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if req == nil {
		return maps.Clone(f.live), nil
	}
	if f.beforeWrite != nil {
		f.beforeWrite()
	}
	if !reflect.DeepEqual(f.live, req.Before) {
		return nil, errChanged
	}
	f.live = maps.Clone(req.After)
	if f.afterWrite != nil {
		f.afterWrite()
	}
	return nil, nil
}

func TestBypassEditAtSamePortRecoversAndRespectsExternalChanges(t *testing.T) {
	for _, after := range []bool{false, true} {
		m, f := newFake(t)
		ctx := t.Context()
		before := maps.Clone(f.live)
		old, updated := []string{"localhost", "old.test"}, []string{"localhost", "new.test"}
		if err := m.update(ctx, "owner", 7897, old, false); err != nil {
			t.Fatal(err)
		}
		m.access = func(ctx context.Context, c *change) (snapshot, error) {
			if c != nil {
				if after {
					_, _ = f.backend(ctx, c)
				}
				return nil, context.Canceled
			}
			return f.backend(ctx, nil)
		}
		if err := m.update(ctx, "owner", 7897, updated, true); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		m.access = f.backend
		if err := m.update(ctx, "owner", 7897, updated, true); err != nil {
			t.Fatal(err)
		}
		s, err := m.inspect(ctx, "owner")
		if err != nil || !s.Applied || s.LiveBypass != "corp.invalid,localhost,new.test" || s.InheritedBypass != "corp.invalid" {
			t.Fatalf("same-port readback %+v %v", s, err)
		}
		if after {
			f.live["ignore-hosts"] = field{[]any{"external.test"}, true}
			before = maps.Clone(f.live)
			if err := m.update(ctx, "owner", 7897, old, true); err != nil {
				t.Fatal(err)
			}
		}
		if err := m.update(ctx, "owner", 0, nil, false); err != nil || !reflect.DeepEqual(f.live, before) {
			t.Fatalf("restoration or external edit lost: %v", err)
		}
	}
}

func TestReconcileCannotAcquireOrReplaceAnExternalProxy(t *testing.T) {
	ctx := t.Context()
	m, f := newFake(t)
	original := maps.Clone(f.live)
	update := func(owner string, port int, automatic bool) error {
		return m.update(ctx, owner, port, []string{"localhost"}, automatic)
	}
	if err := update("one", 17890, true); err != nil || !reflect.DeepEqual(original, f.live) {
		t.Fatalf("unowned reconcile: %v", err)
	}
	if err := update("one", 17890, false); err != nil {
		t.Fatal(err)
	}
	if got := f.live["ignore-hosts"]; !reflect.DeepEqual(got.Value, []any{"corp.invalid", "localhost"}) {
		t.Fatalf("lost user's previous exceptions")
	}
	if err := update("two", 17891, false); !errors.Is(err, errChanged) {
		t.Fatalf("foreign acquisition: %v", err)
	}
	if err := update("two", 0, true); err != nil {
		t.Fatal(err)
	}
	s, err := m.inspect(ctx, "one")
	if err != nil || !s.Applied || s.Port != 17890 {
		t.Fatalf("changed another owner's proxy: %+v, %v", s, err)
	}
	f.live["https.port"] = field{float64(3128), true}
	edit := maps.Clone(f.live)
	if err := update("one", 17891, true); err != nil {
		t.Fatal(err)
	}
	s, err = m.inspect(ctx, "one")
	if err != nil || !s.Owned || !s.Conflict || s.Applied {
		t.Fatalf("stale desktop reported applied: %+v %v", s, err)
	}
	if err := update("one", 0, false); err != nil || !reflect.DeepEqual(edit, f.live) {
		t.Fatalf("release overwrote external configuration: %v", err)
	}
	if err := update("two", 17891, false); !errors.Is(err, errChanged) {
		t.Fatalf("took over externally enabled proxy: %v", err)
	}
	if _, err := os.Stat(filepath.Join(m.dir, "gnome.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale owner remains: %v", err)
	}
}

func TestInterruptedPortChangeRecoversFromObservedTransaction(t *testing.T) {
	for _, committed := range []bool{false, true} {
		t.Run(map[bool]string{true: "after_commit", false: "before_commit"}[committed], func(t *testing.T) {
			m, f := newFake(t)
			original := maps.Clone(f.live)
			if err := m.update(t.Context(), "owner", 18001, nil, false); err != nil {
				t.Fatal(err)
			}
			backend := m.access
			m.access = func(ctx context.Context, req *change) (snapshot, error) {
				if req != nil {
					if committed {
						_, _ = backend(ctx, req)
					}
					return nil, context.Canceled
				}
				return backend(ctx, req)
			}
			if err := m.update(t.Context(), "owner", 18002, nil, true); !errors.Is(err, context.Canceled) {
				t.Fatalf("write failure: %v", err)
			}
			m.access = backend
			s, err := m.inspect(t.Context(), "owner")
			want := map[bool]int{true: 18002, false: 18001}[committed]
			if err != nil || !s.Applied || s.Port != want {
				t.Fatalf("restart observed %+v %v, wanted port %d", s, err, want)
			}
			if err := m.update(t.Context(), "owner", 18003, nil, true); err != nil {
				t.Fatal(err)
			}
			if err := m.update(t.Context(), "owner", 0, nil, false); err != nil || !reflect.DeepEqual(original, f.live) {
				t.Fatalf("rollback after restart: %v", err)
			}
		})
	}
}

func TestExternalChangeBetweenReadAndWriteSurvivesFailedEnable(t *testing.T) {
	m, f := newFake(t)
	f.beforeWrite = func() { f.live["mode"] = field{"auto", true} }
	if err := m.update(t.Context(), "owner", 18001, nil, false); !errors.Is(err, errChanged) {
		t.Fatalf("expected compare failure: %v", err)
	}
	f.beforeWrite = nil
	if err := m.update(t.Context(), "owner", 0, nil, false); err != nil || f.live["mode"].Value != "auto" {
		t.Fatalf("external PAC mode lost: %v", err)
	}
}

func TestObservedPortChangeProtectsExternalReturnToPreviousPort(t *testing.T) {
	for _, when := range []string{"after_snapshot", "during_snapshot", "during_automatic_update"} {
		t.Run(when, func(t *testing.T) {
			ctx := t.Context()
			m, f := newFake(t)
			const oldPort, newPort = 18001, 18002
			if err := m.update(ctx, "owner", oldPort, nil, false); err != nil {
				t.Fatal(err)
			}
			old := maps.Clone(f.live)
			// The desktop applied the new port, but the process did not
			// reach its final journal update.
			m.access = func(ctx context.Context, c *change) (snapshot, error) {
				s, err := f.backend(ctx, c)
				if err == nil && c != nil {
					err = context.Canceled
				}
				return s, err
			}
			if err := m.update(ctx, "owner", newPort, nil, true); !errors.Is(err, context.Canceled) {
				t.Fatalf("expected an interrupted change: %v", err)
			}
			m.access = func(ctx context.Context, c *change) (snapshot, error) {
				s, err := f.backend(ctx, c)
				if when != "after_snapshot" && c == nil {
					f.live = maps.Clone(old)
				}
				return s, err
			}
			if when == "during_automatic_update" {
				if err := m.update(ctx, "owner", newPort, nil, true); err != nil {
					t.Fatal(err)
				}
			} else {
				s, err := m.inspect(ctx, "owner")
				if err != nil || !s.Applied || s.Port != newPort {
					t.Fatalf("could not confirm committed port: %+v, %v", s, err)
				}
			}
			m.access = f.backend
			if when == "after_snapshot" {
				f.live = maps.Clone(old)
			}
			if err := m.update(ctx, "owner", newPort, nil, true); err != nil {
				t.Fatal(err)
			}
			s, err := m.inspect(ctx, "owner")
			if err != nil || !s.Conflict || s.Applied || !reflect.DeepEqual(old, f.live) {
				t.Fatalf("automatic reconciliation reclaimed an external edit: %+v, %v", s, err)
			}
		})
	}
}

func TestProxyReadbackFailureDoesNotReportSuccess(t *testing.T) {
	m, f := newFake(t)
	f.afterWrite = func() { f.live["https.port"] = field{float64(3000), true} }
	if err := m.update(t.Context(), "owner", 18001, nil, false); err == nil {
		t.Fatal("write accepted without observing the requested group of settings")
	}
	if s, err := m.inspect(t.Context(), "owner"); err != nil || s.Applied || !s.Conflict {
		t.Fatalf("partial readback: %+v, %v", s, err)
	}
}

func TestCredentialBearingDormantProxyIsNotRecorded(t *testing.T) {
	m, f := newFake(t)
	f.live["http.host"] = field{"user:secret@proxy.invalid", true}
	if err := m.update(t.Context(), "owner", 18001, nil, false); !errors.Is(err, errChanged) {
		t.Fatalf("accepted unsafe dormant host: %v", err)
	}
	if _, err := os.Stat(filepath.Join(m.dir, "gnome.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unexpected recovery record")
	}
}

func TestDamagedOwnershipRecordLeavesSettingsVisibleAndUntouched(t *testing.T) {
	m, f := newFake(t)
	if err := m.update(t.Context(), "owner", 18001, nil, false); err != nil {
		t.Fatal(err)
	}
	want := maps.Clone(f.live)
	if err := os.WriteFile(filepath.Join(m.dir, "gnome.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	status, err := m.inspect(t.Context(), "owner")
	if !status.Available || status.Applied || err == nil {
		t.Fatalf("corrupt recovery state reported as %+v, %v", status, err)
	}
	if err := m.update(t.Context(), "owner", 0, nil, false); err == nil || !reflect.DeepEqual(f.live, want) {
		t.Fatalf("release with damaged state: %v", err)
	}
}

func TestOwnedDesktopBecomingReadOnlyReportsPartialFailure(t *testing.T) {
	m, f := newFake(t)
	if err := m.update(t.Context(), "owner", 18001, nil, false); err != nil {
		t.Fatal(err)
	}
	m.access = func(context.Context, *change) (snapshot, error) { return nil, errUnavailable }
	if err := m.update(t.Context(), "owner", 0, nil, true); !errors.Is(err, errUnavailable) {
		t.Fatalf("unconfirmed restoration reported as %v", err)
	}
	if s, err := m.inspect(t.Context(), "owner"); s.Available || !errors.Is(err, errUnavailable) {
		t.Fatalf("read-only desktop still advertised: %+v, %v", s, err)
	}
	if err := m.update(t.Context(), "another", 0, nil, true); err != nil {
		t.Fatal(err)
	}
	m.access = f.backend
	if s, err := m.inspect(t.Context(), "owner"); err != nil || !s.Applied {
		t.Fatalf("ownership lost after failure: %+v, %v", s, err)
	}
}

func TestFailedClientNotificationRetriesAfterRestart(t *testing.T) {
	for _, release := range []bool{false, true} {
		t.Run(map[bool]string{false: "apply", true: "release"}[release], func(t *testing.T) {
			m, f := newFake(t)
			ctx := t.Context()
			original := maps.Clone(f.live)
			notifyErr := errors.New("bus unavailable")
			calls := 0
			m.refresh = func(context.Context) error { calls++; return nil }
			if err := m.update(ctx, "owner", 18001, nil, false); err != nil {
				t.Fatal(err)
			}
			m.refresh = func(context.Context) error { calls++; return notifyErr }
			port := 18002
			if release {
				port = 0
			}
			if err := m.update(ctx, "owner", port, nil, false); !errors.Is(err, notifyErr) {
				t.Fatalf("notification failure: %v", err)
			}
			status, err := m.inspect(ctx, "owner")
			if err != nil || !status.Owned || !status.RefreshPending {
				t.Fatalf("lost pending notification: %+v %v", status, err)
			}
			m.refresh = func(context.Context) error { calls++; return nil }
			if err := m.update(ctx, "owner", 18002, nil, true); err != nil {
				t.Fatal(err)
			}
			status, err = m.inspect(ctx, "owner")
			if err != nil || status.RefreshPending || calls != 3 || release != !status.Owned {
				t.Fatalf("after retry: %+v %v, calls %d", status, err, calls)
			}
			if release && !reflect.DeepEqual(original, f.live) || !release && status.Port != port {
				t.Fatal("retry selected the wrong settings")
			}
		})
	}
}

func TestDesktopJournalFollowsSettingsDatabase(t *testing.T) {
	m, f := newFake(t)
	ctx := t.Context()
	original := maps.Clone(f.live)
	if err := m.update(ctx, "one", 18001, nil, false); err != nil {
		t.Fatal(err)
	}
	other, _ := newFake(t)
	other.dir = m.dir
	other.database = "kioslaverc"
	if got, err := other.inspect(ctx, "one"); err != nil || got.Owned {
		t.Fatalf("unrelated desktop store inherited ownership: %+v %v", got, err)
	}
	shared := m
	shared.desktop = "Cinnamon"
	if got, err := shared.inspect(ctx, "one"); err != nil || !got.Applied || got.Desktop != "Cinnamon" {
		t.Fatalf("shared dconf lost ownership: %+v %v", got, err)
	}
	if err := shared.update(ctx, "two", 18002, nil, false); !errors.Is(err, errChanged) {
		t.Fatalf("second instance took over shared settings: %v", err)
	}
	if err := shared.update(ctx, "one", 0, nil, false); err != nil || !reflect.DeepEqual(f.live, original) {
		t.Fatalf("release from second desktop: %v", err)
	}
}

func TestDesktopProxyConfigScope(t *testing.T) {
	home := t.TempDir()
	standard := filepath.Join(home, ".config")
	for _, value := range []string{"", "../relative", standard} {
		if got, err := desktopJournalDir(home, value); err != nil || got != filepath.Join(standard, "lazyclash", "desktop-proxy") {
			t.Fatalf("XDG_CONFIG_HOME=%q: got %q, %v", value, got, err)
		}
	}
	for _, value := range []string{filepath.Join(home, "custom"), home + "/elsewhere/../.config"} {
		if _, err := desktopJournalDir(home, value); !errors.Is(err, errUnavailable) {
			t.Fatalf("accepted nonstandard desktop config %q: %v", value, err)
		}
	}
}
