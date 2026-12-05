package app

import (
	"bytes"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

func TestNewProfileOverridesReportInstanceAccessSettings(t *testing.T) {
	a, svc := installedApp(t)
	ctx := t.Context()
	addFixtureProfile(t, a, "active")
	addFixtureProfile(t, a, "other")
	before, generation, err := a.load()
	if err != nil || before.Applied != "active" {
		t.Fatal("expected first profile to be selected", err)
	}
	_, index, err := a.library().Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, profile := range []string{"active", "other"} {
		for _, entry := range []string{"import", "editor"} {
			t.Run(profile+"/"+entry, func(t *testing.T) {
				doc, err := a.GetProfileDocument(ctx, profile, ProfileOverrides)
				if err != nil {
					t.Fatal(err)
				}
				for _, tc := range []struct{ key, value, menu string }{
					{"lan-allowed-ips", "[]", "Access rules"},
					{"lan-disallowed-ips", "[192.0.2.0/24]", "Access rules"},
					{"skip-auth-prefixes", "null", "User authentication → Exceptions"},
				} {
					raw := []byte("set: {" + tc.key + ": " + tc.value + "}")
					if entry == "import" {
						err = a.SetProfileOverrides(ctx, profile, raw)
					} else {
						err = a.SaveProfileDocument(ctx, doc, raw)
					}
					if err == nil || !strings.Contains(err.Error(), tc.key) || !strings.Contains(err.Error(), tc.menu) || strings.Contains(err.Error(), "192.0.2.") {
						t.Fatalf("%s must identify the setting and its editor: %v", tc.key, err)
					}
				}
			})
		}
	}
	all := []byte("set: {lan-allowed-ips: [], lan-disallowed-ips: [], skip-auth-prefixes: []}")
	message := i18n.New(i18n.Chinese).Error(a.SetProfileOverrides(ctx, "other", all))
	for _, want := range []string{"lan-allowed-ips", "lan-disallowed-ips", "访问规则", "skip-auth-prefixes", "免验证网段"} {
		if !strings.Contains(message, want) {
			t.Fatalf("missing %q in translated guidance: %s", want, message)
		}
	}
	_, after, err := a.library().Load()
	if err != nil || !bytes.Equal(index, after) {
		t.Fatal("rejected overrides changed the saved library", err)
	}
	if _, current, err := a.load(); err != nil || current != generation || len(svc.actions) != 0 {
		t.Fatal("rejected overrides affected the running generation or service", err)
	}
}

func TestSavedOverrideWithAccessFieldsCanStillBuildAndEditRules(t *testing.T) {
	a, _ := installedApp(t)
	ctx := t.Context()
	addFixtureProfile(t, a, "other")
	addFixtureProfile(t, a, "saved")
	lib, old, err := a.library().Load()
	if err != nil {
		t.Fatal(err)
	}
	record := lib.Profiles["saved"]
	record.Spec.Overrides = "set: {lan-allowed-ips: [], lan-disallowed-ips: [192.0.2.0/24], skip-auth-prefixes: [192.0.2.7]}\n"
	lib.Profiles["saved"] = record
	if err := a.library().Save(lib, old); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply(ctx, "saved"); err != nil {
		t.Fatal("could not select saved recipe", err)
	}
	draft, err := a.GetCustomRules(ctx, "saved")
	if err != nil {
		t.Fatal(err)
	}
	draft.Rules = []string{"DOMAIN,example.org,DIRECT"}
	if _, err := a.SaveCustomRules(ctx, draft); err != nil {
		t.Fatal("updating unrelated rules in a saved recipe failed", err)
	}
	settings, err := a.GetRuntimeSettings(ctx)
	if err != nil || settings.AccessRules != (mihomo.AccessRules{LANAllowedIPs: mihomo.DefaultLANAllowedIPs}) {
		t.Fatal("saved override changed instance access policy", err)
	}
	if err := a.SetProfileOverrides(ctx, "saved", nil); err != nil {
		t.Fatal("could not clear the saved override", err)
	}
}
