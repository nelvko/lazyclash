package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/service"
)

func TestHumanStatusDistinguishesInstalledAndRunningVersions(t *testing.T) {
	s := app.Snapshot{
		Installed: true, Version: "v2", RunningVersion: "v1",
		ControlSocket:   "/run/user/1000/lazyclash/control.sock",
		Capabilities:    app.Capabilities{Backend: service.SystemdBackend, Autostart: app.Capability{Supported: true}, Scope: "system"},
		Service:         service.Status{Active: true, State: "active", EnableState: "enabled"},
		RuntimeSettings: app.RuntimeSettings{MixedPort: 7897}, AppliedName: "office\nprofile",
	}
	var out bytes.Buffer
	if err := printStatus(&out, i18n.New(i18n.Chinese), "lazyclash-test", s); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"系统 · lazyclash-test.service", "v2", "运行版本  v1", "http://127.0.0.1:7897", "控制 API  可用", "本地控制套接字  /run/user/1000/lazyclash/control.sock", "officeprofile"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("summary missing %q: %s", want, out.String())
		}
	}
}

func TestDiagnosisTreatsStoppedCoreAndLingerAsNormal(t *testing.T) {
	s := app.Snapshot{Installed: true, Capabilities: app.Capabilities{Backend: service.SystemdBackend, Autostart: app.Capability{Supported: true}, Scope: "user"},
		Service: service.Status{State: "inactive", LingerKnown: true}, APIError: "Start the service to view proxy groups"}
	var out bytes.Buffer
	if err := diagnose(&out, i18n.New(i18n.English), s); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Linger") || !strings.Contains(out.String(), "lazyclash start") {
		t.Fatalf("missing actionable findings: %s", out.String())
	}
	for _, state := range []string{"failed", "active"} {
		s.Service.State, s.Service.Active = state, state == "active"
		s.APIError = "connection refused"
		if err := diagnose(&out, i18n.New(i18n.English), s); err == nil {
			t.Errorf("doctor accepted %s with an unavailable API", state)
		}
	}
}

func TestBuiltinManagerStatusAndDoctor(t *testing.T) {
	s := app.Snapshot{Installed: true, Capabilities: app.Capabilities{Backend: service.BuiltinBackend, Scope: "user"},
		Service: service.Status{State: "active", Active: true, PID: 81, SupervisorPID: 79}}
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		locale := i18n.New(lang)
		var summary, doctor bytes.Buffer
		if err := printStatus(&summary, locale, "lazyclash-test", s); err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{locale.T("runtime.backend.builtin"), locale.T("cli.status.corePID") + "  81",
			locale.T("cli.status.supervisorPID") + "  79", locale.T("cli.status.autostart") + "  " + locale.T("dashboard.status.unsupported")} {
			if !strings.Contains(summary.String(), want) {
				t.Errorf("status missing %q: %s", want, summary.String())
			}
		}
		if err := diagnose(&doctor, locale, s); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(summary.String(), ".service") || !strings.Contains(doctor.String(), locale.T("runtime.backend.builtin")) ||
			strings.Contains(strings.ToLower(doctor.String()), "linger") || strings.Contains(doctor.String(), "systemd") {
			t.Fatalf("misleading status or diagnosis: %s %s", summary.String(), doctor.String())
		}
		failed := s
		failed.Service.State, failed.Service.Result, failed.Service.ExitCode = "failed", "signal", 9
		err := diagnose(&doctor, locale, failed)
		if err == nil || strings.Contains(locale.Error(err), "systemd") || !strings.Contains(locale.Error(err), "9") {
			t.Fatalf("unhelpful exit diagnostic: %v", err)
		}
	}
}
