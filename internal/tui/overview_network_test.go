package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/service"
)

func TestOverviewNetworkShowsTwoPermanentItemsAndGatesActions(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{16, 40, 100} {
			for _, state := range []string{"", "unsupported", "off", "incomplete", "error"} {
				for _, tun := range []bool{false, true} {
					o := dashboardOptions{Locale: i18n.New(language), Snapshot: hostTUNBackend().snapshot}
					o.Snapshot.TerminalProxy.State = state
					o.Snapshot.Capabilities.TUN.Supported = tun
					o.Snapshot.MixedPort = 17890
					o.Snapshot.Controller = "http://private-user:private-password@127.0.0.1:19090/private-path?token=private-token"
					card := overviewNetworkCard(o, width)
					view := ansi.Strip(strings.Join(card.Lines, "\n"))
					assertCanvas(t, view, width, len(card.Lines))
					assertRegions(t, card.Targets, width, len(card.Lines))
					if !hasAction(card.Targets, "network.configure") {
						t.Fatalf("incorrect settings entry for shell=%q TUN=%t:\n%s", state, tun, view)
					}
					if width >= 40 && (!strings.Contains(view, o.Locale.T("terminal.title")) ||
						!strings.Contains(view, o.Locale.T("dashboard.network.tun"))) {
						t.Fatalf("incorrect capability rows for shell=%q TUN=%t:\n%s", state, tun, view)
					}
					for _, hidden := range []string{"17890", o.Locale.T("dashboard.field.systemProxy"), "127.0.0.1", "private-user", "private-password", "private-path", "private-token"} {
						if strings.Contains(view, hidden) {
							t.Fatalf("network summary exposed %q:\n%s", hidden, view)
						}
					}
					o.StateUnavailable = true
					if c := overviewNetworkCard(o, width); len(c.Targets) != 0 || width >= 40 && !strings.Contains(ansi.Strip(strings.Join(c.Lines, "\n")), o.Locale.T("dashboard.status.unknown")) {
						t.Fatal("unreadable snapshot exposed actions or a known state")
					}
				}
			}
		}
	}
}

func TestOverviewNetworkHostTUNGuardsSwitchIntent(t *testing.T) {
	actual := false
	o := dashboardOptions{Snapshot: hostTUNBackend().snapshot}
	o.Snapshot.Service = service.Status{Active: true, State: "active"}
	o.Snapshot.TUN, o.Snapshot.TUNActual = true, &actual
	for _, kind := range []string{"service error", "transition", "busy", "applying", "unreadable snapshot"} {
		candidate := o
		switch kind {
		case "service error":
			candidate.Snapshot.ServiceError = "Manager unavailable"
		case "transition":
			candidate.Snapshot.Service.State = "activating"
		case "busy":
			candidate.Busy = true
		case "applying":
			candidate.PendingOperation = "tun"
		case "unreadable snapshot":
			candidate.StateUnavailable = true
		}
		card := overviewNetworkCard(candidate, 100)
		control, found := candidate.overviewSwitch("tun.toggle")
		if _, actionable := control.Intent(); !found || actionable || hasAction(card.Targets, "tun.toggle") {
			t.Fatalf("%s retained an actionable TUN operation", kind)
		}
	}
}

func TestNetworkBodyCentersSingleAndAdaptsTwoAndThreeSettings(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		o := dashboardOptions{Locale: i18n.New(language)}
		for _, count := range []int{1, 2, 3} {
			for _, width := range []int{16, 36, 76} {
				t.Run(fmt.Sprintf("%s/%d/%d", language, count, width), func(t *testing.T) {
					var settings []overviewNetworkSetting
					for _, name := range []string{"First", "Two", "Third"}[:count] {
						settings = append(settings, overviewNetworkSetting{title: name, status: overviewControl{id: name, face: "○ Off"}})
					}
					body := overviewNetworkBody(o, settings, width, 0)
					assertCanvas(t, strings.Join(body.Lines, "\n"), width, len(body.Lines))
					assertRegions(t, body.Targets, width, len(body.Lines))
					if len(body.Targets) != count {
						t.Fatalf("missing network switches: %+v", body.Targets)
					}
					horizontal := count == 1 || width == 76 || width == 36 && count == 2 && language == i18n.English
					for i, hit := range body.Targets {
						var x, y int
						for line, row := range body.Lines {
							prefix, _, found := strings.Cut(ansi.Strip(row), settings[i].title)
							if found {
								x, y = ansi.StringWidth(prefix), line
								break
							}
						}
						if horizontal {
							// The label and switch share a column center, to the nearest terminal cell.
							delta := 2*(hit.X-x) + hit.W - ansi.StringWidth(settings[i].title)
							if hit.Y != y+1 || delta < -1 || delta > 1 || hit.Y != body.Targets[0].Y {
								t.Fatalf("uncentered column %q:\n%s", hit.ID, strings.Join(body.Lines, "\n"))
							}
						} else if width == 16 {
							if hit.Y != y+1 {
								t.Fatalf("narrow control was clipped beside its label: %+v", hit)
							}
						} else if hit.Y != y || hit.X != body.Targets[0].X || i > 0 && hit.Y != body.Targets[i-1].Y+2 {
							t.Fatalf("narrow list lost its aligned rows:\n%s", strings.Join(body.Lines, "\n"))
						}
					}
				})
			}
		}
	}
}

