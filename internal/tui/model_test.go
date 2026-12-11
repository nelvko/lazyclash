package tui

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/netprobe"
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

type fakeBackend struct {
	getDocument  func(context.Context, string, app.ProfileDocumentKind) (app.ProfileDocument, error)
	saveDocument func(context.Context, app.ProfileDocument, []byte) error
	updateGeo    func(context.Context) error
	prepareGeo   func(context.Context, download.Config, func(download.Progress)) (app.GeoPreparation, error)

	deleteAndSwitch     func(context.Context, string, string) error
	checkUpdate         func(context.Context, mihomo.Channel, download.Config) (app.CoreUpdateCheck, error)
	upgradeCore         func(context.Context, app.CoreUpdateCheck, download.Config, func(download.Progress)) (app.CoreUpgradeResult, error)
	snapshot            app.Snapshot
	snapshotErr         error
	lookupIPInfo        func(context.Context) (netprobe.IPInfo, error)
	addWebsite          func(context.Context, preferences.Website) ([]preferences.Website, error)
	updateWebsite       func(context.Context, preferences.Website, preferences.Website) ([]preferences.Website, error)
	relocateWebsite     func(context.Context, preferences.Website, preferences.Website, bool) ([]preferences.Website, error)
	removeWebsite       func(context.Context, preferences.Website) ([]preferences.Website, error)
	testWebsite         func(context.Context, preferences.Website) (netprobe.WebsiteResult, error)
	prefs               preferences.Values
	prefsErr            error
	saveLanguage        func(context.Context, string) error
	saveStartPage       func(context.Context, string) error
	saveTheme           func(context.Context, string) error
	resolve             func(context.Context, string, download.Config) (release.Info, error)
	testFile            func(context.Context, release.Info, download.Config) error
	prepare             func(context.Context, release.Info, string, bool) (app.InstallPlan, error)
	install             func(context.Context, app.InstallPlan, download.Config, func(download.Progress)) (app.InstallResult, error)
	save                func(context.Context, download.Config) error
	add                 func(context.Context, string, string) error
	createProfile       func(context.Context, app.ProfileDraft) error
	saveProfile         func(context.Context, app.ProfileDraft) (app.ProfileSaveResult, error)
	completeImport      func(context.Context, app.ProfileSaveResult) error
	validateSaved       func(context.Context, string) error
	getProfileSettings  func(context.Context, string) (app.ProfileSettings, error)
	saveProfileSettings func(context.Context, app.ProfileSettings) error
	refresh             func(context.Context, string) error
	refreshProfile      func(context.Context, string) (app.ProfileRefreshResult, error)
	refreshAllProfiles  func(context.Context) (app.ProfileRefreshSummary, error)
	deleteProfile       func(context.Context, string) error
	control             func(context.Context, string) error
	startWithPort       func(context.Context, *app.StartPortConflict, int) error
	autostart           func(context.Context, bool) error
	setCoreSetting      func(context.Context, string, string) error
	mode                func(context.Context, string) error
	reapplyMode         func(context.Context) error
	tun                 func(context.Context, bool) error
	runtime             func(context.Context) (app.RuntimeSnapshot, error)
	streamRuntime       func(context.Context, func(app.RuntimeEvent)) error
	rules               func(context.Context) (app.RuleSnapshot, error)
	streamLogs          func(context.Context, func(controller.LogEntry)) error
	closeConnection     func(context.Context, string, time.Time) error
	closeAllConnections func(context.Context) error
	getSettings         func(context.Context) (app.RuntimeSettings, error)
	getControlAddress   func(context.Context, app.RuntimeSettings, bool) (string, error)
	getControlSecret    func(context.Context, app.RuntimeSettings) (string, error)
	bindAddresses       []app.BindAddressOption
	getProxyAuth        func(context.Context) (app.ProxyAuthSettings, error)
	getTerminalAddress  func(context.Context, app.ProxyAuthSettings, string, int) (string, error)
	getProxyAddress     func(context.Context, app.ProxyAuthSettings, string) (string, error)
	getAuthEditor       func(context.Context, app.RuntimeSettings, string) (app.ProxyAuthSettings, map[string]string, error)
	prepareProxyAuth    func(context.Context, app.ProxyAuthSettings, []app.ProxyAuthUser, string) (app.RuntimeSettingsPlan, error)
	prepareSettings     func(context.Context, app.RuntimeSettings) (app.RuntimeSettingsPlan, error)
	applySettings       func(context.Context, app.RuntimeSettingsPlan) (app.RuntimeSettingsResult, error)
}

func (f *fakeBackend) BindAddressOptions(context.Context) []app.BindAddressOption {
	return f.bindAddresses
}

func (f *fakeBackend) UpdateActiveGeo(ctx context.Context) error {
	if f.updateGeo != nil {
		return f.updateGeo(ctx)
	}
	return ctx.Err()
}

func (f *fakeBackend) PrepareDefaultGeo(ctx context.Context, cfg download.Config, p func(download.Progress)) (app.GeoPreparation, error) {
	if f.prepareGeo != nil {
		return f.prepareGeo(ctx, cfg, p)
	}
	return app.GeoPreparation{}, ctx.Err()
}

