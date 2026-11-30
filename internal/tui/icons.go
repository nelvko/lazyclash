package tui

const (
	iconCollapsed       = "⌄"
	iconExpanded        = "⌃"
	iconFocus           = "›"
	iconEnterProxyGroup = "→"
	iconLocateProxy     = "⌖"
	iconTestAll         = "⚡︎"
)

func disclosureIcon(expanded bool) string {
	if expanded {
		return iconExpanded
	}
	return iconCollapsed
}
