package app

import (
	"crypto/rand"
	"encoding/hex"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/profile"
)

func newProfileID(lib profile.Library, preferred string) (string, error) {
	available := func(id string) bool {
		_, profile := lib.Profiles[id]
		return !profile
	}
	// Use an explicit name as the initial ID when it fits the identifier format.
	// The display label can subsequently change without changing this ID.
	if profile.ValidID(preferred) && available(preferred) {
		return preferred, nil
	}
	for {
		var value [16]byte
		if _, err := rand.Read(value[:]); err != nil {
			return "", err
		}
		id := "p-" + hex.EncodeToString(value[:])
		if available(id) {
			return id, nil
		}
	}
}

func resolveProfileID(lib profile.Library, reference string) (string, error) {
	if _, ok := lib.Profiles[reference]; ok {
		return reference, nil
	}
	key := profile.NameKey(reference)
	for id, entry := range lib.Profiles {
		if profile.NameKey(entry.Name) == key {
			return id, nil
		}
	}
	return "", diagnostic.New("diagnostic.profile.missing", "profile does not exist")
}

func nameProfile(lib *profile.Library, id string, candidate profile.NameCandidate) {
	entry := lib.Profiles[id]
	entry.Name = profile.UniqueName(candidate.Name, lib.Profiles, id)
	entry.NameBase, entry.NameSource = candidate.Name, candidate.Source
	lib.Profiles[id] = entry
}