func (f *fakeBackend) GetRuntimeSettings(ctx context.Context) (app.RuntimeSettings, error) {
	if f.getSettings != nil {
		return f.getSettings(ctx)
	}
	return app.RuntimeSettings{MixedPort: 7897, ControllerPort: 9097}, ctx.Err()
}
func (f *fakeBackend) GetControllerAddress(ctx context.Context, saved app.RuntimeSettings, https bool) (string, error) {
	if f.getControlAddress == nil {
		return "", errors.New("unexpected controller address read")
	}
	return f.getControlAddress(ctx, saved, https)
}
func (f *fakeBackend) GetControllerSecret(ctx context.Context, saved app.RuntimeSettings, _ string) (string, error) {
	if f.getControlSecret == nil {
		return "example-api-key", ctx.Err()
	}
	return f.getControlSecret(ctx, saved)
}
func (f *fakeBackend) GetProxyAuth(ctx context.Context) (app.ProxyAuthSettings, error) {
	if f.getProxyAuth != nil {
		return f.getProxyAuth(ctx)
	}
	return app.ProxyAuthSettings{}, ctx.Err()
}
func (f *fakeBackend) GetProxyAuthEditor(ctx context.Context, saved app.RuntimeSettings, generation string) (app.ProxyAuthSettings, map[string]string, error) {
	if f.getAuthEditor != nil {
		return f.getAuthEditor(ctx, saved, generation)
	}
	users, err := f.GetProxyAuth(ctx)
	passwords := make(map[string]string)
	for _, name := range users.Usernames {
		passwords[name] = "fixture-password"
	}
	return users, passwords, err
}
func (f *fakeBackend) GetTerminalProxyAddress(ctx context.Context, original app.ProxyAuthSettings, username string, port int) (string, error) {
	if f.getTerminalAddress != nil {
		return f.getTerminalAddress(ctx, original, username, port)
	}
	return "", ctx.Err()
}
func (f *fakeBackend) GetProxyAddress(ctx context.Context, original app.ProxyAuthSettings, username string) (string, error) {
	if f.getProxyAddress != nil {
		return f.getProxyAddress(ctx, original, username)
	}
	return "", errors.New("missing proxy address fixture")
}
func (f *fakeBackend) PrepareProxyAuthRules(ctx context.Context, original app.ProxyAuthSettings, users []app.ProxyAuthUser, prefixes string) (app.RuntimeSettingsPlan, error) {
	if f.prepareProxyAuth != nil {
		return f.prepareProxyAuth(ctx, original, users, prefixes)
	}
	current := f.snapshot.RuntimeSettings
	next := current
	next.ProxyUserCount = len(users)
	next.SkipAuthPrefixes = prefixes
	return app.RuntimeSettingsPlan{Current: current, Proposed: next, Changed: true, Active: f.snapshot.Service.Active}, ctx.Err()
}
func (f *fakeBackend) PrepareRuntimeSettingsEdit(ctx context.Context, current, settings app.RuntimeSettings) (app.RuntimeSettingsPlan, error) {
	if f.prepareSettings != nil {
		return f.prepareSettings(ctx, settings)
	}
	host, _, _ := net.SplitHostPort(settingspage.ControllerAddress(settings))
	active := f.snapshot.Service.Active
	restart := active && (settingspage.ControllerAddress(current) != settingspage.ControllerAddress(settings) || settings.NewSecret != "")
	return app.RuntimeSettingsPlan{Current: current, Proposed: settings, ControllerHost: host, Active: active, Changed: current != settings, RestartRequired: restart, AppliedProfile: f.snapshot.Applied}, ctx.Err()
}
func (f *fakeBackend) SaveSystemProxyBypass(_ context.Context, original, custom string) error {
	preview := &f.snapshot.SystemProxy.Bypass
	if preview.Custom != original {
		return errors.New("changed bypass list")
	}
	preview.Custom = custom
	return nil
}

func (f *fakeBackend) ApplyTerminalSettings(ctx context.Context, plan app.RuntimeSettingsPlan, original, next app.TerminalPreferences) (app.RuntimeSettingsResult, error) {
	result, err := f.ApplyRuntimeSettings(ctx, plan)
	if err == nil {
		if original.DefaultEnabled != next.DefaultEnabled {
			f.snapshot.TerminalDefault = next.DefaultEnabled
		}
		if original.Bypass != next.Bypass {
			f.snapshot.TerminalBypass.Custom = next.Bypass
		}
		result.Changed = result.Changed || original != next
	}
	return result, err
}

func (f *fakeBackend) ApplyRuntimeSettings(ctx context.Context, plan app.RuntimeSettingsPlan) (app.RuntimeSettingsResult, error) {
	if f.applySettings != nil {
		return f.applySettings(ctx, plan)
	}
	return app.RuntimeSettingsResult{Settings: plan.Proposed, Controller: settingspage.ControllerAddress(plan.Proposed), Changed: plan.Changed, Restarted: plan.RestartRequired, HotApplied: plan.Active && plan.Changed && !plan.RestartRequired}, ctx.Err()
}

func (f *fakeBackend) StreamLogs(ctx context.Context, emit func(controller.LogEntry)) error {
	if f.streamLogs != nil {
		return f.streamLogs(ctx, emit)
	}
	<-ctx.Done()
	return ctx.Err()
}

func (f *fakeBackend) Snapshot(context.Context) (app.Snapshot, error) {
	return f.snapshot, f.snapshotErr
}
func (f *fakeBackend) LookupIPInfo(ctx context.Context) (netprobe.IPInfo, error) {
	if f.lookupIPInfo != nil {
		return f.lookupIPInfo(ctx)
	}
	return netprobe.IPInfo{}, errors.New("missing IP info fixture")
}
func (f *fakeBackend) Add(ctx context.Context, site preferences.Website) ([]preferences.Website, error) {
	if f.addWebsite != nil {
		return f.addWebsite(ctx, site)
	}
	return nil, errors.New("missing add website fixture")
}
func (f *fakeBackend) Remove(ctx context.Context, site preferences.Website) ([]preferences.Website, error) {
	if f.removeWebsite != nil {
		return f.removeWebsite(ctx, site)
	}
	return nil, errors.New("missing remove website fixture")
}
func (f *fakeBackend) Update(ctx context.Context, original, replacement preferences.Website) ([]preferences.Website, error) {
	if f.updateWebsite != nil {
		return f.updateWebsite(ctx, original, replacement)
	}
	return nil, errors.New("missing update website fixture")
}
func (f *fakeBackend) Relocate(ctx context.Context, site, neighbor preferences.Website, after bool) ([]preferences.Website, error) {
	if f.relocateWebsite != nil {
		return f.relocateWebsite(ctx, site, neighbor, after)
	}
	return nil, errors.New("missing relocate website fixture")
}
func (f *fakeBackend) RelocateProfile(context.Context, string, string, bool) error {
	return errors.New("missing relocate profile fixture")
}
func (f *fakeBackend) TestWebsite(ctx context.Context, site preferences.Website) (netprobe.WebsiteResult, error) {
	if f.testWebsite != nil {
		return f.testWebsite(ctx, site)
	}
	return netprobe.WebsiteResult{}, errors.New("missing website test fixture")
}
func (f *fakeBackend) ReadPreferences(context.Context) (preferences.Values, error) {
	return f.prefs, f.prefsErr
}
func (f *fakeBackend) SaveKeyHintsPreference(_ context.Context, hidden bool) error {
	f.prefs.HideKeyHints = hidden
	return nil
}
func (f *fakeBackend) SaveClientSetting(ctx context.Context, key preferences.ClientSetting, input string) (preferences.ClientSettings, error) {
	if err := ctx.Err(); err != nil {
		return preferences.ClientSettings{}, err
	}
	next, err := f.snapshot.ClientSettings.With(key, input)
	if err == nil {
		f.snapshot.ClientSettings = next
	}
	return next, err
}

