package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/service"
)

// Serve the subscription through its real HTTP fixture while observing the
// managed controller independently. Neither endpoint may receive the other's
// credentials or operations.
func observeActiveRefresh(t *testing.T, a *App, svc *fakeService, server *httptest.Server) *int {
	t.Helper()
	m, _, err := a.load()
	if err != nil {
		t.Fatal(err)
	}
	svc.active = true
	a.Service = &proxyPIDService{fakeService: svc, pid: 100}
	reloads := 0
	a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != fixtureControllerAddress(m) {
			if server == nil || "http://"+r.URL.Host != server.URL || r.Header.Get("Authorization") != "" {
				t.Fatal("unexpected subscription request")
			}
			return server.Client().Transport.RoundTrip(r)
		}
		if r.Header.Get("Authorization") != "Bearer "+m.Secret {
			t.Fatal("missing controller authentication")
		}
		switch {
		case r.URL.Path == "/configs" && r.Method == http.MethodPut:
			reloads++
			resp := proxyTestResponse(r, "")
			resp.StatusCode = http.StatusNoContent
			return resp, nil
		case r.URL.Path == "/version" && r.Method == http.MethodGet:
			return proxyTestResponse(r, `{"version":"v1.19.33","meta":true}`), nil
		default:
			t.Fatalf("unexpected controller operation %s %s", r.Method, r.URL.Path)
			return nil, nil
		}
	})}
	return &reloads
}

func TestRememberedSubscriptionRefreshLoadsNewSourceWithAppliedOverrides(t *testing.T) {
	a, svc := installedApp(t)
	a.HTTP = &http.Client{}
	content := "rules: ['MATCH,DIRECT']\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("token") != "private-subscription-token" {
			t.Error("source lost its credentials")
		}
		_, _ = w.Write([]byte(content))
	}))
	defer server.Close()
	source := server.URL + "/profile?token=private-subscription-token"
	if err := addTestSubscription(t.Context(), a, "remote", source); err != nil {
		t.Fatal(err)
	}
	if err := saveTestPrependRules(t, a, "remote", "DOMAIN,custom.example,REJECT"); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply(t.Context(), "remote"); err != nil {
		t.Fatal(err)
	}
	reloads := observeActiveRefresh(t, a, svc, server)
	previous, _, _ := a.library().Load()
	content = "mode: direct\nrules: ['MATCH,REJECT']\n"
	if err := a.Refresh(t.Context(), "remote"); err != nil {
		t.Fatal(err)
	}
	if *reloads != 1 || !svc.active || len(svc.actions) != 0 {
		t.Fatal("refresh failed to reload once without restarting", *reloads, svc.actions)
	}
	lib, _, err := a.library().Load()
	if err != nil {
		t.Fatal(err)
	}
	id := fixtureProfileID(lib, "remote")
	metadata := lib.Profiles[id]
	raw, err := a.library().ReadSource(id, metadata.Spec.Revision)
	if err != nil || string(raw) != content || metadata.Address != source || metadata.Spec.Revision != digest(raw) {
		t.Fatal("snapshot metadata mismatch", err)
	}
	if metadata.Spec.Rules == "" || metadata.Spec.Rules != previous.Profiles[id].Spec.Rules {
		t.Fatal("refresh overwrote user rules")
	}
	old, err := a.library().ReadSource(id, previous.Profiles[id].Spec.Revision)
	if err == nil || old != nil {
		t.Fatal("managed source retained a superseded revision", err)
	}
	info, err := a.ProfileDetails(t.Context(), "remote")
	if err != nil || info.Pending || !info.Validated {
		t.Fatal("updated source should be applied", info, err)
	}
	for _, path := range []string{filepath.Join(a.Home, "profiles.json"), savedSourcePath(t, a, "remote")} {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatal("subscription files are not private", err)
		}
	}
	public, err := a.ListProfiles(t.Context())
	encoded, _ := json.Marshal(public)
	if err != nil || strings.Contains(string(encoded), "private-subscription-token") || strings.Contains(string(encoded), server.URL) {
		t.Fatal("public source listing exposed credentials", err)
	}
}

