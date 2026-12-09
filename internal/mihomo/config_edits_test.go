package mihomo

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestRuleEditsWithStableTargetsAndExplicitOrder(t *testing.T) {
	const repeated = "DOMAIN,repeated.example,DIRECT"
	const other = "DOMAIN,other.example,DIRECT"
	const before = "DOMAIN,before.example,REJECT"
	const after = "DOMAIN,after.example,REJECT"
	const front1 = "DOMAIN,front1.example,DIRECT"
	const front2 = "DOMAIN,front2.example,DIRECT"
	const tail = "DOMAIN,tail.example,DIRECT"
	const match = "MATCH,DIRECT"
	replacement := "DOMAIN,replaced.example,REJECT"
	for _, tc := range []struct {
		name  string
		base  []string
		want  []string
		stale bool
	}{
		{name: "duplicate occurrences", base: []string{repeated, other, repeated, match}, want: []string{front2, front1, other, before, replacement, after, match, tail}},
		{name: "source reordered", base: []string{other, repeated, repeated, match}, want: []string{front2, front1, other, before, replacement, after, match, tail}},
		{name: "second occurrence removed", base: []string{repeated, other, match}, want: []string{front2, front1, other, match, tail}, stale: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := buildOptions("rules:\n  - " + strings.Join(tc.base, "\n  - "))
			opts.Edits.Rules = RuleEdits{
				Prepend: []string{front2, front1}, Append: []string{tail},
				Remove: []string{repeated},
				Changes: []RuleChange{
					{Target: RuleKey{Text: repeated, Occurrence: 2}, Replacement: &replacement, Before: []string{before}, After: []string{after}},
				},
			}
			raw, view, err := BuildWithReport(opts)
			if err != nil {
				t.Fatal(err)
			}
			cfg, err := decodeConfig(raw)
			if err != nil {
				t.Fatal(err)
			}
			got, _ := configRules(cfg)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("got rules %v, want %v", got, tc.want)
			}
			if len(view.BaseRules) != len(tc.base) || len(view.Rules) != len(tc.want) || view.Rules[0].Position != RulePrepend || view.Rules[len(view.Rules)-1].Position != RuleAppend {
				t.Fatalf("bad preview rows %+v", view.Rules)
			}
			if !tc.stale && (view.Rules[3].Position != RuleBefore || view.Rules[4].Target.Occurrence != 2 || view.Rules[4].Source != EditSourceModified || view.Rules[5].Position != RuleAfter) {
				t.Fatalf("bad relative edit preview %+v", view.Rules)
			}
			if tc.stale != hasEditNotice(view, "diagnostic.edits.targetMissing") || !hasEditNotice(view, "diagnostic.edits.afterMatch") {
				t.Fatalf("unexpected edit notices %+v", view.Notices)
			}
		})
	}
}

func TestRulesKeepAnExplicitAnchorWhenItsRuleIsRemoved(t *testing.T) {
	opts := buildOptions(`rules: ['MATCH,PASS']`)
	opts.Edits.Rules.Remove = []string{"MATCH,PASS"}
	opts.Edits.Rules.Changes = []RuleChange{{
		Target: RuleKey{Text: "MATCH,PASS", Occurrence: 1},
		Before: []string{"DOMAIN,first.example,DIRECT"}, After: []string{"DOMAIN,second.example,REJECT"},
	}}
	_, view, err := BuildWithReport(opts)
	if err != nil || len(view.Rules) != 2 || len(view.Notices) != 0 {
		t.Fatalf("unexpected removed-anchor result %+v, %v", view, err)
	}
	opts.Edits.Rules.Remove = nil
	_, view, err = BuildWithReport(opts)
	if err != nil || len(view.Rules) != 3 || len(view.Notices) != 0 {
		t.Fatalf("MATCH,PASS should allow subsequent rules %+v, %v", view, err)
	}
}