func (f *fakeBackend) SaveEditorPreference(_ context.Context, value string) error {
	f.prefs.Editor = value
	return nil
}
func (f *fakeBackend) SaveLanguagePreference(ctx context.Context, language string) error {
	if f.saveLanguage != nil {
		return f.saveLanguage(ctx, language)
	}
	f.prefs.Language = language
	return ctx.Err()
}
func (f *fakeBackend) SaveThemePreference(ctx context.Context, theme string) error {
	if f.saveTheme != nil {
		return f.saveTheme(ctx, theme)
	}
	f.prefs.Theme = theme
	return ctx.Err()
}
func (f *fakeBackend) SaveStartPagePreference(ctx context.Context, page string) error {
	if f.saveStartPage != nil {
		return f.saveStartPage(ctx, page)
	}
	f.prefs.StartPage = page
	return ctx.Err()
}
func (f *fakeBackend) SaveNetworkPreferences(ctx context.Context, cfg download.Config) error {
	if f.save != nil {
		return f.save(ctx, cfg)
	}
	return nil
}
func (f *fakeBackend) SetAutostart(ctx context.Context, enabled bool) error {
	if f.autostart != nil {
		return f.autostart(ctx, enabled)
	}
	return ctx.Err()
}
func (f *fakeBackend) SetCoreSetting(ctx context.Context, key, value string) error {
	if f.setCoreSetting != nil {
		return f.setCoreSetting(ctx, key, value)
	}
	return ctx.Err()
}
func (f *fakeBackend) SetMode(ctx context.Context, mode string) error {
	if f.mode != nil {
		return f.mode(ctx, mode)
	}
	return ctx.Err()
}
func (f *fakeBackend) ReapplySavedMode(ctx context.Context) error {
	if f.reapplyMode != nil {
		return f.reapplyMode(ctx)
	}
	return ctx.Err()
}
func (f *fakeBackend) SetTUN(ctx context.Context, enabled bool) error {
	if f.tun != nil {
		return f.tun(ctx, enabled)
	}
	return ctx.Err()
}
func (f *fakeBackend) ResolveRelease(ctx context.Context, selection string, cfg download.Config) (release.Info, error) {
	if f.resolve != nil {
		return f.resolve(ctx, selection, cfg)
	}
	return testRelease(), nil
}
func (f *fakeBackend) TestReleaseFile(ctx context.Context, r release.Info, cfg download.Config) error {
	if f.testFile != nil {
		return f.testFile(ctx, r, cfg)
	}
	return nil
}
func (f *fakeBackend) PrepareInstall(ctx context.Context, r release.Info, local string, reinstall bool) (app.InstallPlan, error) {
	if f.prepare != nil {
		return f.prepare(ctx, r, local, reinstall)
	}
	return app.InstallPlan{Release: r, Local: local, ActualPath: "/tmp/lazyclash/installation/mihomo", Operation: "install", DiskKnown: true, FreeBytes: 1 << 30}, nil
}
func (f *fakeBackend) InstallCore(ctx context.Context, p app.InstallPlan, cfg download.Config, progress func(download.Progress)) (app.InstallResult, error) {
	if f.install != nil {
		return f.install(ctx, p, cfg, progress)
	}
	return app.InstallResult{InstalledVersion: p.Release.Version, ActualPath: p.ActualPath, Operation: p.Operation}, nil
}
func (f *fakeBackend) SaveProfile(ctx context.Context, draft app.ProfileDraft) (app.ProfileSaveResult, error) {
	if f.saveProfile != nil {
		return f.saveProfile(ctx, draft)
	}
	name := draft.Name
	if name == "" {
		name = "Imported profile"
	}
	err := ctx.Err()
	switch {
	case f.createProfile != nil:
		err = f.createProfile(ctx, draft)
	case f.add != nil:
		err = f.add(ctx, draft.Name, draft.Address)
	}
	if err != nil {
		return app.ProfileSaveResult{}, err
	}
	return app.ProfileSaveResult{ProfileInfo: app.ProfileInfo{ID: "new-profile", Name: name}}, nil
}

func (f *fakeBackend) CompleteProfileImport(ctx context.Context, saved app.ProfileSaveResult) error {
	if f.completeImport != nil {
		return f.completeImport(ctx, saved)
	}
	return ctx.Err()
}

func (f *fakeBackend) ValidateSavedProfile(ctx context.Context, id string) error {
	if f.validateSaved != nil {
		return f.validateSaved(ctx, id)
	}
	return ctx.Err()
}

func (f *fakeBackend) GetProfileDocument(ctx context.Context, id string, k app.ProfileDocumentKind) (app.ProfileDocument, error) {
	if f.getDocument != nil {
		return f.getDocument(ctx, id, k)
	}
	return app.ProfileDocument{ID: id, Kind: k}, ctx.Err()
}
func (f *fakeBackend) ReadRuntimeConfig(ctx context.Context) ([]byte, error) {
	return []byte("mode: rule\n" + strings.Repeat("  - MATCH,DIRECT\n", 40) + "ipv6: true\n"), ctx.Err()
}
func (f *fakeBackend) SaveProfileDocument(ctx context.Context, d app.ProfileDocument, b []byte) error {
	if f.saveDocument != nil {
		return f.saveDocument(ctx, d, b)
	}
	return ctx.Err()
}

func (f *fakeBackend) WriteProfileDocument(ctx context.Context, d app.ProfileDocument, b []byte) error {
	return f.SaveProfileDocument(ctx, d, b)
}

func (f *fakeBackend) GetProfileSettings(ctx context.Context, id string) (app.ProfileSettings, error) {
	if f.getProfileSettings != nil {
		return f.getProfileSettings(ctx, id)
	}
	for _, entry := range f.snapshot.ProfileDetails {
		if entry.ID == id {
			return app.ProfileSettings{ID: id, Name: entry.Name, Description: entry.Description}, nil
		}
	}
	return app.ProfileSettings{}, errors.New("profile does not exist")
}
func (f *fakeBackend) SaveProfileSettings(ctx context.Context, s app.ProfileSettings) error {
	if f.saveProfileSettings != nil {
		return f.saveProfileSettings(ctx, s)
	}
	return ctx.Err()
}
func (f *fakeBackend) RefreshProfile(ctx context.Context, name string) (app.ProfileRefreshResult, error) {
	if f.refreshProfile != nil {
		return f.refreshProfile(ctx, name)
	}
	if f.refresh != nil {
		return app.ProfileRefreshResult{}, f.refresh(ctx, name)
	}
	return app.ProfileRefreshResult{}, ctx.Err()
}
func (f *fakeBackend) RefreshAllProfiles(ctx context.Context) (app.ProfileRefreshSummary, error) {
	if f.refreshAllProfiles != nil {
		return f.refreshAllProfiles(ctx)
	}
	return app.ProfileRefreshSummary{}, ctx.Err()
}

func (f *fakeBackend) DeleteProfileWithReplacement(ctx context.Context, name, replacement string) error {
	if f.deleteAndSwitch != nil {
		return f.deleteAndSwitch(ctx, name, replacement)
	}
	if f.deleteProfile != nil {
		return f.deleteProfile(ctx, name)
	}
	return ctx.Err()
}
func (f *fakeBackend) Apply(context.Context, string) error { return nil }
func (f *fakeBackend) Control(ctx context.Context, action string) error {
	if f.control != nil {
		return f.control(ctx, action)
	}
	return nil
}
func (f *fakeBackend) Select(context.Context, string, string) error { return nil }

// Fixture backends generate source events through the same public session seam
// as production. Polling here is only a test data generator, never TUI behavior.
func (f *fakeBackend) StreamRuntime(ctx context.Context, emit func(app.RuntimeEvent)) error {
	if f.streamRuntime != nil {
		return f.streamRuntime(ctx, emit)
	}
	return streamRuntimeFixture(ctx, f, emit)
}

