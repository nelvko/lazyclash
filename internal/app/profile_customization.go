package app

import (
	"context"
	"encoding/json"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/profile"
)

// ProfileCustomization is a private editor snapshot. Only Edits is written
// back. Source, overrides and preview bytes may contain credentials.
type ProfileCustomization struct {
	ProfileID              string
	ProfileName            string
	Token                  string                `json:"-"`
	Edits                  mihomo.ConfigEdits    `json:"-"`
	View                   mihomo.ConfigEditView `json:"-"`
	Source                 []byte                `json:"-"`
	Effective              []byte                `json:"-"`
	GlobalOverride         []byte                `json:"-"`
	ProfileOverride        []byte                `json:"-"`
	BuildError             error                 `json:"-"`
	GlobalOverrideEnabled  bool
	ProfileOverrideEnabled bool
	HasGlobalOverride      bool
	HasProfileOverride     bool
	Applied                bool
	Pending                bool
	Validated              bool
	Reloaded               bool `json:"-"` // Only set on a Save that commits a confirmed hot reload.
}

// GetProfileCustomization uses the current library snapshot, including edits
// saved for profiles that are inactive. An empty ID selects the active subscription.
func (a *App) GetProfileCustomization(ctx context.Context, id string) (ProfileCustomization, error) {
	var out ProfileCustomization
	err := a.locked(ctx, func() error {
		lib, _, err := a.library().Load()
		if err != nil {
			return err
		}
		m, installed, err := a.buildContext()
		if err != nil {
			return err
		}
		if id == "" {
			id = m.Applied
		}
		out, err = a.customizationDraft(lib, id, m, installed)
		if err != nil {
			return err
		}
		return ctx.Err()
	})
	return out, err
}

// PreviewProfileCustomization builds the edited draft from the same source and
// YAML layers as Save. It leaves the library, generation and core untouched.
func (a *App) PreviewProfileCustomization(ctx context.Context, draft ProfileCustomization) (ProfileCustomization, error) {
	return a.reviewProfileCustomization(ctx, draft, false)
}

func (a *App) SaveProfileCustomization(ctx context.Context, draft ProfileCustomization) (ProfileCustomization, error) {
	return a.reviewProfileCustomization(ctx, draft, true)
}

func (a *App) reviewProfileCustomization(ctx context.Context, draft ProfileCustomization, save bool) (ProfileCustomization, error) {
	var out ProfileCustomization
	err := a.locked(ctx, func() error {
		lib, old, err := a.library().Load()
		if err != nil {
			return err
		}
		id := draft.ProfileID
		entry, ok := lib.Profiles[id]
		if !ok {
			return diagnostic.New("diagnostic.profile.missing", "profile does not exist")
		}
		record, err := recipeRecord(lib, id)
		if err != nil {
			return err
		}
		m, target, err := a.buildTarget()
		if err != nil {
			return err
		}
		if draft.Token == "" || draft.Token != customizationToken(record, m) {
			return diagnostic.New("diagnostic.profile.customizationConflict", "profile configuration changed while editing. Reopen customization to review its latest content")
		}
		raw, err := mihomo.EncodeConfigEdits(draft.Edits)
		if err != nil {
			return err
		}
		previous := editState(lib, id)
		entry.Spec.Edits = string(raw)
		lib.Profiles[id] = entry
		if save && editState(lib, id) != previous {
			reloaded := false
			reload := func(client controller.Client, ctx context.Context) (bool, error) {
				replied, err := client.Reload(ctx)
				reloaded = replied && err == nil
				return replied, err
			}
			if err := a.commitCustomizationWithReload(ctx, lib, old, id, previous, m, target, nil, reload); err != nil {
				return err
			}
			if err := a.readSavedCustomization(&out, id); err != nil {
				return err
			}
			out.Reloaded = reloaded
			return nil
		}
		out, err = a.customizationDraft(lib, id, m, target != "")
		if err == nil && !save {
			// Each keystroke still reviews the same saved snapshot.
			out.Token = draft.Token
		}
		if err == nil && save {
			err = out.BuildError
		}
		if err != nil {
			return err
		}
		return ctx.Err()
	})
	return out, err
}

// Read within the Save lock so the refreshed draft reports committed metadata.
func (a *App) readSavedCustomization(out *ProfileCustomization, id string) error {
	lib, _, err := a.library().Load()
	if err != nil {
		return err
	}
	m, installed, err := a.buildContext()
	if err != nil {
		return err
	}
	*out, err = a.customizationDraft(lib, id, m, installed)
	return err
}

func customizationToken(record buildRecord, m manifest) string {
	raw, _ := json.Marshal([]string{m.ID, m.Applied, record.fingerprint()})
	return digest(raw)
}

func (a *App) customizationDraft(lib profile.Library, id string, m manifest, installed bool) (ProfileCustomization, error) {
	entry, ok := lib.Profiles[id]
	if !ok {
		return ProfileCustomization{}, diagnostic.New("diagnostic.profile.missing", "profile does not exist")
	}
	record, err := recipeRecord(lib, id)
	if err != nil {
		return ProfileCustomization{}, err
	}
	applied := installed && m.Applied == id
	pending := applied && (m.Build == nil || m.Build.fingerprint() != record.fingerprint())
	global, local := lib.Global, profileOverride(lib, id)
	out := ProfileCustomization{
		ProfileID: id, ProfileName: entry.Name, Token: customizationToken(record, m),
		GlobalOverride: []byte(global.Overrides), ProfileOverride: []byte(local.Overrides),
		GlobalOverrideEnabled: global.Effective() != "", ProfileOverrideEnabled: local.Effective() != "",
		HasGlobalOverride: global.Overrides != "", HasProfileOverride: local.Overrides != "",
		Applied: applied, Pending: pending, Validated: applied && !pending || entry.Validated && entry.ValidatedGlobal == global.ValidationStamp(),
	}
	out.Edits, err = mihomo.DecodeConfigEdits([]byte(entry.Spec.Edits))
	if err != nil {
		return out, err
	}
	out.Effective, out.Source, out.View, out.BuildError = a.buildRecipeView(record, m, true)
	if out.Source == nil && out.BuildError != nil {
		return out, out.BuildError
	}
	return out, nil
}