func TestRefreshFailureNeverCommitsCandidateIndexOrControlsService(t *testing.T) {
	for _, scenario := range []string{"corrupt-snapshot", "invalid-yaml", "validation-failure", "concurrent-index-edit", "cancel-validation", "override-reference"} {
		t.Run(scenario, func(t *testing.T) {
			a, svc := installedApp(t)
			source := filepath.Join(t.TempDir(), "source.yaml")
			original := []byte("proxy-groups: [{name: ROUTE, type: select, proxies: [DIRECT]}]\nrules: ['MATCH,ROUTE']\n")
			write(t, source, original)
			if err := addTestSubscription(t.Context(), a, "saved", source); err != nil {
				t.Fatal(err)
			}
			index := filepath.Join(a.Home, "profiles.json")
			before := read(t, index)
			write(t, source, []byte("rules: ['MATCH,REJECT']\n"))
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			switch scenario {
			case "corrupt-snapshot":
				write(t, savedSourcePath(t, a, "saved"), []byte("# manual corruption\nrules: ['MATCH,DIRECT']\n"))
			case "invalid-yaml":
				write(t, source, []byte("sensitive-token: ["))
			case "validation-failure":
				a.Validate = func(context.Context, string, string, string) error { return errors.New("engine rejected candidate") }
			case "concurrent-index-edit":
				a.Validate = func(context.Context, string, string, string) error { write(t, index, append(before, ' ')); return nil }
			case "cancel-validation":
				a.Validate = func(context.Context, string, string, string) error { cancel(); return context.Canceled }
			case "override-reference":
				if err := editProfileOverrides(t, a, "saved", []byte("rules: ['DOMAIN,custom.example,ROUTE', 'MATCH,DIRECT']")); err != nil {
					t.Fatal(err)
				}
				before = read(t, index)
			}
			if err := a.Refresh(ctx, "saved"); err == nil {
				t.Fatal("unsafe refresh succeeded")
			}
			want := string(before)
			if scenario == "concurrent-index-edit" {
				want += " "
			}
			if string(read(t, index)) != want || len(svc.actions) != 0 {
				t.Fatal("failed refresh changed published index or service")
			}
			assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
		})
	}
}

// Seed a record saved by a version that allowed imports before installation.
func seedUnvalidatedProfile(t *testing.T, a *App, name, address string, raw []byte) {
	t.Helper()
	lib, old, err := a.library().Load()
	if err != nil {
		t.Fatal(err)
	}
	id, err := a.library().NewID(lib)
	if err != nil {
		t.Fatal(err)
	}
	lib.Profiles[id] = profile.Record{
		Spec:    profile.Spec{Core: "mihomo", Revision: profile.Hash(raw), Source: string(raw)},
		Address: address, Name: name, NameBase: name, NameSource: profile.NameCustom,
	}
	if err := a.library().Save(lib, old); err != nil {
		t.Fatal(err)
	}
}