type runtimeFixtureBackend interface {
	Runtime(context.Context) (app.RuntimeSnapshot, error)
	StreamLogs(context.Context, func(controller.LogEntry)) error
}

func streamRuntimeFixture(ctx context.Context, backend runtimeFixtureBackend, emit func(app.RuntimeEvent)) error {
	var emitMu sync.Mutex
	send := func(event app.RuntimeEvent) { emitMu.Lock(); defer emitMu.Unlock(); emit(event) }
	logDone := make(chan struct{})
	startLogs := func() {
		go func() {
			defer close(logDone)
			for ctx.Err() == nil {
				err := backend.StreamLogs(ctx, func(entry controller.LogEntry) {
					send(app.RuntimeEvent{Source: app.RuntimeLogs, Instance: 1, ObservedAt: time.Now(), Log: &entry})
				})
				if ctx.Err() != nil {
					return
				}
				send(app.RuntimeEvent{Source: app.RuntimeLogs, Instance: 1, ObservedAt: time.Now(), Err: err})
				timer := time.NewTimer(time.Second)
				select {
				case <-ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
				}
			}
		}()
	}
	logsStarted := false
	defer func() {
		if logsStarted {
			<-logDone
		}
	}()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	instance, pid := uint64(1), 0
	for ctx.Err() == nil {
		sample, err := backend.Runtime(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			sample = app.RuntimeSnapshot{State: "unavailable", Error: err.Error()}
		}
		if sample.ObservedAt.IsZero() {
			sample.ObservedAt = time.Now()
		}
		if pid != 0 && sample.Service.PID != pid {
			instance++
		}
		pid = sample.Service.PID
		for _, event := range fixtureRuntimeEvents(sample, instance) {
			send(event)
		}
		if !logsStarted {
			logsStarted = true
			startLogs()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
	return ctx.Err()
}

func fixtureRuntimeEvents(s app.RuntimeSnapshot, instance uint64) []app.RuntimeEvent {
	at := s.ObservedAt
	if at.IsZero() {
		at = time.Now()
	}
	events := []app.RuntimeEvent{{Source: app.RuntimeStatus, Instance: instance, ObservedAt: at, Snapshot: s}}
	if s.State != "ready" {
		return events
	}
	events = append(events,
		app.RuntimeEvent{Source: app.RuntimeVersion, Instance: instance, ObservedAt: at, Snapshot: s},
		app.RuntimeEvent{Source: app.RuntimeTraffic, Instance: instance, ObservedAt: at, Traffic: s.Traffic},
		app.RuntimeEvent{Source: app.RuntimeMemory, Instance: instance, ObservedAt: at, Memory: s.Memory},
		app.RuntimeEvent{Source: app.RuntimeConnections, Instance: instance, ObservedAt: at, Connections: s.Connections},
	)
	if s.TrafficError != "" {
		events[2].Err = errors.New(s.TrafficError)
	}
	if s.MemoryError != "" {
		events[3].Err = errors.New(s.MemoryError)
	}
	if s.ConnectionsError != "" {
		events[4].Err = errors.New(s.ConnectionsError)
	}
	return events
}

func acceptRuntimeFixture(m Model, s app.RuntimeSnapshot) Model {
	if !m.runtime.active {
		m.runtime.active = true
	}
	instance := m.runtime.instance
	if instance == 0 {
		instance = 1
	}
	if m.runtime.snapshot.Service.PID > 0 && s.Service.PID != m.runtime.snapshot.Service.PID {
		instance++
	}
	for _, event := range fixtureRuntimeEvents(s, instance) {
		m.acceptRuntimeEvent(event)
	}
	return m
}

func (f *fakeBackend) Runtime(ctx context.Context) (app.RuntimeSnapshot, error) {
	if f.runtime != nil {
		return f.runtime(ctx)
	}
	return app.RuntimeSnapshot{State: "stopped"}, ctx.Err()
}
func (f *fakeBackend) Rules(ctx context.Context) (app.RuleSnapshot, error) {
	if f.rules != nil {
		return f.rules(ctx)
	}
	return app.RuleSnapshot{State: "stopped"}, ctx.Err()
}
func (f *fakeBackend) CloseObservedConnection(ctx context.Context, id string, start time.Time) error {
	if f.closeConnection != nil {
		return f.closeConnection(ctx, id, start)
	}
	return ctx.Err()
}

func (f *fakeBackend) CloseAllConnections(ctx context.Context) error {
	if f.closeAllConnections != nil {
		return f.closeAllConnections(ctx)
	}
	return ctx.Err()
}

func testRelease() release.Info {
	return release.Info{Version: "v1.19.33", Asset: "mihomo-linux-arm64-v1.19.33.gz", URL: "https://github.com/MetaCubeX/mihomo/releases/download/v1.19.33/mihomo-linux-arm64-v1.19.33.gz", Platform: "linux/arm64", Size: 1024}
}
func update(m Model, msg tea.Msg) (Model, tea.Cmd) {
	next, cmd := m.Update(msg)
	return next.(Model), cmd
}
func key(value string) tea.KeyPressMsg {
	r := []rune(value)
	code := rune(0)
	if len(r) > 0 {
		code = r[0]
	}
	return tea.KeyPressMsg{Code: code, Text: value}
}
func special(code rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: code} }
func ctrlC() tea.KeyPressMsg            { return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl} }

type memoryBackend interface {
	Backend
	websiteStore
}

func newTestModel(ctx context.Context, backend memoryBackend, languages ...string) Model {
	return New(ctx, backend, backend, languages...)
}

func ready(b *fakeBackend) Model {
	m := newTestModel(context.Background(), b, "en")
	m, _ = update(m, m.snapshotCmd(m.id, m.opCtx, true)())
	// Most tests begin after the initial observation. Keep their backend call
	// counts independent; startup tests drive the actual CheckUpdate command.
	if m.inlineVersionCtx != nil {
		m.stopInlineVersionCheck()
		m.wizard.updateCheck = app.CoreUpdateCheck{LatestVersion: "v1.19.33", Channel: mihomo.ChannelStable, Status: mihomo.UpdateNotInstalled, CheckedAt: time.Now()}
		m.message = ""
		m.layout()
	}
	return m
}
func profileFixtures(ids ...string) []app.ProfileInfo {
	profiles := make([]app.ProfileInfo, 0, len(ids))
	for _, id := range ids {
		profiles = append(profiles, app.ProfileInfo{ID: id, Name: id, Core: "mihomo", Validated: true})
	}
	return profiles
}
func commandBatch(t *testing.T, cmd tea.Cmd) tea.BatchMsg {
	t.Helper()
	if cmd == nil {
		t.Fatal("expected asynchronous command")
	}
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) == 0 {
		t.Fatal("expected operation batch")
	}
	return batch
}
func actionCmd(t *testing.T, cmd tea.Cmd) tea.Cmd { t.Helper(); return commandBatch(t, cmd)[0] }
func activateWizard(m Model, id string) (Model, tea.Cmd) {
	if m.wizard.inline && !m.wizard.open && !m.wizard.networkOpen {
		m.focus = "setup." + id
	}
	m.wizard.focus = id
	return update(m, special(tea.KeyEnter))
}