func TestNarrowNetworkCardKeepsTUNSummaryReadable(t *testing.T) {
	actual := false
	for _, tc := range []struct{ lang, notApplied, onNextStart string }{
		{i18n.English, "Not applied", "On at start"},
		{i18n.Chinese, "未生效", "启动时开启"},
	} {
		o := dashboardOptions{Locale: i18n.New(tc.lang), Snapshot: hostTUNBackend().snapshot}
		o.Snapshot.TerminalProxy.State = "pending"
		o.Snapshot.TUN, o.Snapshot.TUNActual = true, &actual
		for _, state := range []struct{ service, apiError, label string }{
			{"active", "", tc.notApplied},
			{"active", "unavailable", o.Locale.T("dashboard.status.unknown")},
			{"inactive", "", tc.onNextStart},
		} {
			o.Snapshot.Service = service.Status{Active: state.service == "active", State: state.service}
			o.Snapshot.APIError = state.apiError
			// The 40-column PTY gives this card 36 cells, shared with the terminal proxy.
			card := overviewNetworkCard(o, 36)
			shown := ansi.Strip(strings.Join(card.Lines, "\n"))
			if !strings.Contains(shown, o.Locale.T("dashboard.network.tun")) || !strings.Contains(shown, state.label) {
				t.Fatalf("missing complete TUN status %q on a narrow %s terminal:\n%s", state.label, tc.lang, shown)
			}
		}
	}
}

func TestOverviewTUNStatusAlignment(t *testing.T) {
	for _, language := range []string{i18n.Chinese, i18n.English} {
		o := dashboardOptions{Locale: i18n.New(language), Snapshot: hostTUNBackend().snapshot}
		o.Snapshot.Service = service.Status{Active: true, State: "active"}
		o.Snapshot.TerminalProxy.State = "on"
		tr := o.Locale.T
		title := tr("dashboard.network.tun")
		for _, tc := range []struct {
			label         string
			supported, on bool
		}{
			{"● " + tr("dashboard.network.on"), true, true},
			{"○ " + tr("dashboard.network.off"), true, false},
			{tr("network.tunConfig.requiresSystem"), false, false},
		} {
			o.Snapshot.Capabilities.TUN.Supported = tc.supported
			o.Snapshot.TUN, o.Snapshot.TUNActual = tc.on, &tc.on
			for _, width := range []int{27, 36, 37, 80} {
				card := overviewNetworkCard(o, width)
				titleY := findAuxiliaryLine(card.Lines, title)
				if titleY < 0 || hasAction(card.Targets, "tun.toggle") != tc.supported {
					t.Fatalf("%s width=%d: missing TUN title or incorrect action for %q", language, width, tc.label)
				}
				if width == 36 || width == 37 {
					// The compact list puts both visible values in the same status column.
					terminal := listSearchTarget(t, card.Targets, "terminal.toggle")
					want := proxyLabelColumn(t, ansi.Strip(card.Lines[terminal.Y]), "● "+tr("dashboard.network.on"))
					if x := proxyLabelColumn(t, ansi.Strip(card.Lines[titleY]), tc.label); x != want {
						t.Errorf("%s width=%d: %q starts at column %d, want %d", language, width, tc.label, x, want)
					}
					continue
				}
				titleX := proxyLabelColumn(t, ansi.Strip(card.Lines[titleY]), title)
				row := ansi.Strip(card.Lines[titleY+1])
				start := 0
				if tc.supported {
					start = listSearchTarget(t, card.Targets, "tun.toggle").X
				}
				labelX := start + proxyLabelColumn(t, ansi.Cut(row, start, width), tc.label)
				delta := 2*(labelX-titleX) + ansi.StringWidth(tc.label) - ansi.StringWidth(title)
				if delta < -1 || delta > 1 {
					t.Errorf("%s width=%d: %q at column %d is off-center under %q at column %d", language, width, tc.label, labelX, title, titleX)
				}
			}
		}
	}
}

