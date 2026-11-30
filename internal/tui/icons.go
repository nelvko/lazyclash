package tui

const (
	iconCollapsed       = "⌄"
	iconExpanded        = "⌃"
	iconFocus           = "›"
	iconEnterProxyGroup = "→"
)

func disclosureIcon(expanded bool) string {
	if expanded {
		return iconExpanded
	}
	return iconCollapsed
}