// confirmModel isolates the already-prepared installation transaction. The
// ordinary first-run UI is exercised separately and no longer visits Confirm.
func confirmModel(t *testing.T, b *fakeBackend) Model {
	t.Helper()
	m := ready(b)
	m.wizard.inline = false
	m.wizard.open, m.wizard.step, m.wizard.focus = true, stepConfirm, "install"
	plan, err := b.PrepareInstall(t.Context(), testRelease(), "", false)
	if err != nil {
		t.Fatal(err)
	}
	m.wizard.plan, m.wizard.release = plan, plan.Release
	m.layout()
	return m
}
func findTarget(t *testing.T, m Model, id string) layout.Region {
	t.Helper()
	for _, r := range m.targets {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("target %q absent; got %+v", id, m.targets)
	return layout.Region{}
}
func click(m Model, r layout.Region) (Model, tea.Cmd) {
	x, y := r.X+r.W/2, r.Y+r.H/2
	if r.InputWidth > 0 {
		// A shared input frame also contains inner actions. Clicking the input
		// target means its editor, rather than an action at the frame's center.
		x, y = r.X+2+r.InputWidth/2, r.Y+min(1, r.H-1)
	}
	return update(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
}
func expectQuit(t *testing.T, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		t.Fatal("expected quit after cleanup")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("expected QuitMsg")
	}
}

func TestInitialOverviewAndExplicitInstallFlow(t *testing.T) {
	b := &fakeBackend{}
	m := ready(b)
	if m.page != "overview" || m.wizard.open || m.wizard.networkOpen {
		t.Fatal("startup must leave the dashboard browsable")
	}
	for _, label := range []string{"Mihomo core", "Not installed", "Stable · v1.19.33", "Download and install"} {
		if !strings.Contains(ansi.Strip(m.View().Content), label) {
			t.Fatalf("missing %s", label)
		}
	}
	m, _ = update(m, key("i"))
	if m.wizard.open || !m.wizard.inline || m.wizard.step != stepVersion || m.busy {
		t.Fatal("install shortcut did not focus the inline installation region")
	}
	if m.busy || m.wizard.updateCheck.LatestVersion == "" || m.wizard.release.Asset != "" {
		t.Fatal("read-only version check downloaded or resolved a release asset")
	}
	m, cmd := activateWizard(m, "install")
	for _, stage := range []string{"resolve", "prepare", "install"} {
		if !m.busy || m.job != stage || m.wizard.step == stepConfirm {
			t.Fatalf("explicit install did not continue automatically through %s: step=%s job=%s", stage, m.wizard.step, m.job)
		}
		if stage == "install" {
			b.snapshot = onboardingDefaultSnapshot()
		}
		m, cmd = update(m, actionCmd(t, cmd)())
	}
	if m.wizard.step != stepResult || m.wizard.result.InstalledVersion != "v1.19.33" || m.busy {
		t.Fatal("verified result not shown")
	}
	m, _ = click(m, findTarget(t, m, "setup.done"))
	if m.wizard.open || m.page != "overview" {
		t.Fatal("Done did not return to Overview")
	}
}

func TestResizePreservesWizardInputNetworkFocusAndJob(t *testing.T) {
	m := ready(&fakeBackend{})
	m.openManagementWizard(false)
	m.layout()
	m.wizard.step = stepVersion
	m.wizard.specific = true
	m.wizard.focus = "version-input"
	m.wizard.version.SetValue("v1.19.33")
	m.wizard.local.SetValue("/tmp/中文/mihomo")
	m.wizard.cfg = download.Config{Method: "accelerated", Prefix: "https://accelerator.example.invalid/"}
	m.wizard.draft = m.wizard.cfg
	ctx := m.newJob("resolve")
	id := m.id
	for _, size := range [][2]int{{120, 32}, {100, 28}, {80, 24}, {60, 20}, {120, 18}, {160, 45}, {60, 20}, {120, 32}} {
		m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		if m.id != id || ctx.Err() != nil || !m.busy || m.job != "resolve" || m.wizard.focus != "version-input" {
			t.Fatalf("resize %v changed active operation or focus", size)
		}
		if m.wizard.version.Value() != "v1.19.33" || m.wizard.local.Value() != "/tmp/中文/mihomo" || m.wizard.cfg != m.wizard.draft {
			t.Fatal("resize discarded choices")
		}
		assertCanvas(t, m.View().Content, size[0], size[1])
		assertRegions(t, m.targets, size[0], size[1])
	}
	m.cancel()
}

func TestResponsiveWizardModalAndFullPage(t *testing.T) {
	for _, size := range [][2]int{{120, 32}, {100, 28}, {80, 24}, {60, 20}, {120, 18}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			m := ready(&fakeBackend{})
			m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			check := m.openManagementWizard(false)
			m.layout()
			if hasAction(m.targets, "install") {
				t.Fatal("pending version check retained a clickable Install button")
			}
			m, _ = update(m, actionCmd(t, check)())
			plain := ansi.Strip(m.View().Content)
			if !strings.Contains(plain, "Install Mihomo") {
				t.Fatal("wizard title missing")
			}
			modal := size[0] >= 110 && size[1] >= 30
			screen, _ := m.renderWizard("visible dashboard")
			if strings.HasPrefix(ansi.Strip(screen), "visible dashboard") != modal {
				t.Fatalf("wrong modal/full-page layout at %v:\n%s", size, plain)
			}
			assertCanvas(t, m.View().Content, size[0], size[1])
			assertRegions(t, m.targets, size[0], size[1])
			for _, id := range []string{"back", "install"} {
				r := findTarget(t, m, id)
				if r.Y >= size[1]-1 {
					t.Fatalf("footer target not inside frame: %+v", r)
				}
			}
		})
	}
}

