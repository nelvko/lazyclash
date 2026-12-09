package tui

import (
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/mihomo"
)

const incrementalOutboundActionPrefix = "customization.outbound."

func incrementalOutboundActionID(action string, index int) string {
	return incrementalOutboundActionPrefix + action + "." + strconv.Itoa(index)
}

func parseIncrementalOutboundActionID(id string) (action string, index int, ok bool) {
	raw, found := strings.CutPrefix(id, incrementalOutboundActionPrefix)
	if !found {
		return "", 0, false
	}
	action, rawIndex, found := strings.Cut(raw, ".")
	index, err := strconv.Atoi(rawIndex)
	return action, index, found && err == nil && index >= 0 &&
		(action == "remove" || action == "restore" || action == "relocate")
}

func (c customizationEditor) incrementalOutboundActionsVisible() bool {
	return (c.page.name == "proxies" || c.page.name == "groups") && c.incremental.mode == incrementalFormMode && c.draft.Token != ""
}

func (m *Model) incrementalOutboundFocusOrder(ids []string) []string {
	c := &m.profileDialogs.customization
	if c.incrementalOutboundActionsVisible() {
		for _, hit := range m.targets {
			if _, index, ok := parseIncrementalOutboundActionID(hit.ID); ok && index == c.page.selected {
				ids = append(ids, hit.ID)
			}
		}
	}
	return ids
}

func (m *Model) applyIncrementalOutboundAction(action string, index int) tea.Cmd {
	c := &m.profileDialogs.customization
	if !c.incrementalOutboundActionsVisible() || m.busy || m.quitting || index < 0 || index >= len(c.outbounds()) {
		return nil
	}
	filtered := m.filteredIncrementalRows()
	at := slices.Index(filtered, index)
	if at < 0 {
		return nil
	}
	row := c.outbounds()[index]
	if row.Removed != (action == "restore") || action == "relocate" && row.Source != mihomo.EditSourceCustom {
		return nil
	}
	c.page.selected = index
	m.hover, m.failure = "", ""
	c.incremental.blockedDelete = nil
	if action == "remove" {
		if refs := c.draft.View.ReferencesToOutbound(row.Name); len(refs) != 0 {
			c.incremental.blockedDelete = &incrementalDeleteBlock{name: row.Name, refs: refs}
			return m.focusIncremental(incrementalReferences)
		}
	}
	m.focusIncremental(customList)
	target := row.Name
	if action == "remove" && row.Source == mihomo.EditSourceCustom {
		switch {
		case at+1 < len(filtered):
			target = c.outbounds()[filtered[at+1]].Name
		case at > 0:
			target = c.outbounds()[filtered[at-1]].Name
		default:
			target = ""
		}
	}
	cmd := m.changeCustomizationOutbound(action, row.Name)
	if cmd != nil {
		c.incremental.outboundSelection = target
	}
	return cmd
}
