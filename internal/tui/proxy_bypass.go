package tui

import (
	"context"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/localproxy"
	"github.com/nelvko/lazyclash/internal/shellintegration"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const bypassField = "bypass.entries"
const bypassSection = "bypass.open"

func (m *Model) bypassPreview(scope localproxy.BypassScope) app.BypassPreview {
	if scope == localproxy.SystemBypass {
		return m.snapshot.SystemProxy.Bypass
	}
	return m.snapshot.TerminalBypass
}

func (p *portsState) bypassScope() localproxy.BypassScope {
	if p.kind == "system" {
		return localproxy.SystemBypass
	}
	return localproxy.TerminalBypass
}

func (p *portsState) initBypass(original string) {
	p.bypassOriginal = original
	area := newAccessTextarea(strings.ReplaceAll(original, ",", "\n"), "example.org", 3)
	p.access.areas = map[string]*textarea.Model{bypassField: area}
	p.access.sections = make(map[string]bool)
}

func (p *portsState) bypassValue() (string, error) {
	field := p.textarea(bypassField)
	if field == nil {
		return "", nil
	}
	return localproxy.NormalizeBypass(p.bypassScope(), field.Value())
}

func (p *portsState) bypassChanged() bool {
	value, err := p.bypassValue()
	return err != nil || value != p.bypassOriginal
}

func (m *Model) bypassFields(d *wizardDocument) {
	p := &m.ports
	scope := p.bypassScope()
	preview := m.bypassPreview(scope)
	value, err := p.bypassValue()
	customCount := 0
	if value != "" {
		customCount = 1 + strings.Count(value, ",")
	}
	summary := m.tr("bypass.counts", 1+strings.Count(localproxy.Bypass, ","), customCount)
	if err != nil {
		summary = m.tr("bypass.invalid")
	}
	title := m.tr("bypass.list") + " · " + summary
	narrow := 4+ansi.StringWidth(title) > d.width
	if narrow {
		title = m.tr("bypass.list")
	}
	expanded := m.accessSection(d, title, bypassSection)
	if narrow {
		d.line(summary)
		hit := &d.targets[len(d.targets)-1]
		hit.H = len(d.lines) - hit.Y
	}
	if !expanded {
		return
	}
	d.label(m.tr("bypass.custom"))
	m.accessTextarea(d, bypassField, err != nil)
	d.line(m.tr("bypass.help." + string(scope)))
	if err != nil {
		d.line(theme.Render(m.localizeError(err), theme.Error, modalBackground, false))
	}
	d.control("bypass.lan", m.tr("bypass.lan"), p.focus)
	show := func(key, list string) {
		if list == "" {
			list = m.tr("bypass.none")
		}
		d.pair(m.tr(key), strings.ReplaceAll(list, ",", ", "))
	}
	d.space()
	show("bypass.defaults", localproxy.Bypass)
	desktopAvailable := scope != localproxy.SystemBypass || m.snapshot.Capabilities.SystemProxy.Supported
	if desktopAvailable {
		show("bypass.inherited", preview.Inherited)
	}
	if err == nil {
		show("bypass.effective", preview.Effective(scope, value))
		if slices.Contains(strings.Split(value, ","), "*") {
			d.line(m.tr("bypass.all"))
		}
	}
	if desktopAvailable {
		key := "bypass.current." + string(scope)
		if preview.Reversed {
			key = "bypass.reversed"
		}
		show(key, preview.Current)
	}
	if preview.Hidden {
		d.line(m.tr("bypass.hidden"))
	}
	if scope == localproxy.TerminalBypass {
		key := "bypass.terminalTiming"
		if shellintegration.ManualShell(m.snapshot.TerminalProxy.Shell) {
			key = "bypass.manualTiming"
		}
		d.line(m.tr(key))
	}
}

func (m *Model) bypassAction(id string) tea.Cmd {
	p := &m.ports
	field := p.textarea(bypassField)
	if field == nil || p.step != "edit" {
		return nil
	}
	if id == bypassSection {
		p.access.sections[id] = !p.access.sections[id]
		p.focus, p.reveal = id, true
		return nil
	}
	if !p.access.sections[bypassSection] {
		return nil
	}
	switch id {
	case bypassField:
		p.focus, p.reveal = id, true
		return field.Focus()
	case "bypass.lan":
		// Preserve the draft, including invalid text that still needs correction.
		existing := strings.Split(localproxy.MergeBypass(field.Value()), ",")
		var missing []string
		for _, prefix := range strings.Split(localproxy.PrivateNetworks, ",") {
			if !slices.Contains(existing, prefix) {
				missing = append(missing, prefix)
			}
		}
		if len(missing) > 0 {
			lines := strings.TrimSpace(field.Value())
			if lines != "" {
				lines += "\n"
			}
			field.SetValue(lines + strings.Join(missing, "\n"))
			p.err = ""
		}
	}
	return nil
}

func (m *Model) saveSystemBypass(value string) tea.Cmd {
	original, backend := m.ports.bypassOriginal, m.backend
	ctx := m.newJob("ports-bypass")
	jobID := m.id
	return tea.Batch(func() tea.Msg {
		err := backend.SaveSystemProxyBypass(ctx, original, value)
		refreshCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
		defer cancel()
		snapshot, refreshErr := backend.Snapshot(refreshCtx)
		return portsMsg{id: jobID, kind: "bypass", err: err, snapshot: snapshot, hasSnapshot: refreshErr == nil, refreshError: refreshErr}
	}, m.spinner.Tick)
}
