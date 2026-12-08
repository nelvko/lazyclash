package app

import (
	"bytes"
	"errors"
	"net/http"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/nelvko/lazyclash/internal/mihomo"
)

func TestProfileLayersApplyToDefaultFromFreshInstallAndRetainDisabledContent(t *testing.T) {
	a, _ := testApp(t)
	ctx := t.Context()
	global := []byte("dns:\n  enable: false\n  ipv6: true\n  nameserver: [223.5.5.5]\n")
	local := []byte("dns:\n  nameserver: [119.29.29.29]\n")
	for _, scope := range []struct {
		id  string
		raw []byte
	}{{"", global}, {"default", local}} {
		if err := editProfileOverrides(t, a, scope.id, scope.raw); err != nil {
			t.Fatal(err)
		}
	}
	draft, err := a.GetProfileCustomization(ctx, "")
	if err != nil || draft.ProfileID != "default" || draft.Validated || draft.Applied || draft.BuildError != nil {
		t.Fatal("default customization not available before installation", err)
	}
	draft.Edits.Rules.Prepend = []string{"DOMAIN,custom.invalid,REJECT"}
	preview, err := a.PreviewProfileCustomization(ctx, draft)
	if err != nil || preview.BuildError != nil || preview.Token != draft.Token || !bytes.Contains(preview.Effective, []byte("custom.invalid")) {
		t.Fatal("default preview failed", err, preview.BuildError)
	}
	saved, err := a.GetProfileCustomization(ctx, "default")
	if err != nil || !saved.Edits.Empty() {
		t.Fatal("preview committed draft", err)
	}
	if _, err := a.SaveProfileCustomization(ctx, preview); err != nil {
		t.Fatal(err)
	}
	if err := installTestCore(ctx, a, ""); err != nil {
		t.Fatal(err)
	}
	assertProfileLayerDNS(t, a, "119.29.29.29", true)
	if want, got := []any{"DOMAIN,custom.invalid,REJECT"}, generatedDocument(t, a)["rules"]; !reflect.DeepEqual(want, got) {
		t.Fatalf("default structured edits = %v, want %v", got, want)
	}
	if err := a.SetProfileOverrideEnabled(ctx, "default", false); err != nil {
		t.Fatal(err)
	}
	assertProfileLayerDNS(t, a, "223.5.5.5", true)
	doc, err := a.GetProfileDocument(ctx, "default", ProfileOverrides)
	if err != nil || !bytes.Equal(doc.Bytes, local) {
		t.Fatal("disabling the local override lost the source YAML", err)
	}
	if err := editProfileOverrides(t, a, "default", []byte("dns: {nameserver: [1.1.1.1]}\n")); err != nil {
		t.Fatal(err)
	}
	assertProfileLayerDNS(t, a, "223.5.5.5", true)
	if err := a.SetProfileOverrideEnabled(ctx, "default", true); err != nil {
		t.Fatal(err)
	}
	if err := a.SetProfileOverrideEnabled(ctx, "", false); err != nil {
		t.Fatal(err)
	}
	assertProfileLayerDNS(t, a, "1.1.1.1", false)
	if err := editProfileOverrides(t, a, "", nil); err != nil {
		t.Fatal(err)
	}
	draft, err = a.GetProfileCustomization(ctx, "default")
	if err != nil || !draft.Applied || !draft.Validated || draft.HasGlobalOverride || draft.GlobalOverrideEnabled || !draft.ProfileOverrideEnabled {
		t.Fatal("incorrect override status after deletion", err)
	}
}

func assertProfileLayerDNS(t *testing.T, a *App, nameserver string, ipv6 bool) {
	t.Helper()
	dns := generatedDocument(t, a)["dns"].(map[string]any)
	if !reflect.DeepEqual(dns["nameserver"], []any{nameserver}) || (dns["ipv6"] == true) != ipv6 {
		t.Fatalf("unexpected effective DNS: %v", dns)
	}
}

