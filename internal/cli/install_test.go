package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/downloadnet"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/service"
)

type installService struct{ installs, actions, starts int }

func (s *installService) BackendName() string                 { return service.SystemdBackend }
func (s *installService) Check(ctx context.Context) error     { return ctx.Err() }
func (s *installService) Available(ctx context.Context) error { return ctx.Err() }
func (s *installService) Inspect(ctx context.Context) (service.Status, error) {
	return service.Status{State: "inactive"}, ctx.Err()
}
func (s *installService) Install(ctx context.Context, _, _, _ string) error {
	s.installs++
	return ctx.Err()
}
func (s *installService) Verify(ctx context.Context, _, _, _ string) error      { return ctx.Err() }
func (s *installService) RemoveOwned(ctx context.Context, _, _, _ string) error { return ctx.Err() }
func (s *installService) Action(ctx context.Context, action string) error {
	s.actions++
	if action == "start" || action == "restart" {
		s.starts++
	}
	return ctx.Err()
}

func installBackend(t *testing.T) (*app.App, *installService) {
	t.Helper()
	a, err := app.New(t.TempDir(), "lazyclash-cli-fixture")
	if err != nil {
		t.Fatal(err)
	}
	s := &installService{}
	a.Service = s
	a.PlatformError = nil
	a.CheckPorts = func(string, int) error { return nil }
	a.Version = func(ctx context.Context, _ string) (string, error) { return "v1.20.0", ctx.Err() }
	a.Validate = func(ctx context.Context, _, _, _ string) error { return ctx.Err() }
	a.DownloadRelease = func(ctx context.Context, dest string, r mihomo.Release, cfg downloadnet.Config, p func(mihomo.Progress)) error {
		return os.WriteFile(dest, []byte("fixture core"), 0700)
	}
	a.DownloadGeo = func(context.Context, string, string, downloadnet.Config, func(mihomo.Progress)) error {
		return errors.New("offline test fixture")
	}
	return a, s
}

func TestInstallCLIUsesSharedPlanDefaultsOverridesAndExplicitReinstall(t *testing.T) {
	a, svc := installBackend(t)
	saved := downloadnet.Config{Method: downloadnet.MethodAccelerated, Prefix: "https://mirror.example/"}
	if err := a.SaveNetworkPreferences(t.Context(), saved); err != nil {
		t.Fatal(err)
	}
	queries := 0
	downloads := 0
	a.Resolve = func(ctx context.Context, selection string, cfg downloadnet.Config) (mihomo.Release, error) {
		queries++
		if selection != "latest" || cfg.Method != downloadnet.MethodDirect || cfg.Prefix != "" {
			t.Fatalf("selection=%s cfg=%+v", selection, cfg)
		}
		return mihomo.Release{Version: "v1.20.0"}, ctx.Err()
	}
	downloader := a.DownloadRelease
	a.DownloadRelease = func(ctx context.Context, dest string, r mihomo.Release, cfg downloadnet.Config, p func(mihomo.Progress)) error {
		downloads++
		return downloader(ctx, dest, r, cfg, p)
	}
	for _, args := range [][]string{{"--download-method", "direct"}, {"--download-method", "direct"}, {"--download-method", "direct", "--reinstall"}} {
		cmd := newInstallCommand(func() *app.App { return a })
		var out, diagnostics bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&diagnostics)
		cmd.SetArgs(args)
		if err := cmd.ExecuteContext(t.Context()); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), `"InstalledVersion": "v1.20.0"`) {
			t.Fatal(out.String())
		}
	}
	if queries != 3 || downloads != 2 || svc.installs != 1 || svc.actions != 0 {
		t.Fatalf("queries=%d downloads=%d svc=%+v", queries, downloads, svc)
	}
	loaded, err := a.LoadPreferences(t.Context())
	if err != nil || loaded.Network != saved {
		t.Fatalf("override was implicitly remembered: %+v %v", loaded, err)
	}
}

