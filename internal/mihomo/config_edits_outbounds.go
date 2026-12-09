package mihomo

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"unicode"

	"github.com/nelvko/lazyclash/internal/diagnostic"
)

// applyConfigEdits starts from the configuration after its YAML overrides.
// Validate the resulting containers and references only after all edits have run,
// so removing or renaming an outbound and repairing its references is atomic.
func applyConfigEdits(cfg map[string]any, edits ConfigEdits, view *ConfigEditView) error {
	if view == nil && edits.Empty() {
		return nil
	}
	if view != nil {
		providers, _ := cfg["proxy-providers"].(map[string]any)
		view.ProxyProviders = slices.Sorted(maps.Keys(providers))
	}
	if view != nil || len(edits.Proxies)+len(edits.Groups) > 0 {
		proxies, err := prepareOutboundRows(cfg, "proxies", "edits.proxies", edits.Proxies, view)
		if err != nil {
			return err
		}
		groups, err := prepareOutboundRows(cfg, "proxy-groups", "edits.groups", edits.Groups, view)
		if err != nil {
			return err
		}
		if err := applyGroupListEdits(cfg, proxies.rows, groups, edits.Groups, view); err != nil {
			return err
		}
		if len(edits.Proxies) != 0 {
			replaceOutboundEntries(cfg, "proxies", proxies.rows)
		}
		if len(edits.Groups) != 0 {
			replaceOutboundEntries(cfg, "proxy-groups", groups.rows)
		}
		if view != nil {
			view.BaseProxies, view.Proxies, view.ProxyEditorRows = proxies.base, proxies.rows, proxies.editor
			view.BaseGroups, view.Groups, view.GroupEditorRows = groups.base, groups.rows, groups.editor
		}
	}
	if view != nil || edits.Rules.Count() > 0 {
		return applyRuleEdits(cfg, edits.Rules, view)
	}
	return nil
}

type outboundRows struct {
	base     []OutboundRow
	rows     []OutboundRow
	editor   []OutboundRow
	byTarget map[string]int // Saved edit index for each surviving edited row.
}

func prepareOutboundRows(cfg map[string]any, key, editKey string, edits []OutboundEdit, view *ConfigEditView) (outboundRows, error) {
	list, err := configEntries(cfg, key)
	if err != nil {
		return outboundRows{}, err
	}
	indexes := make(map[string]int, len(edits))
	for i, edit := range edits {
		path := editPath(editKey, i)
		if err := validateOutboundEdit(path, key, edit); err != nil {
			return outboundRows{}, err
		}
		if _, duplicate := indexes[edit.Name]; duplicate {
			return outboundRows{}, diagnostic.New("diagnostic.edits.outboundDuplicate", "%s.name duplicates another outbound edit target", path)
		}
		indexes[edit.Name] = i
	}
	result := outboundRows{rows: make([]OutboundRow, 0, len(list)), byTarget: make(map[string]int, len(edits))}
	seen := make(map[string]bool, len(edits))
	hasRemoved := false
	for i, item := range list {
		fields, ok := item.(map[string]any)
		name, named := fields["name"].(string)
		if !ok || !named {
			return outboundRows{}, invalidEntryError(key, i)
		}
		row := OutboundRow{Name: name, Target: name, Fields: fields, Source: view.source(key)}
		if view != nil {
			result.base = append(result.base, row)
		}
		index, edited := indexes[name]
		if !edited {
			result.rows = append(result.rows, row)
			continue
		}
		seen[name] = true
		edit := edits[index]
		switch edit.Action {
		case OutboundAdd:
			return outboundRows{}, diagnostic.New("diagnostic.edits.outboundCollision", "%s.name conflicts with an outbound in the current configuration", editPath(editKey, index))
		case OutboundUpdate, OutboundRemove:
			removed := edit.Action == OutboundRemove
			if removed && view == nil {
				continue
			}
			if !removed || len(edit.Fields) != 0 {
				row.Fields = make(map[string]any, len(fields)+len(edit.Fields))
				mergeMapping(row.Fields, fields)
				mergeMapping(row.Fields, edit.Fields)
				row.Name, _ = row.Fields["name"].(string) // validateOutboundEdit checks an explicitly supplied name.
			}
			if !removed || len(edit.Fields) != 0 || !edit.Members.empty() || !edit.Providers.empty() {
				row.Source = EditSourceModified
			}
			if removed {
				row.Removed, hasRemoved = true, true
			} else {
				result.byTarget[name] = index
			}
			result.rows = append(result.rows, row)
		}
	}
	var leading []OutboundRow
	for i, edit := range edits {
		if edit.Action == OutboundAdd {
			fields := make(map[string]any, len(edit.Fields)+1)
			mergeMapping(fields, edit.Fields)
			fields["name"] = edit.Name
			row := OutboundRow{Name: edit.Name, Target: edit.Name, Fields: fields, Source: EditSourceCustom, Prepend: edit.Prepend}
			if edit.Prepend {
				leading = append(leading, row)
			} else {
				result.rows = append(result.rows, row)
			}
			result.byTarget[edit.Name] = i
		} else if !seen[edit.Name] {
			view.notice(editPath(editKey, i)+".name", "diagnostic.edits.targetMissing", "Edit skipped because its target is absent from the current configuration.")
		}
	}
	result.rows = append(leading, result.rows...)
	if view != nil {
		result.editor = result.rows
		if hasRemoved {
			// Only active outbounds can be materialized, validated as references,
			// or offered as candidates. Keep source positions for the editor.
			result.rows = slices.DeleteFunc(slices.Clone(result.rows), func(row OutboundRow) bool { return row.Removed })
		}
	}
	return result, nil
}

