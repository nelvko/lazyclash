package providers

import (
	"context"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type Kind string

const (
	Rules   Kind = "rules"
	Proxies Kind = "proxies"
)

type ruleProviderBackend interface {
	RuleProviders(context.Context) (app.RuleProviderSnapshot, error)
	UpdateRuleProvider(context.Context, string) error
}

type proxyProviderBackend interface {
	ProxyProviders(context.Context) (app.ProxyProviderSnapshot, error)
	UpdateProxyProvider(context.Context, string) error
}

// Source identifies the core state that supplied the panel's data.
type Source struct {
	Generation, Profile, Version string
	PID                          int
}

// Access contains the use cases available for one provider kind.
type Access struct {
	read   func(context.Context) (snapshot, error)
	update func(context.Context, string) error
}

func AccessFor(backend any, kind Kind) Access {
	if kind == Proxies {
		b, ok := backend.(proxyProviderBackend)
		if !ok {
			return Access{}
		}
		return Access{
			read: func(ctx context.Context) (snapshot, error) {
				snapshot, err := b.ProxyProviders(ctx)
				return proxyProviderSnapshot(snapshot), err
			},
			update: b.UpdateProxyProvider,
		}
	}
	b, ok := backend.(ruleProviderBackend)
	if !ok {
		return Access{}
	}
	return Access{
		read: func(ctx context.Context) (snapshot, error) {
			snapshot, err := b.RuleProviders(ctx)
			return ruleProviderSnapshot(snapshot), err
		},
		update: b.UpdateRuleProvider,
	}
}

func (a Access) Available() bool { return a.read != nil }

// row is presentation metadata shared by both provider kinds. Raw
// provider payloads, URLs and node credentials never enter the panel.
type row struct {
	Name, Type, VehicleType, Behavior, Format string
	Count                                     int
	UpdatedAt                                 time.Time
	updateable                                bool
}

type snapshot struct {
	State      string
	Providers  []row
	Error      string
	Diagnostic error
}

func ruleProviderSnapshot(raw app.RuleProviderSnapshot) snapshot {
	s := snapshot{State: raw.State, Error: raw.Error, Diagnostic: raw.Diagnostic}
	for _, p := range raw.Providers {
		s.Providers = append(s.Providers, row{Name: p.Name, Type: p.Type, VehicleType: p.VehicleType,
			Behavior: p.Behavior, Format: p.Format, Count: p.RuleCount, UpdatedAt: p.UpdatedAt,
			updateable: !strings.EqualFold(p.VehicleType, "Inline")})
	}
	return s
}

func proxyProviderSnapshot(raw app.ProxyProviderSnapshot) snapshot {
	s := snapshot{State: raw.State, Error: raw.Error, Diagnostic: raw.Diagnostic}
	for _, p := range raw.Providers {
		s.Providers = append(s.Providers, row{Name: p.Name, Type: p.Type, VehicleType: p.VehicleType,
			Count: p.ProxyCount, UpdatedAt: p.UpdatedAt,
			updateable: strings.EqualFold(p.Type, "Proxy") && (strings.EqualFold(p.VehicleType, "HTTP") || strings.EqualFold(p.VehicleType, "File"))})
	}
	return s
}

type rowUpdate struct {
	id     uint64
	state  string
	err    error
	cancel context.CancelFunc
}

type Model struct {
	kind                        Kind
	source                      Source
	snapshot                    snapshot
	search                      textinput.Model
	selected                    string
	selectedIndex               int
	viewport                    viewport.Model
	controls, rowTargets        []layout.Region
	bounds, bodyBounds          layout.Region
	editing, active, pending    bool
	received                    bool
	generation, request, nextID uint64
	cancel                      context.CancelFunc
	err                         error
	updates                     map[string]rowUpdate
	queue                       []string
}

type ReadResult struct {
	kind                Kind
	source              Source
	generation, request uint64
	snapshot            snapshot
	err                 error
}

type Poll struct {
	kind                Kind
	source              Source
	generation, request uint64
}

type UpdateResult struct {
	Kind               Kind
	Source             Source
	generation, update uint64
	name               string
	err                error
}

func New() Model {
	search := components.NewSearchInput("", 512, theme.InputBackground)
	return Model{kind: Rules, search: search, viewport: viewport.New(), updates: make(map[string]rowUpdate)}
}

func (p *Model) hasControl(id string) bool {
	for _, hit := range p.controls {
		if hit.ID == id {
			return true
		}
	}
	return false
}

func (p *Model) Stop() {
	if !p.active && !p.pending && !p.editing && p.cancel == nil && len(p.queue) == 0 && len(p.updates) == 0 {
		return
	}
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
	for _, update := range p.updates {
		if update.cancel != nil {
			update.cancel()
		}
	}
	if p.active || p.pending || len(p.queue) > 0 || p.running() > 0 {
		p.generation++
	}
	p.active, p.pending, p.editing = false, false, false
	p.search.Blur()
	p.updates, p.queue = make(map[string]rowUpdate), nil
}

func (p Model) running() int {
	count := 0
	for _, update := range p.updates {
		if update.state == "updating" {
			count++
		}
	}
	return count
}

// Open retains the previous query and selection when reopening the same kind.
func (p *Model) Open(kind Kind) {
	p.Stop()
	if p.kind != kind {
		p.search.Reset()
		p.selected, p.selectedIndex = "", 0
	}
	p.kind = kind
	p.viewport.GotoTop()
}

func (p *Model) Close() {
	p.Stop()
	p.controls, p.rowTargets = nil, nil
}

func (p Model) Kind() Kind { return p.kind }

func (p Model) Controls() []layout.Region { return p.controls }

func (p Model) Input() (textinput.Model, bool) { return p.search, p.editing }

// Frame carries the shell inputs for one interaction. Model keeps the local
// search and requests, while the caller applies changes to focus and visibility.
type Frame struct {
	*Model
	Context                  context.Context
	Source                   Source
	Access                   Access
	Locale                   i18n.Localizer
	Focus, Hover             string
	Visible, Disabled, Plain bool

	CloseRequested bool
}

func (m *Frame) tr(key string, args ...any) string { return m.Locale.T(key, args...) }

func (m *Frame) localizeError(err error) string { return layout.Clean(m.Locale.Error(err)) }

func (m *Frame) title() string { return m.tr("providers.title." + string(m.kind)) }

func (m *Frame) searchPlaceholder() string { return m.tr("providers.search." + string(m.kind)) }
