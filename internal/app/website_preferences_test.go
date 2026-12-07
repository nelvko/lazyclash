package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/preferences"
)

func TestWebsitePreferencesPersistDefaultsEditsAndAnEmptyList(t *testing.T) {
	a, _ := testApp(t)
	path := filepath.Join(a.Home, "preferences.json")
	write(t, path, []byte(`{"Language":"zh-Hans"}`))
	p, err := a.ReadPreferences(t.Context())
	defaults := []preferences.Website{
		{Name: "GitHub", URL: "https://github.com/"},
		{Name: "Google", URL: "https://www.google.com/"},
		{Name: "Cloudflare", URL: "https://www.cloudflare.com/"},
	}
	if err != nil || !slices.Equal(p.Sites(), defaults) {
		t.Fatal(p.Sites(), err)
	}
	for _, site := range defaults {
		if _, err := a.RemoveWebsite(t.Context(), site); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.SaveThemePreference(t.Context(), preferences.ThemeLight); err != nil {
		t.Fatal(err)
	}
	p, err = a.ReadPreferences(t.Context())
	if err != nil || p.Websites == nil || len(p.Sites()) != 0 || p.Language != "zh-Hans" {
		t.Fatal(p, err)
	}
	want := preferences.Website{Name: "example.org", URL: "https://example.org/health"}
	got, err := a.AddWebsite(t.Context(), preferences.Website{URL: "  EXAMPLE.ORG:443/health "})
	if err != nil || !slices.Equal(got, []preferences.Website{want}) {
		t.Fatal(got, err)
	}
	p, err = a.ReadPreferences(t.Context())
	if err != nil || !slices.Equal(p.Sites(), got) || p.Theme != preferences.ThemeLight {
		t.Fatal(p, err)
	}
	for _, duplicate := range []preferences.Website{
		{Name: "EXAMPLE.org", URL: "sample.org"},
		{Name: "Different name", URL: "https://EXAMPLE.org:443/health"},
	} {
		if _, err := a.AddWebsite(t.Context(), duplicate); err == nil {
			t.Fatal("duplicate accepted")
		}
	}
	if current, err := a.RemoveWebsite(t.Context(), preferences.Website{Name: want.Name, URL: "https://example.org/old"}); err == nil || !slices.Equal(current, got) {
		t.Fatal("stale removal did not return the current list", current, err)
	}
	p, err = a.ReadPreferences(t.Context())
	if err != nil || !slices.Equal(p.Sites(), got) {
		t.Fatal(p, err)
	}
	if _, err := a.RemoveWebsite(t.Context(), want); err != nil {
		t.Fatal(err)
	}
	if current, err := a.RemoveWebsite(t.Context(), want); err == nil || current == nil || len(current) > 0 {
		t.Fatal("stale removal did not return an explicitly empty list", current, err)
	}
}

func TestWebsitePreferencesKeepSavedSitesAndOrder(t *testing.T) {
	a, _ := testApp(t)
	write(t, filepath.Join(a.Home, "preferences.json"), []byte(`{"Websites":[{"Name":"YouTube","URL":"https://www.youtube.com/"},{"Name":"GitHub","URL":"https://github.com/"}]}`))
	prefs, err := a.ReadPreferences(t.Context())
	want := []preferences.Website{
		{Name: "YouTube", URL: "https://www.youtube.com/"},
		{Name: "GitHub", URL: "https://github.com/"},
	}
	if err != nil || !slices.Equal(prefs.Sites(), want) {
		t.Fatalf("saved websites = %v, want %v, err = %v", prefs.Sites(), want, err)
	}
}

func TestInvalidWebsitePreferencesAreRejectedAndPreserved(t *testing.T) {
	a, _ := testApp(t)
	for _, site := range []preferences.Website{
		{URL: "https://user:private-token@example.org"}, {URL: "https://example.org/?token=private-token"},
		{URL: "example.org/#private-token"}, {URL: "ftp://example.org"}, {URL: "example.org:65536"},
		{URL: "http://bad host/"}, {URL: "https://[nothost]/"}, {URL: ""}, {Name: "line\nprivate-token", URL: "example.org"},
	} {
		if _, err := a.AddWebsite(t.Context(), site); err == nil || strings.Contains(err.Error(), "private-token") {
			t.Fatal("invalid website accepted or sensitive input echoed")
		}
	}
	path := filepath.Join(a.Home, "preferences.json")
	assertMissing(t, path)
	write(t, path, []byte(`{"Websites":[{"Name":"Example","URL":"https://example.org/?token=private-token"}]}`))
	before := string(read(t, path))
	if _, err := a.ReadPreferences(t.Context()); err == nil || strings.Contains(err.Error(), "private-token") {
		t.Fatal("invalid stored URL exposed")
	}
	if err := a.SaveThemePreference(t.Context(), preferences.ThemeDark); err == nil || string(read(t, path)) != before {
		t.Fatal("invalid stored target overwritten")
	}
}

func TestUpdateWebsitePreservesPositionAndOtherSessionEdits(t *testing.T) {
	a, _ := testApp(t)
	b, err := New(a.Home, a.Name)
	if err != nil {
		t.Fatal(err)
	}
	current, err := b.AddWebsite(t.Context(), preferences.Website{URL: "status.example"})
	if err != nil {
		t.Fatal(err)
	}
	original := current[1]
	want := slices.Clone(current)
	want[1] = preferences.Website{Name: original.Name, URL: "https://google.example/check"}
	changed, err := a.UpdateWebsite(t.Context(), original, preferences.Website{Name: original.Name, URL: "GOOGLE.example:443/check"})
	if err != nil || !slices.Equal(changed, want) {
		t.Fatal(changed, err)
	}
	// A rename can keep the address, including after normalization.
	renamed := preferences.Website{Name: "Search", URL: want[1].URL}
	changed, err = b.UpdateWebsite(t.Context(), want[1], renamed)
	want[1] = renamed
	if err != nil || !slices.Equal(changed, want) {
		t.Fatal(changed, err)
	}
	for _, invalid := range []preferences.Website{
		{Name: "github", URL: "other.example"}, {Name: "Other", URL: "GITHUB.COM:443"},
		{Name: "Private", URL: "https://user:token@example.org"},
	} {
		if result, err := a.UpdateWebsite(t.Context(), renamed, invalid); err == nil || result != nil {
			t.Fatal("invalid update accepted", result, err)
		}
	}
	if result, err := a.UpdateWebsite(t.Context(), original, preferences.Website{URL: "old.example"}); err == nil || !slices.Equal(result, want) {
		t.Fatal("stale update did not return the current list", result, err)
	}
	prefs, err := b.ReadPreferences(t.Context())
	if err != nil || !slices.Equal(prefs.Sites(), want) {
		t.Fatal(prefs.Websites, err)
	}
	left, err := b.RemoveWebsite(t.Context(), renamed)
	if err != nil {
		t.Fatal(err)
	}
	if result, err := a.UpdateWebsite(t.Context(), renamed, preferences.Website{URL: "old.example"}); err == nil || !slices.Equal(result, left) {
		t.Fatal("stale update after deletion did not return the current list", result, err)
	}
}

func TestMoveWebsiteSwapsCurrentNeighborsAndPreservesOtherSessionEdits(t *testing.T) {
	a, _ := testApp(t)
	b, err := New(a.Home, a.Name)
	if err != nil {
		t.Fatal(err)
	}
	initial := preferences.DefaultWebsites()
	first, middle, last := initial[0], initial[1], initial[2]
	custom := preferences.Website{Name: "Status", URL: "https://status.example/"}
	if _, err := b.AddWebsite(t.Context(), custom); err != nil {
		t.Fatal(err)
	}
	// A separate session shifts the target to a new position before the move.
	if _, err := b.MoveWebsite(t.Context(), first, 1); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		site      preferences.Website
		direction int
		want      []preferences.Website
	}{
		{middle, -1, []preferences.Website{middle, first, last, custom}},
		{middle, 1, []preferences.Website{first, middle, last, custom}},
		{last, 1, []preferences.Website{first, middle, custom, last}},
		{last, 1, []preferences.Website{first, middle, custom, last}},
		{last, -1, []preferences.Website{first, middle, last, custom}},
	} {
		got, err := a.MoveWebsite(t.Context(), step.site, step.direction)
		if err != nil || !slices.Equal(got, step.want) {
			t.Fatal(step, got, err)
		}
		prefs, err := b.ReadPreferences(t.Context())
		if err != nil || !slices.Equal(prefs.Sites(), step.want) {
			t.Fatal("order not persisted", prefs.Websites, err)
		}
	}
	for _, direction := range []int{-2, 0, 2} {
		if got, err := a.MoveWebsite(t.Context(), last, direction); err == nil || got != nil {
			t.Fatal("invalid direction accepted", direction, got, err)
		}
	}
	remaining, err := b.RemoveWebsite(t.Context(), middle)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := a.MoveWebsite(t.Context(), middle, -1); err == nil || !slices.Equal(got, remaining) {
		t.Fatal("stale move failed to return the current list", got, err)
	}
}

