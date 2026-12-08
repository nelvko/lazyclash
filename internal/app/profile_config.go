package app

import (
	"context"
	"encoding/json"
	"path/filepath"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/profile"
)

// buildRecord pins a profile's content and overrides for one generation.
// Later downloads, renames and address edits cannot change its restart inputs.
type buildRecord struct {
	Profile        string                `json:"profile"`
	Recipe         *profile.Spec         `json:"recipe,omitempty"`
	GlobalOverride string                `json:"global_override,omitempty"`
	Default        profile.Customization `json:"default,omitzero"`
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
	if a.installationAbsent(err) {
		return manifest{Secret: "structure-validation-only", Port: 7897, accessRules: mihomo.AccessRules{LANAllowedIPs: mihomo.DefaultLANAllowedIPs}}, "", nil
	}
	return m, target, err
}

func recipeRecord(lib profile.Library, name string) (buildRecord, error) {
	record := buildRecord{Profile: name, GlobalOverride: lib.Global.Effective()}
	if name == "default" {
		record.Default = effectiveCustomization(lib.Default)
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
	p.Customization = effectiveCustomization(p.Customization)
	record.Recipe = &p
	return record, nil
}

func effectiveCustomization(c profile.Customization) profile.Customization {
	c.Override = profile.Override{Overrides: c.Effective()}
	return c
}

type profileBuild struct {
	config  []byte
	recipe  buildRecord
	notices int
}

func (a *App) buildProfile(ctx context.Context, lib profile.Library, name string, m manifest, engine bool) (profileBuild, error) {
	record, err := recipeRecord(lib, name)
	if err != nil {
		return profileBuild{}, err
	}
	return a.buildProfileRecipe(ctx, record, m, engine)
}

func (a *App) buildProfileRecipe(ctx context.Context, record buildRecord, m manifest, engine bool) (profileBuild, error) {
	cfg, _, view, err := a.buildRecipeView(record, m, true)
	if err == nil && engine {
		err = a.validateRecipe(ctx, record.Profile, m, cfg)
	}
	return profileBuild{config: cfg, recipe: record, notices: len(view.Notices) + len(view.Managed)}, err
}

// Use the generation's immutable inputs. Library edits and downloads may be
// newer than the profile that the user actually applied.
func (a *App) buildAppliedRecipe(m manifest) ([]byte, error) {
	if m.Build == nil || m.Build.Profile != m.Applied ||
		(m.Applied != "default" && (m.Build.Recipe == nil || m.Build.Recipe.Core != "mihomo")) {
		return nil, missingPinnedRecipe()
	}
	return a.buildRecipe(*m.Build, m)
}

func (a *App) buildRecipe(record buildRecord, m manifest) ([]byte, error) {
	cfg, _, _, err := a.buildRecipeView(record, m, false)
	return cfg, err
}

func (a *App) buildRecipeView(record buildRecord, m manifest, preview bool) ([]byte, []byte, mihomo.ConfigEditView, error) {
	var view mihomo.ConfigEditView
	opts := mihomo.BuildOptions{
		Controller: m.Controller, Secret: m.Secret, MixedPort: m.Port, Listeners: m.Listeners,
		ProxyUsers: m.proxyUsers, AccessRules: &m.accessRules, General: m.CoreSettings,
		Mode: m.Mode, TUN: m.TUN, ServiceName: a.Name, GlobalOverride: []byte(record.GlobalOverride),
	}
	customization := record.Default
	if record.Profile == "default" {
		opts.Base = []byte(mihomo.DefaultProfile)
	} else {
		if record.Recipe == nil {
			return nil, nil, view, missingPinnedRecipe()
		}
		base, err := a.library().Read(record.Recipe.Revision)
		if err != nil {
			return nil, nil, view, err
		}
		opts.Base = base
		customization = record.Recipe.Customization
	}
	opts.Overrides = []byte(customization.Effective())
	var err error
	opts.Edits, err = mihomo.DecodeConfigEdits([]byte(customization.Edits))
	if err != nil {
		return nil, opts.Base, view, diagnostic.New("diagnostic.profile.build", "profile %s could not be built: %w", record.Profile, err)
	}
	var cfg []byte
	if preview {
		cfg, view, err = mihomo.BuildWithReport(opts)
	} else {
		cfg, err = mihomo.Build(opts)
	}
	if err != nil {
		err = diagnostic.New("diagnostic.profile.build", "profile %s could not be built: %w", record.Profile, err)
	}
	return cfg, opts.Base, view, err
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
