package tui

import (
	"strings"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

const incrementalReferences = "customization.editor.references"

type incrementalDeleteBlock struct {
	name string
	refs []mihomo.OutboundReference
}

func (m *Model) incrementalDeleteWarning() string {
	c := &m.profileDialogs.customization
	if blocked := c.incremental.blockedDelete; blocked != nil {
		key := "node_referenced"
		if c.page.name == "groups" {
			key = "group_referenced"
		}
		return m.incrementalLabel(key, len(blocked.refs), layout.Clean(blocked.name))
	}
	return ""
}

func (m *Model) openIncrementalReferences() {
	c := &m.profileDialogs.customization
	blocked := c.incremental.blockedDelete
	if !c.incrementalOutboundActionsVisible() || blocked == nil {
		return
	}
	lines := make([]string, 0, len(blocked.refs))
	for _, ref := range blocked.refs {
		switch ref.Kind {
		case mihomo.OutboundReferenceRule:
			lines = append(lines, m.incrementalLabel("reference_rule", ref.Index, layout.Clean(ref.Rule)))
		case mihomo.OutboundReferenceSubRule:
			lines = append(lines, m.incrementalLabel("reference_sub_rule", layout.Clean(ref.Name), ref.Index, layout.Clean(ref.Rule)))
		case mihomo.OutboundReferenceMember:
			lines = append(lines, m.incrementalLabel("reference_member", layout.Clean(ref.Name), ref.Index))
		case mihomo.OutboundReferenceFallback:
			lines = append(lines, m.incrementalLabel("reference_fallback", layout.Clean(ref.Name)))
		case mihomo.OutboundReferenceDialer:
			lines = append(lines, m.incrementalLabel("reference_dialer", layout.Clean(ref.Name)))
		}
	}
	c.page.focus = incrementalReferences
	c.viewerTitle = m.incrementalLabel("references_title", layout.Clean(blocked.name))
	m.form = "runtime-config"
	m.hover = ""
	m.profileDialogs.runtimeConfig = newPlainRuntimeConfigViewer(strings.Join(lines, "\n"))
}
