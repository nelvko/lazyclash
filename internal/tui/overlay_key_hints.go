package tui

import (
	"slices"
	"strings"

	"github.com/nelvko/lazyclash/internal/i18n"
)

func (m *Model) notificationContextHelp() string {
	action := "details"
	switch {
	case m.focus == "notification.expand":
		return m.tr("notification.hints.list") + " · " + m.tr("notification.hints.overflowControls")
	case strings.HasPrefix(m.focus, "notification.close."):
		action = "dismiss"
	case strings.HasPrefix(m.focus, "notification.cancel."):
		action = "cancel"
	}
	return m.tr("notification.hints."+action) + " · " + m.tr("notification.hints.controls")
}

func (p notificationPanel) contextHelp(locale i18n.Localizer) string {
	if p.detailID != 0 {
		return locale.T("notification.hints.detail")
	}
	focused, visible := p.focusedAction()
	if !visible {
		return locale.T("notification.hints.empty")
	}
	action := "details"
	id := focused.ID
	if strings.HasPrefix(id, "notification.panel.dismiss.") {
		action = "dismiss"
	} else if strings.HasPrefix(id, "notification.cancel.") {
		action = "cancel"
	}
	return locale.T("notification.hints."+action) + " · " + locale.T("notification.hints.listControls")
}

func (m *Model) portsContextHelp() string {
	if m.busy {
		return m.tr("ports.busy_help")
	}
	if m.ports.access.bindMenu.open && m.ports.step == "edit" {
		return m.tr("access.bindMenuKeys")
	}
	if m.ports.step == "edit" && m.ports.textarea(m.ports.focus) != nil {
		return m.tr("navigation.hints.control", m.tr("access.newLine"))
	}
	if m.ports.accessEditor() && m.ports.step == "edit" && (m.ports.field(m.ports.focus) != nil || m.ports.focus == "ports.review") && !slices.Contains(m.ports.controls, "ports.review") {
		return m.tr("navigation.hints.browse")
	}
	label := ""
	switch m.ports.focus {
	case "system.enable", "system.disable", "system.release":
		label = m.tr(m.ports.focus)
	case "terminal.copyActivation":
		label = m.tr("terminal.activationCopy")
	case "ports.manual":
		label = m.tr("ports.startConflict.manual")
	case "ports.start":
		label = m.startPortLabel()
	case "ports.mixed", "ports.review":
		label = m.tr("ports.review")
		if m.ports.startConflict != nil {
			label = m.startPortLabel()
		} else if m.ports.kind == "terminal" {
			label = m.tr("network.terminalConfig.save")
		}
	case "ports.cancel", "ports.done", "ports.back":
		label = m.tr(m.ports.focus)
		if m.ports.kind == "activation" || m.ports.kind == "system" || m.ports.kind == "tun" && !m.canConfigureHostTUN() {
			label = m.tr("profiles.close")
		}
	case "tun.policy", "ports.private":
		label = m.tr("network.tunConfig.toggle")
	case "ports.rulesReset":
		label = m.tr("access.rulesReset")
	case bindAllID:
		label = m.tr("access.allInterfaces")
	case bindMenuID:
		label = m.tr("access.bindChoose")
	case "ports.auth.add":
		label = m.tr("access.authAdd")
	case "ports.tlsSection", "ports.corsSection", "ports.advancedSection", proxyAuthBypass:
		label = m.tr("access.expand")
		if m.ports.access.sections[m.ports.focus] {
			label = m.tr("access.collapse")
		}
	case "tun.save":
		label = m.tr("profile_settings.save")
	case "ports.apply":
		label = m.tr("ports.apply")
		if !m.ports.plan.Changed {
			label = m.tr("ports.keep_current")
		} else if m.ports.plan.Active {
			label = m.tr("ports.apply_restart")
		}
	case "ports.retry":
		label = m.tr("ports.review_retry")
		if m.ports.step == "load-error" {
			label = m.tr("ports.retry")
		}
	default:
		if strings.HasPrefix(m.ports.focus, "ports.copyUser.") {
			label = m.tr("access.copyAddress")
		}
		if strings.HasPrefix(m.ports.focus, "ports.auth.remove.") {
			label = m.tr("access.authRemove")
		}
		if m.ports.field(m.ports.focus) != nil {
			label = m.tr("ports.review")
		}
		if strings.HasSuffix(m.ports.focus, ".clear") {
			label = m.tr("navigation.hints.clear")
		}
	}
	if label == "" {
		return m.tr("navigation.hints.browse")
	}
	return m.tr("navigation.hints.control", label)
}

func (m *Model) profileDeleteContextHelp() string {
	label := m.tr("navigation.hints.continue")
	switch m.profilesUI.deleteFocus {
	case "profile-delete.cancel":
		label = m.tr("profiles.create_cancel")
	case deleteChoice:
		label = m.tr("profiles.choose_replacement")
	case "profile-delete.confirm":
		label = m.tr("profiles.delete_confirm")
	}
	return m.tr("navigation.hints.control", label)
}