func TestGlobalOverrideAppliesToPinnedSourceAndRollsBackOnReload(t *testing.T) {
	a, svc := installedApp(t)
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "source.yaml")
	original := []byte("rules: ['MATCH,DIRECT']\n")
	pending := []byte("rules: ['MATCH,REJECT']\n")
	write(t, path, original)
	if err := addTestSubscription(ctx, a, "saved", path); err != nil {
		t.Fatal(err)
	}
	svc.verifyErr = errors.New("unit unavailable")
	write(t, path, pending)
	if err := a.Refresh(ctx, "saved"); err == nil {
		t.Fatal("expected a saved revision with its application pending")
	}
	svc.verifyErr = nil
	before, target, err := a.load()
	if err != nil || before.Build.Recipe.Revision != digest(original) {
		t.Fatal("refresh changed the applied revision", err)
	}
	_, oldIndex, err := a.library().Load()
	if err != nil {
		t.Fatal(err)
	}
	doc, err := a.GetProfileDocument(ctx, "", ProfileOverrides)
	if err != nil {
		t.Fatal(err)
	}
	svc.active = true
	puts := 0
	onProfileReload(t, a, func() int {
		puts++
		if puts == 1 {
			return http.StatusBadRequest
		}
		return http.StatusNoContent
	})
	raw := []byte("dns: {enable: false, nameserver: [223.5.5.5]}\n")
	if err := a.SaveProfileDocument(ctx, doc, raw); err == nil {
		t.Fatal("rejected global reload reported success")
	}
	_, index, err := a.library().Load()
	if err != nil || !bytes.Equal(index, oldIndex) {
		t.Fatal("rejected global reload changed library", err)
	}
	if m, got, err := a.load(); err != nil || got != target || m.SHA != before.SHA || puts != 2 {
		t.Fatal("rejected global reload changed runtime or failed to restore it", err)
	}
	if err := a.SaveProfileDocument(ctx, doc, raw); err != nil {
		t.Fatal("could not retry the same global edit after successful rollback", err)
	}
	m, _, err := a.load()
	if err != nil || m.Build.GlobalOverride != string(raw) || m.Build.Recipe.Revision != digest(original) || puts != 3 || len(svc.actions) != 0 {
		t.Fatal("global override applied pending source or restarted the core", err)
	}
	draft, err := a.GetProfileCustomization(ctx, "saved")
	if err != nil || !draft.Pending || !bytes.Equal(draft.Source, pending) {
		t.Fatal("global edit removed pending subscription", err)
	}
	assertProfileLayerDNS(t, a, "223.5.5.5", false)
	if err := a.DeactivateProfile(ctx, "saved"); err != nil {
		t.Fatal(err)
	}
	assertProfileLayerDNS(t, a, "223.5.5.5", false)
}

func TestGlobalOverridePreflightsInactiveRecipes(t *testing.T) {
	a, _ := installedApp(t)
	ctx := t.Context()
	addFixtureProfile(t, a, "active")
	path := filepath.Join(t.TempDir(), "inactive.yaml")
	raw := []byte("proxies: [{name: NODE, type: direct}]\nproxy-groups: [{name: GROUP, type: select, proxies: [NODE]}]\nrules: ['MATCH,GROUP']\n")
	write(t, path, raw)
	if err := addTestSubscription(ctx, a, "inactive", path); err != nil {
		t.Fatal(err)
	}
	_, before, _ := a.library().Load()
	if err := editProfileOverrides(t, a, "", []byte("proxies: []\n")); err == nil {
		t.Fatal("global override invalidated a saved inactive profile")
	}
	if _, after, err := a.library().Load(); err != nil || !bytes.Equal(after, before) {
		t.Fatal("rejected global override changed library", err)
	}
}

func TestProfileCustomizationReappliesAnchorsToRefreshedSource(t *testing.T) {
	a, _, path := customRulesApp(t, true)
	ctx := t.Context()
	draft, err := a.GetProfileCustomization(ctx, "saved")
	if err != nil {
		t.Fatal(err)
	}
	draft.Edits.Rules.Changes = []mihomo.RuleChange{{
		Target: mihomo.RuleKey{Text: "MATCH,ROUTE", Occurrence: 1},
		Before: []string{"DOMAIN,office.invalid,DIRECT"},
	}}
	if _, err = a.SaveProfileCustomization(ctx, draft); err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		rules  string
		want   []any
		notice bool
	}{
		{"['DOMAIN,new.invalid,ROUTE', 'MATCH,ROUTE']", []any{"DOMAIN,new.invalid,ROUTE", "DOMAIN,office.invalid,DIRECT", "MATCH,ROUTE"}, false},
		{"['DOMAIN,new.invalid,ROUTE', 'MATCH,DIRECT']", []any{"DOMAIN,new.invalid,ROUTE", "MATCH,DIRECT"}, true},
	} {
		raw := []byte("proxy-groups: [{name: ROUTE, type: select, proxies: [DIRECT, REJECT]}]\nrules: " + item.rules + "\n")
		write(t, path, raw)
		if err := a.Refresh(ctx, "saved"); err != nil {
			t.Fatal(err)
		}
		if got := generatedDocument(t, a)["rules"]; !reflect.DeepEqual(got, item.want) {
			t.Fatalf("rules = %v, want %v", got, item.want)
		}
		fresh, err := a.GetProfileCustomization(ctx, "saved")
		if err != nil || len(fresh.Edits.Rules.Changes) != 1 || (len(fresh.View.Notices) != 0) != item.notice || !bytes.Equal(fresh.Source, raw) {
			t.Fatal("refresh lost source bytes, edit intent or diagnostics", err)
		}
		info, err := a.ProfileDetails(ctx, "saved")
		if err != nil || (info.EditNotices != 0) != item.notice {
			t.Fatal("refresh did not expose the notice on the subscription", err, info.EditNotices)
		}
		snapshot, err := a.Snapshot(ctx)
		if err != nil || snapshot.ProfileEditNotices != info.EditNotices {
			t.Fatal("applied notice count disagrees with active profile", err)
		}
	}
}
