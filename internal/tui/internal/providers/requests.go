package providers

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"
)

func (m *Frame) Sync() tea.Cmd {
	if !m.Visible {
		m.Stop()
		return nil
	}
	p := m.Model
	if p.active && p.source != m.Source {
		m.Stop()
	}
	if p.active {
		return nil
	}
	p.source = m.Source
	p.active = true
	p.generation++
	// A reopened panel must observe the current core before its old names can
	// become mutation targets. Query and selection survive; cached rows do not.
	p.received, p.err, p.snapshot = false, nil, snapshot{}
	if !m.Access.Available() {
		p.received = true
		p.snapshot = snapshot{State: "unsupported"}
		return nil
	}
	return m.read()
}

func (m *Frame) read() tea.Cmd {
	p := m.Model
	if !m.Access.Available() || p.pending || !p.active || !m.Visible {
		return nil
	}
	p.request++
	ctx, cancel := context.WithTimeout(m.Context, 8*time.Second)
	p.cancel, p.pending = cancel, true
	generation, request, kind, source := p.generation, p.request, p.kind, p.source
	read := m.Access.read
	return func() tea.Msg {
		snapshot, err := read(ctx)
		return ReadResult{kind: kind, source: source, generation: generation, request: request, snapshot: snapshot, err: err}
	}
}

func (m *Frame) acceptRead(result ReadResult) tea.Cmd {
	p := m.Model
	if !p.active || !p.pending || result.kind != p.kind || result.source != p.source || p.source != m.Source || result.generation != p.generation || result.request != p.request {
		return nil
	}
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
	p.pending, p.received, p.err = false, true, result.err
	p.snapshot = result.snapshot
	if result.err != nil {
		p.snapshot = snapshot{State: "unavailable", Error: result.err.Error(), Diagnostic: result.err}
	}
	// Missing or unavailable sources cannot keep queued work from an older
	// observation. Running responses are rejected unless their update ID remains.
	for name, update := range p.updates {
		if _, ok := m.findRow(name); !ok {
			if update.cancel != nil {
				update.cancel()
			}
			delete(p.updates, name)
		}
	}
	m.reconcileSelection()
	generation, request, kind, source := p.generation, p.request, p.kind, p.source
	return tea.Batch(m.dispatch(), tea.Tick(5*time.Second, func(time.Time) tea.Msg {
		return Poll{kind: kind, source: source, generation: generation, request: request}
	}))
}

func (m *Frame) reload() tea.Cmd {
	p := m.Model
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
	p.pending = false
	return m.read()
}

func (m *Frame) enqueue(names []string) tea.Cmd {
	p := m.Model
	if !p.active || !m.Visible || p.source != m.Source {
		return nil
	}
	if p.updates == nil {
		p.updates = make(map[string]rowUpdate)
	}
	for _, name := range names {
		provider, ok := m.findRow(name)
		if !ok || !provider.updateable {
			continue
		}
		if update := p.updates[name]; update.state == "queued" || update.state == "updating" {
			continue
		}
		p.nextID++
		p.updates[name] = rowUpdate{id: p.nextID, state: "queued"}
		p.queue = append(p.queue, name)
	}
	return m.dispatch()
}

func (m *Frame) dispatch() tea.Cmd {
	p := m.Model
	if !m.Access.Available() || !p.active || !m.Visible {
		return nil
	}
	updateProvider := m.Access.update
	var commands []tea.Cmd
	for len(p.queue) > 0 && p.running() < 3 {
		name := p.queue[0]
		p.queue = p.queue[1:]
		update, exists := p.updates[name]
		if !exists || update.state != "queued" {
			continue
		}
		ctx, cancel := context.WithTimeout(m.Context, 30*time.Second)
		update.state, update.cancel = "updating", cancel
		p.updates[name] = update
		generation, id, kind, source := p.generation, update.id, p.kind, p.source
		commands = append(commands, func() tea.Msg {
			return UpdateResult{Kind: kind, Source: source, generation: generation, update: id, name: name, err: updateProvider(ctx, name)}
		})
	}
	return tea.Batch(commands...)
}

func (m *Frame) acceptUpdate(result UpdateResult) tea.Cmd {
	p := m.Model
	update, exists := p.updates[result.name]
	if !p.active || result.Kind != p.kind || result.Source != p.source || p.source != m.Source || result.generation != p.generation || !exists || update.id != result.update || update.state != "updating" {
		return nil
	}
	if update.cancel != nil {
		update.cancel()
	}
	update.cancel, update.err, update.state = nil, result.err, "success"
	if result.err != nil {
		update.state = "failed"
	}
	p.updates[result.name] = update
	next := m.dispatch()
	if p.running() == 0 && len(p.queue) == 0 {
		return tea.Batch(next, m.reload())
	}
	return next
}

func (m *Frame) poll(v Poll) tea.Cmd {
	p := m.Model
	if !p.active || v.kind != p.kind || v.source != m.Source || v.generation != p.generation || v.request != p.request {
		return nil
	}
	return m.read()
}

func (m *Frame) Update(msg tea.Msg) tea.Cmd {
	switch result := msg.(type) {
	case ReadResult:
		return m.acceptRead(result)
	case Poll:
		return m.poll(result)
	case UpdateResult:
		return m.acceptUpdate(result)
	}
	return nil
}
