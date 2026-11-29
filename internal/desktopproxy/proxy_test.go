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
	m := manager{dir: filepath.Join(t.TempDir(), "desktop-proxy"), backend: f.backend}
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
			backend := m.backend
			m.backend = func(ctx context.Context, req *change) (snapshot, error) {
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
			m.backend = backend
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
	m.backend = func(context.Context, *change) (snapshot, error) { return nil, errUnavailable }
	if err := m.update(t.Context(), "owner", 0, nil, true); !errors.Is(err, errUnavailable) {
		t.Fatalf("unconfirmed restoration reported as %v", err)
	}
	if s, err := m.inspect(t.Context(), "owner"); s.Available || !errors.Is(err, errUnavailable) {
		t.Fatalf("read-only desktop still advertised: %+v, %v", s, err)
	}
	if err := m.update(t.Context(), "another", 0, nil, true); err != nil {
		t.Fatal(err)
	}
	m.backend = f.backend
	if s, err := m.inspect(t.Context(), "owner"); err != nil || !s.Applied {
		t.Fatalf("ownership lost after failure: %+v, %v", s, err)
	}
}
