package tui

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/netprobe"
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/shellintegration"
)

// TestOverviewPTYFixture runs the real TUI with isolated in-memory observations.
// It does not read managed data, contact a core or change system services.
func TestOverviewPTYFixture(t *testing.T) {
	report := os.Getenv("LAZYCLASH_OVERVIEW_PTY_REPORT")
	if report == "" {
		t.Skip("explicit Overview PTY report path required")
	}
	scenario := os.Getenv("LAZYCLASH_OVERVIEW_PTY_SCENARIO")
	if scenario == "" {
		scenario = "running"
	}
	b := newOverviewPTYBackend(scenario)
	if scenario == "manage-websites" || scenario == "website-list" {
		b.websitePrefs = &app.App{Home: filepath.Join(filepath.Dir(report), "settings")}
	}
	language := os.Getenv("LAZYCLASH_OVERVIEW_PTY_LANGUAGE")
	if language == "" {
		language = "en"
	}
	if err := Run(context.Background(), b, language); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]int64{
		"service_changes": b.controls.Load(), "modes": b.modes.Load(), "reapplications": b.reapplications.Load(),
		"selections": b.selections.Load(), "runtime_queries": b.runtimeQueries.Load(),
		"ip_lookups":     b.ipLookups.Load(),
		"website_github": b.websiteGitHub.Load(), "website_google": b.websiteGoogle.Load(), "website_cloudflare": b.websiteCloudflare.Load(),
		"website_custom": b.websiteCustom.Load(),
		"tun_changes":    b.tunChanges.Load(), "terminal_changes": b.terminalChanges.Load(),
		"settings_reads": b.settingsReads.Load(), "settings_writes": b.settingsWrites.Load(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(report, raw, 0600); err != nil {
		t.Fatal(err)
	}
}

type overviewPTYBackend struct {
	*fakeBackend
	scenario                                        string
	controls, modes, selections, runtimeQueries     atomic.Int64
	reapplications                                  atomic.Int64
	tunChanges, terminalChanges                     atomic.Int64
	settingsReads, settingsWrites                   atomic.Int64
	ipLookups                                       atomic.Int64
	websiteGitHub, websiteGoogle, websiteCloudflare atomic.Int64
	websiteCustom                                   atomic.Int64
	websitePrefs                                    *app.App
	confirmedMode                                   atomic.Value // string, set by the IP route scenario
}

func newOverviewPTYBackend(scenario string) *overviewPTYBackend {
	groups := []controller.Group{{Name: "PROXY", Type: "Selector", Now: "香港 01 · 日常线路", All: []string{"香港 01 · 日常线路", "DIRECT"}}}
	s := app.Snapshot{
		Installed: true, ConfigReady: true, HasRun: true, GuideDismissed: true,
		Version: "v1.19.33", RunningVersion: "v1.19.33",
		Applied: "overview-preview", AppliedName: "日常订阅 · 工作与生活.yaml", Generation: "overview-pty-generation",
		TerminalProxy: shellintegration.Status{Shell: "bash", State: "off", Loaded: true, Installed: true},
		Profiles:      []string{"default", "overview-preview", "travel"},
		ProfileDetails: []app.ProfileInfo{{ID: "overview-preview", Name: "日常订阅 · 工作与生活.yaml",
			Core: "mihomo", Kind: "remote", Origin: "subscription.example", Validated: true,
			UpdatedAt: time.Now().Add(-2 * time.Hour),
			Quota: &profile.Quota{UsedBytes: 3 << 30, TotalBytes: 10 << 30,
				ExpiresAt: time.Now().AddDate(0, 1, 0).Unix()}}},
		MixedPort: 17897, Controller: "http://private-user:private-password@127.0.0.1:19097/private-path?token=private-token#private-fragment",
		Groups: groups, Proxies: map[string]controller.Proxy{
			"PROXY":        {Name: "PROXY", Type: "Selector", Now: groups[0].Now, All: groups[0].All},
			"香港 01 · 日常线路": {Name: "香港 01 · 日常线路", Type: "Trojan"},
			"DIRECT":       {Name: "DIRECT", Type: "Direct"},
		},
		Service:      service.Status{Active: true, State: "active", PID: 4242, EnableState: "disabled", StartedAt: time.Now().Add(-2*time.Hour - 18*time.Minute - 34*time.Second)},
		Mode:         app.ModeStatus{Desired: "rule", Actual: "rule", Running: true},
		Desired:      app.DesiredState{Known: true, Running: true},
		Capabilities: app.Capabilities{Scope: "user", Runtime: app.Capability{Supported: true}},
	}
	switch scenario {
	case "running", "ip-route":
		s.Groups = []controller.Group{
			{Name: "AUTO", Type: "URLTest", Now: "新加坡 02", All: []string{"新加坡 02"}},
			{Name: "GLOBAL", Type: "Selector", Now: "PROXY", All: []string{"PROXY", "DIRECT"}},
			groups[0],
			{Name: "办公", Type: "Selector", Now: "AUTO", All: []string{"AUTO", "DIRECT"}},
			{Name: "负载均衡", Type: "LoadBalance", All: []string{"新加坡 02", groups[0].Now}},
		}
		for _, group := range s.Groups {
			s.Proxies[group.Name] = controller.Proxy{Name: group.Name, Type: group.Type, Now: group.Now, All: group.All}
		}
		s.Proxies["新加坡 02"] = controller.Proxy{Name: "新加坡 02", Type: "Trojan"}
	case "manual-credentials":
		s.TerminalProxy = shellintegration.Status{State: "unsupported", Shell: "dash"}
		s.TerminalPort, s.TerminalAuthRequired = s.MixedPort, true
	case "activation-command":
		s.TerminalProxy = shellintegration.Status{Shell: "bash", State: "pending", Pending: true, Desired: true,
			ActivationCommand: "source '/home/demo/.config/lazyclash/shell/bash.sh'"}
	case "manual-dash", "manual-nu":
		s.TerminalProxy = shellintegration.Status{State: "unsupported", Shell: scenario[len("manual-"):]}
		s.TerminalPort = s.MixedPort
	case "profiles-empty", "profiles-unselected", "profiles-applied":
		s.Groups, s.Proxies = nil, nil
		if scenario != "profiles-applied" {
			s.Applied, s.AppliedName = "", ""
		}
		if scenario == "profiles-empty" {
			s.Profiles, s.ProfileDetails = []string{"default"}, nil
		}
	case "stopped":
		s.Service.Active, s.Service.State, s.Service.PID = false, "inactive", 0
		s.RunningVersion = ""
		s.Mode.Actual, s.Mode.Running = "", false
		s.Desired.Running = false
	case "unavailable":
		s.ServiceError = "Fixture service observation unavailable"
		s.Service.State = "unknown"
		s.RunningVersion, s.Mode.Actual = "", ""
	case "mode-read-error":
		err := diagnostic.New("diagnostic.api.configResponse", "invalid Mihomo runtime configuration response")
		s.Mode = app.ModeStatus{Desired: "direct", Running: true, Error: err.Error(), ErrorDiagnostic: err}
	case "drift":
		s.Version = "v1.20.0"
		s.Mode.Actual = "global"
		s.Groups = append(s.Groups, controller.Group{Name: "GLOBAL", Type: "Selector", Now: "PROXY", All: []string{"PROXY", "DIRECT"}})
		s.Proxies["GLOBAL"] = controller.Proxy{Name: "GLOBAL", Type: "Selector", Now: "PROXY", All: []string{"PROXY", "DIRECT"}}
		s.Drift = "Fixture running service differs from saved settings"
	case "direct":
		s.Mode.Desired, s.Mode.Actual = "direct", "direct"
	case "pending":
		s.ProfilePending, s.ProfileDetails[0].Pending = true, true
		s.Capabilities.Scope, s.Capabilities.TUN.Supported = "system", true
		s.Capabilities.SystemProxy.Supported = true
		s.SystemProxy = app.SystemProxyStatus{Desktop: "GNOME", State: "off", CanEnable: true}
		s.TUN = true
		actual := false
		s.TUNActual = &actual
	}
	b := &overviewPTYBackend{fakeBackend: &fakeBackend{snapshot: s}, scenario: scenario}
	if scenario == "manual-credentials" {
		b.getProxyAuth = func(context.Context) (app.ProxyAuthSettings, error) {
			return app.ProxyAuthSettings{Usernames: []string{"desktop", "tablet"}}, nil
		}
		b.getTerminalAddress = func(_ context.Context, _ app.ProxyAuthSettings, user string, port int) (string, error) {
			if user != "tablet" || port != s.MixedPort {
				return "", errors.New("unexpected account or listener")
			}
			return "http://tablet:pty-fixture@127.0.0.1:17897", nil
		}
	}
	return b
}

func (b *overviewPTYBackend) Runtime(ctx context.Context) (app.RuntimeSnapshot, error) {
	b.runtimeQueries.Add(1)
	result := app.RuntimeSnapshot{State: "stopped", Service: b.snapshot.Service, ObservedAt: time.Now()}
	if b.scenario == "unavailable" {
		result.State, result.Error = "unavailable", "Fixture service observation unavailable"
		// An unavailable observation cannot also confirm the service state.
		result.Service = service.Status{}
	} else if b.snapshot.Service.Active {
		result = liveRuntime()
		result.Service, result.RunningVersion = b.snapshot.Service, b.snapshot.RunningVersion
		result.Traffic = &controller.Traffic{Up: 12 << 10, Down: 2304 << 10}
		result.Connections.Connections = []controller.Connection{{ID: "overview-1"}, {ID: "overview-2"}, {ID: "overview-3"}}
	}
	return result, ctx.Err()
}

func (b *overviewPTYBackend) LookupIPInfo(ctx context.Context) (netprobe.IPInfo, error) {
	call := b.ipLookups.Add(1)
	if b.scenario == "ip-route" && call == 2 {
		// Simulate a superseded provider that still reports success on cancellation.
		<-ctx.Done()
		return netprobe.IPInfo{IP: "203.0.113.99"}, nil
	}
	if b.scenario == "running" && call == 2 {
		return netprobe.IPInfo{}, errors.New("fixture IP lookup failed")
	}
	ip := "203.0.113.17"
	if call > 1 {
		ip = "203.0.113.18"
	}
	return netprobe.IPInfo{
		IP: ip, Country: "Japan", Region: "Tokyo", City: "Tokyo",
		ISP: "Example ISP", ASN: "AS64496",
	}, ctx.Err()
}

func (b *overviewPTYBackend) ReadPreferences(ctx context.Context) (preferences.Values, error) {
	if b.websitePrefs != nil {
		return b.websitePrefs.ReadPreferences(ctx)
	}
	return b.fakeBackend.ReadPreferences(ctx)
}

func (b *overviewPTYBackend) AddWebsite(ctx context.Context, site preferences.Website) ([]preferences.Website, error) {
	if b.websitePrefs == nil {
		return nil, errors.New("website editing is unavailable in this fixture")
	}
	return b.websitePrefs.AddWebsite(ctx, site)
}

func (b *overviewPTYBackend) UpdateWebsite(ctx context.Context, original, replacement preferences.Website) ([]preferences.Website, error) {
	if b.websitePrefs == nil {
		return nil, errors.New("website editing is unavailable in this fixture")
	}
	return b.websitePrefs.UpdateWebsite(ctx, original, replacement)
}

func (b *overviewPTYBackend) RelocateWebsite(ctx context.Context, site, neighbor preferences.Website, after bool) ([]preferences.Website, error) {
	if b.websitePrefs == nil {
		return nil, errors.New("website editing is unavailable in this fixture")
	}
	return b.websitePrefs.RelocateWebsite(ctx, site, neighbor, after)
}

func (b *overviewPTYBackend) RemoveWebsite(ctx context.Context, site preferences.Website) ([]preferences.Website, error) {
	if b.websitePrefs == nil {
		return nil, errors.New("website editing is unavailable in this fixture")
	}
	return b.websitePrefs.RemoveWebsite(ctx, site)
}

func (b *overviewPTYBackend) TestWebsite(ctx context.Context, site preferences.Website) (netprobe.WebsiteResult, error) {
	if b.scenario == "website-list" {
		// Leave the bounded batch visible long enough for the PTY to inspect its rows.
		select {
		case <-time.After(time.Second):
		case <-ctx.Done():
			return netprobe.WebsiteResult{}, ctx.Err()
		}
	}
	switch site.Name {
	case "GitHub":
		b.websiteGitHub.Add(1)
		return netprobe.WebsiteResult{StatusCode: 200, Duration: 173 * time.Millisecond}, ctx.Err()
	case "Google":
		b.websiteGoogle.Add(1)
		return netprobe.WebsiteResult{StatusCode: 403, Duration: 212 * time.Millisecond}, ctx.Err()
	case "Cloudflare":
		b.websiteCloudflare.Add(1)
		return netprobe.WebsiteResult{}, context.DeadlineExceeded
	case "Status API":
		if site.URL == "https://status.example/ready" {
			b.websiteCustom.Add(1)
			return netprobe.WebsiteResult{StatusCode: 204, Duration: 91 * time.Millisecond}, ctx.Err()
		}
		return netprobe.WebsiteResult{}, errors.New("unexpected custom URL")
	default:
		return netprobe.WebsiteResult{}, errors.New("unexpected website")
	}
}

func (b *overviewPTYBackend) Control(ctx context.Context, _ string) error {
	b.controls.Add(1)
	return ctx.Err()
}

func (b *overviewPTYBackend) Snapshot(ctx context.Context) (app.Snapshot, error) {
	s, err := b.fakeBackend.Snapshot(ctx)
	if mode, ok := b.confirmedMode.Load().(string); ok {
		s.Mode = app.ModeStatus{Actual: mode, Desired: mode, Running: true}
	}
	return s, err
}

func (b *overviewPTYBackend) SetMode(ctx context.Context, mode string) error {
	b.modes.Add(1)
	if b.scenario == "ip-route" && ctx.Err() == nil {
		b.confirmedMode.Store(mode)
	}
	return ctx.Err()
}

func (b *overviewPTYBackend) ReapplySavedMode(ctx context.Context) error {
	if b.reapplications.Add(1) == 1 {
		return b.snapshot.Mode.ErrorDiagnostic
	}
	b.confirmedMode.Store(b.snapshot.Mode.Desired)
	return ctx.Err()
}

func (b *overviewPTYBackend) Select(ctx context.Context, _, _ string) error {
	b.selections.Add(1)
	return ctx.Err()
}

func (b *overviewPTYBackend) SetTUN(ctx context.Context, _ bool) error {
	b.tunChanges.Add(1)
	return ctx.Err()
}

func (b *overviewPTYBackend) SetTerminalProxy(ctx context.Context, _ bool) error {
	b.terminalChanges.Add(1)
	return ctx.Err()
}

func (b *overviewPTYBackend) GetRuntimeSettings(ctx context.Context) (app.RuntimeSettings, error) {
	b.settingsReads.Add(1)
	return app.RuntimeSettings{
		MixedPort: b.snapshot.MixedPort, ControllerPort: 19097,
		AccessRules: mihomo.AccessRules{LANAllowedIPs: mihomo.DefaultLANAllowedIPs},
	}, ctx.Err()
}

func (b *overviewPTYBackend) ApplyRuntimeSettings(ctx context.Context, _ app.RuntimeSettingsPlan) (app.RuntimeSettingsResult, error) {
	b.settingsWrites.Add(1)
	return app.RuntimeSettingsResult{}, ctx.Err()
}

func (b *overviewPTYBackend) StreamRuntime(ctx context.Context, emit func(app.RuntimeEvent)) error {
	return streamRuntimeFixture(ctx, b, emit)
}