func TestStandaloneNetworkCardFitsContentsAndKeepsVisualFocusOrder(t *testing.T) {
	actual := false
	for _, locale := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{16, 29, 46, 76} {
			o := dashboardOptions{Snapshot: hostTUNBackend().snapshot, Locale: i18n.New(locale)}
			o.Snapshot.Service = service.Status{Active: true, State: "active"}
			terminal := &o.Snapshot.TerminalProxy
			terminal.State = "off"
			o.Snapshot.TUNActual = &actual
			for _, state := range []string{"unsupported", "pending", "conflict", "error", "on", "disabling"} {
				terminal.State, terminal.Pending, terminal.ActivationCommand = state, true, "source shell-hook"
				for _, tun := range []bool{false, true} {
					o.Snapshot.Capabilities.TUN.Supported, o.Snapshot.TUN, o.Snapshot.TUNError = tun, !actual, strings.Repeat("verbose diagnostic ", 100)
					card := overviewNetworkCard(o, width)
					view := ansi.Strip(strings.Join(card.Lines, "\n"))
					assertCanvas(t, view, width, len(card.Lines))
					assertRegions(t, card.Targets, width, len(card.Lines))
					if strings.TrimSpace(ansi.Strip(card.Lines[len(card.Lines)-2])) == "" || strings.Contains(view, "verbose diagnostic") {
						t.Fatalf("unexpected padding or diagnostic in the standalone card: width=%d state=%s", width, state)
					}
					if hasAction(card.Targets, "terminal.activation") != (state == "pending") {
						t.Fatal("activation command availability did not follow the pending request")
					}
					for i, h := range card.Targets {
						if i > 0 && (h.Y < card.Targets[i-1].Y || h.Y == card.Targets[i-1].Y && h.X <= card.Targets[i-1].X) {
							t.Fatalf("tab order disagrees with the visible order at width %d: %+v", width, card.Targets)
						}
						o.Focus = h.ID
						if !slices.Equal(card.Targets, overviewNetworkCard(o, width).Targets) {
							t.Fatal("focus changed switch geometry")
						}
					}
				}
			}
		}
	}
}

func TestNetworkCardTabVisitsHeaderAndSwitchesInReadingOrder(t *testing.T) {
	for _, size := range [][2]int{{220, 50}, {120, 32}, {40, 16}} {
		b := hostTUNBackend()
		b.snapshot.Service = service.Status{State: "active", Active: true}
		terminal := &b.snapshot.TerminalProxy
		terminal.State, terminal.Pending, terminal.ActivationCommand = "pending", true, "source shell-hook"
		b.snapshot.Capabilities.SystemProxy.Supported = true
		b.snapshot.SystemProxy = app.SystemProxyStatus{Desktop: "GNOME", State: "off", CanEnable: true}
		m := ready(b)
		m.width, m.height = size[0], size[1]
		m.focus = "overview.card.dashboard.overview.network"
		m.layout()
		tab := special(tea.KeyTab)
		back := tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
		m, _ = update(m, special(tea.KeyEnter))
		actions := []string{"network.configure", "terminal.toggle", "terminal.activation", "system.toggle", "tun.toggle"}
		if size[0] == 220 {
			// In columns, every switch is above the optional activation command.
			actions = []string{"network.configure", "terminal.toggle", "system.toggle", "tun.toggle", "terminal.activation"}
		}
		if m.focus != actions[0] {
			t.Fatal("card entry skipped its configuration action")
		}
		for _, key := range []tea.KeyPressMsg{tab, back} {
			if key.Mod == tea.ModShift {
				slices.Reverse(actions)
			}
			for _, want := range actions[1:] {
				m, _ = update(m, key)
				if m.focus != want || m.ports.open || m.form != "" || m.busy {
					t.Fatalf("%dx%d %s focused %q, want %q", size[0], size[1], key.String(), m.focus, want)
				}
				findTarget(t, m, want)
			}
		}
		m.stopRuntime()
	}
}

func TestNetworkToggleFocusFollowsNewObservation(t *testing.T) {
	snapshot := hostTUNBackend().snapshot
	snapshot.TerminalProxy.State = "on"
	snapshot.TerminalProxy.Desired = true
	m := Model{page: "overview", width: 120, height: 32, focus: "terminal.toggle"}
	m.adoptSnapshot(snapshot)
	if m.focus != "terminal.toggle" {
		t.Fatalf("updated terminal switch lost focus: %s", m.focus)
	}
	m.focus = "tun.toggle"
	snapshot.TUN = true
	m.adoptSnapshot(snapshot)
	if m.focus != "tun.toggle" {
		t.Fatalf("updated host TUN switch lost focus: %s", m.focus)
	}
	snapshot.Capabilities.TUN.Supported = false
	m.adoptSnapshot(snapshot)
	if m.focus != "network.configure" {
		t.Fatalf("unavailable switch stole focus from the TUN row: %s", m.focus)
	}
}

