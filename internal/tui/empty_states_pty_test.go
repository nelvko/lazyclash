package tui

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/providers"
)

// This opt-in fixture renders explicit, isolated observations in the real Tea
// program. It never runs page commands or contacts a core. n selects the next
// fixture observation; q exits. Ordinary app interactions are tested elsewhere.
func TestEmptyStatesPTYFixture(t *testing.T) {
	report := os.Getenv("LAZYCLASH_EMPTY_PTY_REPORT")
	if report == "" {
		t.Skip("explicit empty-state PTY report path required")
	}
	backend := &emptyStatesPTYBackend{rulesPTYBackend: newRulesPTYBackend(20)}
	fixture := emptyStatesPTYModel{backend: backend, language: os.Getenv("LAZYCLASH_EMPTY_PTY_LANGUAGE"), report: report, width: 80, height: 24}
	fixture.selectCase()
	if _, err := tea.NewProgram(fixture, tea.WithoutSignalHandler()).Run(); err != nil {
		t.Fatal(err)
	}
	calls := map[string]int64{"rules_reads": backend.queries.Load(), "service_changes": backend.controls.Load(), "modes": backend.modes.Load(), "selections": backend.selections.Load()}
	data, err := json.Marshal(calls)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(report+".calls.json", data, 0600); err != nil {
		t.Fatal(err)
	}
}

type emptyStatesPTYBackend struct {
	*rulesPTYBackend
	providerSnapshot app.RuleProviderSnapshot
	providerError    error
}

func (b *emptyStatesPTYBackend) RuleProviders(ctx context.Context) (app.RuleProviderSnapshot, error) {
	return b.providerSnapshot, b.providerError
}
func (b *emptyStatesPTYBackend) UpdateRuleProvider(ctx context.Context, _ string) error {
	return ctx.Err()
}

type emptyStatesPTYCase struct{ page, state, title string }

func emptyStatesPTYCases() []emptyStatesPTYCase {
	var cases []emptyStatesPTYCase
	for _, page := range []string{"rules", "connections", "logs", "proxies"} {
		for _, state := range []string{"empty", "filtered", "stopped", "failed"} {
			cases = append(cases, emptyStatesPTYCase{page: page, state: state})
		}
	}
	cases = append(cases,
		emptyStatesPTYCase{page: "providers", state: "empty", title: "providers.none.rules"},
		emptyStatesPTYCase{page: "providers", state: "filtered", title: "providers.no_matches.rules"},
		emptyStatesPTYCase{page: "providers", state: "stopped", title: "providers.core_idle.rules"},
		emptyStatesPTYCase{page: "providers", state: "failed", title: "empty.providers.read_failed"},
		emptyStatesPTYCase{page: "profiles", state: "empty", title: "empty.profiles.none"},
		emptyStatesPTYCase{page: "profiles", state: "failed", title: "profiles.unavailable"})
	for _, page := range []string{"rules", "connections", "logs", "proxies"} {
		cases = append(cases, emptyStatesPTYCase{page: page, state: "initial-failed", title: "empty.read_failed"})
	}
	return cases
}

type emptyStatesPTYModel struct {
	model          Model
	backend        *emptyStatesPTYBackend
	language       string
	report         string
	index          int
	width, height  int
	fixtureFailure error
}

func (f emptyStatesPTYModel) Init() tea.Cmd  { return nil }
func (f emptyStatesPTYModel) View() tea.View { return f.model.View() }
func (f emptyStatesPTYModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		f.width, f.height = msg.Width, msg.Height
		f.selectCase()
	case tea.KeyPressMsg:
		switch msg.String() {
		case "q", "ctrl+c":
			return f, tea.Quit
		case "n":
			f.index = (f.index + 1) % len(emptyStatesPTYCases())
			f.selectCase()
		}
	}
	if f.fixtureFailure != nil {
		return f, tea.Quit
	}
	return f, nil
}

