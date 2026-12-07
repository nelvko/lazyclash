package providers

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func (m *Frame) filtered() []row {
	p := m.Model
	if !p.received || p.snapshot.State != "ready" {
		return nil
	}
	query := strings.ToLower(strings.TrimSpace(p.search.Value()))
	if query == "" {
		return p.snapshot.Providers
	}
	var filtered []row
	for _, provider := range p.snapshot.Providers {
		value := strings.Join([]string{provider.Name, provider.Type, provider.VehicleType, provider.Behavior, provider.Format}, " ")
		if strings.Contains(strings.ToLower(value), query) {
			filtered = append(filtered, provider)
		}
	}
	return filtered
}

func (m *Frame) findRow(name string) (row, bool) {
	if m.received && m.snapshot.State == "ready" {
		for _, provider := range m.snapshot.Providers {
			if provider.Name == name {
				return provider, true
			}
		}
	}
	return row{}, false
}

func (m *Frame) reconcileSelection() {
	p := m.Model
	list := m.filtered()
	for index, provider := range list {
		if provider.Name == p.selected {
			previous := p.selectedIndex
			p.selectedIndex = index
			if previous != index && m.Focus == "provider.row."+p.selected {
				m.revealSelection()
			}
			return
		}
	}
	p.selected = ""
	if len(list) > 0 {
		p.selectedIndex = max(0, min(p.selectedIndex, len(list)-1))
		p.selected = list[p.selectedIndex].Name
	}
	if strings.HasPrefix(m.Focus, "provider.row.") {
		m.Focus = "providers.search"
		if p.selected != "" {
			m.Focus = "provider.row." + p.selected
			m.revealSelection()
		}
	}
}

func (m *Frame) focusSearch() tea.Cmd {
	m.editing = true
	m.Focus = "providers.search"
	m.viewport.GotoTop()
	return m.search.Focus()
}

func (m *Frame) searchKey(key tea.KeyPressMsg) tea.Cmd {
	p := m.Model
	switch key.String() {
	case "enter", "esc":
		p.editing = false
		p.search.Blur()
		m.reconcileSelection()
		m.Focus = "providers.search"
		if p.selected != "" {
			m.Focus = "provider.row." + p.selected
			m.revealSelection()
		}
		return nil
	case "tab", "shift+tab":
		p.editing = false
		p.search.Blur()
		delta := 1
		if key.String() == "shift+tab" {
			delta = -1
		}
		m.CycleFocus(delta)
		return nil
	}
	var command tea.Cmd
	p.search, command = p.search.Update(key)
	p.viewport.GotoTop()
	m.reconcileSelection()
	return command
}

func (m *Frame) Key(key tea.KeyPressMsg) tea.Cmd {
	if m.editing {
		return m.searchKey(key)
	}
	switch key.String() {
	case "/":
		if m.hasControl("providers.search") {
			return m.focusSearch()
		}
		return nil
	case "esc", "q":
		m.CloseRequested = true
		return nil
	case "tab", "shift+tab":
		delta := 1
		if key.String() == "shift+tab" {
			delta = -1
		}
		m.CycleFocus(delta)
		return nil
	case "enter", "space", " ":
		return m.activate(m.Focus)
	case "g", "ctrl+r":
		return m.reload()
	case "u":
		if m.bodyBounds.H > 0 {
			return m.enqueue([]string{m.selected})
		}
		return nil
	case "up", "k", "down", "j", "home", "end", "pgup", "pgdown":
		list := m.filtered()
		if len(list) == 0 || m.bodyBounds.H <= 0 {
			return nil
		}
		index := m.selectedIndex
		switch key.String() {
		case "up", "k":
			index--
		case "down", "j":
			index++
		case "home":
			index = 0
		case "end":
			index = len(list) - 1
		case "pgup":
			index -= max(1, m.viewport.Height()/4)
		case "pgdown":
			index += max(1, m.viewport.Height()/4)
		}
		index = max(0, min(index, len(list)-1))
		m.selectedIndex, m.selected = index, list[index].Name
		m.Focus = "provider.row." + list[index].Name
		m.revealSelection()
		return nil
	}
	return nil
}

