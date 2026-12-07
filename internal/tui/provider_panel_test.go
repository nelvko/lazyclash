package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/internal/providers"
)

type panelProvidersBackend struct {
	*fakeBackend
	proxies       []controller.ProxyProvider
	rules         []controller.RuleProvider
	updates       map[string]int
	snapshotReads int
	update        func(context.Context, string) error
}

func (b *panelProvidersBackend) ProxyProviders(ctx context.Context) (app.ProxyProviderSnapshot, error) {
	return app.ProxyProviderSnapshot{State: "ready", Providers: b.proxies, ObservedAt: time.Now()}, ctx.Err()
}
func (b *panelProvidersBackend) UpdateProxyProvider(ctx context.Context, name string) error {
	b.updates[name]++
	if b.update != nil {
		return b.update(ctx, name)
	}
	return ctx.Err()
}
func (b *panelProvidersBackend) RuleProviders(ctx context.Context) (app.RuleProviderSnapshot, error) {
	return app.RuleProviderSnapshot{State: "ready", Providers: b.rules, ObservedAt: time.Now()}, ctx.Err()
}
func (b *panelProvidersBackend) UpdateRuleProvider(ctx context.Context, name string) error {
	b.updates["rule:"+name]++
	return ctx.Err()
}
func (b *panelProvidersBackend) Snapshot(ctx context.Context) (app.Snapshot, error) {
	b.snapshotReads++
	return b.fakeBackend.Snapshot(ctx)
}

func TestProviderEntryRequiresAnActiveCore(t *testing.T) {
	for _, kind := range []providers.Kind{providers.Proxies, providers.Rules} {
		for _, installed := range []bool{false, true} {
			m := headerModel(string(kind), 120, 32)
			id := string(kind) + ".providers"
			hit := findTarget(t, m, id)
			m.snapshot.Installed = installed
			m.snapshot.Service.State, m.snapshot.Service.Active = "inactive", false
			m.layout()
			if m.pageHeader().enabled(id) || hasAction(m.targets, id) || hasAction(m.focusTargets(), id) {
				t.Fatalf("offline %s entry remained active", kind)
			}
			m, _ = click(m, hit)
			if cmd := m.activate(id); cmd != nil || m.providersOpen {
				t.Fatalf("offline %s entry opened its modal", kind)
			}
			m.snapshot.Installed = true
			m.snapshot.Service.State, m.snapshot.Service.Active = "active", true
			m.snapshot.APIError = "independent proxy directory error"
			m.layout()
			if !m.pageHeader().enabled(id) || !hasAction(m.targets, id) || m.activate(id) == nil || !m.providersOpen {
				t.Fatalf("running core blocked its separate %s provider API", kind)
			}
			m.providers.Stop()
		}
	}
}

func proxyProviderPanelModel(t *testing.T) (Model, *panelProvidersBackend) {
	t.Helper()
	m, original := proxiesModel(t, 160, 45)
	b := &panelProvidersBackend{fakeBackend: original.fakeBackend, updates: make(map[string]int),
		rules: []controller.RuleProvider{{Name: "rule-source", Type: "Rule", VehicleType: "HTTP", Behavior: "Domain", Format: "yaml", RuleCount: 99}}}
	for index, vehicle := range []string{"HTTP", "HTTP", "HTTP", "HTTP", "File", "Inline", "Compatible", "Future"} {
		b.proxies = append(b.proxies, controller.ProxyProvider{Name: fmt.Sprintf("proxy-%d-中文", index), Type: "Proxy", VehicleType: vehicle, ProxyCount: index + 1})
	}
	m.backend = b
	request := m.openProviders(providers.Proxies)
	if request == nil {
		t.Fatal("opening proxy providers did not request metadata")
	}
	m.updateProviders(request())
	m.layout()
	t.Cleanup(m.providers.Stop)
	t.Cleanup(m.stopRuntime)
	return m, b
}