func TestSubscriptionImportsRequireInstallationBeforeReadingSources(t *testing.T) {
	a, _ := testApp(t)
	ctx := t.Context()
	const remote = "https://unit.invalid/subscription"
	a.HTTP = &http.Client{Transport: fixtureTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("requested a subscription before core installation")
		return nil, errors.New("unexpected request")
	})}
	requireInstall := func(err error) {
		t.Helper()
		var detail *diagnostic.Error
		if !errors.As(err, &detail) || detail.Code != "diagnostic.profile.installForImport" {
			t.Fatalf("expected installation requirement, got %v", err)
		}
	}
	source := filepath.Join(t.TempDir(), "source.yaml")
	requireInstall(addTestSubscription(ctx, a, "remote", remote))
	requireInstall(addTestSubscription(ctx, a, "local", source))
	summary, err := a.RefreshAllProfiles(ctx)
	requireInstall(err)
	if summary != (ProfileRefreshSummary{}) {
		t.Fatalf("refresh attempted profiles before installation: %+v", summary)
	}
	assertMissing(t, filepath.Join(a.Home, "profiles.json"))

	seedUnvalidatedProfile(t, a, "saved", source, []byte("rules: ['MATCH,DIRECT']\n"))
	seedUnvalidatedProfile(t, a, "remote", remote, []byte("rules: ['MATCH,DIRECT']\n"))
	lib, before, err := a.library().Load()
	if err != nil {
		t.Fatal(err)
	}
	requireInstall(a.Refresh(ctx, "saved"))
	requireInstall(a.Refresh(ctx, "remote"))
	summary, err = a.RefreshAllProfiles(ctx)
	requireInstall(err)
	if summary != (ProfileRefreshSummary{}) {
		t.Fatalf("refresh attempted profiles before installation: %+v", summary)
	}
	requireInstall(setTestProfileAddress(ctx, a, "saved", remote))
	settings, err := a.GetProfileSettings(ctx, testProfileID(t, a, "remote"))
	if err != nil {
		t.Fatal(err)
	}
	edited := settings
	edited.UserAgent = "Custom/1.0"
	requireInstall(a.SaveProfileSettings(ctx, edited))
	edited = settings
	edited.Address = source
	requireInstall(a.SaveProfileSettings(ctx, edited))
	if _, after, err := a.library().Load(); err != nil || string(before) != string(after) || lib.Profiles[fixtureProfileID(lib, "saved")].Validated {
		t.Fatal("blocked import changed the library", err)
	}
	edited = settings
	edited.Description = "Offline edit"
	if err := a.SaveProfileSettings(ctx, edited); err != nil {
		t.Fatal(err)
	}
	if err := a.DeleteProfileWithReplacement(ctx, testProfileID(t, a, "remote"), ""); err != nil {
		t.Fatal(err)
	}
	write(t, source, []byte("rules: ['MATCH,REJECT']\n"))
	if err := installTestCore(ctx, a, ""); err != nil {
		t.Fatal(err)
	}
	if err := a.Refresh(ctx, "saved"); err != nil {
		t.Fatal(err)
	}
	lib, _, err = a.library().Load()
	if err != nil || !lib.Profiles[fixtureProfileID(lib, "saved")].Validated {
		t.Fatal("refresh with a stopped core did not record engine validation", err)
	}
}

func TestImportPreservesIncompleteInstallationErrorBeforeDownload(t *testing.T) {
	a, _ := installedApp(t)
	if err := os.Remove(filepath.Join(a.Home, "installation", service.InstanceFile)); err != nil {
		t.Fatal(err)
	}
	a.HTTP = &http.Client{Transport: fixtureTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("downloaded a subscription with a damaged installation")
		return nil, errors.New("unexpected request")
	})}
	_, _, expected := a.load()
	if !errors.Is(expected, os.ErrNotExist) {
		t.Fatalf("expected missing instance file, got %v", expected)
	}
	if _, err := a.Snapshot(t.Context()); err == nil || err.Error() != expected.Error() {
		t.Fatalf("snapshot lost damaged installation error %v, got %v", expected, err)
	}
	err := addTestSubscription(t.Context(), a, "saved", "https://unit.invalid/subscription")
	if err == nil || err.Error() != expected.Error() {
		t.Fatalf("expected damaged installation error %v, got %v", expected, err)
	}
	assertMissing(t, filepath.Join(a.Home, "profiles.json"))
}

