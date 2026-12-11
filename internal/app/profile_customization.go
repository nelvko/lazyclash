package app

import (
	"context"
	"encoding/json"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/profile"
)

// ProfileCustomization is a private editor snapshot. The three scoped
// documents, drafts and preview bytes may contain credentials.
type ProfileCustomization struct {
	ProfileID              string
	ProfileName            string
	Token                  string                `json:"-"`
	Edits                  mihomo.ConfigEdits    `json:"-"`
	Documents              profile.Customization `json:"-"`
	YAMLKind               string                `json:"-"`
	YAMLText               string                `json:"-"`
	documentEdits          uint8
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
		record, err := a.recipeRecord(lib, id)
		if err != nil {
			return err
		}
		m, target, err := a.buildTarget()
		if err != nil {
			return err
		}
		if draft.Token == "" || draft.Token != customizationToken(record, m, entry.Spec.Customization) {
			return diagnostic.New("diagnostic.profile.customizationConflict", "profile configuration changed while editing. Reopen customization to review its latest content")
		}
		docs, touched, err := mergeCustomizationDocuments(entry.Spec.Customization, draft)
		if err != nil {
			return err
		}
		previous := editState(lib, id)
		entry.Spec.Customization = docs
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
			out.Token, out.documentEdits = draft.Token, touched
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

func customizationToken(record buildRecord, m manifest, docs profile.Customization) string {
	// Exact recipe bytes participate in optimistic editor concurrency even
	// when the applied recipe fingerprint ignores comments and formatting.
	raw, _ := json.Marshal([]any{m.ID, m.Applied, record.fingerprint(),
		digest([]byte(docs.Rules)), digest([]byte(docs.Proxies)), digest([]byte(docs.Groups)),
		digest([]byte(docs.Overrides)), docs.OverridesDisabled})
	return digest(raw)
}

func (a *App) customizationDraft(lib profile.Library, id string, m manifest, installed bool) (ProfileCustomization, error) {
	entry, ok := lib.Profiles[id]
	if !ok {
		return ProfileCustomization{}, diagnostic.New("diagnostic.profile.missing", "profile does not exist")
	}
	record, err := a.recipeRecord(lib, id)
	if err != nil {
		return ProfileCustomization{}, err
	}
	applied := installed && m.Applied == id
	pending := applied && (m.Build == nil || m.Build.fingerprint() != record.fingerprint())
	global, local := lib.Global, profileOverride(lib, id)
	out := ProfileCustomization{
		ProfileID: id, ProfileName: entry.Name, Token: customizationToken(record, m, entry.Spec.Customization),
		GlobalOverride: []byte(global.Overrides), ProfileOverride: []byte(local.Overrides),
		Documents:             entry.Spec.Customization,
		GlobalOverrideEnabled: global.Effective() != "", ProfileOverrideEnabled: local.Effective() != "",
		HasGlobalOverride: global.Overrides != "", HasProfileOverride: local.Overrides != "",
		Applied: applied, Pending: pending, Validated: applied && !pending || entry.Validated && entry.ValidatedGlobal == global.ValidationStamp(),
	}
	out.Edits, err = decodeProfileEdits(entry.Spec.Customization)
	if err != nil {
		return out, err
	}
	out.Effective, out.Source, out.View, out.BuildError = a.buildRecipeView(record, m, true)
	return out, nil
}