func validateOutboundEdit(path, key string, edit OutboundEdit) error {
	if edit.Prepend && edit.Action != OutboundAdd {
		return invalidConfigEditsEncoding()
	}
	if strings.TrimSpace(edit.Name) == "" || (edit.Action == OutboundAdd && !validEditName(edit.Name)) {
		return diagnostic.New("diagnostic.edits.outboundName", "%s.name requires a nonempty outbound name without control characters", path)
	}
	if name, set := edit.Fields["name"]; set {
		value, ok := name.(string)
		if !ok || !validEditName(value) || (edit.Action == OutboundAdd && value != edit.Name) {
			return diagnostic.New("diagnostic.edits.outboundNewName", "%s.fields.name has an invalid outbound name or conflicts with the added name", path)
		}
	}
	hasLists := !edit.Members.empty() || !edit.Providers.empty()
	if key == "proxies" && hasLists {
		return diagnostic.New("diagnostic.edits.outboundMembers", "%s can edit members and proxy providers only for groups", path)
	}
	switch edit.Action {
	case OutboundAdd, OutboundUpdate, OutboundRemove:
		value, specified := edit.Fields["type"]
		kind, _ := value.(string)
		if (edit.Action == OutboundAdd || specified) && strings.TrimSpace(kind) == "" {
			return diagnostic.New("diagnostic.edits.outboundType", "%s.fields.type requires a nonempty outbound type", path)
		}
	default:
		return diagnostic.New("diagnostic.edits.outboundAction", "%s.action must be add, update or remove", path)
	}
	if err := validateListEdits(path+".members", edit.Members); err != nil {
		return err
	}
	if err := validateListEdits(path+".providers", edit.Providers); err != nil {
		return err
	}
	if edit.Action == OutboundRemove {
		return validateDormantOutboundReferences(path, key, edit.Fields)
	}
	return nil
}

// A suppressed patch must remain editable, but references only need to resolve
// when the row is restored. Check the patch shape, not its inherited source.
func validateDormantOutboundReferences(path, key string, fields map[string]any) error {
	single := "dialer-proxy"
	if key == "proxy-groups" {
		single = "empty-fallback"
		for _, list := range []string{"proxies", "use"} {
			if _, ok := stringReferences(fields, list); !ok {
				return diagnostic.New("diagnostic.edits.memberList", "%s cannot edit a group field that is not a list of nonempty names", path+".fields."+list)
			}
		}
	}
	if value := fields[single]; value != nil {
		if name, ok := value.(string); !ok || name != "" && !validEditName(name) {
			return diagnostic.New("diagnostic.edits.memberName", "%s requires a nonempty, unique name without control characters", path+".fields."+single)
		}
	}
	return nil
}