func TestOutboundEditsMergePropertiesAndPreserveNewGroupMembers(t *testing.T) {
	const base = `
proxies:
  - {name: upstream-extra, type: direct}
  - {name: replaced, type: direct}
  - {name: first, type: direct, tls-opts: {enabled: true, server-name: original.example}}
  - {name: last, type: direct}
proxy-groups:
  - {name: route, type: select, proxies: [first, upstream-extra, last, replaced], use: [remote]}
proxy-providers:
  remote: {type: inline, payload: [{name: provider-node, type: direct}]}
  local: {type: inline, payload: [{name: provider-other, type: direct}]}
rules: ['MATCH,route']
`
	opts := buildOptions(base)
	patch := map[string]any{"tls-opts": map[string]any{"enabled": false}}
	opts.Edits = ConfigEdits{
		Proxies: []OutboundEdit{
			{Name: "first", Action: OutboundUpdate, Fields: patch},
			{Name: "replaced", Action: OutboundRemove},
			{Name: "custom-last", Action: OutboundAdd, Fields: map[string]any{"type": "direct"}},
			{Name: "custom-first", Action: OutboundAdd, Fields: map[string]any{"type": "direct"}},
			{Name: "no-longer-present", Action: OutboundUpdate, Fields: map[string]any{"type": "direct"}},
		},
		Groups: []OutboundEdit{
			{Name: "route", Action: OutboundUpdate, Fields: map[string]any{"hidden": true},
				Members:   ListEdits{Remove: []string{"replaced"}, Add: []string{"custom-group", "gone"}, Order: []string{"last", "first", "gone"}},
				Providers: ListEdits{Remove: []string{"remote"}, Add: []string{"local", "retired"}}},
			{Name: "custom-group", Action: OutboundAdd, Fields: map[string]any{"type": "select"}, Members: ListEdits{Add: []string{"custom-first"}}},
		},
	}
	raw, view, err := BuildWithReport(opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.BaseProxies) != 4 || len(view.Proxies) != 5 || view.Proxies[3].Name != "custom-last" || view.Proxies[4].Name != "custom-first" || view.Proxies[1].Source != EditSourceModified {
		t.Fatalf("unexpected proxy rows %+v", view.Proxies)
	}
	if !reflect.DeepEqual(view.Proxies[1].Fields["tls-opts"], map[string]any{"enabled": false, "server-name": "original.example"}) ||
		!reflect.DeepEqual(patch, map[string]any{"tls-opts": map[string]any{"enabled": false}}) {
		t.Fatal("unexpected merged properties or edits were mutated")
	}
	if !reflect.DeepEqual(view.Groups[0].Fields["proxies"], []any{"last", "upstream-extra", "first", "custom-group"}) ||
		!reflect.DeepEqual(view.Groups[0].Fields["use"], []any{"local"}) || !reflect.DeepEqual(view.Groups[1].Fields["proxies"], []any{"custom-first"}) ||
		view.Groups[0].Fields["hidden"] != true || view.Groups[0].Fields["type"] != "select" || view.Groups[1].Source != EditSourceCustom {
		t.Fatalf("unexpected group rows %+v", view.Groups)
	}
	wantPaths := []string{"edits.proxies[5].name", "edits.groups[1].members.add[2]", "edits.groups[1].members.order[3]", "edits.groups[1].providers.add[2]"}
	var paths []string
	for _, notice := range view.Notices {
		paths = append(paths, notice.Path)
	}
	if !slices.Equal(paths, wantPaths) {
		t.Fatalf("got notice locations %v, want %v", paths, wantPaths)
	}
	again, err := Build(opts)
	if err != nil || !bytes.Equal(raw, again) || string(opts.Base) != base {
		t.Fatal("building again changed the result or source", err)
	}
}

