package mihomo

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

func TestRuleEditorRowsKeepAllRemovedOccurrencesAtTheirAnchors(t *testing.T) {
	const repeated = "DOMAIN,clone.example.invalid,DIRECT"
	const middle = "DOMAIN,middle.example.invalid,REJECT"
	const before = "DOMAIN,before.example.invalid,DIRECT"
	const after = "DOMAIN,after.example.invalid,DIRECT"
	const front = "DOMAIN,front.example.invalid,DIRECT"
	const tail = "DOMAIN,tail.example.invalid,DIRECT"
	const match = "MATCH,DIRECT"
	base := "rules:\n  - " + strings.Join([]string{repeated, middle, repeated, match}, "\n  - ") + "\n"
	removed := RuleKey{Text: repeated, Occurrence: 2}
	for _, source := range []EditSource{EditSourceBase, EditSourceGlobalOverlay, EditSourceOverlay} {
		t.Run(string(source), func(t *testing.T) {
			opts := buildOptions(base)
			switch source {
			case EditSourceGlobalOverlay:
				opts = buildOptions("rules: ['MATCH,REJECT']")
				opts.GlobalOverride = []byte(base)
			case EditSourceOverlay:
				opts = buildOptions("rules: ['MATCH,REJECT']")
				opts.Overrides = []byte(base)
			}
			opts.Edits.Rules = RuleEdits{
				Prepend: []string{front}, Append: []string{tail},
				Remove:  []string{repeated},
				Changes: []RuleChange{{Target: removed, Before: []string{before}, After: []string{after}}},
			}
			raw, view, err := BuildWithReport(opts)
			if err != nil {
				t.Fatal(err)
			}
			if want := []string{front, repeated, middle, before, repeated, after, match, tail}; !sameRuleEditorText(view.RuleEditorRows, want) {
				t.Fatalf("editor rows got %+v; want %v", view.RuleEditorRows, want)
			}
			for index, row := range view.RuleEditorRows {
				if row.Removed != (index == 1 || index == 4) {
					t.Fatalf("row %d has incorrect removal state: %+v", index, row)
				}
			}
			if row := view.RuleEditorRows[4]; row.Target != removed || row.Source != source {
				t.Fatalf("removed occurrence lost its original identity: %+v", row)
			}
			wantEffective := []string{front, middle, before, after, match, tail}
			if !sameRuleEditorText(view.Rules, wantEffective) || slices.ContainsFunc(view.Rules, func(row RuleRow) bool { return row.Removed }) {
				t.Fatalf("effective view includes a suppressed rule: %+v", view.Rules)
			}
			if runtime, err := Build(opts); err != nil || !bytes.Equal(runtime, raw) {
				t.Fatalf("requesting a report changed runtime YAML: %v", err)
			}
			cfg, err := decodeConfig(raw)
			if err != nil {
				t.Fatal(err)
			}
			if effective, err := configRules(cfg); err != nil || !slices.Equal(effective, wantEffective) {
				t.Fatalf("runtime configuration got %v, %v", effective, err)
			}
		})
	}
}

func TestRuleEditorTextRemovalsFollowRefreshedAndReplacedSourceRulesNotAddedRules(t *testing.T) {
	const duplicate = "DOMAIN,clone.example.invalid,DIRECT"
	const different = "DOMAIN, clone.example.invalid,DIRECT"
	const targetBeforeReplacement = "DOMAIN,original.example.invalid,REJECT"
	const fallback = "MATCH,DIRECT"
	displayed := duplicate
	modified := RuleKey{Text: targetBeforeReplacement, Occurrence: 1}
	for _, source := range []EditSource{EditSourceBase, EditSourceGlobalOverlay, EditSourceOverlay} {
		t.Run(string(source), func(t *testing.T) {
			const base = "rules: ['MATCH,REJECT']"
			opts := buildOptions(base)
			putSource := func(rules []string) {
				raw := []byte("rules:\n  - " + strings.Join(rules, "\n  - ") + "\n")
				switch source {
				case EditSourceBase:
					opts.Base = raw
				case EditSourceGlobalOverlay:
					opts.GlobalOverride = raw
				case EditSourceOverlay:
					opts.Overrides = raw
				}
			}
			initial := []string{duplicate, different, targetBeforeReplacement, duplicate}
			putSource(initial)
			opts.Edits.Rules = RuleEdits{
				Remove: []string{duplicate}, Prepend: []string{duplicate}, Append: []string{duplicate},
				Changes: []RuleChange{
					{Target: modified, Replacement: &displayed, Before: []string{duplicate}, After: []string{duplicate}},
				},
			}
			check := func(wantRuntime []string, wantRemoved []int) {
				t.Helper()
				raw, view, err := BuildWithReport(opts)
				if err != nil {
					t.Fatal(err)
				}
				var removed []int
				for i, row := range view.RuleEditorRows {
					if row.Removed {
						removed = append(removed, i)
					}
					if row.Removed && row.Source == EditSourceCustom {
						t.Fatal("suppression hid an independently added rule")
					}
				}
				if !slices.Equal(removed, wantRemoved) || !sameRuleEditorText(view.Rules, wantRuntime) {
					t.Fatalf("removed %v runtime %+v, want %v / %v", removed, view.Rules, wantRemoved, wantRuntime)
				}
				if row := view.RuleEditorRows[4]; row.Text != duplicate || row.Source != EditSourceModified || row.Target != modified {
					t.Fatalf("modified source rule lost its displayed text or anchor: %+v", row)
				}
				if fresh, err := Build(opts); err != nil || !bytes.Equal(fresh, raw) {
					t.Fatalf("runtime without report diverged after source suppression: %v", err)
				}
				cfg, err := decodeConfig(raw)
				if err != nil {
					t.Fatal(err)
				}
				if effective, err := configRules(cfg); err != nil || !slices.Equal(effective, wantRuntime) {
					t.Fatalf("runtime rules %v, want %v: %v", effective, wantRuntime, err)
				}
			}
			check([]string{duplicate, different, duplicate, duplicate, duplicate}, []int{1, 4, 6})
			putSource(append(initial, duplicate, fallback))
			check([]string{duplicate, different, duplicate, duplicate, fallback, duplicate}, []int{1, 4, 6, 7})
			opts.Edits.Rules.Remove = nil
			check([]string{duplicate, duplicate, different, duplicate, duplicate, duplicate, duplicate, duplicate, fallback, duplicate}, nil)
		})
	}
}

func sameRuleEditorText(rows []RuleRow, texts []string) bool {
	return slices.EqualFunc(rows, texts, func(row RuleRow, text string) bool { return row.Text == text })
}