func (f *emptyStatesPTYModel) selectCase() {
	c := emptyStatesPTYCases()[f.index]
	m := newTestModel(context.Background(), f.backend, f.language)
	m.snapshot, m.snapshotReady, m.busy, m.job = f.backend.snapshot, true, false, ""
	m.message, m.failure, m.notification.items = "", "", nil
	m.logoIntro.used, m.width, m.height, m.page, m.focus = true, f.width, f.height, c.page, "content"
	m.wizard = newWizard()
	m.runtime.received, m.runtime.snapshot = true, liveRuntime()
	m.rules.Active, m.rules.Received = true, true
	m.rules.Snapshot = app.RuleSnapshot{State: "ready"}
	m.runtime.active = true
	m.logs.Connected(time.Now())
	if c.page == "proxies" && c.state == "empty" {
		m.snapshot.Groups = nil
	}
	if c.state == "filtered" {
		m.rules.Snapshot.Rules = []controller.Rule{{Index: 0, Type: "Domain", Payload: "fixture.example.invalid", Proxy: "DIRECT", Size: -1}}
		m.rules.Search.SetValue("missing")
		m.runtime.snapshot.Connections.Connections = []controller.Connection{fixtureConnection("fixture", "fixture.example.invalid", 1)}
		m.connections.search.SetValue("missing")
		m.logs.Append(controller.LogEntry{Level: "info", Message: "fixture retained event"})
		setLogQuery(&m, "missing")
		m.snapshot.Groups = []controller.Group{{Name: "Fixture group", Type: "Selector", Now: "DIRECT", All: []string{"DIRECT"}}}
	}
	if c.state == "stopped" {
		m.snapshot.Service.State, m.snapshot.Service.Active = "inactive", false
		m.runtime.snapshot.State, m.runtime.snapshot.Connections = "stopped", nil
		m.rules.Snapshot.State = "stopped"
	}
	if c.state == "failed" {
		m.rules.Snapshot.State, m.rules.Err = "unavailable", errors.New("Fixture rule source unavailable")
		m.runtime.snapshot.Connections, m.runtime.snapshot.ConnectionsError = nil, "Fixture connection source unavailable"
		m.logs.StartReconnect(errors.New("Fixture log source unavailable"))
		m.snapshot.APIError = "Fixture proxy source unavailable"
	}
	if c.state == "initial-failed" {
		m.snapshotReady, m.busy, m.failure = false, false, "Fixture initial snapshot unavailable"
		m.runtime.received, m.rules.Received, m.runtime.active = false, false, false
	}
	if c.page == "providers" {
		m.page = "rules"
		m.providersOpen = true
		m.providers.Open(providers.Rules)
		f.backend.providerSnapshot, f.backend.providerError = app.RuleProviderSnapshot{State: "ready"}, nil
		switch c.state {
		case "filtered":
			f.backend.providerSnapshot.Providers = []controller.RuleProvider{{Name: "Fixture provider", Type: "Rule", VehicleType: "HTTP"}}
		case "stopped":
			f.backend.providerSnapshot.State = "stopped"
		case "failed":
			f.backend.providerError = errors.New("Fixture provider source unavailable")
		}
		m.updateProviders(m.providerFrame().Sync()())
		if c.state == "filtered" {
			m.layout()
			m.handleKey(key("/"))
			m.forwardTextInput(tea.PasteMsg{Content: "missing"})
			m.handleKey(special(tea.KeyEnter))
		}
	}
	if c.page == "profiles" && c.state == "failed" {
		m.snapshotReady = false
	}
	if c.page != "providers" {
		m.enterContent()
	}
	if c.page == "proxies" && c.state == "filtered" {
		m.focusProxySearch()
		m.proxies.Search.SetValue("missing")
		m.proxySearchKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	}
	m.layout()
	if c.title == "" {
		var state components.EmptyStateOptions
		switch c.page {
		case "rules":
			state = m.rulesView().EmptyState()
		case "connections":
			state = m.connectionsEmptyState()
		case "logs":
			state = m.logs.EmptyState(m.logViewport())
		case "proxies":
			switch c.state {
			case "empty":
				state.Title = m.tr("proxies.no_groups")
			case "stopped":
				state.Title = m.tr("proxies.core_idle")
			case "filtered":
				state.Title = m.tr("proxies.search_no_match")
			case "failed":
				state.Title = m.tr("empty.proxies.failed")
			}
		}
		c.title = state.Title
	} else {
		c.title = m.tr(c.title)
	}
	metadata := map[string]any{"index": f.index, "total": len(emptyStatesPTYCases()), "page": c.page, "state": c.state, "title": c.title, "width": f.width, "height": f.height, "targets": m.targets}
	data, err := json.Marshal(metadata)
	if err == nil {
		err = os.MkdirAll(filepath.Dir(f.report), 0700)
	}
	if err == nil {
		err = os.WriteFile(f.report, data, 0600)
	}
	f.model, f.fixtureFailure = m, err
}
