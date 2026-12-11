package app

import (
	"context"
	"slices"
	"strings"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/editor"
	"github.com/nelvko/lazyclash/internal/preferences"
)

// ReadPreferences is for read-only commands: it neither creates storage nor
// runs recovery. Writers publish preferences atomically.
func (a *App) ReadPreferences(ctx context.Context) (preferences.Values, error) {
	if err := ctx.Err(); err != nil {
		return preferences.Values{}, err
	}
	p, _, err := preferences.Read(a.SettingsDir)
	return p, err
}

func (a *App) SaveNetworkPreferences(ctx context.Context, cfg download.Config) error {
	return preferences.Edit(ctx, a.Home, a.SettingsDir, func(p *preferences.Values) error {
		p.Network = p.Network.WithRoute(cfg)
		return p.Network.ValidateForSave()
	})
}

// SaveClientSetting atomically changes only the requested setting. Operations
// already in flight keep their own request policy and no runtime is restarted.
func (a *App) SaveClientSetting(ctx context.Context, key preferences.ClientSetting, value string) (preferences.ClientSettings, error) {
	var saved preferences.ClientSettings
	err := preferences.Edit(ctx, a.Home, a.SettingsDir, func(p *preferences.Values) error {
		next, err := p.Client.With(key, value)
		if err != nil {
			return err
		}
		saved, p.Client = next, next
		return nil
	})
	return saved, err
}

func (a *App) SetGuideDismissed(ctx context.Context, dismissed bool) error {
	return preferences.Edit(ctx, a.Home, a.SettingsDir, func(p *preferences.Values) error { p.GuideDismissed = dismissed; return nil })
}

// SaveEditorPreference stores the user's command, or an empty string for automatic selection.
func (a *App) SaveEditorPreference(ctx context.Context, command string) error {
	command = strings.TrimSpace(command)
	if err := editor.Validate(command); err != nil {
		return err
	}
	return preferences.Edit(ctx, a.Home, a.SettingsDir, func(p *preferences.Values) error { p.Editor = command; return nil })
}

// SaveLanguagePreference changes presentation only and preserves other preferences.
func (a *App) SaveLanguagePreference(ctx context.Context, language string) error {
	if language != "auto" && language != "en" && language != "zh-Hans" {
		return diagnostic.New("language.unsupported", "Language must be auto, en or zh-Hans")
	}
	return preferences.Edit(ctx, a.Home, a.SettingsDir, func(p *preferences.Values) error { p.Language = language; return nil })
}

func (a *App) SaveThemePreference(ctx context.Context, theme string) error {
	if !preferences.ValidTheme(theme) {
		return diagnostic.New("theme.unsupported", "Theme must be Light, Dark or Auto")
	}
	return preferences.Edit(ctx, a.Home, a.SettingsDir, func(p *preferences.Values) error { p.Theme = theme; return nil })
}

func (a *App) SaveStartPagePreference(ctx context.Context, page string) error {
	if !slices.Contains(preferences.StartPages(), page) {
		return diagnostic.New("startPage.unsupported", "Unknown startup page")
	}
	return preferences.Edit(ctx, a.Home, a.SettingsDir, func(p *preferences.Values) error { p.StartPage = page; return nil })
}

// SaveKeyHintsPreference changes presentation without replacing other preferences.
func (a *App) SaveKeyHintsPreference(ctx context.Context, hidden bool) error {
	return preferences.Edit(ctx, a.Home, a.SettingsDir, func(p *preferences.Values) error { p.HideKeyHints = hidden; return nil })
}

func (a *App) markHasRunLocked(ctx context.Context) error {
	p, old, err := preferences.Read(a.SettingsDir)
	if err != nil || p.HasRun {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	p.HasRun = true
	return preferences.Write(ctx, a.SettingsDir, p, old)
}
