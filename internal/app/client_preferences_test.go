package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/profile"
)

func TestRemoteSubscriptionsInheritClientPreferencesAtFetch(t *testing.T) {
	a, svc := installedApp(t)
	ctx := t.Context()
	var inherited, explicit atomic.Pointer[string]
	var slow atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		value := r.UserAgent()
		if r.URL.Path == "/inherited" {
			inherited.Store(&value)
		} else {
			explicit.Store(&value)
		}
		if slow.Load() {
			<-r.Context().Done()
			return
		}
		_, _ = w.Write([]byte("rules: ['MATCH,DIRECT']\n"))
	}))
	defer server.Close()
	a.HTTP = server.Client()
	if _, err := a.SaveClientSetting(ctx, preferences.SubscriptionUserAgent, "Global-One"); err != nil {
		t.Fatal(err)
	}
	if err := createTestProfile(ctx, a, ProfileDraft{Name: "inherited", Address: server.URL + "/inherited"}); err != nil {
		t.Fatal(err)
	}
	if err := createTestProfile(ctx, a, ProfileDraft{Name: "explicit", Address: server.URL + "/explicit", UserAgent: "Own/1"}); err != nil {
		t.Fatal(err)
	}
	if *inherited.Load() != "Global-One" || *explicit.Load() != "Own/1" {
		t.Fatal("initial User-Agent inheritance incorrect")
	}

	saved := func(name string) ProfileSettings {
		t.Helper()
		r, err := a.GetProfileSettings(ctx, testProfileID(t, a, name))
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	original := saved("inherited")
	if original.UserAgent != "" {
		t.Fatal("global default was copied into the profile record")
	}
	local := filepath.Join(t.TempDir(), "profile.yaml")
	write(t, local, []byte("rules: ['MATCH,DIRECT']\n"))
	if _, err := a.SaveClientSetting(ctx, preferences.SubscriptionTimeout, "1"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SaveClientSetting(ctx, preferences.SubscriptionUserAgent, "Global-Two"); err != nil {
		t.Fatal(err)
	}
	if *inherited.Load() != "Global-One" || *explicit.Load() != "Own/1" || svc.active {
		t.Fatal("changing client preferences unexpectedly used the network or started the core")
	}
	if err := createTestProfile(ctx, a, ProfileDraft{Name: "local", Address: local}); err != nil || saved("local").UserAgent != "" {
		t.Fatal("local file used subscription network settings", err)
	}
	if _, err := a.RefreshAllProfiles(ctx); err != nil || *inherited.Load() != "Global-Two" || *explicit.Load() != "Own/1" {
		t.Fatal("refresh did not pick up current defaults", err)
	}
	preFailure := saved("inherited")
	slow.Store(true)
	start := time.Now()
	err := a.Refresh(ctx, "inherited")
	if err == nil || time.Since(start) > 4*time.Second || saved("inherited") != preFailure {
		t.Fatal("configured timeout did not preserve the prior subscription", err)
	}
	slow.Store(false)
	if _, err := a.SaveClientSetting(ctx, preferences.SubscriptionUserAgent, ""); err != nil {
		t.Fatal(err)
	}
	if err := a.Refresh(ctx, "inherited"); err != nil || *inherited.Load() != profile.DefaultSourceUserAgent() {
		t.Fatal("reset did not restore the built-in User-Agent", err)
	}
	prefs, err := a.ReadPreferences(ctx)
	if err != nil || prefs.Client.TimeoutSeconds() != 1 {
		t.Fatal("resetting one setting unexpectedly changed another", err)
	}
}

func TestManualProxyDelayURLIsRevalidatedAndSharedByBatch(t *testing.T) {
	a, svc := installedApp(t)
	svc.active = true
	const newURL = "https://delay.test/check?code=204"
	entered, released := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/proxies":
			return proxyTestResponse(r, delayProxyFixture), nil
		case "/providers/proxies":
			return proxyTestResponse(r, `{"providers":{}}`), nil
		case "/configs":
			return proxyTestResponse(r, `{"mode":"rule"}`), nil
		default:
			if strings.HasSuffix(r.URL.Path, "/delay") {
				n := calls.Add(1)
				if r.URL.Query().Get("timeout") != "5000" {
					t.Error("manual timeout was changed")
				}
				if n == 1 {
					close(entered)
					select {
					case <-released:
					case <-r.Context().Done():
						return nil, r.Context().Err()
					}
				} else if r.URL.Query().Get("url") != newURL {
					t.Errorf("batch sent the old endpoint: %s", r.URL.Query().Get("url"))
				}
				return proxyTestResponse(r, `{"delay":31}`), nil
			}
			if observed := proxyObservationResponse(r, delayProxyFixture); observed != nil {
				return observed, nil
			}
			return proxyTestResponse(r, `{"version":"v1.19.33"}`), nil
		}
	})}
	old, _ := delaySessionDirectory(t, a).Target("MAIN", "HK")
	session := a.NewProxyDelaySession(t.Context())
	t.Cleanup(func() { session.Close(); session.Wait() })
	id := startDelaySessionRun(t, session, old)
	select {
	case <-entered:
	case <-time.After(4 * time.Second):
		t.Fatal("manual probe never reached the controller")
	}
	if _, err := a.SaveClientSetting(t.Context(), preferences.ManualDelayEndpoint, newURL); err != nil {
		t.Fatal(err)
	}
	close(released)
	first := waitDelaySessionRuns(t, session, id)[id]
	if len(first.Targets) != 1 || first.Targets[0].State != ProxyDelayCancelled || first.Targets[0].Result.Delay != 0 {
		t.Fatalf("old measurement was accepted: %+v", first)
	}
	staleID := startDelaySessionRun(t, session, old)
	stale := waitDelaySessionRuns(t, session, staleID)[staleID]
	if len(stale.Targets) != 1 || stale.Targets[0].State != ProxyDelayCancelled || calls.Load() != 1 {
		t.Fatalf("stale target reached controller: %+v", stale)
	}
	fresh := delaySessionDirectory(t, a).Group("MAIN")
	batch := make([]ProxyDelayTarget, 0, 2)
	for _, target := range fresh {
		if target.Name == "HK" || target.Name == "DIRECT" {
			if target.Key().URL != newURL || target.Key().Source != old.Key().Source {
				t.Fatalf("URL should change without replacing the core: %+v", target.Key())
			}
			batch = append(batch, target)
		}
	}
	if len(batch) != 2 {
		t.Fatal("missing group targets")
	}
	id, err := session.Start(batch, false)
	if err != nil {
		t.Fatal(err)
	}
	results := make(map[string]ProxyDelayTargetUpdate)
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	done := false
	for !done {
		select {
		case <-session.Wake():
			for _, next := range session.Updates() {
				if next.ID != id {
					continue
				}
				if next.Err != nil {
					t.Fatal(next.Err)
				}
				for _, sample := range next.Targets {
					if sample.State == ProxyDelaySuccess {
						results[sample.Target.Name] = sample
					}
				}
				done = next.Done
			}
		case <-ctx.Done():
			t.Fatal("batch did not finish")
		}
	}
	if len(results) != 2 || calls.Load() != 3 {
		t.Fatalf("batch did not use two fresh targets: %+v", results)
	}
	for _, sample := range results {
		if sample.Result.URL != newURL || sample.Result.Delay != 31 {
			t.Fatalf("unexpected batch result: %+v", sample)
		}
	}
}
