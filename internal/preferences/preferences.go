// Package preferences owns the per-instance preference file and its defaults.
package preferences

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/localproxy"
	"github.com/nelvko/lazyclash/internal/store"
)

const (
	ThemeLight = "light"
	ThemeDark  = "dark"
	ThemeAuto  = "auto"
)

const StartPageOverview = "overview"

const filename = "preferences.json"

// StartPages lists selectable startup pages in navigation order.
func StartPages() []string {
	return []string{StartPageOverview, "proxies", "profiles", "connections", "rules", "logs", "settings"}
}

// Values never contains controller credentials or subscription URLs.
type Values struct {
	TerminalBypass  string `json:",omitempty"`
	SystemBypass    string `json:",omitempty"`
	TerminalDefault bool   `json:",omitempty"`
	Network         download.Config
	GuideDismissed  bool
	HasRun          bool
	Language        string    `json:",omitempty"`
	Theme           string    `json:",omitempty"`
	StartPage       string    `json:",omitempty"`
	Editor          string    `json:",omitempty"`
	HideKeyHints    bool      `json:",omitempty"`
	Websites        []Website `json:",omitzero"`
}

func defaults() Values {
	return Values{Network: download.Config{Method: download.MethodDirect}, Theme: ThemeDark, StartPage: StartPageOverview}
}

// ReadLanguage reads only the saved language so CLI help can load without
// validating unrelated settings, taking a lock, or creating any files.
func ReadLanguage(home string) string {
	raw, err := store.Read(filepath.Join(home, filename))
	if err != nil {
		return ""
	}
	var saved struct{ Language string }
	if json.Unmarshal(raw, &saved) != nil {
		return ""
	}
	return saved.Language
}

// Read loads preferences and returns the original bytes for an atomic write.
func Read(home string) (Values, []byte, error) {
	path := filepath.Join(home, filename)
	raw, err := store.Read(path)
	if errors.Is(err, os.ErrNotExist) {
		return defaults(), nil, nil
	}
	if err != nil {
		return Values{}, nil, err
	}
	var p Values
	if json.Unmarshal(raw, &p) != nil {
		return p, nil, diagnostic.New("diagnostic.preferences.invalid", "invalid preferences file; preserving it for inspection")
	}
	if !ValidTheme(p.Theme) {
		p.Theme = ThemeDark
	}
	if !slices.Contains(StartPages(), p.StartPage) {
		p.StartPage = StartPageOverview
	}
	p.Network = p.Network.Normalized()
	if err := p.Network.ValidateForSave(); err != nil {
		return p, nil, diagnostic.New("diagnostic.preferences.networkInvalid", "stored download settings are invalid or contain credentials; file preserved")
	}
	if p.TerminalBypass, err = localproxy.NormalizeBypass(localproxy.TerminalBypass, p.TerminalBypass); err != nil {
		return Values{}, nil, err
	}
	if p.SystemBypass, err = localproxy.NormalizeBypass(localproxy.SystemBypass, p.SystemBypass); err != nil {
		return Values{}, nil, err
	}
	for i, site := range p.Websites {
		normalized, err := site.Normalized()
		if err != nil {
			return Values{}, nil, err
		}
		if err := CheckUniqueWebsite(p.Websites[:i], normalized); err != nil {
			return Values{}, nil, err
		}
		p.Websites[i] = normalized
	}
	return p, raw, nil
}

// Write publishes an edit based on the previously read bytes. The caller must
// hold the instance lock, or use Edit for a standalone preference change.
func Write(home string, p Values, old []byte) error {
	raw, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return store.Replace(filepath.Join(home, filename), raw, old, 0600)
}

// Edit holds the instance lock across a read, edit and atomic publication.
func Edit(ctx context.Context, home string, edit func(*Values) error) error {
	unlock, err := store.Lock(ctx, home)
	if err != nil {
		return err
	}
	defer unlock()
	p, old, err := Read(home)
	if err != nil {
		return err
	}
	if err := edit(&p); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return Write(home, p, old)
}

func ValidTheme(theme string) bool {
	return theme == ThemeLight || theme == ThemeDark || theme == ThemeAuto
}