func TestConcurrentWebsiteEditsPreserveOtherSessions(t *testing.T) {
	a, _ := testApp(t)
	b, err := New(a.Home, a.Name)
	if err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 2)
	go func() { _, err := a.AddWebsite(t.Context(), preferences.Website{URL: "a.example"}); errs <- err }()
	go func() { _, err := b.AddWebsite(t.Context(), preferences.Website{URL: "b.example"}); errs <- err }()
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	p, err := a.ReadPreferences(t.Context())
	if err != nil || len(p.Sites()) != len(preferences.DefaultWebsites())+2 {
		t.Fatal(p, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := a.RemoveWebsite(ctx, p.Websites[0]); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	path := filepath.Join(a.Home, "preferences.json")
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
	after, err := b.ReadPreferences(t.Context())
	if err != nil || !slices.Equal(after.Websites, p.Websites) {
		t.Fatal(after, err)
	}
}

func TestRelocateWebsiteKeepsOrderAcrossConcurrentChanges(t *testing.T) {
	a, _ := testApp(t)
	b, err := New(a.Home, a.Name)
	if err != nil {
		t.Fatal(err)
	}
	initial := preferences.DefaultWebsites()
	one, two, three := initial[0], initial[1], initial[2]
	four := preferences.Website{Name: "D", URL: "https://four.example/"}
	five := preferences.Website{Name: "E", URL: "https://five.example/"}
	for _, site := range []preferences.Website{four, five} {
		if _, err := b.AddWebsite(t.Context(), site); err != nil {
			t.Fatal(err)
		}
	}
	for _, step := range []struct {
		site, anchor preferences.Website
		after        bool
		want         []preferences.Website
	}{
		{one, four, false, []preferences.Website{two, three, one, four, five}},
		{five, two, true, []preferences.Website{two, five, three, one, four}},
		{two, four, true, []preferences.Website{five, three, one, four, two}},
		{four, five, false, []preferences.Website{four, five, three, one, two}},
		{three, three, true, []preferences.Website{four, five, three, one, two}},
	} {
		got, err := a.RelocateWebsite(t.Context(), step.site, step.anchor, step.after)
		if err != nil || !slices.Equal(got, step.want) {
			t.Fatal(step, got, err)
		}
		prefs, err := b.ReadPreferences(t.Context())
		if err != nil || !slices.Equal(prefs.Sites(), step.want) {
			t.Fatal("relocation was not persisted", prefs.Websites, err)
		}
	}
}

func TestRelocateWebsiteRejectsStaleSourceAndNeighbor(t *testing.T) {
	initial := preferences.DefaultWebsites()
	source, anchor := initial[0], initial[2]
	for _, stale := range []preferences.Website{source, anchor} {
		for _, change := range []string{"rename", "change URL", "delete"} {
			t.Run(stale.Name+"/"+change, func(t *testing.T) {
				a, _ := testApp(t)
				b, err := New(a.Home, a.Name)
				if err != nil {
					t.Fatal(err)
				}
				var current []preferences.Website
				switch change {
				case "rename":
					current, err = b.UpdateWebsite(t.Context(), stale, preferences.Website{Name: "Renamed", URL: stale.URL})
				case "change URL":
					current, err = b.UpdateWebsite(t.Context(), stale, preferences.Website{Name: stale.Name, URL: "changed.example"})
				case "delete":
					current, err = b.RemoveWebsite(t.Context(), stale)
				}
				if err != nil {
					t.Fatal(err)
				}
				if got, err := a.RelocateWebsite(t.Context(), source, anchor, true); err != errWebsiteMissing || !slices.Equal(got, current) {
					t.Fatal("stale drag did not return the current list", got, err)
				}
				prefs, err := b.ReadPreferences(t.Context())
				if err != nil || !slices.Equal(current, prefs.Sites()) {
					t.Fatal("stale drag overwrote another session", prefs.Websites, err)
				}
			})
		}
	}
}
