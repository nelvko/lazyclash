package app

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/diagnostic"
)

func TestFirstImportSelectsValidatedCandidateAndPreservesServiceState(t *testing.T) {
	for _, state := range []string{"stopped", "running"} {
		t.Run(state, func(t *testing.T) {
			a, svc := installedApp(t)
			reloads := observeActiveRefresh(t, a, svc, nil)
			svc.active = state == "running"
			initial, err := a.Service.Inspect(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			source := filepath.Join(t.TempDir(), "first.yaml")
			write(t, source, []byte("rules: ['MATCH,REJECT']"))
			validations := 0
			a.Validate = func(ctx context.Context, _, _, _ string) error {
				validations++
				return ctx.Err()
			}

			got, err := a.ImportProfile(t.Context(), ProfileDraft{Name: "First", Address: source})
			if err != nil || got != (ProfileImportResult{ID: "First", Name: "First", Selected: true}) {
				t.Fatalf("first import = %+v, %v", got, err)
			}
			m, target, err := a.load()
			if err != nil || m.Applied != "First" || m.Build == nil || m.Build.Profile != "First" || validations != 1 {
				t.Fatalf("first import deployed %q, build %+v, validations %d: %v", m.Applied, m.Build, validations, err)
			}
			wantReloads := 0
			if initial.Active {
				wantReloads = 1
			}
			afterImport, err := a.Service.Inspect(t.Context())
			if err != nil || *reloads != wantReloads || len(svc.actions) != 0 || afterImport.Active != initial.Active || afterImport.PID != initial.PID {
				t.Fatalf("service status=%+v, reloads=%d, actions=%v: %v", afterImport, *reloads, svc.actions, err)
			}

			got, err = a.ImportProfile(t.Context(), ProfileDraft{Name: "Second", Address: source})
			if err != nil || got != (ProfileImportResult{ID: "Second", Name: "Second"}) {
				t.Fatalf("subsequent import = %+v, %v", got, err)
			}
			_, after, err := a.load()
			if err != nil || after != target || *reloads != wantReloads || len(svc.actions) != 0 {
				t.Fatalf("subsequent import changed deployment: %q, %v, %v", after, svc.actions, err)
			}
		})
	}
}

func TestFirstImportSelectsAgainOnlyAfterLibraryIsEmpty(t *testing.T) {
	a, svc := installedApp(t)
	source := filepath.Join(t.TempDir(), "profile.yaml")
	write(t, source, []byte("rules: ["))
	importNamed := func(name string) (ProfileImportResult, error) {
		return a.ImportProfile(t.Context(), ProfileDraft{Name: name, Address: source})
	}
	if got, err := importNamed("First"); err == nil || got != (ProfileImportResult{}) {
		t.Fatalf("invalid import = %+v, %v", got, err)
	}
	write(t, source, []byte("rules: ['MATCH,DIRECT']"))
	if got, err := importNamed("First"); err != nil || !got.Selected {
		t.Fatalf("first valid import = %+v, %v", got, err)
	}
	if err := a.DeactivateProfile(t.Context(), "First"); err != nil {
		t.Fatal(err)
	}
	if got, err := importNamed("Second"); err != nil || got.Selected {
		t.Fatalf("import after deactivation = %+v, %v", got, err)
	}
	for _, name := range []string{"First", "Second"} {
		if err := a.DeleteProfile(t.Context(), name); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := importNamed("Third"); err != nil || !got.Selected {
		t.Fatalf("import after emptying library = %+v, %v", got, err)
	}
	m, _, err := a.load()
	if err != nil || m.Applied != "Third" || svc.active || len(svc.actions) != 0 {
		t.Fatalf("import after emptying library: selected=%q active=%v actions=%v err=%v", m.Applied, svc.active, svc.actions, err)
	}
}

func TestFirstImportRestartsForChangedGeoData(t *testing.T) {
	a, svc := installedApp(t)
	reloads := observeActiveRefresh(t, a, svc, nil)
	_, _, liveData := a.paths()
	write(t, filepath.Join(liveData, "GeoSite.dat"), []byte("previous GEO data"))
	a.Validate = func(_ context.Context, _, _, data string) error {
		assertMissing(t, filepath.Join(data, "GeoSite.dat"))
		write(t, filepath.Join(data, "GeoSite.dat"), []byte("new GEO data"))
		return nil
	}
	source := filepath.Join(t.TempDir(), "geo.yaml")
	write(t, source, []byte("geox-url: {geosite: https://example.invalid/custom.dat}\nrules: ['MATCH,DIRECT']"))
	got, err := a.ImportProfile(t.Context(), ProfileDraft{Address: source})
	if err != nil || !got.Selected || *reloads != 0 || !slices.Equal(svc.actions, []string{"stop", "restart"}) || !svc.active {
		t.Fatalf("GEO switch: result=%+v, reloads=%d, actions=%v, active=%v, err=%v", got, *reloads, svc.actions, svc.active, err)
	}
	if string(read(t, filepath.Join(liveData, "GeoSite.dat"))) != "new GEO data" {
		t.Fatal("first selection did not publish the validated GEO data")
	}
}

func TestFirstImportReturnsSavedNameWhenSelectionFails(t *testing.T) {
	a, svc := installedApp(t)
	observeActiveRefresh(t, a, svc, nil)
	source := filepath.Join(t.TempDir(), "My Profile.yaml")
	write(t, source, []byte("rules: ['MATCH,REJECT']"))
	_, previous, err := a.load()
	if err != nil {
		t.Fatal(err)
	}
	var loaded []string
	baseTransport := a.HTTP.Transport
	a.HTTP.Transport = fixtureTransport(func(req *http.Request) (*http.Response, error) {
		if req.Method == http.MethodPut && req.URL.Path == "/configs" {
			m, _, err := a.load()
			if err != nil {
				t.Fatal(err)
			}
			loaded = append(loaded, m.Applied)
			if len(loaded) == 1 {
				resp := proxyTestResponse(req, "")
				resp.StatusCode = http.StatusBadRequest
				return resp, nil
			}
		}
		return baseTransport.RoundTrip(req)
	})
	got, err := a.ImportProfile(t.Context(), ProfileDraft{Address: source})
	var detail *diagnostic.Error
	if !errors.As(err, &detail) ||
		detail.Code != "diagnostic.profile.firstImportNotApplied" || !strings.Contains(err.Error(), "HTTP 400") {
		t.Fatalf("partially completed import = %+v, %v", got, err)
	}
	m, target, err := a.load()
	if err != nil || target != previous || m.Applied != "default" {
		t.Fatalf("previous configuration was not restored: %q %q, %v", target, m.Applied, err)
	}
	lib, _, err := a.library().Load()
	if err != nil || len(lib.Profiles) != 1 {
		t.Fatalf("expected one saved subscription: %+v, %v", lib.Profiles, err)
	}
	p := namedProfile(t, a, "My Profile")
	if got != (ProfileImportResult{ID: p.ID, Name: p.Name}) {
		t.Fatalf("partial import did not identify saved profile: %+v", got)
	}
	if !p.Validated {
		t.Fatal("saved profile lost its validation")
	}
	if !slices.Equal(loaded, []string{p.ID, "default"}) || len(svc.actions) != 0 {
		t.Fatalf("expected candidate and rollback reloads, got %v; actions %v", loaded, svc.actions)
	}
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply(t.Context(), p.ID); err != nil {
		t.Fatalf("selecting saved snapshot with unavailable source failed: %v", err)
	}
}
