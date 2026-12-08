package mihomo

import (
	"slices"
	"strings"
	"unicode"

	"github.com/nelvko/lazyclash/internal/diagnostic"
)

func applyRuleEdits(cfg map[string]any, edits RuleEdits, view *ConfigEditView) error {
	rules, err := configRules(cfg)
	if err != nil {
		return err
	}
	if err := checkEditRules("edits.rules.prepend", edits.Prepend); err != nil {
		return err
	}
	if err := checkEditRules("edits.rules.append", edits.Append); err != nil {
		return err
	}
	changes := make(map[RuleKey]int, len(edits.Changes))
	for i, change := range edits.Changes {
		path := editPath("edits.rules.changes", i)
		if change.Target.Occurrence < 1 || strings.TrimSpace(change.Target.Text) == "" {
			return diagnostic.New("diagnostic.edits.ruleTarget", "%s.target requires a rule and a positive occurrence", path)
		}
		if _, duplicate := changes[change.Target]; duplicate {
			return diagnostic.New("diagnostic.edits.ruleTargetDuplicate", "%s.target duplicates another rule target", path)
		}
		if change.Replacement != nil && (change.Remove || !validEditRule(*change.Replacement)) {
			return diagnostic.New("diagnostic.edits.ruleReplacement", "%s.replacement requires a nonempty single-line rule and cannot be combined with remove", path)
		}
		if err := checkEditRules(path+".before", change.Before); err != nil {
			return err
		}
		if err := checkEditRules(path+".after", change.After); err != nil {
			return err
		}
		changes[change.Target] = i
	}
	rows := make([]RuleRow, 0, len(edits.Prepend)+len(rules)+len(edits.Append))
	rows = appendRuleRows(rows, edits.Prepend, RulePrepend, RuleKey{})
	seen := make(map[string]int, len(rules))
	for _, rule := range rules {
		seen[rule]++
		target := RuleKey{Text: rule, Occurrence: seen[rule]}
		row := RuleRow{Text: rule, Source: view.source("rules"), Target: target}
		if view != nil {
			view.BaseRules = append(view.BaseRules, row)
		}
		index, changed := changes[target]
		if !changed {
			rows = append(rows, row)
			continue
		}
		change := edits.Changes[index]
		delete(changes, target)
		rows = appendRuleRows(rows, change.Before, RuleBefore, target)
		if change.Replacement != nil {
			row.Text, row.Source = *change.Replacement, EditSourceModified
		}
		if !change.Remove {
			rows = append(rows, row)
		}
		rows = appendRuleRows(rows, change.After, RuleAfter, target)
	}
	rows = appendRuleRows(rows, edits.Append, RuleAppend, RuleKey{})
	if view != nil {
		view.Rules = rows
		for i, change := range edits.Changes {
			if _, missing := changes[change.Target]; missing {
				view.notice(editPath("edits.rules.changes", i)+".target", "diagnostic.edits.targetMissing", "Edit skipped because its target is absent from the current configuration.")
			}
		}
		warnRulesAfterMatch(view, rows)
	}
	if !slices.EqualFunc(rules, rows, func(rule string, row RuleRow) bool { return rule == row.Text }) {
		entries := make([]any, len(rows))
		for i, row := range rows {
			entries[i] = row.Text
		}
		cfg["rules"] = entries
	}
	return nil
}

func validEditRule(rule string) bool {
	return strings.TrimSpace(rule) != "" && strings.IndexFunc(rule, unicode.IsControl) == -1
}

func checkEditRules(path string, rules []string) error {
	for i, rule := range rules {
		if !validEditRule(rule) {
			return diagnostic.New("diagnostic.edits.rule", "%s requires a nonempty single-line rule", editPath(path, i))
		}
	}
	return nil
}

func appendRuleRows(rows []RuleRow, rules []string, position RulePosition, target RuleKey) []RuleRow {
	for i, rule := range rules {
		rows = append(rows, RuleRow{Text: rule, Source: EditSourceCustom, Target: target, Position: position, Index: i})
	}
	return rows
}

func warnRulesAfterMatch(view *ConfigEditView, rows []RuleRow) {
	matchSeen := false
	for i, row := range rows {
		if matchSeen && (row.Source == EditSourceCustom || row.Source == EditSourceModified) {
			view.notice(editPath("rules", i), "diagnostic.edits.afterMatch", "An earlier MATCH rule may prevent this edited rule from being reached.")
			return
		}
		kind, _, target := ruleReference(row.Text)
		if kind != "MATCH" {
			continue
		}
		switch target {
		case "", "PASS", "PASS-RULE":
		default:
			matchSeen = true
		}
	}
}