func TestProxyProviderPanelUpdatesOnlyExternalSourcesAndSynchronizesMainList(t *testing.T) {
	m, b := proxyProviderPanelModel(t)
	failed := b.proxies[1].Name
	b.update = func(ctx context.Context, name string) error {
		if name == failed {
			return errors.New("fixture download failed")
		}
		b.snapshot.Groups = []controller.Group{{Name: "UPDATED", Type: "Selector", Now: "fresh-node", All: []string{"fresh-node"}}}
		b.snapshot.Proxies = map[string]controller.Proxy{"fresh-node": {Name: "fresh-node", Type: "Shadowsocks"}}
		for index := range b.proxies {
			if b.proxies[index].Name == name {
				b.proxies[index].ProxyCount++
			}
		}
		return ctx.Err()
	}
	m.focus = "providers.all"
	commands, _ := m.handleKey(special(tea.KeyEnter))
	if duplicate, _ := m.handleKey(special(tea.KeyEnter)); duplicate != nil {
		t.Fatal("duplicate update-all enqueued more work")
	}
	messages := providerMessages(commands)
	if len(messages) != 3 {
		t.Fatal("the initial batch exceeded the shared worker limit")
	}
	for len(messages) > 0 {
		message := messages[0]
		messages = messages[1:]
		switch result := message.(type) {
		case providers.UpdateResult:
			messages = append(messages, providerMessages(m.updateProviders(result))...)
		case providers.ReadResult:
			m.updateProviders(result)
		case coreStatusMsg:
			m, _ = update(m, result)
		}
	}
	m.layout()
	if len(b.updates) != 5 || b.snapshotReads != 5 || !strings.Contains(ansi.Strip(m.screen), "fixture download failed") {
		t.Fatalf("wrong provider mutations or missing main-list synchronization: updates=%v reads=%d", b.updates, b.snapshotReads)
	}
	for _, provider := range b.proxies[5:] {
		if b.updates[provider.Name] != 0 || hasAction(m.targets, "provider.update."+provider.Name) {
			t.Fatalf("non-external provider remained updateable: %+v", provider)
		}
	}
	if len(m.snapshot.Groups) != 1 || m.snapshot.Groups[0].Name != "UPDATED" || m.snapshot.Proxies["fresh-node"].Name != "fresh-node" {
		t.Fatal("provider updates did not automatically replace the underlying proxy list")
	}
}

