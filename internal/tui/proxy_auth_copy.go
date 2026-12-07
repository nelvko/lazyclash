package tui

import (
	"errors"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/shellintegration"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// Reject late clipboard results when navigation, the owner, or its port changed.
type terminalCopyTarget struct {
	action, page, dialog, generation, shell string
	port                                    int
}

func (m *Model) terminalCopyTarget(action string, p *portsState) (terminalCopyTarget, bool) {
	if !m.snapshot.TerminalAuthRequired || !p.open || m.navigationOptions().networkView().HasAutomaticTerminal() ||
		(p.kind != "manual" && (p.kind != "terminal" || p.step != "edit")) {
		return terminalCopyTarget{}, false
	}
	shell := m.snapshot.TerminalProxy.Shell
	if action == "terminal.copyCredentialSOCKS" && p.kind == "terminal" && shellintegration.ManualShell(shell) {
		return terminalCopyTarget{}, false
	}
	target := terminalCopyTarget{
		action: action, page: m.page, dialog: p.kind, generation: m.snapshot.Generation,
		shell: shell, port: m.manualPort(),
	}
	return target, target.port > 0
}

func (target *terminalCopyTarget) current(m *Model, dialog *portsState) bool {
	now, ok := m.terminalCopyTarget(target.action, dialog)
	return ok && now == *target
}

// Only the clipboard command captures the URL. The model and its feedback
// retain no credentials.
type proxyCopyMsg struct {
	terminal *terminalCopyTarget
	id       uint64
	accounts app.ProxyAuthSettings
	write    tea.Cmd
	template bool
	err      error
}

func proxyCopyAccountID(index int) string { return "ports.copyUser." + strconv.Itoa(index) }

func (m *Model) proxyCopyAccounts(d *wizardDocument) {
	for i, name := range m.ports.access.auth.current.Usernames {
		id, y := proxyCopyAccountID(i), len(d.lines)
		color, marker := theme.Foreground, "  "
		if id == m.ports.focus {
			color, marker = theme.Focus, "› "
		}
		lines := strings.Split(layout.Wrap(layout.Clean(name), d.width-4), "\n")
		for j, line := range lines {
			if j == 0 {
				d.lines = append(d.lines, theme.Render(marker+layout.Pad(line, d.width-4)+" ›", color, modalBackground, false))
			} else {
				d.lines = append(d.lines, theme.Render("  "+line, color, modalBackground, false))
			}
		}
		d.targets = append(d.targets, layout.Region{ID: id, Y: y, W: d.width, H: len(lines)})
	}
}

func (m *Model) copyProxyAddress() tea.Cmd {
	if !m.pageSelectionMenuAvailable("settings") || !m.snapshotReady || m.snapshotStale || !m.snapshot.Installed {
		return nil
	}
	saved := m.snapshot.RuntimeSettings
	if saved.ProxyUserCount == 0 {
		address := saved.ProxyAddress("")
		if address == "" {
			return nil
		}
		m.resolveNotificationIssue("settings.copyProxyAddress")
		return m.notifyCopyRequest(proxyAddressClipboard(address, m.locale))
	}
	return m.requestProxyCopy(nil, "", nil)
}

func proxyAddressClipboard(address string, locale i18n.Localizer) (tea.Cmd, bool) {
	return tea.SetClipboard(locale.ProxyAddress(address)), strings.Contains(address, "<LAN ")
}

func (m *Model) chooseProxyCopyAccount(id string) tea.Cmd {
	index, err := strconv.Atoi(strings.TrimPrefix(id, "ports.copyUser."))
	accounts := m.ports.access.auth.current
	if err != nil || index < 0 || index >= len(accounts.Usernames) {
		return nil
	}
	terminal := m.ports.copyTarget
	m.closePorts()
	if terminal != nil && !terminal.current(m, &m.ports) {
		return nil
	}
	return m.requestProxyCopy(&accounts, accounts.Usernames[index], terminal)
}

func (m *Model) requestProxyCopy(selected *app.ProxyAuthSettings, name string, terminal *terminalCopyTarget) tea.Cmd {
	ctx := m.newJob("settings.copyProxyAddress", notificationOperation{Key: "settings.copyProxyAddress", Context: m.tr("access.copyAddress")})
	id, backend, locale := m.id, m.backend, m.locale
	return func() tea.Msg {
		reply := proxyCopyMsg{id: id, terminal: terminal}
		copyError := func(err error) proxyCopyMsg {
			if terminal != nil {
				// Backend errors can quote a URL. The clipboard is the only
				// destination for credentials in the terminal workflow.
				err = errors.New(locale.T("network.manualConfig.credentialFailed"))
			}
			reply.err = err
			return reply
		}
		accounts, username := selected, name
		if accounts == nil {
			saved, err := backend.GetProxyAuth(ctx)
			if err != nil {
				return copyError(err)
			}
			if len(saved.Usernames) != 1 {
				reply.accounts = saved
				return reply
			}
			accounts, username = &saved, saved.Usernames[0]
		}
		if ctx.Err() != nil {
			return reply
		}
		if terminal != nil {
			address, err := backend.GetTerminalProxyAddress(ctx, *accounts, username, terminal.port)
			if err != nil {
				return copyError(err)
			}
			if terminal.action == "terminal.copyCredentialSOCKS" {
				address = "socks5h://" + strings.TrimPrefix(address, "http://")
			}
			reply.write = tea.SetClipboard(address)
			return reply
		}
		address, err := backend.GetProxyAddress(ctx, *accounts, username)
		if err != nil {
			reply.err = err
			return reply
		}
		reply.write, reply.template = proxyAddressClipboard(address, locale)
		return reply
	}
}

func (m *Model) acceptProxyCopy(msg proxyCopyMsg) tea.Cmd {
	if msg.id != m.id || m.job != "settings.copyProxyAddress" {
		return nil
	}
	cancelled := m.opCtx.Err() != nil
	m.abortLookup()
	if m.quitting {
		return tea.Quit
	}
	if msg.terminal != nil {
		m.ports.cancelling = false
		if !msg.terminal.current(m, &m.ports) {
			return nil
		}
	} else if m.page != "settings" || m.ports.open {
		return nil
	}
	if cancelled {
		return nil
	}
	if msg.err != nil || msg.write == nil && len(msg.accounts.Usernames) == 0 {
		message := m.tr("access.authEmpty")
		if msg.err != nil {
			message = m.localizeError(msg.err)
		}
		if msg.terminal != nil {
			m.ports.err = message
		} else {
			m.failure = message
		}
		return nil
	}
	if msg.write != nil {
		if msg.terminal == nil {
			m.resolveNotificationIssue("settings.copyProxyAddress")
		}
		return m.notifyCopyRequest(msg.write, msg.template)
	}
	p := newPortsState()
	p.kind, p.open, p.step = "copyProxy", true, "choose"
	p.returnFocus, p.focus, p.reveal = "settings.copyProxyAddress", proxyCopyAccountID(0), true
	p.access.auth.current = msg.accounts
	if msg.terminal != nil {
		// Keep the editor, including unsaved fields and scroll position,
		// while the shared account picker is on top.
		parent := m.ports
		parent.focus, parent.reveal = msg.terminal.action, true
		p.copyParent, p.copyTarget = &parent, msg.terminal
	}
	m.ports = p
	return nil
}