func TestInstallCLILocalAndEnvironmentCredentialsAreNotLoggedOrSaved(t *testing.T) {
	a, _ := installBackend(t)
	t.Setenv("HTTPS_PROXY", "http://user:private-token@127.0.0.1:18080")
	a.Resolve = func(ctx context.Context, selection string, cfg downloadnet.Config) (mihomo.Release, error) {
		if cfg.Method != downloadnet.MethodEnvironment {
			t.Fatal("explicit environment download method was not passed")
		}
		return mihomo.Release{Version: "v1.20.0"}, nil
	}
	cmd := newInstallCommand(func() *app.App { return a })
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"--download-method", "environment"})
	if err := cmd.ExecuteContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "private-token") {
		t.Fatal("proxy credential leaked")
	}
	if _, err := os.Stat(filepath.Join(a.Home, "preferences.json")); !os.IsNotExist(err) {
		t.Fatal("session settings were implicitly written")
	}
	a, _ = installBackend(t)
	a.Resolve = func(context.Context, string, downloadnet.Config) (mihomo.Release, error) {
		t.Fatal("--bin queried network metadata")
		return mihomo.Release{}, nil
	}
	local := filepath.Join(t.TempDir(), "mihomo")
	if err := os.WriteFile(local, []byte("local fixture"), 0700); err != nil {
		t.Fatal(err)
	}
	cmd = newInstallCommand(func() *app.App { return a })
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"--bin", local})
	if err := cmd.ExecuteContext(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestInstallCLIAppliesOneAcceleratedRouteAndRejectsObsoleteSettings(t *testing.T) {
	a, _ := installBackend(t)
	queries := 0
	wantPrefix := "https://gh-proxy.org/"
	a.Resolve = func(ctx context.Context, _ string, cfg downloadnet.Config) (mihomo.Release, error) {
		queries++
		if cfg.Method != downloadnet.MethodAccelerated || cfg.Prefix != wantPrefix {
			t.Fatalf("download route = %+v, want accelerator %s", cfg, wantPrefix)
		}
		return mihomo.Release{Version: "v1.20.0"}, ctx.Err()
	}
	cmd := newInstallCommand(func() *app.App { return a })
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"--download-method", "accelerated", "--dry-run"})
	if err := cmd.ExecuteContext(t.Context()); err != nil || queries != 1 {
		t.Fatalf("preset accelerated dry run failed: queries=%d err=%v", queries, err)
	}
	wantPrefix = "https://accelerator.example/proxy/"
	cmd.SetArgs([]string{"--download-method", "accelerated", "--acceleration-prefix", "https://accelerator.example/proxy///", "--dry-run"})
	if err := cmd.ExecuteContext(t.Context()); err != nil || queries != 2 {
		t.Fatalf("accelerated dry run failed: queries=%d err=%v", queries, err)
	}
	for _, args := range [][]string{
		{"--download-method", "unknown"},
		{"--acceleration-prefix", "https://accelerator.example/"},
		{"--download-method", "direct", "--acceleration-prefix", "https://accelerator.example/"},
		{"--download-method", "accelerated", "--acceleration-prefix", ""},
		{"--download-method", "accelerated", "--acceleration-prefix", "https://private-user:private-pass@accelerator.example/"},
		{"--download-method", "accelerated", "--acceleration-prefix", "https://accelerator.example/?token=private-token"},
		{"--download-proxy", "http://proxy.example"},
		{"--download-method", "proxy"},
		{"--download-method", "proxy", "--download-proxy", "https://proxy.example/?token=private-token"},
		{"--proxy-mode", "none"},
		{"--download-source", "official"},
		{"--download-mirror", "https://mirror.example/{version}/{asset}"},
	} {
		cmd := newInstallCommand(func() *app.App { return a })
		cmd.SilenceUsage = true
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(args)
		if err := cmd.ExecuteContext(t.Context()); err == nil || strings.Contains(err.Error(), "private-") {
			t.Fatalf("unsupported flags were accepted or exposed: args=%q err=%v", args, err)
		}
	}
	if queries != 2 {
		t.Fatal("invalid settings triggered network activity", queries)
	}
}

func TestInstallCLIUsesStoredProxyAndKeepsExplicitOverridesPrivate(t *testing.T) {
	a, _ := installBackend(t)
	saved := downloadnet.Config{Method: downloadnet.MethodProxy, ProxyURL: "socks5h://localhost:1080"}
	if err := a.SaveNetworkPreferences(t.Context(), saved); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, saved.ProxyURL},
		{[]string{"--download-proxy", "http://user:private-password@localhost:8080"}, "http://user:private-password@localhost:8080"},
	} {
		called := false
		a.Resolve = func(ctx context.Context, _ string, cfg downloadnet.Config) (mihomo.Release, error) {
			called = true
			if cfg.Method != downloadnet.MethodProxy || cfg.ProxyURL != tc.want {
				t.Fatal("proxy settings were not passed to the version query")
			}
			return mihomo.Release{Version: "v1.20.0"}, ctx.Err()
		}
		cmd := newInstallCommand(func() *app.App { return a })
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(append([]string{"--dry-run"}, tc.args...))
		if err := cmd.ExecuteContext(t.Context()); err != nil || !called || strings.Contains(out.String(), "private-password") {
			t.Fatalf("proxy dry run failed or exposed credentials: %v", err)
		}
	}
	prefs, err := a.LoadPreferences(t.Context())
	if err != nil || prefs.Network != saved {
		t.Fatal("command-line override changed saved preferences", err)
	}
}
