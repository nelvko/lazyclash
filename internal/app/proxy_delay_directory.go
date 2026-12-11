package app

import (
	"encoding/json"
	"maps"
	"sync"
	"time"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

// ProxyDelaySource ties a proxy directory to the process and configuration that
// supplied it. Revision advances on in-process reloads, including rollbacks.
type ProxyDelaySource struct {
	Installation, Generation string
	PID                      int
	Started, Revision        uint64
}

type ProxyDelayKey struct {
	Source                ProxyDelaySource
	Name, Provider, Route string
	URL                   string
	Timeout               time.Duration
}

type ProxyDelayTarget struct {
	Group, Name string
	key         ProxyDelayKey
	path        []proxyDelayHop
	submittedAt time.Time
}

func (t ProxyDelayTarget) Key() ProxyDelayKey { return t.key }

type proxyDelayScope struct{ kind, name string }

type proxyDelayRevision struct {
	version uint64
	changes int
}

type proxyDelayMutations struct {
	mu      sync.Mutex
	sources map[proxyDelayScope]proxyDelayRevision
}

var proxyDelayCore = proxyDelayScope{}

// Changes hold no scheduler or application locks while the core is doing I/O.
func (a *App) beginProxyDelayChange(scope proxyDelayScope) func() {
	m := &a.proxyDelayMutations
	advance := func(delta int) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.sources == nil {
			m.sources = make(map[proxyDelayScope]proxyDelayRevision)
		}
		if scope == proxyDelayCore && delta > 0 {
			for key, revision := range m.sources {
				if key != proxyDelayCore && revision.changes == 0 {
					delete(m.sources, key)
				}
			}
		}
		revision := m.sources[scope]
		revision.version++
		revision.changes += delta
		m.sources[scope] = revision
	}
	advance(1)
	return func() { advance(-1) }
}

func (a *App) proxyDelayRevisions() map[proxyDelayScope]proxyDelayRevision {
	m := &a.proxyDelayMutations
	m.mu.Lock()
	defer m.mu.Unlock()
	return maps.Clone(m.sources)
}

type proxyDelayHop struct {
	Name, Provider, ID string
	Now, Dialer        string
	Updated            time.Time
	Reference          bool
	ProviderRevision   uint64
	SelectionRevision  uint64
}

// ProxyDelayDirectory resolves route identities once per authoritative snapshot.
// Group preserves the order of the controller's direct members.
type ProxyDelayDirectory struct {
	groups map[string][]ProxyDelayTarget
	rows   map[string]map[string]ProxyDelayTarget
	keys   map[ProxyDelayKey]bool
}

func NewProxyDelayDirectory(snapshot Snapshot) *ProxyDelayDirectory {
	d := &ProxyDelayDirectory{}
	source, revisions := snapshot.ProxyDelaySource, snapshot.proxyDelayRevisions
	delayURL := snapshot.ClientSettings.DelayURL()
	if snapshot.ProxyMembersDiagnostic != nil || snapshot.proxyDelayPartial || revisions[proxyDelayCore].changes > 0 ||
		source.Installation != "" && (source.Generation != snapshot.Generation || source.PID != snapshot.Service.PID || source.Started != snapshot.Service.StartTimestampMonotonic) {
		return d
	}
	d.groups = make(map[string][]ProxyDelayTarget, len(snapshot.Groups))
	d.rows = make(map[string]map[string]ProxyDelayTarget, len(snapshot.Groups))
	d.keys = make(map[ProxyDelayKey]bool)
	groups := make(map[string]controller.Group, len(snapshot.Groups))
	members := make(map[string]map[string]bool, len(snapshot.Groups))
	for _, group := range snapshot.Groups {
		groups[group.Name] = group
		members[group.Name] = make(map[string]bool, len(group.All))
		for _, name := range group.All {
			members[group.Name][name] = true
		}
	}
	for _, group := range snapshot.Groups {
		rows := make(map[string]ProxyDelayTarget, len(group.All))
		for _, name := range group.All {
			if _, exists := rows[name]; exists {
				continue
			}
			path, ok := proxyDelayPath(snapshot, groups, members, group.Name, name)
			if !ok {
				continue
			}
			encoded, _ := json.Marshal(path)
			key := ProxyDelayKey{Source: source, Name: name, Provider: path[0].Provider, Route: string(encoded),
				URL: delayURL, Timeout: controller.ProxyDelayTimeout}
			target := ProxyDelayTarget{Group: group.Name, Name: name, key: key, path: path}
			rows[name], d.keys[key] = target, true
			d.groups[group.Name] = append(d.groups[group.Name], target)
		}
		d.rows[group.Name] = rows
	}
	return d
}

func proxyDelayPath(snapshot Snapshot, groups map[string]controller.Group, members map[string]map[string]bool, group, name string) ([]proxyDelayHop, bool) {
	var path []proxyDelayHop
	for name != "" {
		member, exists := snapshot.ProxyMembers.Lookup(snapshot.Proxies, group, name)
		reference, isGroup := groups[name]
		isGroup = isGroup && member.Provider == ""
		// The directory carries group records even if display metadata is absent.
		if !exists || (!controller.ProxyTypeSupportsDelay(member.Proxy.Type) && (len(path) == 0 || !isGroup)) {
			return nil, false
		}
		for _, hop := range path {
			if hop.Name == name && hop.Provider == member.Provider {
				return nil, false
			}
		}
		provider := snapshot.proxyDelayRevisions[proxyDelayScope{"provider", member.Provider}]
		selection := snapshot.proxyDelayRevisions[proxyDelayScope{"selection", name}]
		if provider.changes > 0 || isGroup && selection.changes > 0 {
			return nil, false
		}
		hop := proxyDelayHop{Name: name, Provider: member.Provider, ID: member.Proxy.ID, Reference: isGroup,
			Dialer: member.Proxy.DialerProxy, ProviderRevision: provider.version}
		if hop.ID == "" {
			hop.Updated = member.ProviderUpdatedAt.UTC()
		}
		if isGroup {
			hop.SelectionRevision = selection.version
			hop.Now = reference.Now
		}
		path = append(path, hop)
		if isGroup {
			if !controller.ProxyTypeSupportsDelay(member.Proxy.Type) {
				// A named dialer can itself distribute traffic. The outer adapter
				// remains testable, but the core does not report a selected hop.
				return path, path[len(path)-2].Dialer == name
			}
			if !members[name][reference.Now] || reference.Now == "" {
				return nil, false
			}
			group, name = name, reference.Now
			continue
		}
		group, name = "", member.Proxy.DialerProxy
	}
	return path, len(path) > 0
}

func (d *ProxyDelayDirectory) Target(group, node string) (ProxyDelayTarget, bool) {
	target, ok := d.rows[group][node]
	return target, ok
}

// Group returns a read-only view of the testable direct members.
func (d *ProxyDelayDirectory) Group(name string) []ProxyDelayTarget { return d.groups[name] }

func (d *ProxyDelayDirectory) Contains(key ProxyDelayKey) bool { return d.keys[key] }

// Complete reports whether missing targets can be treated as removed.
func (d *ProxyDelayDirectory) Complete() bool { return d.keys != nil }
