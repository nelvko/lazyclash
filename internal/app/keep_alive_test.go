package app

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/testfixture"
)

func TestKeepAliveChangeWithMixedPortDisabled(t *testing.T) {
	for _, name := range []string{"no proxy listeners", "HTTP", "SOCKS", "redir", "TProxy"} {
		t.Run(name, func(t *testing.T) {
			a, svc := installedApp(t)
			settings := availableSettings(t)
			port := settings.MixedPort
			settings.MixedPort = 0
			switch name {
			case "HTTP":
				settings.HTTPPort = port
			case "SOCKS":
				settings.SOCKSPort = port
			case "redir":
				settings.RedirPort = port
			case "TProxy":
				settings.TProxyPort = port
			}
			plan, err := a.PrepareRuntimeSettings(t.Context(), settings)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := a.ApplyRuntimeSettings(t.Context(), plan); err != nil {
				t.Fatal(err)
			}
			svc.active = true
			reloads := 0
			onProfileReload(t, a, func() int {
				reloads++
				return http.StatusNoContent
			})
			if err := a.SetCoreSetting(t.Context(), "keep-alive-idle", "90"); err != nil {
				t.Fatal(err)
			}
			if name == "HTTP" || name == "SOCKS" {
				if !slices.Equal(svc.actions, []string{"restart"}) || reloads != 0 {
					t.Fatalf("actions=%v reloads=%d", svc.actions, reloads)
				}
			} else if len(svc.actions) != 0 || reloads != 1 {
				t.Fatalf("actions=%v reloads=%d", svc.actions, reloads)
			}
		})
	}
}

func TestKeepAliveRestartsOnlyForEffectiveListenerChanges(t *testing.T) {
	a, svc := installedApp(t)
	svc.active = true
	for _, tc := range []struct {
		key, value string
		restart    bool
	}{
		{"keep-alive-idle", "15", false}, // Equivalent to Go's default.
		{"keep-alive-idle", "90", true},
		{"keep-alive-interval", "6", true},
		{"disable-keep-alive", "on", true},
		{"keep-alive-idle", "11", false},
		{"keep-alive-interval", "4", false},
		{"disable-keep-alive", "off", true},
	} {
		svc.actions = nil
		if err := a.SetCoreSetting(t.Context(), tc.key, tc.value); err != nil {
			t.Fatal(err)
		}
		var want []string
		if tc.restart {
			want = []string{"restart"}
		}
		if !slices.Equal(svc.actions, want) || !svc.active {
			t.Fatalf("%s=%s: actions %v, want %v; active=%t", tc.key, tc.value, svc.actions, want, svc.active)
		}
	}
}

func TestKeepAliveRestartFailureRestoresPreviousListenerPolicy(t *testing.T) {
	a, svc := installedApp(t)
	_, previous, err := a.load()
	if err != nil {
		t.Fatal(err)
	}
	svc.active = true
	rejected := errors.New("failed to restart the candidate")
	svc.actionHook = func(_ context.Context, action string) error {
		m, target, err := a.load()
		if err != nil {
			t.Fatal(err)
		}
		if action != "restart" {
			t.Fatalf("unexpected recovery action %s", action)
		}
		if len(svc.actions) == 1 && target != previous && m.CoreSettings.KeepAliveIdle == "90" {
			return rejected
		}
		if len(svc.actions) != 2 || target != previous || m.CoreSettings.KeepAliveIdle != "15" {
			t.Fatalf("restart used wrong generation: %v, idle=%s", svc.actions, m.CoreSettings.KeepAliveIdle)
		}
		return nil
	}
	proposal := requireKeepAliveReview(t, a, "keep-alive-idle", "90")
	if err := a.ConfirmKeepAliveSetting(t.Context(), proposal); !errors.Is(err, rejected) {
		t.Fatalf("change returned %v, want original restart error", err)
	}
	if !svc.active || len(svc.actions) != 2 {
		t.Fatalf("previous listener was not restarted: actions=%v, active=%t", svc.actions, svc.active)
	}
	assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
}

func requireKeepAliveReview(t *testing.T, a *App, key, value string) KeepAliveRestartConfirmation {
	t.Helper()
	proposal, err := a.SetKeepAliveSetting(t.Context(), key, value)
	if err != nil || proposal == nil {
		t.Fatalf("%s=%s: expected restart confirmation, got %v", key, value, err)
	}
	return *proposal
}

func requireStaleKeepAliveReview(t *testing.T, a *App, proposal KeepAliveRestartConfirmation) {
	t.Helper()
	err := a.ConfirmKeepAliveSetting(t.Context(), proposal)
	if issue, ok := errors.AsType[*diagnostic.Error](err); !ok || issue.Code != "diagnostic.settings.keepAliveReviewChanged" {
		t.Fatalf("expected stale confirmation, got %v", err)
	}
}