func TestInstallCancellationWaitsForCleanupAndRejectsDuplicates(t *testing.T) {
	for _, cancelWith := range []string{"cancel task", "parent"} {
		t.Run(cancelWith, func(t *testing.T) {
			started, canceled, allowCleanup := make(chan struct{}), make(chan struct{}), make(chan struct{})
			defer close(allowCleanup)
			b := &fakeBackend{install: func(ctx context.Context, _ app.InstallPlan, _ download.Config, p func(download.Progress)) (app.InstallResult, error) {
				close(started)
				p(download.Progress{Stage: "download", Downloaded: 10, Total: 100})
				<-ctx.Done()
				close(canceled)
				<-allowCleanup
				return app.InstallResult{}, ctx.Err()
			}}
			m := confirmModel(t, b)
			m, cmd := activateWizard(m, "install")
			run := actionCmd(t, cmd)
			result := make(chan tea.Msg, 1)
			go func() { result <- run() }()
			select {
			case <-started:
			case <-time.After(time.Second):
				t.Fatal("install not started")
			}
			id := m.id
			m, cmd = activateWizard(m, "install")
			if cmd != nil || m.id != id {
				t.Fatal("duplicate install accepted")
			}
			if cancelWith == "parent" {
				m, cmd = update(m, parentCanceledMsg{})
			} else {
				m.cancelTask(true)
			}
			if cmd != nil || !m.busy || !m.quitting || !m.wizard.cancelling {
				t.Fatal("quit bypassed cleanup")
			}
			select {
			case <-canceled:
			case <-time.After(time.Second):
				t.Fatal("context cancellation not propagated")
			}
			select {
			case <-result:
				t.Fatal("result returned before cleanup was allowed")
			default:
			}
			// Permit cleanup without closing the channel twice in the deferred guard.
			allowCleanup <- struct{}{}
			var done tea.Msg
			select {
			case done = <-result:
			case <-time.After(time.Second):
				t.Fatal("cleanup did not finish")
			}
			m, cmd = update(m, done)
			if m.busy {
				t.Fatal("operation remained busy")
			}
			expectQuit(t, cmd)
		})
	}
}

func TestEscapeCancelsInstallWithoutClosingResult(t *testing.T) {
	m := confirmModel(t, &fakeBackend{})
	m, _ = activateWizard(m, "install")
	m, cmd := update(m, special(tea.KeyEsc))
	if cmd != nil || !m.busy || m.quitting || !m.wizard.open || !m.wizard.cancelling {
		t.Fatal("Esc should request cancel while retaining progress")
	}
	m, cmd = update(m, wizardMsg{id: m.id, kind: "install", err: context.Canceled})
	if cmd != nil || m.busy || !m.wizard.open || m.wizard.step != stepResult || !strings.Contains(m.wizard.err, "canceled") {
		t.Fatal("canceled install result missing")
	}
}

func TestLateMessagesCannotReplaceCurrentOperation(t *testing.T) {
	m := ready(&fakeBackend{})
	m.openManagementWizard(false)
	m.layout()
	m.wizard.step = stepVersion
	m.newJob("resolve")
	old := m.id
	m.abortLookup()
	m.openNetwork()
	m.wizard.versionTest = checkState{Status: "Not tested"}
	id := m.id
	stale := []tea.Msg{resultMsg{id: old, snapshot: app.Snapshot{Installed: true}, hasSnapshot: true}, wizardMsg{id: old, kind: "prepare", plan: app.InstallPlan{Release: testRelease()}}, networkMsg{id: old, kind: "version", release: testRelease()}, nextProgressMsg{progressMsg: progressMsg{id: old, progress: download.Progress{Stage: "done"}}}}
	for _, msg := range stale {
		m, _ = update(m, msg)
		if m.id != id || m.snapshot.Installed || m.wizard.step != stepVersion || m.wizard.versionTest.Status != "Not tested" || m.wizard.progress.Stage != "" {
			t.Fatalf("stale %T changed current state", msg)
		}
	}
}

func TestNetworkDraftIsPersistedOnlyOnSave(t *testing.T) {
	var saves []download.Config
	m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true}, save: func(_ context.Context, cfg download.Config) error {
		saves = append(saves, cfg)
		return nil
	}})
	original := m.wizard.cfg
	draft := download.Config{Method: download.MethodAccelerated, Prefix: "https://accelerator.example.invalid/"}
	m, _ = update(m, key("n"))
	m.wizard.draft = draft
	m, _ = activateWizard(m, "back")
	if m.wizard.networkOpen || m.wizard.cfg != original || len(saves) != 0 {
		t.Fatal("Cancel committed the draft")
	}
	m, _ = update(m, key("n"))
	if m.wizard.draft != original {
		t.Fatal("reopening restored a canceled edit")
	}
	m.wizard.draft = draft
	m, cmd := activateWizard(m, "save-network")
	if !m.busy || len(saves) != 0 || m.wizard.cfg != original {
		t.Fatal("Save must wait for preference storage before adopting the draft")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	if m.wizard.networkOpen || m.wizard.cfg != draft || len(saves) != 1 || saves[0] != draft {
		t.Fatalf("Save did not commit the selected route exactly once: %+v", saves)
	}
}

func TestNetworkEditInvalidatesChecksAndLateRequests(t *testing.T) {
	m := ready(&fakeBackend{})
	m, _ = update(m, key("n"))
	m.wizard.draft.Method = "accelerated"
	m.wizard.draft.Prefix = "https://example.invalid/"
	m.wizard.prefix.SetValue(m.wizard.draft.Prefix)
	m.wizard.focus = "prefix"
	ctx := m.newJob("network")
	id := m.id
	m.wizard.versionTest = checkState{Status: "Passed"}
	m.wizard.fileTest = checkState{Status: "Passed"}
	m.wizard.testPending = 2
	m, _ = update(m, key("x"))
	if ctx.Err() == nil || m.busy || m.id == id || m.wizard.versionTest.Status != "Not tested" || m.wizard.fileTest.Status != "Not tested" {
		t.Fatal("changed draft retained test results or in-flight requests")
	}
	m, _ = update(m, networkMsg{id: id, kind: "file", err: nil})
	if m.wizard.fileTest.Status != "Not tested" {
		t.Fatal("old test result repopulated changed draft")
	}
}

func TestMetadataFailureKeepsNetworkReachableAndWaitsForExplicitRetry(t *testing.T) {
	calls := 0
	var used download.Config
	b := &fakeBackend{resolve: func(_ context.Context, _ string, cfg download.Config) (release.Info, error) {
		calls++
		used = cfg
		if calls == 1 {
			return release.Info{}, errors.New("metadata unavailable")
		}
		return testRelease(), nil
	}}
	m := ready(b)
	m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	initial := m.openManagementWizard(false)
	m.layout()
	m, _ = update(m, actionCmd(t, initial)())
	m.wizard.specific = true
	m.wizard.version.SetValue("v1.19.33")
	m, cmd := activateWizard(m, "resolve")
	m, _ = update(m, actionCmd(t, cmd)())
	if m.wizard.failedKind != "resolve" || m.wizard.step != stepVersion || m.busy {
		t.Fatal("metadata failure lost recoverable Version state")
	}
	m, cmd = click(m, findTarget(t, m, "network"))
	if cmd != nil || !m.wizard.networkOpen {
		t.Fatal("network settings inaccessible after metadata failure")
	}
	m.wizard.draft = download.Config{Method: "environment"}
	m, cmd = activateWizard(m, "save-network")
	m, _ = update(m, actionCmd(t, cmd)())
	if m.busy || m.wizard.networkOpen || calls != 1 {
		t.Fatal("saving the network settings retried the failed request")
	}
	m, cmd = activateWizard(m, "resolve")
	m, _ = update(m, actionCmd(t, cmd)())
	if calls != 2 || used.Method != "environment" || m.wizard.release.Version == "" || m.wizard.err != "" {
		t.Fatal("retry did not use selected connection")
	}
}