func TestRefreshAllProfilesListsEachFailureOnItsOwnLine(t *testing.T) {
	a, _ := installedApp(t)
	path := filepath.Join(t.TempDir(), "source.yaml")
	write(t, path, []byte("rules: ['MATCH,DIRECT']\n"))
	for _, name := range []string{"Home", "Work"} {
		if err := addTestSubscription(t.Context(), a, name, path); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.RelocateProfile(t.Context(), testProfileID(t, a, "Home"), testProfileID(t, a, "Work"), false); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	summary, err := a.RefreshAllProfiles(t.Context())
	if summary != (ProfileRefreshSummary{Failed: 2}) {
		t.Fatalf("unexpected refresh counts: %+v", summary)
	}
	for lang, want := range map[string]string{
		i18n.Chinese: "Home：无法读取订阅文件\nWork：无法读取订阅文件",
		i18n.English: "Home: cannot read subscription file\nWork: cannot read subscription file",
	} {
		if got := i18n.New(lang).Error(err); got != want {
			t.Errorf("%s failure details = %q, want %q", lang, got, want)
		}
	}
}

func TestSubscriptionErrorsWithholdSourceCredentials(t *testing.T) {
	a, _ := installedApp(t)
	a.HTTP = &http.Client{}
	status := 200
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte("rules: ['MATCH,DIRECT']\n"))
	}))
	defer server.Close()
	source, err := url.Parse(server.URL + "/private-feed?secret=private-token")
	if err != nil {
		t.Fatal(err)
	}
	source.User = url.UserPassword("fixture-user", "fixture-password")
	if err := addTestSubscription(t.Context(), a, "saved", source.String()); err != nil {
		t.Fatal(err)
	}
	status = 500
	if err := a.Refresh(t.Context(), "saved"); err == nil || strings.Contains(err.Error(), "private-token") || strings.Contains(err.Error(), server.URL) {
		t.Fatal("unsafe subscription error", err)
	}
	server.Close()
	err = a.Refresh(t.Context(), "saved")
	for lang, want := range map[string]string{
		i18n.English: "direct subscription download failed; no active local Mihomo HTTP or mixed proxy is available",
		i18n.Chinese: "订阅直连下载失败，且没有可用的本机 Mihomo HTTP 或混合代理端口",
	} {
		if got := i18n.New(lang).Error(err); got != want {
			t.Errorf("%s transport error = %q, want %q", lang, got, want)
		}
	}
}

func TestProfileRefreshValidatesItsOverridesWithoutChangingOtherProfiles(t *testing.T) {
	a, _ := installedApp(t)
	path := filepath.Join(t.TempDir(), "profile.yaml")
	write(t, path, []byte("proxies: [{name: NODE, type: direct}]\nrules: ['MATCH,DIRECT']"))
	for _, name := range []string{"custom", "other"} {
		if err := addTestSubscription(t.Context(), a, name, path); err != nil {
			t.Fatal(err)
		}
	}
	if err := editProfileOverrides(t, a, "custom", []byte("rules: ['DOMAIN,custom.example,NODE', 'MATCH,DIRECT']")); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(a.Home, "profiles.json")
	before := read(t, index)
	write(t, path, []byte("proxies: [{name: OTHER, type: direct}]\nrules: ['MATCH,DIRECT']"))
	if err := a.Refresh(t.Context(), "custom"); err == nil {
		t.Fatal("refresh invalidated custom rules")
	}
	if string(read(t, index)) != string(before) {
		t.Fatal("failed refresh changed a saved profile")
	}
	if err := a.Refresh(t.Context(), "other"); err != nil {
		t.Fatal("another profile's overrides blocked this independent update", err)
	}
	lib, _, err := a.library().Load()
	if err != nil || lib.Profiles[fixtureProfileID(lib, "custom")].Spec.Revision == lib.Profiles[fixtureProfileID(lib, "other")].Spec.Revision {
		t.Fatal("independent profile refresh changed both revisions", err)
	}
}

func TestSelectedRefreshAdvancesEquivalentSourceWithoutRunningValidationOrReload(t *testing.T) {
	a, svc := installedApp(t)
	path := filepath.Join(t.TempDir(), "profile.yaml")
	write(t, path, []byte("mixed-port: 7899\nrules: ['MATCH,DIRECT']\n"))
	if err := addTestSubscription(t.Context(), a, "active", path); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply(t.Context(), "active"); err != nil {
		t.Fatal(err)
	}
	before, _, err := a.load()
	if err != nil {
		t.Fatal(err)
	}
	svc.active = true
	svc.verifyErr = errors.New("must not contact the service")
	a.HTTP = &http.Client{Transport: fixtureTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("equivalent YAML contacted the controller")
		return nil, nil
	})}
	a.Validate = func(context.Context, string, string, string) error {
		t.Fatal("equivalent YAML launched the validator")
		return nil
	}
	raw := []byte("# same effective config\nrules:\n  - MATCH,DIRECT\nmixed-port: 9999\n")
	write(t, path, raw)
	if err := a.Refresh(t.Context(), "active"); err != nil {
		t.Fatal(err)
	}
	info, err := a.ProfileDetails(t.Context(), "active")
	if err != nil || info.Pending || !info.Validated {
		t.Fatal("equivalent source left the card pending", err, info)
	}
	after, _, err := a.load()
	if err != nil || after.SHA != before.SHA || after.Build.Recipe.Revision != digest(raw) || len(svc.actions) != 0 {
		t.Fatal("equivalent refresh lost the new source pin or changed effective configuration", err)
	}
}

