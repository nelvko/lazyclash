package tui

const (
	iconCollapsed        = "⌄"
	iconExpanded         = "⌃"
	iconFocus            = "›"
	iconEnterProxyGroup  = "→"
	iconLocateProxy      = "⊙"
	iconProxySortDefault = "≡"
	iconProxySortName    = "A-Z"
	iconProxySortDelay   = "ms"
	iconTestAll          = "⚡︎"
)

func disclosureIcon(expanded bool) string {
	if expanded {
		return iconExpanded
	}
	return iconCollapsed
}
