package app

import (
	"net"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/store"
)

// Write a deployed generation as produced by an earlier release. Its effective
// accounts and rules become the local policy even if they came from a profile.
func seedDeployedAccess(t *testing.T, a *App, users []string, rules mihomo.AccessRules) {
	t.Helper()
	m, old, err := a.load()
	if err != nil {
		t.Fatal(err)
	}
	_, config, _ := a.paths()
	cfg, err := mihomo.EffectiveListeners(read(t, config), m.Controller, m.Secret, m.Port, m.Listeners, users, rules)
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(a.Home, "installation")
	next, err := a.writeGeneration(base, m, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Switch(filepath.Join(base, "current"), next, old); err != nil {
		t.Fatal(err)
	}
}

func TestInstanceAccessPolicySurvivesProfileUpdates(t *testing.T) {
	a, _ := installedApp(t)
	ctx := t.Context()
	source := filepath.Join(t.TempDir(), "access.yaml")
	subscription := func(allowed, denied, exempt, account string) {
		t.Helper()
		write(t, source, []byte("rules: ['MATCH,DIRECT']\nlan-allowed-ips: ["+allowed+"]\nlan-disallowed-ips: ["+denied+"]\nskip-auth-prefixes: ["+exempt+"]\nauthentication: ["+account+"]\n"))
	}
	subscription("192.0.2.0/24", "192.0.2.7/32", "192.0.2.9/32", "one:fixture")
	if err := addTestSubscription(ctx, a, "acl", source); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply(ctx, "acl"); err != nil {
		t.Fatal(err)
	}

	get := func() RuntimeSettings {
		t.Helper()
		s, err := a.GetRuntimeSettings(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	apply := func(current, proposed RuntimeSettings) {
		t.Helper()
		plan, err := a.PrepareRuntimeSettingsEdit(ctx, current, proposed)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := a.ApplyRuntimeSettings(ctx, plan); err != nil {
			t.Fatal(err)
		}
	}
	current := get()
	if current.AccessRules.LANAllowedIPs != mihomo.DefaultLANAllowedIPs || current.ProxyUserCount != 0 || current.LANDisallowedIPs != "" || current.SkipAuthPrefixes != "" {
		t.Fatalf("profile changed fresh instance access rules: %+v", current.AccessRules)
	}
	want := mihomo.AccessRules{LANAllowedIPs: "192.0.2.0/24", LANDisallowedIPs: "192.0.2.7/32", SkipAuthPrefixes: "192.0.2.9/32"}
	seedDeployedAccess(t, a, []string{"one:fixture"}, want)
	current = get()
	if current.AccessRules != want || current.ProxyUserCount != 1 || current.AllowLAN {
		t.Fatalf("inherited ACL = %+v", current.AccessRules)
	}
	next := current
	ports := availableSettings(t)
	next.MixedPort, next.ControllerPort = ports.MixedPort, ports.ControllerPort
	next.LANAllowedIPs = ""
	next.BindAddress = "::1"
	apply(current, next)
	current = get()
	if current.LANAllowedIPs != "" || current.ConfiguredBindAddress() != "[::1]" || current.ProxyListenHost() != "127.0.0.1" {
		t.Fatalf("inactive bind/empty allow = %+v", current)
	}
	next = current
	next.AllowLAN = true
	apply(current, next)
	current = get()
	if current.ProxyListenHost() != "::1" || current.ProxyUserCount != 1 {
		t.Fatal("saved bind or inherited account not restored")
	}
	editable, err := a.GetProxyAuth(ctx)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := a.PrepareProxyAuthRules(ctx, editable, []ProxyAuthUser{{Username: "one", OriginalUsername: "one", Password: "changed-fixture"}}, editable.SkipAuthPrefixes)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.ApplyRuntimeSettings(ctx, plan); err != nil {
		t.Fatal(err)
	}
	subscription("203.0.113.0/24", "203.0.113.3/32", "203.0.113.4/32", "two:new-fixture")
	if err := a.Refresh(ctx, "acl"); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply(ctx, "acl"); err != nil {
		t.Fatal(err)
	}
	current = get()
	if current.LANAllowedIPs != "" || current.LANDisallowedIPs != want.LANDisallowedIPs || current.SkipAuthPrefixes != want.SkipAuthPrefixes {
		t.Fatalf("unexpected ACL after refresh: %+v", current.AccessRules)
	}
	next = current
	next.AllowLAN = false
	apply(current, next)
	m, _, err := a.load()
	if err != nil {
		t.Fatal(err)
	}
	if m.Listeners.ConfiguredBindAddress() != "[::1]" || m.Listeners.ProxyListenHost() != "127.0.0.1" || m.accessRules != current.AccessRules || len(m.proxyUsers) != 1 || m.proxyUsers[0] != "one:changed-fixture" {
		t.Fatal("toggling LAN or editing accounts changed unrelated overrides")
	}
}

func TestExemptionOnlyEditPreservesInstanceAccounts(t *testing.T) {
	a, _ := installedApp(t)
	ctx := t.Context()
	source := filepath.Join(t.TempDir(), "users.yaml")
	write(t, source, []byte("rules: ['MATCH,DIRECT']\nauthentication: [one:fixture]\n"))
	if err := addTestSubscription(ctx, a, "users", source); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply(ctx, "users"); err != nil {
		t.Fatal(err)
	}
	ports := availableSettings(t)
	ports.AllowLAN = true
	plan, err := a.PrepareRuntimeSettings(ctx, ports)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.ApplyRuntimeSettings(ctx, plan); err != nil {
		t.Fatal(err)
	}
	seedDeployedAccess(t, a, []string{"one:fixture"}, mihomo.AccessRules{LANAllowedIPs: mihomo.DefaultLANAllowedIPs})
	original, err := a.GetProxyAuth(ctx)
	if err != nil {
		t.Fatal(err)
	}
	plan, err = a.PrepareProxyAuthRules(ctx, original, []ProxyAuthUser{{OriginalUsername: "one", Username: "one"}}, " ::1 \n::1/128\n")
	if err != nil || !plan.Changed {
		t.Fatal("exemption edit missing", err)
	}
	if _, err := a.ApplyRuntimeSettings(ctx, plan); err != nil {
		t.Fatal(err)
	}
	write(t, source, []byte("rules: ['MATCH,DIRECT']\nauthentication: [two:updated]\nskip-auth-prefixes: [10.0.0.0/8]\n"))
	if err := a.Refresh(ctx, "users"); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply(ctx, "users"); err != nil {
		t.Fatal(err)
	}
	m, _, err := a.load()
	if err != nil || len(m.proxyUsers) != 1 || m.proxyUsers[0] != "one:fixture" || m.accessRules.SkipAuthPrefixes != "::1/128" {
		t.Fatal("profile update replaced the instance account or exemption", err)
	}
	if _, err := a.PrepareProxyAuthRules(ctx, original, nil, ""); err == nil {
		t.Fatal("stale exemption edit accepted")
	}
}

func TestActiveWildcardDoesNotMaskInvalidNewBindAddress(t *testing.T) {
	current := manifest{Controller: "127.0.0.1:9091", Port: 8888, Listeners: mihomo.ListenerOptions{AllowLAN: true}}
	next := manifestSettings(current)
	next.BindAddress = "192.0.2.253"
	if ln, err := net.Listen("tcp", net.JoinHostPort(next.BindAddress, "0")); err == nil {
		ln.Close()
		t.Skip("reserved documentation IP assigned to this machine")
	}
	if err := checkRuntimePorts(t.Context(), current, next, service.Status{Active: true}); err == nil || !strings.Contains(err.Error(), "cannot bind") {
		t.Fatalf("invalid active wildcard-to-specific bind accepted: %v", err)
	}
}

func TestInstanceIgnoresMissingEmptyAndNullSubscriptionACL(t *testing.T) {
	a, _ := installedApp(t)
	for _, tc := range []struct{ name, field, want string }{
		{"default", "", mihomo.DefaultLANAllowedIPs},
		{"empty", "lan-allowed-ips: []", mihomo.DefaultLANAllowedIPs},
		{"null", "lan-allowed-ips: null", mihomo.DefaultLANAllowedIPs},
	} {
		path := filepath.Join(t.TempDir(), tc.name+".yaml")
		write(t, path, []byte("rules: ['MATCH,DIRECT']\n"+tc.field+"\n"))
		if err := addTestSubscription(t.Context(), a, tc.name, path); err != nil {
			t.Fatal(err)
		}
		if err := a.Apply(t.Context(), tc.name); err != nil {
			t.Fatal(err)
		}
		settings, err := a.GetRuntimeSettings(t.Context())
		if err != nil || settings.LANAllowedIPs != tc.want {
			t.Fatalf("%s allow list = %q, want %q: %v", tc.name, settings.LANAllowedIPs, tc.want, err)
		}
	}
	if err := a.Apply(t.Context(), "default"); err != nil {
		t.Fatal(err)
	}
	settings, err := a.GetRuntimeSettings(t.Context())
	if err != nil || settings.LANAllowedIPs != mihomo.DefaultLANAllowedIPs {
		t.Fatalf("restored allow list = %q: %v", settings.LANAllowedIPs, err)
	}
}

func TestLANToggleAndRefreshKeepEmptyInstanceAccounts(t *testing.T) {
	a, _ := installedApp(t)
	ctx := t.Context()
	source := filepath.Join(t.TempDir(), "accounts.yaml")
	write(t, source, []byte("rules: ['MATCH,DIRECT']\nauthentication: [old:fixture]\n"))
	if err := addTestSubscription(ctx, a, "accounts", source); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply(ctx, "accounts"); err != nil {
		t.Fatal(err)
	}
	write(t, source, []byte("rules: ['MATCH,DIRECT']\nauthentication: [fresh:fixture]\n"))

	ports := availableSettings(t)
	for _, enabled := range []bool{true, false} {
		current, err := a.GetRuntimeSettings(ctx)
		if err != nil || current.ProxyUserCount != 0 {
			t.Fatal("legacy generation had unexpected accounts", err)
		}
		next := current
		next.MixedPort, next.ControllerPort = ports.MixedPort, ports.ControllerPort
		next.AllowLAN = enabled
		plan, err := a.PrepareRuntimeSettingsEdit(ctx, current, next)
		if err != nil || plan.Proposed.ProxyUserCount != 0 {
			t.Fatal("LAN switch restored unreviewed accounts", err)
		}
		if _, err := a.ApplyRuntimeSettings(ctx, plan); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.Refresh(ctx, "accounts"); err != nil {
		t.Fatal(err)
	}
	current, err := a.GetProxyAuth(ctx)
	if err != nil || len(current.Usernames) != 0 {
		t.Fatal("refresh installed unreviewed accounts while LAN was off", err)
	}
	for _, enabled := range []bool{true, false} {
		ports.AllowLAN = enabled
		plan, err := a.PrepareRuntimeSettings(ctx, ports)
		if err != nil || plan.Proposed.ProxyUserCount != 0 {
			t.Fatal("LAN toggle altered inherited account count", err)
		}
		if _, err := a.ApplyRuntimeSettings(ctx, plan); err != nil {
			t.Fatal(err)
		}
		observed, err := a.GetProxyAuth(ctx)
		if err != nil || !slices.Equal(observed.Usernames, current.Usernames) {
			t.Fatal("LAN toggle altered refreshed authentication", err)
		}
	}
}
