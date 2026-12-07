package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/localproxy"
)

func TestTerminalSettingsEditBypassInlineAndSavePortTogether(t *testing.T) {
	for _, size := range [][2]int{{40, 16}, {90, 31}} {
		b := hostTUNBackend()
		b.snapshot.TerminalBypass = app.BypassPreview{Inherited: "work.test", Current: "work.test", Custom: "old.test"}
		m := terminalConfigModel(t, b)
		m.width, m.height = size[0], size[1]
		m.locale = i18n.New(i18n.Chinese)
		m.layout()
		doc, _, _ := m.portsDocument(28)
		if slices.Contains(m.ports.controls, bypassField) || !strings.Contains(ansi.Strip(strings.Join(doc.lines, "\n")), m.tr("bypass.counts", 3, 1)) {
			t.Fatal("collapsed list omitted saved counts or exposed its editor")
		}
		m.ports.mixed.SetValue("12345")
		m.portsActivate("terminal.default")
		m.portsActivate(bypassSection)
		m.layout()
		area := m.ports.textarea(bypassField)
		if m.ports.kind != "terminal" || !slices.Contains(m.ports.controls, "ports.mixed") || area.Value() != "old.test" {
			t.Fatal("opening the list left terminal settings")
		}
		area.SetValue("https://user:secret@example.org")
		m.portsActivate(bypassSection)
		m.layout()
		if hasAction(m.targets, "ports.save") || m.preparePorts() != nil || m.ports.focus != bypassField || !m.ports.access.sections[bypassSection] {
			t.Fatal("invalid collapsed list could be saved or its error was unreachable")
		}
		area.SetValue("Corp.test,\ncorp.test")
		m.portsActivate("bypass.lan")
		m.portsActivate("bypass.lan")
		m.layout()
		if strings.Count(area.Value(), "10.0.0.0/8") != 1 || b.snapshot.TerminalBypass.Custom != "old.test" {
			t.Fatal("preset duplicated entries or saved the draft")
		}
		expected := []string{bypassSection, bypassField, "bypass.lan", "ports.cancel", "ports.save"}
		start := slices.Index(m.ports.controls, bypassSection)
		if start < 0 || !slices.Equal(m.ports.controls[start:], expected) {
			t.Fatalf("wrong action order %v", m.ports.controls)
		}
		m.ports.focus = "bypass.lan"
		m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
		if m.ports.focus != bypassField {
			t.Fatal("reverse Tab missed the list")
		}
		m.portsActivate(bypassSection)
		m.portsActivate(bypassSection)
		doc, _, _ = m.portsDocument(100)
		text := ansi.Strip(strings.Join(doc.lines, "\n"))
		for _, want := range []string{m.tr("bypass.counts", 3, 4), "work.test, localhost, 127.0.0.1, ::1, corp.test", "192.168.0.0/16"} {
			if !strings.Contains(text, want) {
				t.Fatalf("preview lost %q after collapse", want)
			}
		}
		m.portsActivate(bypassSection)
		m = finishDirectSave(t, m, m.portsActivate("ports.save"))
		if m.ports.result.Settings.MixedPort != 12345 || !b.snapshot.TerminalDefault || b.snapshot.TerminalBypass.Custom != "corp.test,"+localproxy.PrivateNetworks {
			t.Fatal("save did not commit the entire terminal draft")
		}
		m.stopRuntime()
	}
}

func TestCancelTerminalSettingsDiscardsPortDefaultAndBypass(t *testing.T) {
	b := hostTUNBackend()
	m := terminalConfigModel(t, b)
	defer m.stopRuntime()
	original := m.ports.mixed.Value()
	m.ports.mixed.SetValue("12345")
	m.portsActivate("terminal.default")
	m.portsActivate(bypassSection)
	m.portsActivate("bypass.lan")
	m.portsActivate(bypassSection)
	m, _ = update(m, special(tea.KeyEscape))
	m, _ = update(m, actionCmd(t, m.activate("network.terminalDetails"))())
	if m.ports.access.sections[bypassSection] || m.ports.textarea(bypassField).Value() != "" || m.ports.defaultEnabled || m.ports.mixed.Value() != original {
		t.Fatal("cancel retained edits or expanded state")
	}
}

func TestSystemSettingsEditBypassIndependentlyWithAndWithoutDesktop(t *testing.T) {
	for _, desktop := range []bool{false, true} {
		b := &systemProxyBackend{fakeBackend: hostTUNBackend()}
		b.snapshot.TerminalBypass.Custom = "terminal.test"
		b.snapshot.Capabilities.SystemProxy.Supported = desktop
		b.snapshot.SystemProxy = app.SystemProxyStatus{State: "off", CanEnable: true, Bypass: app.BypassPreview{Current: "observed.test", Inherited: "observed.test"}}
		m := ready(b.fakeBackend)
		m.backend, m.width, m.height, m.page, m.focus = b, 110, 40, "settings", "network.systemDetails"
		m.activate(m.focus)
		m.layout()
		if m.ports.kind != "system" || slices.Contains(m.ports.controls, bypassField) {
			t.Fatal("system settings did not open with a collapsed list")
		}
		m.portsActivate(bypassSection)
		m.layout()
		m.portsActivate(bypassField)
		m, _ = update(m, tea.PasteMsg{Content: "desktop.test"})
		doc, _, _ := m.portsDocument(100)
		body := ansi.Strip(strings.Join(doc.lines, "\n"))
		if !strings.Contains(body, "desktop.test") || strings.Contains(body, m.tr("bypass.current.system")) != desktop || strings.Contains(body, m.tr("bypass.offline")) == desktop {
			t.Fatal("incorrect desktop preview or headless readback")
		}
		if m.portsActivate("system.enable") != nil || !m.ports.open {
			t.Fatal("desktop action discarded the draft")
		}
		m, _ = update(m, actionCmd(t, m.portsActivate("ports.save"))())
		if m.ports.open || m.focus != "network.systemDetails" || len(b.requests) != 0 || b.snapshot.SystemProxy.Bypass.Custom != "desktop.test" || b.snapshot.TerminalBypass.Custom != "terminal.test" {
			t.Fatal("system save changed the terminal, enabled desktop or lost the settings entry")
		}
		m.stopRuntime()
	}
}
