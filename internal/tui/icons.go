package tui

const (
	iconCollapsed        = "⌄"
	iconExpanded         = "⌃"
	iconFocus            = "›"
	iconEnterProxyGroup  = "→"
	iconLocateProxy      = "⌖"
	iconProxySortDefault = "≡"
	iconProxySortName    = "A-Z"
	iconProxySortDelay   = "ms"
	iconProxyDelayQueued = "·"
	iconTestAll          = "⚡︎"
)

func disclosureIcon(expanded bool) string {
	if expanded {
		return iconExpanded
	}
	return iconCollapsed
}
