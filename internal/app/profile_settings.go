package app

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/nelvko/lazyclash/internal/configuration"
	"github.com/nelvko/lazyclash/internal/diagnostic"
)

// ProfileSettings is read on demand by the editor. Private request details
// stay out of ProfileInfo and Snapshot.
type ProfileSettings struct {
	ID          string
	Name        string
	Description string
	Address     string `json:"-"`
	UserAgent   string `json:"-"`
	reviewed    string
}

func profileSettings(id string, record configuration.ProfileRecord) ProfileSettings {
	// Quota, timestamps and recipe revisions can change while the form is
	// open. They are never copied back from the form.
	fields := [...]string{id, record.Name, record.NameSource, record.NameBase, record.Description, record.Address, record.UserAgent}
	reviewed, _ := json.Marshal(fields)
	return ProfileSettings{
		ID: id, Name: record.Name, Description: record.Description, Address: record.Address, UserAgent: record.UserAgent,
		reviewed: digest(reviewed),
	}
}

func (a *App) GetProfileSettings(ctx context.Context, id string) (ProfileSettings, error) {
	var settings ProfileSettings
	err := a.locked(ctx, func() error {
		lib, _, err := a.library().Load()
		if err != nil {
			return err
		}
		entry, ok := lib.Profiles[id]
		if !ok {
			return diagnostic.New("diagnostic.profile.missing", "profile does not exist")
		}
		settings = profileSettings(id, entry)
		return nil
	})
	return settings, err
}

// SaveProfileSettings commits the edited fields together. An unchanged name
// keeps its provenance, including when a replacement source provides a title.
func (a *App) SaveProfileSettings(ctx context.Context, edited ProfileSettings) error {
	edited.Name = configuration.CleanName(edited.Name)
	if edited.Name == "" {
		return diagnostic.New("diagnostic.profile.emptyName", "profile name must not be empty")
	}
	edited.Description = configuration.CleanDescription(edited.Description)
	edited.Address = strings.TrimSpace(edited.Address)
	userAgent, err := configuration.SourceUserAgent(edited.Address, edited.UserAgent)
	if err != nil {
		return err
	}
	edited.UserAgent = userAgent
	var request *profileSourceUpdate
	err = a.locked(ctx, func() error {
		lib, old, err := a.library().Load()
		if err != nil {
			return err
		}
		id := edited.ID
		entry, ok := lib.Profiles[id]
		if !ok {
			return diagnostic.New("diagnostic.profile.missing", "profile does not exist")
		}
		current := profileSettings(id, entry)
		if current.reviewed != edited.reviewed {
			return profileSettingsChanged()
		}
		if current == edited {
			return nil
		}
		addressChanged := edited.Address != current.Address
		if addressChanged || edited.UserAgent != current.UserAgent {
			m, _, err := a.profileImportTarget()
			if err != nil {
				return err
			}
			request = &profileSourceUpdate{
				target: downloadTarget(m.ID, id, entry), address: edited.Address, userAgent: edited.UserAgent,
				changeAddress: addressChanged, settings: &edited,
			}
			_, err = a.library().Read(entry.Spec.Revision)
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		edited.applyMetadata(&lib)
		return a.library().Save(lib, old)
	})
	if err != nil || request == nil {
		return err
	}
	return a.downloadProfileUpdate(ctx, *request)
}

func (s ProfileSettings) applyMetadata(lib *configuration.Library) {
	entry := lib.Profiles[s.ID]
	entry.Description = s.Description
	lib.Profiles[s.ID] = entry
	if s.Name != entry.Name {
		nameProfile(lib, s.ID, configuration.NameCandidate{Name: s.Name, Source: configuration.NameCustom})
	}
}

func profileSettingsChanged() error {
	return diagnostic.New("diagnostic.profile.settingsChanged", "Profile settings changed. Reopen settings to edit the latest values.")
}
