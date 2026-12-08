package overview

import (
	"cmp"
	"time"

	"charm.land/bubbles/v2/spinner"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/internal/traffic"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

type Model struct {
	Group        string
	route        proxyRoute
	ipInfo       ipState
	websites     []preferences.Website
	websiteTests websiteTests
	websiteDrag  websiteDrag
	scale        trafficScaleState
}

type View struct {
	Model
	Snapshot                                                                app.Snapshot
	Runtime                                                                 app.RuntimeSnapshot
	Locale                                                                  i18n.Localizer
	Initial                                                                 components.EmptyStateOptions
	SelectedGroup, Focus, Hover, OpenDropdown, PendingOperation, CoreAction string
	Now                                                                     time.Time
	TrafficHistory                                                          []traffic.Point
	TrafficNow                                                              time.Time
	Height, ViewportHeight                                                  int
	RuntimeReceived, RuntimePending                                         bool
	Busy, Dim, PlainButtons, Monochrome, StateUnavailable, Tooltips         bool
	probeSpinnerFrame                                                       string
	overviewCardHeight                                                      int
}

func (m Model) View(o View, probeFrame string) View {
	o.Model = m
	if len(o.TrafficHistory) == 0 {
		o.scale.current = trafficChartScale{}
	}
	o.probeSpinnerFrame = probeFrame
	return o
}

func (o View) probeFrame() string {
	return cmp.Or(o.probeSpinnerFrame, spinner.MiniDot.Frames[0])
}

func (m *Model) Sites() []preferences.Website { return m.websites }

func (m *Model) WebsiteTestsPending() bool { return m.websiteTests.pending() }

func (m *Model) ProbesPending() bool { return m.ipInfo.loading || m.WebsiteTestsPending() }

func (m *Model) Stop() {
	m.ipInfo.stop()
	m.websiteTests.clear()
}

func (m *Model) PauseTraffic() { m.scale.lowSince = time.Time{} }

func (m *Model) ObserveTraffic(history []traffic.Point, at time.Time) { m.scale.observe(history, at) }

func (o View) network() networkview.View {
	return networkview.View{Snapshot: o.Snapshot, Locale: o.Locale, PendingOperation: o.PendingOperation, Busy: o.Busy, StateUnavailable: o.StateUnavailable}
}

func (o View) coreStatus() (components.Switch, string) {
	return corestatus.Switch(o.Snapshot, o.Locale, o.CoreAction, o.Busy, o.StateUnavailable)
}

func (o View) emptyState(width, height int, state components.EmptyStateOptions) layout.Block {
	action := buttonOptions(state.ActionID, o, false, state.Surface)
	action.Disabled = o.Busy
	return components.EmptyState(width, height, state, action)
}

func buttonOptions(id string, o View, primary bool, surface string) components.ButtonOptions {
	kind := components.ButtonSecondary
	if primary {
		kind = components.ButtonPrimary
	}
	return components.ButtonOptions{Kind: kind, Surface: surface, Focused: o.Focus == id, Hovered: o.Hover == id, Plain: o.PlainButtons, Dim: o.Dim}
}
