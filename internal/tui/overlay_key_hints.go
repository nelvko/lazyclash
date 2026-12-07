package tui

import (
	"slices"
	"strings"
)

func (m *Model) notificationContextHelp() string {
	action := "details"
	switch {
	case strings.HasPrefix(m.focus, "notification.close."):
		action = "dismiss"
	case strings.HasPrefix(m.focus, "notification.cancel."):
		action = "cancel"
	}
	return m.tr("notification.hints."+action) + " · " + m.tr("notification.hints.controls")
}

func (m *Model) portsContextHelp() string {
	if strings.HasPrefix(m.ports.focus, "notification.close.") {
		return m.tr("notification.hints.dismiss") + " · " + m.tr("notification.hints.controls")
	}
	if m.busy {
		return m.tr("ports.busy_help")
	}
	if m.ports.access.bindMenu.open && m.ports.step == "edit" {
		return m.tr("access.bindMenuKeys")
	}
	if m.ports.copyCredentialField(m.ports.focus) != "" {
		return m.tr("navigation.hints.control", m.tr("access.copyAddress"))
	}
	if m.ports.step == "edit" && m.ports.textarea(m.ports.focus) != nil {
		return m.tr("navigation.hints.control", m.tr("access.newLine"))
	}
	if (m.ports.accessEditor() || m.ports.kind == "terminal") && m.ports.step == "edit" && (m.ports.field(m.ports.focus) != nil || m.ports.focus == "ports.save") && !slices.Contains(m.ports.controls, "ports.save") {
		return m.tr("navigation.hints.browse")
	}
	label := ""
	switch m.ports.focus {
	case "system.enable", "system.disable", "system.release":
		label = m.tr(m.ports.focus)
	case "terminal.default":
		label = m.tr("network.terminalConfig.default")
	case "terminal.viewApply":
		label = m.tr("network.manualConfig.viewApply")
	case "terminal.viewRestore":
		label = m.tr("network.manualConfig.viewRestore")
	case "terminal.copyApply":
		label = m.tr("network.manualConfig.apply")
	case "terminal.copyRestore":
		label = m.tr("network.manualConfig.restore")
	case "terminal.copyCredentialHTTP", "terminal.copyCredentialSOCKS":
		label = m.tr("network.manualConfig." + strings.TrimPrefix(m.ports.focus, "terminal."))
	case "terminal.copyHTTP":
		label = m.tr("network.manualConfig.copyHTTP")
	case "terminal.copySOCKS":
		label = m.tr("network.manualConfig.copySOCKS")
	case "terminal.copyActivation":
		label = m.tr("terminal.activationCopy")
	case "ports.manual":
		label = m.tr("ports.startConflict.manual")
	case "ports.start":
		label = m.startPortLabel()
	case "ports.mixed", "ports.save":
		label = m.tr("profile_settings.save")
		if m.ports.startConflict != nil {
			label = m.startPortLabel()
		}
	case "ports.back":
		label = m.tr("ports.back")
		if m.ports.step == "review" {
			label = m.tr("ports.back_edit")
		}
	case "ports.cancel", "ports.done":
		label = m.tr(m.ports.focus)
		if m.ports.kind == "manual" || m.ports.kind == "activation" || m.ports.kind == "system" || m.ports.kind == "tun" && !m.canConfigureHostTUN() {
			label = m.tr("profiles.close")
		}
	case "tun.policy", "ports.private", controlEnabledID, allowLANID:
		label = m.tr("network.tunConfig.toggle")
	case "ports.copyHTTPControl", "ports.copyHTTPSControl":
		label = m.tr("access.copyAddress")
	case randomSecretID:
		label = m.tr("access.generateSecret")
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
		label = m.tr(m.ports.applyLabel())
	case "ports.retry":
		label = m.tr("ports.retry")
	default:
		if strings.HasPrefix(m.ports.focus, "ports.copyUser.") {
			label = m.tr("access.copyAddress")
		}
		if strings.HasPrefix(m.ports.focus, "ports.auth.remove.") {
			label = m.tr("access.authRemove")
		}
		if m.ports.field(m.ports.focus) != nil {
			label = m.tr("profile_settings.save")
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
	switch m.profileDialogs.deleteFocus {
	case "profile-delete.cancel":
		label = m.tr("profiles.create_cancel")
	case deleteChoice:
		label = m.tr("profiles.choose_replacement")
	case "profile-delete.confirm":
		label = m.tr("profiles.delete_confirm")
	}
	return m.tr("navigation.hints.control", label)
}
