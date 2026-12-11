package tui

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type workspaceOperationCount struct {
	added, removed int
	unavailable    bool
}

// Count declarations before applying them to any source. One remove entry can
// match several base rules, or nothing; it still represents one saved operation.
func savedWorkspaceOperationCounts(docs profile.Customization) [3]workspaceOperationCount {
	var counts [3]workspaceOperationCount
	rules, err := mihomo.DecodeRuleEditorYAML([]byte(docs.Rules))
	counts[0] = workspaceOperationCount{
		added: len(rules.Prepend) + len(rules.Append), removed: len(rules.Remove), unavailable: err != nil,
	}
	for i, raw := range [2]string{docs.Proxies, docs.Groups} {
		count := &counts[i+1]
		edits, err := mihomo.DecodeOutboundEditorYAML([]byte(raw))
		if err != nil {
			count.unavailable = true
			continue
		}
		for _, edit := range edits {
			switch edit.Action {
			case mihomo.OutboundAdd:
				count.added++
			case mihomo.OutboundRemove:
				count.removed++
			}
		}
	}
	return counts
}

// The entire note fits or none of it does. Numeric signs keep the meaning
// visible without color, and the marks share the row's ordinary background.
func (m *Model) workspaceOperationNote(count workspaceOperationCount, label, background string, width int) string {
	available := width - ansi.StringWidth(label) - 1
	if count.unavailable {
		text := m.tr("customization.workspace.count_unavailable")
		if available < 1 {
			return ""
		}
		if ansi.StringWidth(text) > available {
			text = "!"
		}
		return theme.Render(text, theme.Muted, background, false)
	}
	var parts []string
	if count.added != 0 {
		parts = append(parts, theme.Render("+"+strconv.Itoa(count.added), theme.Success, background, false))
	}
	if count.removed != 0 {
		parts = append(parts, theme.Render("−"+strconv.Itoa(count.removed), theme.Error, background, false))
	}
	note := strings.Join(parts, " ")
	if ansi.StringWidth(note) > available {
		return ""
	}
	return note
}
