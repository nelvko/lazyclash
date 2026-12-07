package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/localproxy"
	"github.com/nelvko/lazyclash/internal/shellintegration"
)

func TestBypassPreferencesAreIndependentEvenWithoutADesktop(t *testing.T) {
	a, svc := installedApp(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("XDG_CURRENT_DESKTOP", "")
	ctx := t.Context()
	current, err := a.GetRuntimeSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := a.PrepareRuntimeSettingsEdit(ctx, current, current)
	if err != nil {
		t.Fatal(err)
	}
	_, before, _ := a.load()
	result, err := a.ApplyTerminalSettings(ctx, plan, TerminalPreferences{}, TerminalPreferences{Bypass: " BUILD.test,\nbuild.test"})
	_, after, _ := a.load()
	if err != nil || !result.Changed || before != after || len(svc.actions) != 0 {
		t.Fatalf("bypass-only commit touched the runtime or failed: %+v %v", result, err)
	}
	if err := a.SaveSystemProxyBypass(ctx, "", localproxy.PrivateNetworks); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ApplyTerminalSettings(ctx, plan, TerminalPreferences{}, TerminalPreferences{Bypass: "stale.test"}); err == nil {
		t.Fatal("stale save overwrote a newer terminal list")
	}
	if err := a.SaveSystemProxyBypass(ctx, localproxy.PrivateNetworks, "https://user:secret@host"); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("unsafe validation %v", err)
	}
	p, err := a.ReadPreferences(ctx)
	if err != nil || p.TerminalBypass != "build.test" || p.SystemBypass != localproxy.PrivateNetworks {
		t.Fatalf("saved lists %+v %v", p, err)
	}
	if err := a.SaveSystemProxyBypass(ctx, localproxy.PrivateNetworks, ""); err != nil {
		t.Fatal(err)
	}
	s, err := a.Snapshot(ctx)
	if err != nil || s.TerminalBypass.Custom != "build.test" || s.SystemProxy.Bypass.Custom != "" {
		t.Fatalf("saved snapshot lists %q %q, %v", s.TerminalBypass.Custom, s.SystemProxy.Bypass.Custom, err)
	}
}

func TestBypassPreviewSeparatesShellOriginalFromManagedValues(t *testing.T) {
	t.Setenv("LAZYCLASH_SHELL_BYPASS_BASE", "fixture|base.test,https://user:private@example.org")
	t.Setenv("no_proxy", "base.test,old.test")
	t.Setenv("NO_PROXY", "outside.test")
	p := terminalBypassPreview("old.test", shellintegration.Status{SessionID: "fixture", Loaded: true})
	if p.Inherited != "base.test" || !p.Hidden || p.Current != "base.test,old.test,outside.test" ||
		p.Effective(localproxy.TerminalBypass, "new.test") != "base.test,localhost,127.0.0.1,::1,new.test" {
		t.Fatalf("incorrect preview %+v", p)
	}
	s := Snapshot{TerminalBypass: p, SystemProxy: SystemProxyStatus{Bypass: p}}
	data, err := json.Marshal(s)
	if err != nil || strings.Contains(string(data), "base.test") || strings.Contains(string(data), "private") {
		t.Fatal("preview escaped into machine status")
	}
}
