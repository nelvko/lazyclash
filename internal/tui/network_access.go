package tui

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const (
	allowLANID        = "ports.allowLAN"
	bindAddressID     = "ports.bindAddress"
	allowedNetworksID = "ports.allowedNetworks"
	deniedNetworksID  = "ports.deniedNetworks"
)

func lanAccessSummary(s app.RuntimeSettings, locale i18n.Localizer) string {
	if !s.AllowLAN {
		return locale.T("dashboard.control.off")
	}
	address := s.ConfiguredBindAddress()
	if address == "*" {
		address = locale.T("settings.allAddresses")
	}
	return locale.T("dashboard.control.on") + " · " + address
}

func accessRulesSummary(s app.RuntimeSettings, locale i18n.Localizer) string {
	if s.LANAllowedIPs == mihomo.DefaultLANAllowedIPs && s.LANDisallowedIPs == "" {
		return locale.T("access.rulesDefault")
	}
	if s.DeniesAllSources() {
		return locale.T("access.rulesDenyAll")
	}
	return locale.T("access.rulesCounts", len(strings.Fields(s.LANAllowedIPs)), len(strings.Fields(s.LANDisallowedIPs)))
}

func (m *Model) initNetworkAccess() {
	p := &m.ports
	p.focus = p.firstField()
	if p.kind == "lan" {
		p.access.allowLAN = p.current.AllowLAN
		v := textinput.New()
		v.SetVirtualCursor(false)
		v.SetValue(p.current.ConfiguredBindAddress())
		p.access.inputs[bindAddressID] = &v
		return
	}
	p.access.areas = map[string]*textarea.Model{
		allowedNetworksID: newAccessTextarea(p.current.LANAllowedIPs, "192.168.1.0/24", 3),
		deniedNetworksID:  newAccessTextarea(p.current.LANDisallowedIPs, "192.168.1.50/32", 2),
	}
}

func (m *Model) resetNetworkRules() {
	p := &m.ports
	p.textarea(allowedNetworksID).SetValue(mihomo.DefaultLANAllowedIPs)
	p.textarea(deniedNetworksID).Reset()
	p.focus, p.reveal, p.err = allowedNetworksID, true, ""
}

// Start with the loaded settings. Equivalent formatting in a field must not
// turn an inherited value into an instance override.
func (m *Model) networkAccessProposal() (app.RuntimeSettings, map[string]error) {
	p := &m.ports
	s := p.current
	issues := make(map[string]error)
	if p.kind == "lan" {
		s.AllowLAN = p.access.allowLAN
		if !s.AllowLAN {
			return s, issues
		}
		address, err := mihomo.NormalizeBindAddress(p.field(bindAddressID).Value())
		if err != nil {
			issues[bindAddressID] = err
		} else if address != s.ConfiguredBindAddress() {
			s.BindAddress = address
		}
		return s, issues
	}
	for _, field := range []struct {
		id    string
		value *string
	}{{allowedNetworksID, &s.LANAllowedIPs}, {deniedNetworksID, &s.LANDisallowedIPs}} {
		normalized, err := mihomo.NormalizePrefixes(p.textarea(field.id).Value())
		if err != nil {
			issues[field.id] = err
		} else {
			current, err := mihomo.NormalizePrefixes(*field.value)
			if err != nil || current != normalized {
				*field.value = normalized
			}
		}
	}
	return s, issues
}