func (m *Frame) revealSelection() {
	p := m.Model
	for _, target := range p.rowTargets {
		if target.ID != m.Focus && target.ID != "provider.row."+p.selected {
			continue
		}
		if target.H > p.viewport.Height() || target.Y < p.viewport.YOffset() {
			p.viewport.SetYOffset(target.Y)
		} else if target.Y+target.H > p.viewport.YOffset()+p.viewport.Height() {
			p.viewport.SetYOffset(target.Y + target.H - p.viewport.Height())
		}
		return
	}
}

func (m *Frame) CycleFocus(delta int) {
	p := m.Model
	if len(p.controls) == 0 {
		return
	}
	index := -1
	for i, target := range p.controls {
		if target.ID == m.Focus {
			index = i
			break
		}
	}
	index = (index + delta + len(p.controls)) % len(p.controls)
	m.Focus = p.controls[index].ID
	p.editing = false
	p.search.Blur()
	if strings.HasPrefix(m.Focus, "provider.row.") {
		m.activate(m.Focus)
	} else if strings.HasPrefix(m.Focus, "provider.update.") {
		name := strings.TrimPrefix(m.Focus, "provider.update.")
		for i, provider := range m.filtered() {
			if provider.Name == name {
				p.selectedIndex, p.selected = i, name
				break
			}
		}
	}
	if strings.HasPrefix(m.Focus, "provider.row.") || strings.HasPrefix(m.Focus, "provider.update.") {
		m.revealSelection()
	}
}

func (m *Frame) Mouse(event tea.MouseMsg, targets []layout.Region) tea.Cmd {
	p, point := m.Model, event.Mouse()
	inside := func(hit layout.Region) bool {
		return point.X >= hit.X && point.X < hit.X+hit.W && point.Y >= hit.Y && point.Y < hit.Y+hit.H
	}
	if !inside(p.bounds) {
		m.Hover = ""
		return nil
	}
	if _, wheel := event.(tea.MouseWheelMsg); wheel {
		if inside(p.bodyBounds) {
			p.viewport, _ = p.viewport.Update(event)
		}
		m.Hover = ""
		return nil
	}
	m.Hover = ""
	for _, hit := range targets {
		if !inside(hit) {
			continue
		}
		m.Hover = hit.ID
		if _, click := event.(tea.MouseClickMsg); click && point.Button == tea.MouseLeft {
			m.Focus = hit.ID
			return m.activate(hit.ID)
		}
		break
	}
	return nil
}

func (m *Frame) activate(id string) tea.Cmd {
	if id != "providers.search" {
		m.editing = false
		m.search.Blur()
	}
	switch {
	case id == "providers.search":
		return m.focusSearch()
	case id == "providers.clear":
		m.search.Reset()
		m.reconcileSelection()
		return m.focusSearch()
	case id == "providers.back":
		m.CloseRequested = true
	case id == "providers.reload":
		return m.reload()
	case id == "providers.all":
		if !m.canUpdateAll() {
			return nil
		}
		var names []string
		for _, provider := range m.snapshot.Providers {
			names = append(names, provider.Name)
		}
		return m.enqueue(names)
	case strings.HasPrefix(id, "provider.update."):
		name := strings.TrimPrefix(id, "provider.update.")
		for index, provider := range m.filtered() {
			if provider.Name == name {
				m.selectedIndex, m.selected = index, name
				break
			}
		}
		return m.enqueue([]string{name})
	case strings.HasPrefix(id, "provider.row."):
		name := strings.TrimPrefix(id, "provider.row.")
		for index, provider := range m.filtered() {
			if provider.Name == name {
				m.selectedIndex, m.selected = index, name
				m.Focus = id
				break
			}
		}
	}
	return nil
}

func (m *Frame) UpdateInput(msg tea.Msg) tea.Cmd {
	if !m.editing {
		return nil
	}
	var cmd tea.Cmd
	m.search, cmd = m.search.Update(msg)
	if _, pasted := msg.(tea.PasteMsg); pasted {
		m.viewport.GotoTop()
		m.reconcileSelection()
	}
	return cmd
}
