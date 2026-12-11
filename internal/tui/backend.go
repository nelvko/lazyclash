package tui

import (
	"context"
	"time"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/netprobe"
	"github.com/nelvko/lazyclash/internal/preferences"
)

// Backend provides the use cases consumed by the terminal program.
type Backend interface {
	Snapshot(context.Context) (app.Snapshot, error)
	LookupIPInfo(context.Context) (netprobe.IPInfo, error)
	TestWebsite(context.Context, preferences.Website) (netprobe.WebsiteResult, error)
	ReadPreferences(context.Context) (preferences.Values, error)
	SaveNetworkPreferences(context.Context, download.Config) error
	SaveSystemProxyBypass(context.Context, string, string) error
	SaveLanguagePreference(context.Context, string) error
	SaveStartPagePreference(context.Context, string) error
	SaveThemePreference(context.Context, string) error
	SaveEditorPreference(context.Context, string) error
	SaveClientSetting(context.Context, preferences.ClientSetting, string) (preferences.ClientSettings, error)
	SaveKeyHintsPreference(context.Context, bool) error
	SetAutostart(context.Context, bool) error
	RemoveInstalledCore(context.Context, app.RuntimeSettings) error
	SetCoreSetting(context.Context, string, string) error
	SetKeepAliveSetting(context.Context, string, string) (*app.KeepAliveRestartConfirmation, error)
	ConfirmKeepAliveSetting(context.Context, app.KeepAliveRestartConfirmation) error
	UpdateActiveGeo(context.Context) error
	PrepareDefaultGeo(context.Context, download.Config, func(download.Progress)) (app.GeoPreparation, error)
	SetMode(context.Context, string) error
	ReapplySavedMode(context.Context) error
	SetTUN(context.Context, bool) error
	CheckUpdate(context.Context, mihomo.Channel, download.Config) (app.CoreUpdateCheck, error)
	UpgradeCore(context.Context, app.CoreUpdateCheck, download.Config, func(download.Progress)) (app.CoreUpgradeResult, error)
	ResolveRelease(context.Context, string, download.Config) (release.Info, error)
	TestReleaseFile(context.Context, release.Info, download.Config) error
	PrepareInstall(context.Context, release.Info, string, bool) (app.InstallPlan, error)
	InstallCore(context.Context, app.InstallPlan, download.Config, func(download.Progress)) (app.InstallResult, error)
	SaveProfile(context.Context, app.ProfileDraft) (app.ProfileSaveResult, error)
	CompleteProfileImport(context.Context, app.ProfileSaveResult) error
	ValidateSavedProfile(context.Context, string) error
	GetProfileDocument(context.Context, string, app.ProfileDocumentKind) (app.ProfileDocument, error)
	ReadRuntimeConfig(context.Context) ([]byte, error)
	SaveProfileDocument(context.Context, app.ProfileDocument, []byte) error
	WriteProfileDocument(context.Context, app.ProfileDocument, []byte) error
	GetProfileSettings(context.Context, string) (app.ProfileSettings, error)
	SaveProfileSettings(context.Context, app.ProfileSettings) error
	RelocateProfile(context.Context, string, string, bool) error
	Refresh(context.Context, string) error
	RefreshAllProfiles(context.Context) (app.ProfileRefreshSummary, error)
	DeleteProfileWithReplacement(context.Context, string, string) error
	DeactivateProfile(context.Context, string) error
	Apply(context.Context, string) error
	Control(context.Context, string) error
	StartWithPort(context.Context, *app.StartPortConflict, int) error
	Select(context.Context, string, string) error
	StreamRuntime(context.Context, func(app.RuntimeEvent)) error
	CloseObservedConnection(context.Context, string, time.Time) error
	CloseAllConnections(context.Context) error
	Rules(context.Context) (app.RuleSnapshot, error)
	GetRuntimeSettings(context.Context) (app.RuntimeSettings, error)
	GetControllerAddress(context.Context, app.RuntimeSettings, bool) (string, error)
	GetControllerSecret(context.Context, app.RuntimeSettings, string) (string, error)
	BindAddressOptions(context.Context) []app.BindAddressOption
	GetProxyAuth(context.Context) (app.ProxyAuthSettings, error)
	GetProxyAuthEditor(context.Context, app.RuntimeSettings, string) (app.ProxyAuthSettings, map[string]string, error)
	PrepareProxyAuthRules(context.Context, app.ProxyAuthSettings, []app.ProxyAuthUser, string) (app.RuntimeSettingsPlan, error)
	GetProxyAddress(context.Context, app.ProxyAuthSettings, string) (string, error)
	GetTerminalProxyAddress(context.Context, app.ProxyAuthSettings, string, int) (string, error)
	PrepareRuntimeSettingsEdit(context.Context, app.RuntimeSettings, app.RuntimeSettings) (app.RuntimeSettingsPlan, error)
	ApplyTerminalSettings(context.Context, app.RuntimeSettingsPlan, app.TerminalPreferences, app.TerminalPreferences) (app.RuntimeSettingsResult, error)
	ApplyRuntimeSettings(context.Context, app.RuntimeSettingsPlan) (app.RuntimeSettingsResult, error)
}

// websiteStore edits the instance preferences used by the Overview target list.
type websiteStore interface {
	Add(context.Context, preferences.Website) ([]preferences.Website, error)
	Update(context.Context, preferences.Website, preferences.Website) ([]preferences.Website, error)
	Relocate(context.Context, preferences.Website, preferences.Website, bool) ([]preferences.Website, error)
	Remove(context.Context, preferences.Website) ([]preferences.Website, error)
}
