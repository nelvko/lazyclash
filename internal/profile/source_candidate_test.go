package profile

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func assertCandidateAbsent(t *testing.T, paths ...string) {
	t.Helper()
	for _, path := range paths {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("candidate residue remains at %s: %v", filepath.Base(path), err)
		}
	}
}

func writeCrashReceipt(t *testing.T, path string, stage sourceReceipt) {
	t.Helper()
	raw, err := json.Marshal(stage)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, sourceCandidateMode); err != nil {
		t.Fatal(err)
	}
}

func TestLiveSourceCandidateSurvivesNestedRepositoryLoadAndCleanupIsIdempotent(t *testing.T) {
	r, _, _, original := publishedRepository(t)
	candidate, sidecar, err := r.candidatePaths(primaryID)
	if err != nil {
		t.Fatal(err)
	}
	first := []byte("# new raw source\nrules: ['MATCH,DIRECT']\n")
	cleanup, err := r.StageSource(primaryID, first)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if _, _, err := (Repository{Root: r.Root}).Load(); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(candidate); err != nil || !bytes.Equal(got, first) {
		t.Fatal("nested repository read removed the live candidate", err)
	}
	if accepted, err := r.ReadSource(primaryID, Hash(original)); err != nil || !bytes.Equal(accepted, original) {
		t.Fatal("candidate altered the accepted source", err)
	}
	cleanup()
	assertCandidateAbsent(t, candidate, sidecar)
	next := []byte("# later stage\n")
	cleanupNext, err := r.StageSource(primaryID, next)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanupNext()
	cleanup()
	if got, err := os.ReadFile(candidate); err != nil || !bytes.Equal(got, next) {
		t.Fatal("cleanup from an earlier stage removed the current candidate", err)
	}
}

func TestLoadRemovesOwnedCrashResidueWithoutRefreshing(t *testing.T) {
	for _, state := range []string{"reservation", "reserved-empty", "partial-yaml", "complete"} {
		t.Run(state, func(t *testing.T) {
			r, _, old, accepted := publishedRepository(t)
			path, sidecar, err := r.candidatePaths(primaryID)
			if err != nil {
				t.Fatal(err)
			}
			const target = "# planned download\nrules: ['MATCH,REJECT']\n"
			stage := sourceReceipt{
				Version: sourceCandidateVersion, Process: strings.Repeat("0", 32), Token: strings.Repeat("1", 32),
				Revision: Hash([]byte(target)), Size: len(target),
			}
			if state != "reservation" {
				payload := ""
				if state == "partial-yaml" {
					payload = target[:20]
				} else if state == "complete" {
					payload, stage.Complete = target, true
				}
				if err := os.WriteFile(path, []byte(payload), sourceCandidateMode); err != nil {
					t.Fatal(err)
				}
				if state != "reserved-empty" {
					info, err := os.Lstat(path)
					if err != nil {
						t.Fatal(err)
					}
					if stage.Identity, err = candidateIdentityOf(info); err != nil {
						t.Fatal(err)
					}
				}
			}
			writeCrashReceipt(t, sidecar, stage)
			if _, index, err := (Repository{Root: r.Root}).Load(); err != nil || !bytes.Equal(index, old) {
				t.Fatal("opening the catalog could not reconcile interrupted private staging", err)
			}
			assertCandidateAbsent(t, path, sidecar)
			if got, err := r.ReadSource(primaryID, Hash(accepted)); err != nil || !bytes.Equal(got, accepted) {
				t.Fatal("candidate recovery modified published source", err)
			}
		})
	}
}

func TestCandidateCleanupDoesNotRemoveUnrecognizedFilesOrScanForSubscriptions(t *testing.T) {
	for _, state := range []string{"no receipt", "invalid receipt", "changed complete candidate", "symlink candidate", "unindexed directory"} {
		t.Run(state, func(t *testing.T) {
			r, _, _, _ := publishedRepository(t)
			id := primaryID
			if state == "unindexed directory" {
				id = secondaryID
				if err := os.Mkdir(filepath.Join(r.Root, profilesDirectory, id), 0700); err != nil {
					t.Fatal(err)
				}
			}
			path, sidecar, err := r.candidatePaths(id)
			if err != nil {
				t.Fatal(err)
			}
			const note = "# reserved filename has external contents\n"
			if err := os.WriteFile(path, []byte(note), sourceCandidateMode); err != nil {
				t.Fatal(err)
			}
			if state == "invalid receipt" {
				if err := os.WriteFile(sidecar, []byte("not a receipt\n"), sourceCandidateMode); err != nil {
					t.Fatal(err)
				}
			}
			if state == "changed complete candidate" || state == "symlink candidate" || state == "unindexed directory" {
				info, err := os.Lstat(path)
				if err != nil {
					t.Fatal(err)
				}
				identity, err := candidateIdentityOf(info)
				if err != nil {
					t.Fatal(err)
				}
				revision := Hash([]byte(note))
				if state == "changed complete candidate" {
					revision = Hash([]byte(strings.TrimRight(note, "\n") + "*"))
				}
				writeCrashReceipt(t, sidecar, sourceReceipt{
					Version: sourceCandidateVersion, Process: strings.Repeat("0", 32), Token: strings.Repeat("1", 32),
					Revision: revision, Size: len(note), Identity: identity, Complete: true,
				})
			}
			if state == "symlink candidate" {
				out := filepath.Join(t.TempDir(), "outside.yaml")
				if err := os.Rename(path, out); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(out, path); err != nil {
					t.Fatal(err)
				}
			}
			if lib, _, err := r.Load(); err != nil || len(lib.Profiles) != 1 {
				t.Fatal("unrecognized files blocked the index", err)
			}
			if got, err := os.ReadFile(path); err != nil || string(got) != note {
				t.Fatal("repository deleted or modified unrecognized data", err)
			}
			if state != "no receipt" {
				if _, err := os.Lstat(sidecar); err != nil {
					t.Fatal("repository removed the receipt for unrecognized data", err)
				}
			}
			if state == "symlink candidate" {
				if _, err := os.Readlink(path); err != nil {
					t.Fatal("candidate link was replaced or followed for a write", err)
				}
			}
			if state != "unindexed directory" {
				if cleanup, err := r.StageSource(id, []byte("mode: rule\n")); err == nil || cleanup != nil {
					t.Fatal("stage would overwrite unrecognized candidate data", err)
				}
			}
		})
	}
}
