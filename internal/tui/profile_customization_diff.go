package tui

import (
	"maps"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// Compare canonical YAML by top-level field. This omits pure formatting
// changes and keeps changed sections readable when large lists share edges.
func customizationDiff(source, effective []byte, empty string) string {
	var before, after map[string]any
	if yaml.Unmarshal(source, &before) != nil || yaml.Unmarshal(effective, &after) != nil {
		return ""
	}
	keys := make(map[string]any, len(before)+len(after))
	maps.Copy(keys, before)
	maps.Copy(keys, after)
	var out strings.Builder
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		left, right := diffField(before, key), diffField(after, key)
		if slices.Equal(left, right) {
			continue
		}
		for len(left) != 0 && len(right) != 0 && left[0] == right[0] {
			left, right = left[1:], right[1:]
		}
		for len(left) != 0 && len(right) != 0 && left[len(left)-1] == right[len(right)-1] {
			left, right = left[:len(left)-1], right[:len(right)-1]
		}
		out.WriteString("@@ " + key + " @@\n")
		for _, line := range left {
			out.WriteString("- " + line + "\n")
		}
		for _, line := range right {
			out.WriteString("+ " + line + "\n")
		}
	}
	if out.Len() == 0 {
		return empty
	}
	return out.String()
}

func diffField(cfg map[string]any, key string) []string {
	if value, ok := cfg[key]; ok {
		return strings.Split(yamlDocument(map[string]any{key: value}), "\n")
	}
	return nil
}

func styleCustomizationDiff(lines []string) []string {
	styled := make([]string, len(lines))
	for i, line := range lines {
		ink := theme.Foreground
		if strings.HasPrefix(line, "+ ") {
			ink = theme.Success
		} else if strings.HasPrefix(line, "- ") {
			ink = theme.Error
		}
		styled[i] = theme.Render(line, ink, modalBackground, false)
	}
	return styled
}