func TestVersionAndFileTestsRemainIndependent(t *testing.T) {
	for _, versionFails := range []bool{false, true} {
		t.Run(fmt.Sprint(versionFails), func(t *testing.T) {
			b := &fakeBackend{resolve: func(context.Context, string, download.Config) (release.Info, error) {
				if versionFails {
					return release.Info{}, errors.New("API blocked")
				}
				return testRelease(), nil
			}, testFile: func(context.Context, release.Info, download.Config) error {
				if versionFails {
					return nil
				}
				return errors.New("mirror unavailable")
			}}
			m := ready(b)
			m.wizard.release = testRelease()
			m, _ = update(m, key("n"))
			m, cmd := activateWizard(m, "test")
			commands := commandBatch(t, cmd)
			if len(commands) != 3 || m.wizard.testPending != 2 {
				t.Fatal("version/file tests were not launched independently")
			}
			m, _ = update(m, commands[0]())
			expected := "Passed"
			if versionFails {
				expected = "Failed"
			}
			if m.wizard.versionTest.Status != expected || m.wizard.fileTest.Status != "Testing" || !m.busy {
				t.Fatal("version result incorrectly completed file test")
			}
			m, _ = update(m, commands[2]())
			fileExpected := "Failed"
			if versionFails {
				fileExpected = "Passed"
			}
			if m.wizard.versionTest.Status != expected || m.wizard.fileTest.Status != fileExpected || m.busy {
				t.Fatal("file result replaced version status")
			}
		})
	}
	// Without an asset URL, a metadata failure must say Not applicable rather than
	// claim the independent file request succeeded.
	m := ready(&fakeBackend{resolve: func(context.Context, string, download.Config) (release.Info, error) {
		return release.Info{}, errors.New("API blocked")
	}})
	m, _ = update(m, key("n"))
	m, cmd := activateWizard(m, "test")
	m, _ = update(m, actionCmd(t, cmd)())
	if m.wizard.fileTest.Status != "Not applicable" || m.busy {
		t.Fatal("missing file URL was reported as tested")
	}
}

func TestNetworkCancellationQuitsOnlyAfterBothResults(t *testing.T) {
	for _, parent := range []bool{false, true} {
		for _, order := range [][]string{{"version", "file"}, {"file", "version"}} {
			t.Run(fmt.Sprintf("parent=%t/%s-first", parent, order[0]), func(t *testing.T) {
				m := ready(&fakeBackend{})
				m.wizard.release = testRelease()
				m, _ = update(m, key("n"))
				m, _ = activateWizard(m, "test")
				id := m.id
				var cmd tea.Cmd
				if parent {
					m, cmd = update(m, parentCanceledMsg{})
				} else {
					m, cmd = confirmCtrlCForTest(m)
				}
				if cmd != nil || !m.quitting || !m.busy {
					t.Fatal("network quit did not await both requests")
				}
				m, cmd = update(m, networkMsg{id: id, kind: order[0], err: context.Canceled})
				if cmd != nil || !m.busy {
					t.Fatal("quit before second request completed")
				}
				m, cmd = update(m, networkMsg{id: id, kind: order[1], err: context.Canceled})
				if m.busy {
					t.Fatal("network remained busy after both results")
				}
				expectQuit(t, cmd)
			})
		}
	}
}

func TestFailedInstallSurvivesNetworkBackAndDraftEdits(t *testing.T) {
	for _, edit := range []bool{false, true} {
		t.Run(fmt.Sprint(edit), func(t *testing.T) {
			m := ready(&fakeBackend{})
			m.openManagementWizard(false)
			m.wizard.step = stepResult
			m.wizard.err = "gzip integrity check failed"
			m.wizard.failedKind = "install"
			m.wizard.failedStage = "extract"
			m.layout()
			m, _ = activateWizard(m, "network")
			if edit {
				m.wizard.focus = "method-direct"
				m, _ = update(m, special(tea.KeyRight))
			}
			m, _ = activateWizard(m, "back")
			if m.wizard.err == "" || m.wizard.failedKind != "install" || strings.Contains(ansi.Strip(m.View().Content), "Mihomo installed and verified") {
				t.Fatal("network Back converted failed installation into success")
			}
		})
	}
}

func TestTextInputOwnsQAndDigitsAndSourceEditingIsVisible(t *testing.T) {
	m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true}})
	m.openManagementWizard(false)
	m.layout()
	m.wizard.step = stepVersion
	m.wizard.specific = true
	m.wizard.focus = "version-input"
	m.layout()
	for _, letter := range "q1234" {
		m, _ = update(m, key(string(letter)))
	}
	if m.wizard.version.Value() != "q1234" || m.page != "overview" || !m.wizard.open || m.quitting {
		t.Fatal("global shortcuts intercepted wizard text")
	}
	m.wizard.open = false
	m.layout()
	m, _ = update(m, key("a"))
	for _, letter := range "q1234" {
		m, _ = update(m, key(string(letter)))
	}
	if m.input.Value() != "q1234" || m.page != "overview" || m.quitting {
		t.Fatal("global shortcuts intercepted import text")
	}
	m.input.SetValue("https://secret.example/private-token?q=super-secret")
	m.layout()
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "https://secret.example/private-token?q=super-secret") {
		t.Fatal("subscription source is not visible for editing")
	}
	m, _ = update(m, special(tea.KeyEsc))
	if m.form != "" || m.input.Value() != "" {
		t.Fatal("cancel did not clear source input")
	}
	m, _ = update(m, key("n"))
	m.wizard.draft.Method = "accelerated"
	m.wizard.prefix.SetValue("https://accelerator.example/private-token/")
	m.wizard.draft.Prefix = m.wizard.prefix.Value()
	m.wizard.focus = "prefix"
	m.layout()
	if !strings.Contains(ansi.Strip(m.View().Content), "https://accelerator.example/private-token/") {
		t.Fatal("acceleration prefix is not visible for editing")
	}
}