func TestProxyProviderPanelOwnsInputAndRestoresUnderlyingPage(t *testing.T) {
	m, _ := proxyProviderPanelModel(t)
	focus, page, scroll := m.focus, m.page, m.scroll
	for _, input := range []tea.KeyPressMsg{key("1"), key("2"), key("r"), ctrlT(), key("?"), key("？"), special(tea.KeyLeft)} {
		m, _ = update(m, input)
	}
	if m.page != page || m.scroll != scroll || m.focus != focus || !m.providersOpen || m.keyHints.generation != 0 || m.busy {
		t.Fatal("provider modal leaked navigation or service controls to its page")
	}
	m, _ = update(m, key("/"))
	m, _ = update(m, tea.PasteMsg{Content: "Compatible"})
	if !hasAction(m.targets, "provider.row.proxy-6-中文") || hasAction(m.targets, "provider.row.proxy-0-中文") {
		t.Fatal("shared provider search failed to match proxy metadata")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if _, editing := m.providers.Input(); !m.providersOpen || editing {
		t.Fatal("Escape while editing did not remain in the provider panel")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.providersOpen || m.focus != "proxies.providers" || m.page != page || m.scroll != scroll {
		t.Fatal("closing proxy providers did not restore its page opener")
	}
}

func TestProxyProviderSearchKeepsInputWhenUnderlyingGroupDisappears(t *testing.T) {
	m, _ := proxyProviderPanelModel(t)
	m.closeProviders()
	m.focus = "node.0.0"
	m.layout()
	m, _ = update(m, key("o"))
	if m.proxies.ActiveGroup != "AUTO" || len(m.proxies.History) != 1 {
		t.Fatal("fixture did not enter the nested group")
	}
	request := m.openProviders(providers.Proxies)
	m, _ = update(m, request())
	m, _ = update(m, key("/"))
	m, _ = update(m, key("p"))

	snapshot := m.snapshot
	snapshot.Groups = slices.DeleteFunc(slices.Clone(snapshot.Groups), func(g controller.Group) bool { return g.Name == "AUTO" })
	delete(snapshot.Proxies, "AUTO")
	m, _ = update(m, coreStatusMsg{generation: m.statusGeneration, snapshot: snapshot})
	m, _ = update(m, key("r"))
	input, editing := m.providers.Input()
	if !m.providersOpen || !editing || m.focus != "providers.search" || input.Value() != "pr" {
		t.Fatalf("background refresh interrupted the editor: focus=%s editing=%t query=%q", m.focus, editing, input.Value())
	}
	if m.proxies.ActiveGroup != "PROXY" || len(m.proxies.History) != 0 {
		t.Fatal("the underlying proxy page did not return to the available parent")
	}
	m, _ = update(m, special(tea.KeyEscape))
	m, _ = update(m, special(tea.KeyEscape))
	if m.providersOpen || m.focus != "proxies.providers" || !hasAction(m.targets, "group.0") {
		t.Fatalf("closing the panel did not return to its opener in the repaired page: focus=%s", m.focus)
	}
}

func TestProxyProviderCompletionObservesCoreAfterPanelCloses(t *testing.T) {
	for _, outcome := range []string{"success", "cancelled after write", "error after write"} {
		t.Run(outcome, func(t *testing.T) {
			m, b := proxyProviderPanelModel(t)
			b.update = func(ctx context.Context, _ string) error {
				// A network failure or cancellation does not prove PUT was rolled
				// back. Model an accepted mutation with an uncertain response.
				b.snapshot.Groups = []controller.Group{{Name: "AFTER-CLOSE", Type: "Selector", All: []string{"DIRECT"}, Now: "DIRECT"}}
				switch outcome {
				case "cancelled after write":
					return context.Canceled
				case "error after write":
					return errors.New("connection closed after update")
				}
				return nil
			}
			m.focus = "provider.update." + b.proxies[0].Name
			updateProvider, _ := m.handleKey(special(tea.KeyEnter))
			result := updateProvider()
			m.closeProviders()
			command := m.updateProviders(result)
			if command == nil || m.providersOpen || len(m.providers.Controls()) != 0 {
				t.Fatal("closed panel dropped the core observation or restored its rows")
			}
			m, _ = update(m, command())
			if b.snapshotReads != 1 || len(m.snapshot.Groups) != 1 || m.snapshot.Groups[0].Name != "AFTER-CLOSE" {
				t.Fatal("accepted provider mutation was not observed after closing")
			}
			m.stopCoreStatus()
		})
	}
}

func TestProxyProviderPartialBatchObservesSuccessBeforeDeparture(t *testing.T) {
	m, b := proxyProviderPanelModel(t)
	b.update = func(context.Context, string) error {
		b.snapshot.Groups = []controller.Group{{Name: "PARTIAL", Type: "Selector", All: []string{"DIRECT"}, Now: "DIRECT"}}
		return nil
	}
	m.focus = "provider.update." + b.proxies[0].Name
	first, _ := m.handleKey(special(tea.KeyEnter))
	m.focus = "provider.update." + b.proxies[1].Name
	second, _ := m.handleKey(special(tea.KeyEnter))
	if first == nil || second == nil {
		t.Fatal("fixture did not start two independent sources")
	}
	observations := providerMessages(m.updateProviders(first()))
	if b.snapshotReads != 1 {
		t.Fatal("first success waited for the entire batch before observing the core")
	}
	m.closeProviders()
	for _, message := range observations {
		if result, ok := message.(coreStatusMsg); ok {
			m, _ = update(m, result)
		}
	}
	if len(m.snapshot.Groups) != 1 || m.snapshot.Groups[0].Name != "PARTIAL" || m.providersOpen {
		t.Fatal("departing during a partial batch lost the successful provider's changes")
	}
	m.stopCoreStatus()
}
