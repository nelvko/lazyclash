package app

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"slices"
	"testing"
)

func TestRelocateProfilePersistsOrderWithoutChangingSelection(t *testing.T) {
	a, svc := installedApp(t)
	for _, id := range []string{"gamma", "alpha", "beta"} {
		addFixtureProfile(t, a, id)
	}
	if err := a.Apply(t.Context(), "gamma"); err != nil {
		t.Fatal(err)
	}
	before, err := a.Snapshot(t.Context())
	if err != nil || !slices.Equal(before.Profiles, []string{"alpha", "beta", "gamma"}) {
		t.Fatalf("initial profile order = %v, error = %v", before.Profiles, err)
	}
	libraryBefore, _, err := a.library().Load()
	if err != nil {
		t.Fatal(err)
	}
	actionsBefore := len(svc.actions)
	for _, move := range []struct {
		id, neighbor string
		after        bool
	}{
		{"gamma", "alpha", false},
		{"alpha", "beta", true},
		{"alpha", "beta", true}, // Retrying the same move keeps the saved order.
	} {
		if err := a.RelocateProfile(t.Context(), move.id, move.neighbor, move.after); err != nil {
			t.Fatal(err)
		}
	}
	after, err := a.Snapshot(t.Context())
	if err != nil || !slices.Equal(after.Profiles, []string{"gamma", "beta", "alpha"}) {
		t.Fatalf("saved profile order = %v, error = %v", after.Profiles, err)
	}
	if len(svc.actions) != actionsBefore || after.Generation != before.Generation || after.Applied != before.Applied {
		t.Fatalf("reorder changed runtime: generation %q, selection %q, actions %v", after.Generation, after.Applied, svc.actions)
	}
	libraryAfter, _, err := a.library().Load()
	if err != nil || !maps.Equal(libraryBefore.Profiles, libraryAfter.Profiles) {
		t.Fatalf("reorder changed profile metadata: %v", err)
	}
	listed, err := a.ListProfiles(t.Context())
	if err != nil || !slices.Equal(listed, after.ProfileDetails) {
		t.Fatalf("listing and snapshot disagree: %v", err)
	}
	for i, profile := range listed {
		if profile.ID != after.Profiles[i] {
			t.Fatalf("profile details out of order at %d: %q", i, profile.ID)
		}
	}
}

func TestRelocateProfileOrderFollowsImportsAndDeletes(t *testing.T) {
	a, _ := installedApp(t)
	for _, id := range []string{"a", "b", "c"} {
		addFixtureProfile(t, a, id)
	}
	if err := a.RelocateProfile(t.Context(), "c", "a", false); err != nil {
		t.Fatal(err)
	}
	if err := a.DeleteProfileWithReplacement(t.Context(), "a", "b"); err != nil {
		t.Fatal(err)
	}
	_, before, err := a.library().Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := a.RelocateProfile(t.Context(), "b", "a", false); err == nil {
		t.Fatal("reorder accepted a deleted neighbor")
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if err := a.RelocateProfile(canceled, "b", "c", false); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled reorder returned %v", err)
	}
	_, after, err := a.library().Load()
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("reorder saved a change after failure: %v", err)
	}
	addFixtureProfile(t, a, "a")
	snapshot, err := a.Snapshot(t.Context())
	if err != nil || !slices.Equal(snapshot.Profiles, []string{"c", "b", "a"}) {
		t.Fatalf("profile order after importing a new subscription = %v, error = %v", snapshot.Profiles, err)
	}
}
