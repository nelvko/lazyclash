package tui

import (
	"context"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/internal/providers"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	proxies "github.com/nelvko/lazyclash/internal/tui/pages/proxies"
)

func (m *Model) selectProxyMember(group controller.Group, node string) tea.Cmd {
	frame := m.proxyFrame()
	if !proxies.Selectable(group) || group.Now == node || m.busy || m.quitting || !frame.Ready() || !frame.ExpandedGroup(group.Name) {
		return nil
	}
	cmd := m.begin(m.tr("model.switching_node"), m.tr("model.node_selected"), func(ctx context.Context) error {
		return m.backend.Select(ctx, group.Name, node)
	}, notificationOperation{Key: notificationKey("node.select", group.Name+"\x00"+node), Context: layout.Clean(group.Name) + " / " + layout.Clean(node)})
	m.proxies.PendingGroup, m.proxies.PendingNode = group.Name, node
	return cmd
}

func (m *Model) proxyActivate(id string) tea.Cmd {
	frame := m.proxyFrame()
	if id == "proxies.profiles" {
		if frame.CanOpenProfiles() {
			return m.openProfileLibrary()
		}
		return nil
	}
	if id == "proxies.retry" {
		state, _ := m.corePageState()
		if m.snapshotReady && state == "" && !m.busy && !m.quitting &&
			(!frame.Ready() || frame.MembersNeedRetry()) {
			return m.refresh()
		}
		return nil
	}
	if id == "proxies.providers" {
		return m.openProviders(providers.Proxies)
	}
	cmd := frame.Activate(id)
	return tea.Batch(m.applyProxyFrame(frame), cmd)
}
func (m *Model) reportProxyDelayError(err error) {
	n := &m.notification
	key := "proxy.test.error"
	index := slices.IndexFunc(n.items, func(item notificationItem) bool { return item.Key == key })
	n.nextOperation++
	n.publish(notificationItem{
		Operation: n.nextOperation, Key: key, Page: "proxies", Kind: "error",
		Message: m.localizeError(err), remaining: 4 * time.Second,
	}, index)
}

func (m *Model) notifyProxyTestIssues(group proxies.LatencyReport) {
	key := notificationKey("proxy.group-test", m.snapshot.Applied+"\x00"+group.Group)
	n := &m.notification
	index := slices.IndexFunc(n.items, func(item notificationItem) bool { return item.Key == key })
	if group.Total == 0 || group.Timeouts+group.Failures != group.Total {
		if index >= 0 {
			m.dismissNotificationID(n.items[index].ID)
		}
		return
	}
	var issues []string
	if group.Timeouts > 0 {
		issues = append(issues, m.tr("proxies.test.timeouts", group.Timeouts))
	}
	if group.Failures > 0 {
		issues = append(issues, m.tr("proxies.test.failures", group.Failures))
	}
	n.nextOperation++
	n.publish(notificationItem{
		Operation: n.nextOperation, Key: key, Page: "proxies", Kind: "info", groupTestIssues: true,
		Message:   m.tr("proxies.test.no_latency", layout.Clean(group.Group)) + "\n" + strings.Join(issues, " · "),
		remaining: 4 * time.Second,
	}, index)
}