func TestNetworkTerminalShowsSavedChoiceBeforeShellAcknowledges(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		o := dashboardOptions{Snapshot: hostTUNBackend().snapshot, Locale: i18n.New(language)}
		o.Snapshot.Service.Active = true
		for _, tc := range []struct {
			state            string
			desired, applied bool
			label            string
		}{
			{"enabling", true, false, "dashboard.network.on"},
			{"on", true, true, "dashboard.network.on"},
			{"disabling", false, true, "dashboard.network.off"},
			{"off", false, false, "dashboard.network.off"},
		} {
			terminal := &o.Snapshot.TerminalProxy
			terminal.State, terminal.Desired, terminal.Applied = tc.state, tc.desired, tc.applied
			sw := o.terminalSwitch()
			card := overviewNetworkCard(o, 80)
			hit := listSearchTarget(t, card.Targets, "terminal.toggle")
			face := ansi.Cut(ansi.Strip(card.Lines[hit.Y]), hit.X, hit.X+hit.W)
			if want, ok := sw.Intent(); !ok || want == tc.desired || !strings.Contains(face, o.Locale.T(tc.label)) {
				t.Errorf("%s: incorrect switch for saved choice %t", tc.state, tc.desired)
			}
		}
	}
}

func TestOverviewTerminalControlsCenteredUnderTitle(t *testing.T) {
	for _, language := range []string{i18n.Chinese, i18n.English} {
		o := dashboardOptions{Locale: i18n.New(language)}
		o.Snapshot.Installed, o.Snapshot.Service.Active = true, true
		title := o.Locale.T("terminal.title")
		for _, tc := range []struct {
			state, id, label string
			rowBelowTitle    int
		}{
			{"on", "terminal.toggle", "● " + o.Locale.T("dashboard.network.on"), 1},
			{"off", "terminal.toggle", "○ " + o.Locale.T("dashboard.network.off"), 1},
			{"pending", "terminal.toggle", "◌ " + o.Locale.T("dashboard.network.pending"), 1},
			{"pending", "terminal.activation", o.Locale.T("dashboard.network.activationCommand"), 2},
		} {
			terminal := &o.Snapshot.TerminalProxy
			terminal.State, terminal.Pending, terminal.ActivationCommand = tc.state, tc.state == "pending", "source shell-hook"
			// The narrow cards stack every field. The wider cards put each setting in its own column.
			for _, width := range []int{27, 28, 80, 82} {
				for _, focus := range []string{"", tc.id} {
					o.Focus = focus
					card := overviewNetworkCard(o, width)
					hit := listSearchTarget(t, card.Targets, tc.id)
					titleX := proxyLabelColumn(t, ansi.Strip(card.Lines[hit.Y-tc.rowBelowTitle]), title)
					labelX := proxyLabelColumn(t, ansi.Strip(card.Lines[hit.Y]), tc.label)
					labelWidth := ansi.StringWidth(tc.label)
					if labelX < hit.X || labelX+labelWidth > hit.X+hit.W {
						t.Fatalf("visible %q falls outside its click target %+v", tc.label, hit)
					}
					delta := 2*(labelX-titleX) + labelWidth - ansi.StringWidth(title)
					if delta < -1 || delta > 1 {
						t.Errorf("%s %s width=%d focus=%q: %q at column %d is off-center under %q at column %d", language, tc.state, width, focus, tc.label, labelX, title, titleX)
					}
				}
			}
		}
	}
}

func TestNetworkSwitchCanReversePendingShellRequest(t *testing.T) {
	o := dashboardOptions{Snapshot: hostTUNBackend().snapshot}
	o.Snapshot.Service.Active = true
	terminal := &o.Snapshot.TerminalProxy
	terminal.State, terminal.Applied = "disabling", true
	card := overviewNetworkCard(o, 46)
	if !hasAction(card.Targets, "terminal.toggle") || o.terminalSwitch().On {
		t.Fatal("a pending off request must allow the user to request on again")
	}
	terminal.State, terminal.Applied, terminal.Pending, terminal.ActivationCommand = "off", false, true, "source shell-hook"
	if hasAction(overviewNetworkCard(o, 46).Targets, "terminal.activation") {
		t.Fatal("an off request waiting in a shell ticket must not offer first-time activation")
	}
}