func TestOutboundEditsRejectCollisionsDanglingReferencesAndCycles(t *testing.T) {
	const base = `
proxies: [{name: private-node, type: direct}]
proxy-groups: [{name: route, type: select, proxies: [private-node]}]
rules: ['AND,((DOMAIN,example.com),(NETWORK,tcp)),route', 'MATCH,DIRECT']
`
	for _, tc := range []struct {
		name, reason string
		edits        ConfigEdits
	}{
		{"subscription name collision", "edits.proxies[1].name conflicts", ConfigEdits{Proxies: []OutboundEdit{{Name: "private-node", Action: OutboundAdd, Fields: map[string]any{"type": "direct"}}}}},
		{"cross-kind name collision", "duplicate or reserved", ConfigEdits{Proxies: []OutboundEdit{{Name: "route", Action: OutboundAdd, Fields: map[string]any{"type": "direct"}}}}},
		{"removed node referenced by group", "proxy-groups[1].proxies", ConfigEdits{Proxies: []OutboundEdit{{Name: "private-node", Action: OutboundRemove}}}},
		{"renamed group referenced by logical rule", "rule 1 references", ConfigEdits{Groups: []OutboundEdit{{Name: "route", Action: OutboundUpdate, Fields: map[string]any{"name": "renamed"}}}}},
		{"removed group referenced by logical rule", "rule 1 references", ConfigEdits{Groups: []OutboundEdit{{Name: "route", Action: OutboundRemove}}}},
		{"self-referential group", "reference cycle", ConfigEdits{Groups: []OutboundEdit{{Name: "route", Action: OutboundUpdate, Members: ListEdits{Add: []string{"route"}}}}}},
		{"node dials through its own group", "dialer references contain a cycle", ConfigEdits{Proxies: []OutboundEdit{{Name: "private-node", Action: OutboundUpdate, Fields: map[string]any{"dialer-proxy": "route"}}}}},
		{"empty fallback after rename", "proxy-groups[1].empty-fallback", ConfigEdits{Groups: []OutboundEdit{{Name: "route", Action: OutboundUpdate, Fields: map[string]any{"empty-fallback": "removed-node"}}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := buildOptions(base)
			opts.Edits = tc.edits
			_, view, err := BuildWithReport(opts)
			if err == nil || !strings.Contains(err.Error(), tc.reason) || strings.Contains(err.Error(), "private-node") {
				t.Fatalf("unexpected error %v", err)
			}
			if tc.name == "removed node referenced by group" && (len(view.BaseProxies) != 1 || len(view.Proxies) != 0 || len(view.Groups) != 1) {
				t.Fatal("preview discarded rows needed to repair a dangling reference")
			}
		})
	}
	opts := buildOptions(base)
	opts.Edits.Proxies = []OutboundEdit{{Name: "private-node", Action: OutboundUpdate, Fields: map[string]any{"name": "renamed"}}}
	opts.Edits.Groups = []OutboundEdit{{Name: "route", Action: OutboundUpdate, Members: ListEdits{Remove: []string{"private-node"}, Add: []string{"renamed"}}}}
	_, view, err := BuildWithReport(opts)
	if err != nil || view.Proxies[0].Target != "private-node" || view.Proxies[0].Name != "renamed" {
		t.Fatalf("failed to apply a rename with repaired references %v", err)
	}
}

func TestStaleEditsDoNotChangeAbsentOrNullFields(t *testing.T) {
	for _, base := range []string{
		"mode: rule",
		"proxies: null\nproxy-groups: null\nrules: null",
		"proxy-groups: [{name: route, type: select, proxies: [DIRECT]}]",
		"proxy-groups: [{name: route, type: select, proxies: [DIRECT], use: null}]",
	} {
		opts := buildOptions(base)
		unchanged, err := Build(opts)
		if err != nil {
			t.Fatal(err)
		}
		opts.Edits = ConfigEdits{
			Rules: RuleEdits{
				Remove:  []string{"MATCH,DIRECT"},
				Changes: []RuleChange{{Target: RuleKey{Text: "MATCH,DIRECT", Occurrence: 1}, After: []string{"DOMAIN,after.example,DIRECT"}}},
			},
			Proxies: []OutboundEdit{{Name: "missing", Action: OutboundRemove}},
			Groups:  []OutboundEdit{{Name: "route", Action: OutboundUpdate, Providers: ListEdits{Add: []string{"missing"}}}},
		}
		result, view, err := BuildWithReport(opts)
		if err != nil || !bytes.Equal(result, unchanged) || len(view.Notices) != 3 {
			t.Fatalf("stale edits changed an absent or null field for %q: %v, %+v", base, err, view.Notices)
		}
	}
}

func TestSubRuleReferencesIncludeNestedOutbounds(t *testing.T) {
	for _, tc := range []struct{ document, reason string }{
		{`rules: ['SUB-RULE,(DOMAIN,example.com),private-list']`, "rules[1] references an unknown sub-rule"},
		{"sub-rules:\n  private-list: ['MATCH,private-node']", "sub-rules entry 1 rule 1 references an unknown outbound"},
		{"sub-rules:\n  private-list: ['SUB-RULE,(DOMAIN,example.com),private-list']", "sub-rules contains a reference cycle"},
	} {
		_, err := Build(buildOptions(tc.document))
		if err == nil || !strings.Contains(err.Error(), tc.reason) || strings.Contains(err.Error(), "private-") {
			t.Fatalf("unexpected nested rule diagnostic %v", err)
		}
	}
}

func TestConfigEditsEncodingRejectsUnknownFieldsAndExtraDocuments(t *testing.T) {
	for _, raw := range []string{
		"null", "[]", "{}\n---\n{}", "rules: {}\nrules: {}", "rules: {invalid-field: private-value}",
		"proxies: [{name: test, action: add, fields: {type: direct, type: http}}]",
	} {
		if _, err := DecodeConfigEdits([]byte(raw)); err == nil || strings.Contains(err.Error(), "private-value") {
			t.Fatalf("saved configuration errors must reject malformed data without leaking values, got %v", err)
		}
	}
	raw, err := EncodeConfigEdits(ConfigEdits{})
	if err != nil || raw != nil {
		t.Fatalf("expected empty edits to have no saved data, got %v, %v", raw, err)
	}
	edits := ConfigEdits{Proxies: []OutboundEdit{{Name: "test", Action: OutboundAdd, Fields: map[string]any{"type": "direct", "integer": ^uint64(0)}}}}
	raw, err = EncodeConfigEdits(edits)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeConfigEdits(raw)
	if err != nil || !reflect.DeepEqual(edits, decoded) {
		t.Fatalf("saved fields did not round-trip exactly %+v, %v", decoded, err)
	}
}

func TestMihomoConfigEditsIntegration(t *testing.T) {
	bin := os.Getenv("LAZYCLASH_TEST_MIHOMO")
	if bin == "" {
		t.Skip("set LAZYCLASH_TEST_MIHOMO to a real Mihomo binary")
	}
	opts := buildOptions(`
proxies: [{name: one, type: direct}]
proxy-groups: [{name: route, type: select, proxies: [one, DIRECT]}]
rules: ['MATCH,route']
`)
	opts.GlobalOverride = []byte("dns: {enable: false, ipv6: false}")
	opts.Overrides = []byte("dns: {nameserver: [1.1.1.1]}")
	opts.Edits.Proxies = []OutboundEdit{
		{Name: "one", Action: OutboundUpdate, Fields: map[string]any{"name": "renamed", "udp": true}},
		{Name: "two", Action: OutboundAdd, Fields: map[string]any{"type": "direct"}},
	}
	opts.Edits.Groups = []OutboundEdit{{Name: "route", Action: OutboundUpdate, Members: ListEdits{Remove: []string{"one"}, Add: []string{"renamed", "two"}, Order: []string{"two", "renamed", "DIRECT"}}}}
	opts.Edits.Rules = RuleEdits{Prepend: []string{"DOMAIN,localhost,DIRECT"}, Changes: []RuleChange{{Target: RuleKey{Text: "MATCH,route", Occurrence: 1}, Before: []string{"AND,((DOMAIN,example.org),(NETWORK,tcp)),two"}}}}
	raw, err := Build(opts)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := Validate(t.Context(), bin, path, dir); err != nil {
		t.Fatal(err)
	}
}

func hasEditNotice(view ConfigEditView, code string) bool {
	return slices.ContainsFunc(view.Notices, func(notice EditNotice) bool { return notice.Code == code })
}
