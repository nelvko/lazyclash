package tui

const (
	iconCollapsed        = "⌄"
	iconExpanded         = "⌃"
	iconEnterProxyGroup  = "→"
	iconLocateProxy      = "⌖"
	iconProxySortDefault = "≡"
	iconProxySortName    = "A-Z"
	iconProxySortDelay   = "ms"
	iconProxyDelayQueued = "·"
)

func disclosureIcon(expanded bool) string {
	if expanded {
		return iconExpanded
	}
	return iconCollapsed
}