func TestPortsDetailsShowFreshAddressesAndKeepControllerCredentialsPrivate(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		t.Run(language, func(t *testing.T) {
			m := Model{locale: i18n.New(language), ports: newPortsState(), snapshot: app.Snapshot{
				Installed: true, MixedPort: 17890,
				Controller: "http://private-user:private-password@[::1]:19191/private-path?token=private-token#private-fragment",
			}}
			m.ports.kind, m.ports.step = "control", "edit"
			m.ports.current = app.RuntimeSettings{MixedPort: 18080, ControllerPort: 19090, ControllerHost: "::1"}
			m.initAccessDraft()
			doc, _, _ := m.portsDocument(80)
			plain := ansi.Strip(strings.Join(doc.lines, "\n"))
			for _, want := range []string{"[::1]:19090", m.tr("access.secret")} {
				if !strings.Contains(plain, want) {
					t.Fatalf("freshly loaded endpoint %q missing from settings: %s", want, plain)
				}
			}
			for _, hidden := range []string{"127.0.0.1:17890", "127.0.0.1:18888", "[::1]:19191", "[::1]:19999", "private-user", "private-password", "private-path", "private-token", "private-fragment"} {
				if strings.Contains(plain, hidden) {
					t.Fatalf("settings showed stale/proposed endpoint or leaked %q: %s", hidden, plain)
				}
			}
		})
	}
}

// A saved shell request and the foreground command producing it are distinct.
// While the command runs the switch cannot be reversed, including by mouse.
func TestOverviewTerminalSwitchWaitsForReadbackAndRejectsRepeatedInput(t *testing.T) {
	b := &terminalBackend{fakeBackend: hostTUNBackend()}
	b.snapshot.Service = service.Status{State: "active", Active: true}
	b.snapshot.TerminalProxy.State = "off"
	m := ready(b.fakeBackend)
	m.backend = b
	defer m.stopRuntime()
	m.focus, m.width, m.height = "terminal.toggle", 160, 45
	m.layout()
	initial := findTarget(t, m, m.focus)
	m, cmd := update(m, tea.MouseClickMsg{X: initial.X, Y: initial.Y, Button: tea.MouseLeft})
	s := m.navigationOptions().terminalSwitch()
	if !m.busy || s.Enabled() || !s.Pending || s.On || b.calls != 0 || hasAction(m.targets, "terminal.toggle") {
		t.Fatal("in-flight switch advertised an applied value or remained clickable")
	}
	repeat := special(tea.KeyEnter)
	repeat.IsRepeat = true
	id := m.id
	m, _ = update(m, repeat)
	if m.id != id || m.activate("terminal.toggle") != nil {
		t.Fatal("in-flight switch accepted another activation")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	s = m.navigationOptions().terminalSwitch()
	if b.calls != 1 || m.busy || !s.Enabled() || !s.On || s.Pending || s.Message != "◌ "+m.tr("dashboard.network.pending") {
		t.Fatal("observed shell activation requirement was lost or presented as applied")
	}
	m, _ = update(m, repeat)
	if m.busy || m.id != id {
		t.Fatal("held key reversed the saved request after completion")
	}
}

func TestNetworkSwitchesShowUnknownAfterActionReadbackFails(t *testing.T) {
	for _, id := range []string{"terminal.toggle", "tun.toggle"} {
		t.Run(id, func(t *testing.T) {
			b := &terminalBackend{fakeBackend: hostTUNBackend()}
			b.snapshot.Service = service.Status{State: "active", Active: true}
			b.snapshot.TerminalProxy.State = "off"
			b.snapshot.TUN = true
			m := ready(b.fakeBackend)
			defer m.stopRuntime()
			m.backend = b
			m.focus = id
			m.width, m.height = 120, 32
			m.layout()
			cmd := m.activate(id)
			b.snapshotErr = errors.New("fixture readback unavailable")
			m, _ = update(m, actionCmd(t, cmd)())
			s, _ := m.navigationOptions().overviewSwitch(id)
			if s.Enabled() || s.Message != m.tr("dashboard.status.unknown") || m.failure == "" || m.activate(id) != nil {
				t.Fatal("failed readback presented the earlier value as confirmed")
			}
			b.snapshotErr = nil
			m.adoptSnapshot(b.snapshot)
			s, _ = m.navigationOptions().overviewSwitch(id)
			if !s.Enabled() {
				t.Fatal("successful observation did not restore the switch")
			}
		})
	}
}
