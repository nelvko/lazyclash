package tui

import (
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// Compare canonical YAML by top-level field. This omits pure formatting
// changes and keeps changed sections readable when large lists share edges.
func customizationDiff(source, effective []byte, empty, ruleLimitNotice string) string {
	var before, after map[string]any
	if yaml.Unmarshal(source, &before) != nil || yaml.Unmarshal(effective, &after) != nil {
		return ""
	}
	var out strings.Builder
	for _, key := range customizationDiffKeys(before, after) {
		if key == "rules" {
			if _, handled := appendRuleDiff(&out, before[key], after[key], ruleLimitNotice); handled {
				continue
			}
		}
		appendCustomizationDiffHunk(&out, key, diffField(before, key), diffField(after, key))
	}
	if out.Len() == 0 {
		return empty
	}
	return out.String()
}

func customizationDiffKeys(before, after map[string]any) []string {
	keys := make(map[string]any, len(before)+len(after))
	maps.Copy(keys, before)
	maps.Copy(keys, after)
	return slices.Sorted(maps.Keys(keys))
}

func appendCustomizationDiffHunk(out *strings.Builder, path string, left, right []string) int {
	if slices.Equal(left, right) {
		return 0
	}
	for len(left) != 0 && len(right) != 0 && left[0] == right[0] {
		left, right = left[1:], right[1:]
	}
	for len(left) != 0 && len(right) != 0 && left[len(left)-1] == right[len(right)-1] {
		left, right = left[:len(left)-1], right[:len(right)-1]
	}
	out.WriteString("@@ " + path + " @@\n")
	for _, line := range left {
		out.WriteString("- " + line + "\n")
	}
	for _, line := range right {
		out.WriteString("+ " + line + "\n")
	}
	return 1 + len(left) + len(right)
}

func diffField(cfg map[string]any, key string) []string {
	if value, ok := cfg[key]; ok {
		return strings.Split(yamlDocument(map[string]any{key: value}), "\n")
	}
	return nil
}

// Only a replacement needs per-value styling. These offsets locate the two
// values even when a quoted YAML value contains the display arrow itself.
type compactDiffReplacement struct {
	oldStart, arrowStart, newStart int
}

type customizationDiffPreview struct {
	out             strings.Builder
	count           int
	replacements    map[int]compactDiffReplacement
	ruleLimitNotice string
}

func compactCustomizationDiff(source, effective []byte, empty, ruleLimitNotice string) (string, map[int]compactDiffReplacement) {
	var before, after map[string]any
	if yaml.Unmarshal(source, &before) != nil || yaml.Unmarshal(effective, &after) != nil {
		return "", nil
	}
	preview := customizationDiffPreview{replacements: make(map[int]compactDiffReplacement), ruleLimitNotice: ruleLimitNotice}
	preview.mapping("", before, after)
	if preview.out.Len() == 0 {
		return empty, nil
	}
	return preview.out.String(), preview.replacements
}

func (p *customizationDiffPreview) mapping(prefix string, before, after map[string]any) {
	for _, key := range customizationDiffKeys(before, after) {
		left, hadLeft := before[key]
		right, hadRight := after[key]
		if hadLeft && hadRight && reflect.DeepEqual(left, right) {
			continue
		}
		if prefix == "" && key == "rules" {
			if count, handled := appendRuleDiff(&p.out, left, right, p.ruleLimitNotice); handled {
				p.count += count
				continue
			}
		}
		path := prefix + customizationDiffKey(key)
		leftMap, leftIsMap := left.(map[string]any)
		rightMap, rightIsMap := right.(map[string]any)
		if (leftIsMap || !hadLeft) && (rightIsMap || !hadRight) && len(leftMap)+len(rightMap) > 0 {
			p.mapping(path+".", leftMap, rightMap)
			continue
		}
		oldValue, leftScalar := customizationPreviewAtom(left)
		newValue, rightScalar := customizationPreviewAtom(right)
		if leftScalar && rightScalar {
			p.scalar(path, oldValue, newValue, hadLeft, hadRight)
			continue
		}
		p.count += appendCustomizationDiffHunk(&p.out, path, diffField(before, key), diffField(after, key))
	}
}

func customizationDiffKey(key string) string {
	// Quote dotted keys individually, so "dns.listen" and dns.listen are
	// visibly different. Also quote keys unsuitable for a bare YAML token.
	if key == "" || yamlDocument(key) != key || strings.ContainsFunc(key, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_'
	}) {
		return strconv.Quote(key)
	}
	return key
}

func customizationPreviewAtom(value any) (string, bool) {
	// In addition to YAML scalars, an empty collection fits on one line.
	switch value := value.(type) {
	case string:
		if !utf8.ValidString(value) || strings.ContainsRune(value, '→') || strings.ContainsFunc(value, func(r rune) bool {
			return !strconv.IsPrint(r)
		}) {
			return strconv.Quote(value), true
		}
	case nil, bool, int, int64, uint64, float64, time.Time:
	case []any:
		return "[]", len(value) == 0
	case map[string]any:
		return "{}", len(value) == 0
	case map[any]any:
		return "{}", len(value) == 0
	default:
		return "", false
	}
	return yamlDocument(value), true
}

func (p *customizationDiffPreview) scalar(path, before, after string, hadLeft, hadRight bool) {
	label := path + ": "
	switch {
	case !hadLeft:
		p.out.WriteString("+ " + label + after + "\n")
	case !hadRight:
		p.out.WriteString("- " + label + before + "\n")
	case before == after:
		return
	default:
		const arrow = " → "
		prefix := "~ " + label
		arrowStart := len(prefix) + len(before)
		p.replacements[p.count] = compactDiffReplacement{len(prefix), arrowStart, arrowStart + len(arrow)}
		p.out.WriteString(prefix + before + arrow + after + "\n")
	}
	p.count++
}

func styleCustomizationDiff(lines []string) []string {
	return styleCustomizationDiffOn(lines, modalBackground)
}

func styleCustomizationDiffOn(lines []string, surface string) []string {
	styled := make([]string, len(lines))
	for i, line := range lines {
		ink := theme.Foreground
		if strings.HasPrefix(line, "+ ") {
			ink = theme.Success
		} else if strings.HasPrefix(line, "- ") {
			ink = theme.Error
		}
		styled[i] = theme.Render(line, ink, surface, false)
	}
	return styled
}

func styleCompactCustomizationDiff(lines []string, replacements map[int]compactDiffReplacement) []string {
	const surface = theme.GridCardBackground
	// All + and - rows, including single fields and list items, use the
	// same whole-line colors. Override just the values in a ~ row.
	styled := styleCustomizationDiffOn(lines, surface)
	for row, replacement := range replacements {
		if row >= len(lines) || replacement.oldStart >= len(lines[row]) {
			continue
		}
		line := lines[row]
		arrowStart, newStart := min(replacement.arrowStart, len(line)), min(replacement.newStart, len(line))
		styled[row] = theme.Render(line[:replacement.oldStart], theme.Foreground, surface, false) +
			theme.Render(line[replacement.oldStart:arrowStart], theme.Error, surface, false) +
			theme.Render(line[arrowStart:newStart], theme.Foreground, surface, false) +
			theme.Render(line[newStart:], theme.Success, surface, false)
	}
	return styled
}