func (m *Model) drawNetworkAccess(d *wizardDocument) {
	p := &m.ports
	next, issues := m.networkAccessProposal()
	d.disabled = func(id string) bool { return id == "ports.save" && (len(issues) > 0 || next == p.current) }
	if p.kind == "lan" {
		m.accessControlSwitch(d, allowLANID, m.tr("settings.allowLAN"), p.access.allowLAN)
		d.space()
		d.label(m.tr("settings.bindAddress") + "  " + theme.Render("bind-address", theme.Muted, modalBackground, false))
		if !p.access.allowLAN {
			d.line(theme.Render(p.current.ConfiguredBindAddress(), theme.Muted, modalBackground, false))
			d.space()
			d.line(theme.Render(m.tr("access.bindReadOnly"), theme.Muted, modalBackground, false))
			return
		}
		input := p.field(bindAddressID)
		input.Err = issues[bindAddressID]
		appendAccessFields(d, 0, m.accessInputBlock(bindAddressID, d.width, m.height < 22))
		m.drawBindChoices(d)
		if input.Err != nil {
			d.line(theme.Render(m.localizeError(input.Err), theme.Error, modalBackground, false))
		}
		d.space()
		hint := "access.bindHint"
		if len(p.access.bindMenu.items) == 0 {
			hint = "access.bindManualHint"
		}
		if address := next.ConfiguredBindAddress(); len(issues) == 0 && address != p.current.ConfiguredBindAddress() {
			d.line(theme.Render(m.tr("ports.bindChange", address), theme.Muted, modalBackground, false))
		} else {
			d.line(theme.Render(m.tr(hint), theme.Muted, modalBackground, false))
		}
		return
	}
	d.line(theme.Render(m.tr("access.rulesHint"), theme.Muted, modalBackground, false))
	compact := d.width < 40 && m.height <= 24
	allowHeight := 3
	if compact {
		allowHeight = 2
	}
	if area := p.textarea(allowedNetworksID); area.Height() != allowHeight {
		area.SetHeight(allowHeight)
	}
	for _, field := range []struct{ id, key string }{
		{allowedNetworksID, "lan-allowed-ips"}, {deniedNetworksID, "lan-disallowed-ips"},
	} {
		if !compact || field.id == deniedNetworksID {
			d.space()
		}
		d.label(m.tr(accessKey(field.id)) + "  " + theme.Render(field.key, theme.Muted, modalBackground, false))
		err := issues[field.id]
		m.accessTextarea(d, field.id, err != nil)
		if err != nil {
			d.line(theme.Render(m.localizeError(err), theme.Error, modalBackground, false))
		} else if field.id == allowedNetworksID {
			if strings.TrimSpace(p.textarea(field.id).Value()) == "" {
				d.line(theme.Render(m.tr("access.emptyAllowWarning"), theme.Warning, modalBackground, false))
			} else {
				d.line(theme.Render(m.tr("access.defaultAllowHint"), theme.Muted, modalBackground, false))
			}
		}
		if p.focus == field.id {
			d.focusedRowEnd = len(d.lines)
		}
	}
}

func (m *Model) reviewNetworkAccess(d *wizardDocument) {
	p := &m.ports
	before, after := p.plan.Current, p.plan.Proposed
	if p.kind == "lan" {
		if before.AllowLAN != after.AllowLAN {
			from, to := m.tr("dashboard.control.off"), m.tr("dashboard.control.on")
			if !after.AllowLAN {
				from, to = to, from
			}
			d.accessReviewRow(m.tr("settings.allowLAN"), from+" → "+to)
		}
		old, next := before.ConfiguredBindAddress(), after.ConfiguredBindAddress()
		if old != next {
			d.accessReviewRow(m.tr("settings.bindAddress"), old+" → "+next)
		} else if after.AllowLAN && !slices.Contains(p.saveWarnings, "ports.openLAN") {
			d.accessReviewRow(m.tr("settings.bindAddress"), next)
		}
		return
	}
	for _, field := range []struct{ id, old, next string }{
		{allowedNetworksID, before.LANAllowedIPs, after.LANAllowedIPs},
		{deniedNetworksID, before.LANDisallowedIPs, after.LANDisallowedIPs},
	} {
		if field.old != field.next {
			show := func(s string) string {
				if s != "" {
					return strings.Join(strings.Fields(s), ", ")
				}
				if field.id == allowedNetworksID {
					return m.tr("access.denyAll")
				}
				return m.tr("access.unset")
			}
			d.accessReviewRow(m.tr(accessKey(field.id)), show(field.old)+" → "+show(field.next))
		}
	}
}
