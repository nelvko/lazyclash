package proxies

const (
	IconCollapsed   = "⌄"
	IconExpanded    = "⌃"
	IconEnterGroup  = "→"
	IconLocate      = "⌖"
	IconSortDefault = "≡"
	IconSortName    = "A-Z"
	IconSortDelay   = "ms"
	IconDelayQueued = "·"
)

func disclosureIcon(expanded bool) string {
	if expanded {
		return IconExpanded
	}
	return IconCollapsed
}