func validateListEdits(path string, edits ListEdits) error {
	for _, operation := range []struct {
		name string
		refs []string
	}{{"add", edits.Add}, {"remove", edits.Remove}, {"order", edits.Order}} {
		seen := make(map[string]bool, len(operation.refs))
		for i, ref := range operation.refs {
			if !validEditName(ref) || seen[ref] {
				return diagnostic.New("diagnostic.edits.memberName", "%s requires a nonempty, unique name without control characters", editPath(path+"."+operation.name, i))
			}
			seen[ref] = true
		}
	}
	return nil
}

func validEditName(name string) bool {
	return strings.TrimSpace(name) != "" && strings.IndexFunc(name, unicode.IsControl) == -1
}

func applyGroupListEdits(cfg map[string]any, proxies []OutboundRow, groups outboundRows, edits []OutboundEdit, view *ConfigEditView) error {
	if len(edits) == 0 && view == nil {
		return nil
	}
	names := make(map[string]bool, len(proxies)+len(groups.rows)+len(builtinOutbounds))
	for name := range builtinOutbounds {
		names[name] = true
	}
	for _, rows := range [][]OutboundRow{proxies, groups.rows} {
		for _, row := range rows {
			names[row.Name] = true
		}
	}
	if view != nil {
		view.GroupMemberNames = slices.Sorted(maps.Keys(names))
	}
	providers, _ := cfg["proxy-providers"].(map[string]any)
	for _, group := range groups.rows {
		i, edited := groups.byTarget[group.Target]
		if !edited {
			continue
		}
		path := editPath("edits.groups", i)
		edit := edits[i]
		if err := applyListEdits(group.Fields, "proxies", path+".members", edit.Members, func(name string) bool { return names[name] }, view); err != nil {
			return err
		}
		if err := applyListEdits(group.Fields, "use", path+".providers", edit.Providers, func(name string) bool { _, ok := providers[name]; return ok }, view); err != nil {
			return err
		}
	}
	return nil
}

func applyListEdits(fields map[string]any, key, path string, edits ListEdits, exists func(string) bool, view *ConfigEditView) error {
	if edits.empty() {
		return nil
	}
	refs, ok := stringReferences(fields, key)
	if !ok {
		return diagnostic.New("diagnostic.edits.memberList", "%s cannot edit a group field that is not a list of nonempty names", path)
	}
	counts := make(map[string]int, len(refs)+len(edits.Add))
	for _, ref := range refs {
		counts[ref]++
	}
	removed := make(map[string]bool, len(edits.Remove))
	for i, name := range edits.Remove {
		if counts[name] == 0 {
			missingListMember(view, editPath(path+".remove", i))
		}
		removed[name] = true
		delete(counts, name)
	}
	result := make([]string, 0, len(refs)+len(edits.Add))
	for _, ref := range refs {
		if !removed[ref] {
			result = append(result, ref)
		}
	}
	for i, name := range edits.Add {
		if !exists(name) {
			missingListMember(view, editPath(path+".add", i))
			continue
		}
		if counts[name] == 0 {
			result = append(result, name)
			counts[name] = 1
		}
	}
	order := make([]string, 0, len(edits.Order))
	ordered := make(map[string]bool, len(edits.Order))
	for i, name := range edits.Order {
		if counts[name] == 0 {
			missingListMember(view, editPath(path+".order", i))
			continue
		}
		ordered[name] = true
		for range counts[name] {
			order = append(order, name)
		}
	}
	for i, name := range result {
		if ordered[name] {
			result[i] = order[0]
			order = order[1:]
		}
	}
	if slices.Equal(result, refs) {
		return nil
	}
	entries := make([]any, len(result))
	for i, name := range result {
		entries[i] = name
	}
	fields[key] = entries
	return nil
}

func missingListMember(view *ConfigEditView, path string) {
	view.notice(path, "diagnostic.edits.memberMissing", "Member edit skipped because the named reference is absent from the current configuration.")
}

func replaceOutboundEntries(cfg map[string]any, key string, rows []OutboundRow) {
	if len(rows) == 0 && cfg[key] == nil {
		return
	}
	entries := make([]any, len(rows))
	for i, row := range rows {
		entries[i] = row.Fields
	}
	if !reflect.DeepEqual(cfg[key], entries) {
		cfg[key] = entries
	}
}