func TestModalMouseDoesNotReachDashboardAndActualButtonsWork(t *testing.T) {
	m := ready(&fakeBackend{})
	m, _ = update(m, tea.WindowSizeMsg{Width: 160, Height: 45})
	behind := findTarget(t, m, "nav.settings")
	initial := m.openManagementWizard(false)
	m.layout()
	m, _ = update(m, actionCmd(t, initial)())
	for _, r := range m.targets {
		if strings.HasPrefix(r.ID, "nav.") {
			t.Fatal("modal kept dashboard targets")
		}
	}
	m, _ = click(m, behind)
	if m.page != "overview" || !m.wizard.open {
		t.Fatal("mouse click penetrated modal")
	}
	target := findTarget(t, m, "install")
	line := strings.Split(m.View().Content, "\n")[target.Y]
	if !strings.Contains(ansi.Strip(ansi.Cut(line, target.X, target.X+target.W)), "Download and install") {
		t.Fatal("button target misses painted label")
	}
	m, cmd := click(m, target)
	if !m.busy || m.job != "resolve" || m.wizard.step != stepVersion {
		t.Fatal("actual install click did not trigger pinned asset lookup")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	m.abortLookup()
	m.wizard.step = stepConfirm
	m.wizard.plan.Warnings = make([]string, 30)
	for i := range m.wizard.plan.Warnings {
		m.wizard.plan.Warnings[i] = "long diagnostic line 中文"
	}
	m, _ = update(m, tea.WindowSizeMsg{Width: 60, Height: 20})
	m.wizard.scroll = 0
	m.wizard.reveal = false
	m.layout()
	m, _ = update(m, tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	if m.wizard.scroll == 0 {
		t.Fatal("wheel did not scroll wizard")
	}
	m, _ = update(m, tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	if m.wizard.scroll != 0 {
		t.Fatal("wheel up did not return to previous position")
	}
}

func TestWizardLongContentAndProgressRemainWithinTerminal(t *testing.T) {
	long := strings.Repeat("中文路径/", 40) + strings.Repeat("x", 200)
	for _, size := range [][2]int{{160, 45}, {120, 32}, {100, 28}, {80, 24}, {60, 20}, {120, 18}, {20, 7}, {3, 2}} {
		for _, step := range []wizardStep{stepCore, stepVersion, stepConfirm, stepInstalling, stepResult} {
			t.Run(fmt.Sprintf("%v/%s", size, step), func(t *testing.T) {
				m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true, Version: long, Service: service.Status{Active: true}}})
				m.openManagementWizard(false)
				m.wizard.step = step
				m.wizard.release = testRelease()
				m.wizard.plan = app.InstallPlan{Release: testRelease(), ActualPath: long, Warnings: []string{long}}
				m.wizard.result = app.InstallResult{InstalledVersion: long, ActualPath: long}
				m.wizard.progress = download.Progress{Stage: "download", Downloaded: 256, Total: 0, Detail: long}
				m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				assertCanvas(t, m.View().Content, size[0], size[1])
				assertRegions(t, m.targets, size[0], size[1])
			})
		}
	}
	m := ready(&fakeBackend{})
	m.openManagementWizard(false)
	m.wizard.step = stepInstalling
	m.wizard.progress = download.Progress{Stage: "download", Downloaded: 512, Total: 0}
	m.layout()
	if !strings.Contains(ansi.Strip(m.View().Content), "indeterminate") {
		t.Fatal("unknown total not clearly indicated")
	}
	m.wizard.progress.Total = 1024
	m.layout()
	if !strings.Contains(ansi.Strip(m.View().Content), "50.0%") {
		t.Fatal("known progress percent missing")
	}
}

func TestFailedRefreshPreservesLastSnapshotAndProfilesDeduplicate(t *testing.T) {
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true, Version: "known", Profiles: []string{"default", "work", "work"}}, snapshotErr: errors.New("lock timeout")}
	m := newTestModel(context.Background(), b, "en")
	m, _ = update(m, resultMsg{id: m.id, snapshot: b.snapshot, hasSnapshot: true})
	cmd := m.serviceAction("restart")
	m, _ = update(m, actionCmd(t, cmd)())
	if !m.snapshot.Installed || m.snapshot.Version != "known" || !strings.Contains(m.failure, "refresh current state") {
		t.Fatal("failed refresh erased valid dashboard state")
	}
	if got := strings.Join(profileview.IDs(m.snapshot.Profiles), ","); got != "work" {
		t.Fatal(got)
	}
}

func TestNetworkSaveFailureKeepsDraftAndOriginalInstallFailure(t *testing.T) {
	b := &fakeBackend{save: func(context.Context, download.Config) error {
		return errors.New("credentials must remain session-only")
	}}
	m := ready(b)
	m.openManagementWizard(false)
	m.wizard.step = stepResult
	m.wizard.err = "gzip integrity check failed"
	m.wizard.failedKind = "install"
	m.layout()
	m, _ = activateWizard(m, "network")
	original := m.wizard.cfg
	m.wizard.draft = download.Config{Method: "environment"}
	m, cmd := activateWizard(m, "save-network")
	m, _ = update(m, actionCmd(t, cmd)())
	if !m.wizard.networkOpen || m.wizard.cfg != original || !strings.Contains(m.wizard.err, "session-only") {
		t.Fatal("failed preference save applied settings or lost editable draft")
	}
	m, _ = activateWizard(m, "back")
	if m.wizard.err != "gzip integrity check failed" || m.wizard.failedKind != "install" {
		t.Fatal("preference failure overwrote original installation failure")
	}
}

func TestNetworkVersionSuccessStartsFileTestForResolvedAsset(t *testing.T) {
	files := 0
	b := &fakeBackend{testFile: func(_ context.Context, r release.Info, _ download.Config) error {
		files++
		if r.URL != testRelease().URL {
			t.Fatal("file test did not use the resolved release")
		}
		return nil
	}}
	m := ready(b)
	m, _ = update(m, key("n"))
	m, cmd := activateWizard(m, "test")
	if m.wizard.fileTest.Status != "Not applicable" {
		t.Fatal("file request started without an asset")
	}
	m, cmd = update(m, actionCmd(t, cmd)())
	if !m.busy || m.wizard.versionTest.Status != "Passed" || m.wizard.fileTest.Status != "Testing" || cmd == nil {
		t.Fatal("metadata success did not schedule asset test")
	}
	m, _ = update(m, cmd())
	if m.busy || m.wizard.fileTest.Status != "Passed" || files != 1 {
		t.Fatal("scheduled file test did not complete independently")
	}
}

func (f *fakeBackend) CheckUpdate(ctx context.Context, channel mihomo.Channel, cfg download.Config) (app.CoreUpdateCheck, error) {
	if f.checkUpdate != nil {
		return f.checkUpdate(ctx, channel, cfg)
	}
	check := app.CoreUpdateCheck{LatestVersion: "v1.19.33", Channel: mihomo.ChannelStable, Status: mihomo.UpdateNotInstalled, CheckedAt: time.Now()}
	if f.snapshot.Installed {
		check.InstalledVersion, check.Status = f.snapshot.Version, mihomo.UpdateAvailable
	}
	return check, ctx.Err()
}
func (f *fakeBackend) UpgradeCore(ctx context.Context, check app.CoreUpdateCheck, cfg download.Config, progress func(download.Progress)) (app.CoreUpgradeResult, error) {
	if f.upgradeCore != nil {
		return f.upgradeCore(ctx, check, cfg, progress)
	}
	return app.CoreUpgradeResult{InstalledVersion: check.LatestVersion, PreviousVersion: check.InstalledVersion}, ctx.Err()
}
