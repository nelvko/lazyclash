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
	if err := checkEditRules("edits.prepend", edits.Prepend); err != nil {
		return err
	}
	if err := checkEditRules("edits.append", edits.Append); err != nil {
		return err
	}
	removeByText, err := ruleTextRemovals(edits.Remove)
	if err != nil {
		return err
	}
	changes, err := indexRuleChanges(edits.Changes)
	if err != nil {
		return err
	}
	rows := make([]RuleRow, 0, len(edits.Prepend)+len(rules)+len(edits.Append))
	rows = appendRuleRows(rows, edits.Prepend, RulePrepend, RuleKey{})
	seen := make(map[string]int, len(rules))
	hasRemoved := false
	for _, rule := range rules {
		seen[rule]++
		target := RuleKey{Text: rule, Occurrence: seen[rule]}
		row := RuleRow{Text: rule, Source: view.source("rules"), Target: target}
		if view != nil {
			view.BaseRules = append(view.BaseRules, row)
		}
		var change RuleChange
		if index, changed := changes[target]; changed {
			change = edits.Changes[index]
			delete(changes, target)
			rows = appendRuleRows(rows, change.Before, RuleBefore, target)
			if change.Replacement != nil {
				row.Text, row.Source = *change.Replacement, EditSourceModified
			}
		}
		// Match the displayed source text after replacements, but never apply a
		// source suppression to the separately added before/after/prepend/append rows.
		if _, removed := removeByText[row.Text]; !removed {
			rows = append(rows, row)
		} else if view != nil {
			row.Removed, hasRemoved = true, true
			rows = append(rows, row)
		}
		rows = appendRuleRows(rows, change.After, RuleAfter, target)
	}
	rows = appendRuleRows(rows, edits.Append, RuleAppend, RuleKey{})
	if view != nil {
		view.RuleEditorRows = rows
		if hasRemoved {
			// The editable list keeps the suppressed anchor, but runtime rules,
			// previews, and diagnostics must all see the same effective sequence.
			rows = slices.DeleteFunc(slices.Clone(rows), func(row RuleRow) bool { return row.Removed })
		}
		view.Rules = rows
		for i, change := range edits.Changes {
			if _, missing := changes[change.Target]; missing {
				view.notice(editPath("edits.changes", i)+".target", "diagnostic.edits.targetMissing", "Edit skipped because its target is absent from the current configuration.")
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

func indexRuleChanges(edits []RuleChange) (map[RuleKey]int, error) {
	changes := make(map[RuleKey]int, len(edits))
	for i, change := range edits {
		path := editPath("edits.changes", i)
		if change.Target.Occurrence < 1 || strings.TrimSpace(change.Target.Text) == "" {
			return nil, diagnostic.New("diagnostic.edits.ruleTarget", "%s.target requires a rule and a positive occurrence", path)
		}
		if _, duplicate := changes[change.Target]; duplicate {
			return nil, diagnostic.New("diagnostic.edits.ruleTargetDuplicate", "%s.target duplicates another rule target", path)
		}
		if change.Replacement != nil && !validEditRule(*change.Replacement) {
			return nil, diagnostic.New("diagnostic.edits.ruleReplacement", "%s.replacement requires a nonempty single-line rule", path)
		}
		if err := checkEditRules(path+".before", change.Before); err != nil {
			return nil, err
		}
		if err := checkEditRules(path+".after", change.After); err != nil {
			return nil, err
		}
		changes[change.Target] = i
	}
	return changes, nil
}

func ruleTextRemovals(texts []string) (map[string]struct{}, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	removed := make(map[string]struct{}, len(texts))
	for i, text := range texts {
		path := editPath("edits.remove", i)
		if strings.TrimSpace(text) == "" {
			return nil, diagnostic.New("diagnostic.edits.removeText", "%s requires nonempty rule text", path)
		}
		if _, duplicate := removed[text]; duplicate {
			return nil, diagnostic.New("diagnostic.edits.removeTextDuplicate", "%s lists a rule more than once", path)
		}
		removed[text] = struct{}{}
	}
	return removed, nil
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
		kind, _, target := RuleFields(row.Text)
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