func TestSelectedRefreshRejectsLossOfTargetUsedBySavedOverrides(t *testing.T) {
	a, svc := installedApp(t)
	path := filepath.Join(t.TempDir(), "profile.yaml")
	write(t, path, []byte("proxy-groups: [{name: ROUTE, type: select, proxies: [DIRECT]}]\nrules: ['MATCH,DIRECT']\n"))
	if err := addTestSubscription(t.Context(), a, "active", path); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply(t.Context(), "active"); err != nil {
		t.Fatal(err)
	}
	if err := saveTestPrependRules(t, a, "active", "DOMAIN,office.invalid,ROUTE"); err != nil {
		t.Fatal(err)
	}
	reloads := observeActiveRefresh(t, a, svc, nil)
	raw := []byte("rules: ['MATCH,REJECT']\n")
	write(t, path, raw)
	if err := a.Refresh(t.Context(), "active"); err == nil {
		t.Fatal("refresh removed an override target")
	}
	draft, err := a.GetProfileCustomization(t.Context(), testProfileID(t, a, "active"))
	if err != nil || draft.Pending || !draft.Validated || *reloads != 0 {
		t.Fatal("failed refresh disturbed current overrides", err)
	}
	draft.Edits.Rules.Prepend = []string{"DOMAIN,office.invalid,DIRECT"}
	if _, err := a.SaveProfileCustomization(t.Context(), draft); err != nil {
		t.Fatal(err)
	}
	if err := a.Refresh(t.Context(), "active"); err != nil {
		t.Fatal(err)
	}
	m, _, err := a.load()
	if err != nil || m.Build.Recipe.Revision != digest(raw) || *reloads != 2 || len(svc.actions) != 0 {
		t.Fatal("refresh after fixing target", err)
	}
}

func TestFailedSelectedRefreshKeepsSourceUntilRetryAndPreservesPinnedOverrides(t *testing.T) {
	a, svc := installedApp(t)
	path := filepath.Join(t.TempDir(), "profile.yaml")
	write(t, path, []byte("rules: ['MATCH,DIRECT']\n"))
	if err := addTestSubscription(t.Context(), a, "active", path); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply(t.Context(), "active"); err != nil {
		t.Fatal(err)
	}
	if err := saveTestPrependRules(t, a, "active", "DOMAIN,manual.invalid,DIRECT"); err != nil {
		t.Fatal(err)
	}
	old, generation, err := a.load()
	if err != nil {
		t.Fatal(err)
	}
	reloads := observeActiveRefresh(t, a, svc, nil)
	svc.verifyErr = errors.New("unit unavailable")
	raw := []byte("rules: ['MATCH,REJECT']\n")
	write(t, path, raw)
	sourcePath := savedSourcePath(t, a, "active")
	original := read(t, sourcePath)
	if err := a.Refresh(t.Context(), "active"); err == nil {
		t.Fatal("failed live apply reported success")
	}
	lib, _, err := a.library().Load()
	if err != nil || lib.Profiles[fixtureProfileID(lib, "active")].Spec.Revision != digest(original) || string(read(t, sourcePath)) != string(original) {
		t.Fatal("failed live apply replaced the existing managed subscription", err)
	}
	m, target, err := a.load()
	if err != nil || target != generation || m.SHA != old.SHA {
		t.Fatal("failed refresh replaced working configuration", err)
	}
	svc.verifyErr = nil
	if err := a.Refresh(t.Context(), "active"); err != nil {
		t.Fatal(err)
	}
	m, target, err = a.load()
	if err != nil || target == generation || m.Build.Recipe.Revision != digest(raw) || m.Build.Recipe.Edits != old.Build.Recipe.Edits || *reloads != 1 || len(svc.actions) != 0 {
		t.Fatal("retry did not apply the fetched source with saved overrides", err, *reloads)
	}
	info, err := a.ProfileDetails(t.Context(), "active")
	if err != nil || info.Pending {
		t.Fatal("retry left a pending override", err)
	}
}
