package tui

import (
	"strings"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

func (m *Model) proxiesContextHelp() string {
	tr := m.tr
	if m.focus == "proxies.profiles" {
		return m.controlActionHelp(tr("proxies.open_profiles"))
	}
	if m.focus == "proxies.retry" && (!m.proxiesReady() || m.proxyMembersNeedRetry()) {
		return m.controlActionHelp(tr("empty.retry"))
	}
	if m.coreListIdle() {
		return tr("navigation.hints.back")
	}
	if strings.HasPrefix(m.focus, "mode.") && m.proxyModeControl().enabled(m.focus) {
		return tr("navigation.overview.modeChoice")
	}
	if m.proxiesDirect() || !m.proxiesReady() {
		return tr("navigation.proxies.directBrowse")
	}
	if m.proxies.editing {
		return tr("navigation.proxies.searching")
	}
	backHint := tr("navigation.proxies.backKey")
	if m.proxySearchVisible() {
		backHint = tr("navigation.proxies.endSearchKey")
	} else if len(m.proxies.history) == 0 && m.proxyEscapeClosesGroup() {
		backHint = tr("navigation.proxies.collapseKey")
	}
	control := ""
	switch m.focus {
	case "proxies.back":
		control = "back"
	case "proxies.directory":
		control = "directory"
	case "proxies.collapse_all":
		control = "collapseAll"
	case "proxies.search":
		control = "search"
	case "proxies.clear":
		control = "clear"
	}
	_, group, node, ok := m.proxyAtFocus()
	for prefix, action := range map[string]string{
		"proxies.delay.": "testNode", "proxies.sort.": "sort", "proxies.test.": "testGroup", proxyLocatePrefix: "locate",
	} {
		if strings.HasPrefix(m.focus, prefix) {
			control = action
		}
	}
	var testHints []string
	nodeTest := ok && node != "" && m.proxyNodeHasTestAction(group.Name, node)
	if nodeTest {
		testHints = append(testHints, tr("navigation.proxies.testNodeKey"))
	}
	if ok && isProxyGroupFocus(m.focus) {
		switch {
		case m.proxyGroupTesting(group.Name):
			testHints = append(testHints, tr("navigation.proxies.cancelTestKey"))
			if control == "testGroup" {
				control = "cancelTest"
			}
		case m.proxyGroupHasTestAction(group):
			testHints = append(testHints, tr("navigation.proxies.testKey"))
		case control == "testGroup":
			control = ""
		}
	}
	if control == "testNode" && !nodeTest {
		control = ""
	}
	if control != "" {
		hint := tr("navigation.proxies.control", tr("navigation.proxies.action."+control), backHint)
		return strings.Join(append([]string{hint}, testHints...), " · ")
	}
	var hints []string
	if ok && strings.HasPrefix(m.focus, "group.") && len(m.proxies.history) == 0 {
		action := "expand"
		if m.proxyGroupExpanded(group.Name) {
			action = "collapse"
			if m.proxiesNarrow() {
				action = "directory"
			}
		}
		hints = append(hints, tr("navigation.proxies.action."+action))
	} else if ok && node != "" && strings.HasPrefix(m.focus, "node.") {
		_, reference := m.proxyReference(group.Name, node)
		if proxyGroupSelectable(group) && group.Now != node {
			action := "selectNode"
			if reference {
				action = "select"
			}
			hints = append(hints, tr("navigation.proxies.action."+action))
		}
		if reference && m.canBrowseProxyReference(group.Name, node) {
			hints = append(hints, tr("navigation.proxies.openKey"))
		}
	}
	if len(m.visibleProxyGroups()) == 0 {
		return tr("navigation.proxies.emptyBrowse", backHint)
	}
	hints = append(hints, tr("navigation.proxies.listBrowse"))
	if ok && isProxyGroupFocus(m.focus) && m.visibleCurrentProxyMember(group) >= 0 {
		hints = append(hints, tr("navigation.proxies.locateKey"))
	}
	if ok && node != "" && m.proxyGrid(dashboardBodyWidth(m.dashboardOptions())).columns > 1 && len(m.proxyMembers(group)) > 1 {
		hints = append(hints, tr("navigation.proxies.columnsKey"))
	}
	hints = append(hints, testHints...)
	if ok && m.proxySortable(group) {
		hints = append(hints, tr("navigation.proxies.sortKey"))
	}
	hints = append(hints, backHint)
	return strings.Join(hints, " · ")
}

func (m *Model) proxyGroupHasTestAction(group controller.Group) bool {
	if _, supported := m.backend.(proxyDelayBackend); !supported {
		return false
	}
	directory := m.proxies.latency.directory
	return directory != nil && len(directory.Group(group.Name)) > 0
}

func (m *Model) proxyNodeHasTestAction(group, node string) bool {
	if _, supported := m.backend.(proxyDelayBackend); !supported {
		return false
	}
	target, ok := m.proxyDelayTarget(group, node)
	return ok && m.proxies.latency.interactive[target.Key()] == 0 && m.proxyNodeTestState(group, node) != "testing"
}
