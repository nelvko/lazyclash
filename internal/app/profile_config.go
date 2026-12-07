package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/profile"
)

// buildRecord pins a profile's content and overrides for one generation.
// Later downloads, renames and address edits cannot change its restart inputs.
type buildRecord struct {
	Profile string        `json:"profile"`
	Recipe  *profile.Spec `json:"recipe,omitempty"`
}

func (r buildRecord) fingerprint() string { raw, _ := json.Marshal(r); return digest(raw) }

func (a *App) library() profile.Repository {
	return profile.Repository{Root: filepath.Join(a.Home, "configuration")}
}

func (a *App) buildContext() (manifest, bool, error) {
	m, target, err := a.buildTarget()
	return m, target != "", err
}

func (a *App) buildTarget() (manifest, string, error) {
	m, target, err := a.load()
	if errors.Is(err, os.ErrNotExist) {
		return manifest{Secret: "structure-validation-only", Port: 7897, accessRules: mihomo.AccessRules{LANAllowedIPs: mihomo.DefaultLANAllowedIPs}}, "", nil
	}
	return m, target, err
}

func recipeRecord(lib profile.Library, name string) (buildRecord, error) {
	record := buildRecord{Profile: name}
	if name == "default" {
		return record, nil
	}
	entry, ok := lib.Profiles[name]
	if !ok {
		return record, diagnostic.New("diagnostic.profile.missing", "profile does not exist")
	}
	p := entry.Spec
	if p.Core != "mihomo" {
		return record, diagnostic.New("diagnostic.profile.unsupportedCore", "this profile requires an unsupported core")
	}
	record.Recipe = &p
	return record, nil
}

func (a *App) buildProfile(ctx context.Context, lib profile.Library, name string, m manifest, engine bool) ([]byte, buildRecord, error) {
	record, err := recipeRecord(lib, name)
	if err != nil {
		return nil, record, err
	}
	cfg, err := a.buildRecipe(record, m)
	if err == nil && engine {
		err = a.validateRecipe(ctx, name, m, cfg)
	}
	return cfg, record, err
}

// Use the generation's immutable inputs. Library edits and downloads may be
// newer than the profile that the user actually applied.
func (a *App) buildAppliedRecipe(m manifest) ([]byte, error) {
	if m.Build == nil || m.Build.Profile != m.Applied ||
		(m.Applied != "default" && (m.Build.Recipe == nil || m.Build.Recipe.Core != "mihomo")) {
		return nil, diagnostic.New("diagnostic.profile.pinnedRecipeMissing", "could not identify the applied profile recipe")
	}
	return a.buildRecipe(*m.Build, m)
}

func (a *App) buildRecipe(record buildRecord, m manifest) ([]byte, error) {
	opts := mihomo.BuildOptions{
		Controller: m.Controller, Secret: m.Secret, MixedPort: m.Port, Listeners: m.Listeners,
		ProxyUsers:  m.proxyUsers,
		AccessRules: &m.accessRules,
		General:     m.CoreSettings, Mode: m.Mode, TUN: m.TUN, ServiceName: a.Name,
	}
	if record.Profile == "default" {
		opts.Base = []byte(mihomo.DefaultProfile)
	} else {
		base, err := a.library().Read(record.Recipe.Revision)
		if err != nil {
			return nil, err
		}
		opts.Base = base
		opts.Overrides = []byte(record.Recipe.Overrides)
	}
	cfg, err := mihomo.Build(opts)
	if err != nil {
		return nil, diagnostic.New("diagnostic.profile.build", "profile %s could not be built: %w", record.Profile, err)
	}
	return cfg, nil
}

func (a *App) validateRecipe(ctx context.Context, name string, m manifest, cfg []byte) error {
	bin, _, _ := a.paths()
	candidate, err := a.prepareGeoCandidate(ctx, bin, m, cfg)
	if err != nil {
		return diagnostic.New("diagnostic.profile.validate", "profile %s failed core validation: %w", name, err)
	}
	candidate.Close()
	return nil
}
