package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	overview "github.com/nelvko/lazyclash/internal/tui/pages/overview"
)

func (o dashboardOptions) overviewView(g dashboardLayout) overview.View {
	return o.overview.View(overview.View{
		Snapshot: o.Snapshot, Runtime: o.Runtime, RuntimeReceived: o.RuntimeReceived, RuntimePending: o.RuntimePending,
		Locale: o.Locale, Initial: o.initialSnapshot, SelectedGroup: o.SelectedGroup, Focus: o.Focus, Hover: o.Hover,
		OpenDropdown: o.OpenDropdown, Busy: o.Busy, Dim: o.Dim, PlainButtons: o.PlainButtons, Monochrome: o.Monochrome,
		PendingOperation: o.PendingOperation, CoreAction: o.CoreAction, StateUnavailable: o.StateUnavailable,
		Now: o.Now, Height: o.Height, ViewportHeight: g.height, TrafficHistory: o.TrafficHistory, TrafficNow: o.TrafficNow, Tooltips: o.tooltips != nil,
	}, o.websiteSpinnerFrame)
}

func (o dashboardOptions) networkView() networkview.View {
	return networkview.View{
		Snapshot: o.Snapshot, Locale: o.Locale, PendingOperation: o.PendingOperation, Busy: o.Busy, StateUnavailable: o.StateUnavailable,
	}
}

func (m *Model) syncIPInfo(force bool) tea.Cmd {
	active := m.page == "overview" && !m.quitting && !m.inlineInstallVisible()
	return m.overview.SyncIP(m.ctx, m.backend.LookupIPInfo, m.snapshot, m.snapshotReady, active, m.busy, force)
}

func (m *Model) websiteCardInnerWidth() int {
	return overview.WebsiteInnerWidth(dashboardBodyWidth(m.dashboardOptions()))
}

func (m *Model) testWebsites(target string) tea.Cmd {
	if m.page != "overview" || m.busy || m.quitting || !m.snapshotReady || m.snapshotStale || !overview.ProxyAvailable(m.snapshot) {
		return nil
	}
	cmd, all := m.overview.TestWebsites(m.ctx, m.backend.TestWebsite, target)
	if all && m.form == "" {
		m.revealWebsiteCard()
	}
	return cmd
}

func (m *Model) revealWebsiteCard() {
	for _, card := range m.overviewCards() {
		if card.ID == "overview.card.dashboard.website.title" {
			card.H = min(card.H, max(1, dashboardGeometry(m.dashboardOptions()).height))
			m.revealBodyTarget(card)
			return
		}
	}
}

func (m *Model) overviewFrame() overview.View {
	o := m.navigationOptions()
	return o.overviewView(dashboardGeometry(o))
}