func TestKeepAliveSaveOnlyAsksBeforeRestart(t *testing.T) {
	a, svc := installedApp(t)
	save := func(key, value string) {
		t.Helper()
		if proposal, err := a.SetKeepAliveSetting(t.Context(), key, value); err != nil || proposal != nil {
			t.Fatalf("%s=%s: expected immediate save, got proposal=%v error=%v", key, value, proposal != nil, err)
		}
	}
	save("keep-alive-interval", "60") // Stopped core.
	svc.active = true
	save("keep-alive-idle", "15") // Effective listener default.
	save("keep-alive-idle", "15") // No change.
	m, old, err := a.load()
	if err != nil || m.CoreSettings.KeepAliveInterval != "60" || m.CoreSettings.KeepAliveIdle != "15" {
		t.Fatalf("safe edits were not saved: %v", err)
	}
	dir := filepath.Join(a.Home, "installation", "generations")
	before, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	proposal := requireKeepAliveReview(t, a, "disable-keep-alive", "on")
	after, err := os.ReadDir(dir)
	if err != nil || len(after) != len(before) {
		t.Fatalf("preview staged a generation: %v", err)
	}
	assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
	if _, target, err := a.load(); err != nil || target != old || len(svc.actions) > 0 {
		t.Fatalf("preview changed live generation or restarted: actions=%v error=%v", svc.actions, err)
	}
	if err := a.ConfirmKeepAliveSetting(t.Context(), proposal); err != nil {
		t.Fatal(err)
	}
	requireStaleKeepAliveReview(t, a, proposal)
	save("keep-alive-idle", "90") // Disabled keepalive ignores listener timing.
	m, _, err = a.load()
	if err != nil || m.CoreSettings.DisableKeepAlive != "on" || m.CoreSettings.KeepAliveIdle != "90" || !slices.Equal(svc.actions, []string{"restart"}) {
		t.Fatalf("confirmed edit or subsequent safe save failed: actions=%v err=%v", svc.actions, err)
	}
}

func TestKeepAliveConfirmationRejectsChangedReview(t *testing.T) {
	for _, name := range []string{"setting", "value", "GEO setting", "generation", "reinstalled", "PID", "reused PID", "stopped", "zero"} {
		t.Run(name, func(t *testing.T) {
			a, svc := installedApp(t)
			svc.active = true
			status := service.Status{Active: true, State: "active", PID: 55, StartTimestampMonotonic: 100}
			a.Service = monitorService{Services: svc, inspect: func(ctx context.Context) (service.Status, error) { return status, ctx.Err() }}
			proposal := requireKeepAliveReview(t, a, "keep-alive-idle", "90")
			switch name {
			case "setting":
				proposal.key = "keep-alive-interval"
			case "value":
				proposal.value = "120"
			case "GEO setting":
				proposal.key, proposal.value = "geo-auto-update", "on"
			case "generation":
				if err := a.SetCoreSetting(t.Context(), "profile.store-fake-ip", "on"); err != nil {
					t.Fatal(err)
				}
			case "reinstalled":
				a.Service = svc
				svc.active = false
				if err := a.RemoveCore(t.Context()); err != nil {
					t.Fatal(err)
				}
				if err := installTestCore(t.Context(), a, ""); err != nil {
					t.Fatal(err)
				}
				svc.active = true
				a.Service = monitorService{Services: svc, inspect: func(ctx context.Context) (service.Status, error) { return status, ctx.Err() }}
			case "PID":
				status.PID++
			case "reused PID":
				status.StartTimestampMonotonic++
			case "stopped":
				status = service.Status{State: "inactive"}
			case "zero":
				proposal = KeepAliveRestartConfirmation{}
			}
			_, old, err := a.load()
			if err != nil {
				t.Fatal(err)
			}
			requireStaleKeepAliveReview(t, a, proposal)
			if _, actual, err := a.load(); err != nil || actual != old || len(svc.actions) != 0 {
				t.Fatalf("stale review changed generation or service: actions=%v error=%v", svc.actions, err)
			}
		})
	}
}

func TestKeepAliveReviewIncludesGeoRestart(t *testing.T) {
	a, svc := installedApp(t)
	if err := a.SetCoreSetting(t.Context(), "disable-keep-alive", "on"); err != nil {
		t.Fatal(err)
	}
	svc.active = true
	_, _, data := a.paths()
	live := filepath.Join(data, "GeoSite.dat")
	original := testfixture.GeoSite()
	write(t, live, original)
	updated := bytes.ReplaceAll(original, []byte("example.com"), []byte("example.org"))
	validated := updated
	a.Validate = func(ctx context.Context, _, _, dir string) error {
		return os.WriteFile(filepath.Join(dir, "GeoSite.dat"), validated, 0600)
	}
	// With keepalive disabled, changing a timer only needs a restart for the GEO change.
	proposal := requireKeepAliveReview(t, a, "keep-alive-idle", "30")
	validated = bytes.ReplaceAll(original, []byte("example.com"), []byte("example.net"))
	requireStaleKeepAliveReview(t, a, proposal)
	validated = original // The same edit now only needs a reload.
	requireStaleKeepAliveReview(t, a, proposal)
	if !bytes.Equal(read(t, live), original) || len(svc.actions) != 0 {
		t.Fatal("preview or stale review touched the live files or service")
	}
	validated = updated
	if err := a.ConfirmKeepAliveSetting(t.Context(), proposal); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(read(t, live), updated) || !slices.Equal(svc.actions, []string{"stop", "restart"}) {
		t.Fatalf("GEO changes did not follow the confirmed restart transaction: %v", svc.actions)
	}
}
