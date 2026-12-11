package tui

import (
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const ctrlCWindow = 2 * time.Second

const (
	ctrlCExitHint    = "navigation.ctrl_c.exit"
	ctrlCDiscardHint = "navigation.ctrl_c.discard"
	ctrlCWaitingHint = "navigation.ctrl_c.waiting"
	ctrlCRetained    = "navigation.ctrl_c.retained"
	ctrlCEnlargeHint = "navigation.ctrl_c.enlarge"
)

type ctrlCState struct {
	deadline time.Time
	hint     string
	waiting  bool
}

type ctrlCExpired struct{ deadline time.Time }

func (m *Model) showTimedCtrlCHint(hint string, now time.Time) tea.Cmd {
	deadline := now.Add(ctrlCWindow)
	m.ctrlQuit = ctrlCState{hint: hint, deadline: deadline}
	return tea.Tick(ctrlCWindow, func(time.Time) tea.Msg {
		return ctrlCExpired{deadline}
	})
}

func (m *Model) pressCtrlC(key tea.KeyPressMsg, now time.Time) tea.Cmd {
	if key.IsRepeat || m.quitting || m.ctrlQuit.waiting {
		return nil
	}
	hint := ctrlCExitHint
	if m.ctrlCHasDraft() {
		hint = ctrlCDiscardHint
	}
	// Never accept consent for a warning that could not be shown in full.
	if m.width < 2 || len(m.ctrlCHintLines(hint)) > m.height {
		return m.showTimedCtrlCHint(ctrlCEnlargeHint, now)
	}
	armed := now.Before(m.ctrlQuit.deadline) &&
		(m.ctrlQuit.hint == hint || m.ctrlQuit.hint == ctrlCDiscardHint && hint == ctrlCExitHint)
	if !armed {
		return m.showTimedCtrlCHint(hint, now)
	}
	if m.ctrlCWaitForWork() {
		m.ctrlQuit = ctrlCState{hint: m.ctrlQuit.hint, waiting: true}
		return nil
	}
	m.ctrlQuit = ctrlCState{}
	return m.requestQuit()
}

// Reads can use the old cancellation path. Default to waiting for any job
// that might write: cancelling the TUI must not interrupt save/apply or rollback.
func (m *Model) ctrlCWaitForWork() bool {
	if m.keyHints.pending {
		return true
	}
	if !m.busy {
		return false
	}
	switch m.job {
	case "refresh", "check-update", "resolve", "prepare", "network",
		"profile.document.read", "profile.document.override-external", "profile.document.edit",
		"profile.settings.load", "profile.customization.load", "profile.customization.preview",
		"profile.customization.document", "profiles.runtime", "ports-load", "ports-prepare",
		"ports-copy", "settings.copyProxyAddress":
		return false
	}
	return true
}

func (m *Model) ctrlCWorkSettled() tea.Cmd {
	if m.ctrlCHasDraft() && m.ctrlQuit.hint != ctrlCDiscardHint {
		// A previous clean-exit confirmation cannot authorize losing a draft
		// left behind by a failed save. Restore input and show a fresh result.
		return m.showTimedCtrlCHint(ctrlCRetained, time.Now())
	}
	m.ctrlQuit = ctrlCState{}
	return m.requestQuit()
}

func (m *Model) ctrlCHintLines(hint string) []string {
	if hint == "" || m.width <= 0 {
		return nil
	}
	// A sufficiently narrow terminal wraps the warning rather than hiding
	// the text that distinguishes a normal exit from discarding changes.
	return strings.Split(layout.Wrap(m.tr(hint), m.width-m.ctrlCHintInset()), "\n")
}

func (m *Model) ctrlCHintInset() int {
	if m.width < 24 {
		return 0
	}
	return 2
}

func (m *Model) ctrlCNotice(screen string) (string, int) {
	hint := m.ctrlQuit.hint
	if m.ctrlQuit.waiting {
		hint = ctrlCWaitingHint
	}
	lines := m.ctrlCHintLines(hint)
	if len(lines) == 0 || m.height <= 0 {
		return screen, m.height
	}
	lines = lines[:min(len(lines), m.height)]
	prefix := strings.Repeat(" ", m.ctrlCHintInset())
	for i := range lines {
		lines[i] = theme.Render(layout.Pad(prefix+lines[i], m.width), theme.Warning, theme.ShellBackground, false)
	}
	y := m.height - len(lines)
	return layout.Overlay(screen, strings.Join(lines, "\n"), 0, y, m.width, m.height), y
}

// Text fields that only filter/search are not drafts. Check the actual
// editors even when a menu, viewer, or discard confirmation covers them.
func (m *Model) ctrlCHasDraft() bool {
	c := &m.profileDialogs.customization
	if m.form == customizationForm || c.viewerTitle != "" || c.returnFromDoc {
		e := &c.incremental
		if c.incrementalChanged() || e.rule.Value() != "" || e.name.Value() != "" || e.links.Value() != "" ||
			len(e.picked) > 0 || c.page.name == "input" && c.text.Value() != "" {
			return true
		}
	}
	switch m.form {
	case "profile-document":
		// The original external editor's recovery file is kept on exit.
		return m.profileDialogs.editor.inline != nil && m.profileDialogs.editor.inline.dirty
	case "profile-settings":
		return m.profileSettingsDirty()
	case "profile-create":
		f := &m.profileDialogs.fields
		return f.source.Value() != "" || f.name.Value() != "" || f.description.Value() != "" || f.userAgent.Value() != ""
	case "source":
		return m.input.Value() != ""
	case "editor-preference":
		return m.input.Value() != m.editorPreference
	case clientPreferenceForm:
		return m.input.Value() != m.snapshot.ClientSettings.Value(m.clientSetting)
	case "website-editor":
		e := &m.websiteEditor
		return e.address.Value() != e.original.URL || e.name.Value() != e.original.Name
	}
	if p := &m.ports; p.open {
		if p.copyParent != nil {
			p = p.copyParent
		}
		if !p.applied && m.ctrlCPortsDraft(p) {
			return true
		}
	}
	if id := m.settings.Number.ID; id != "" {
		_, value, _ := settingspage.NumberSetting(id, m.snapshot.CoreSettings)
		return m.settings.Number.Input.Value() != value
	}
	w := &m.wizard
	if w.networkOpen || w.inline && m.inlineInstallVisible() {
		if m.inlineRouteChanged() {
			return true
		}
	}
	if (w.open || w.inline && m.inlineInstallVisible()) && w.step == stepVersion {
		if w.localMode && w.local.Value() != "" || w.specific && w.version.Value() != "" {
			return true
		}
	}
	return m.page == "profiles" && m.profilesUI.URL.Value() != ""
}

func (m *Model) ctrlCPortsDraft(p *portsState) bool {
	switch p.kind {
	case "terminal":
		return p.terminalPreferencesChanged() ||
			p.step != "loading" && p.step != "load-error" && p.mixed.Value() != strconv.Itoa(p.current.MixedPort)
	case "system":
		return p.bypassChanged()
	case "tun":
		return p.tunOriginal != p.tunEnabled
	case "auth":
		prefixes, err := m.proxyAuthPrefixes()
		return err != nil || m.proxyAuthChanged(prefixes)
	case "lan":
		address := p.access.inputs[bindAddressID]
		return address != nil && (address.Value() != p.current.ConfiguredBindAddress() || p.access.allowLAN != p.current.AllowLAN)
	case "rules":
		allowed, denied := p.textarea(allowedNetworksID), p.textarea(deniedNetworksID)
		return allowed != nil && allowed.Value() != p.current.LANAllowedIPs ||
			denied != nil && denied.Value() != p.current.LANDisallowedIPs
	case "proxy", "control":
		values := accessValues(p.current)
		values["ports.secret"] = p.access.savedSecret
		for id, field := range p.access.inputs {
			if field.Value() != values[id] {
				return true
			}
		}
		if p.kind == "proxy" {
			return p.access.inputs != nil && p.mixed.Value() != optionalPort(p.current.MixedPort)
		}
		origins := p.textarea("ports.origins")
		return origins != nil && (origins.Value() != p.current.AllowedOrigins || p.access.private != p.current.AllowPrivateNetwork ||
			p.access.controlEnabled != p.current.ExternalControlEnabled())
	}
	return false
}
