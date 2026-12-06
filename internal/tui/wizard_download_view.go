package tui

import (
	"charm.land/bubbles/v2/textinput"
	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/downloadnet"
)

func (m *Model) downloadDocument(d wizardDocument) (wizardDocument, []wizardButton, string) {
	w := &m.wizard
	method := w.draft.Normalized().Method
	tabs := TextTabs{
		Variant: textTabsLine, Surface: modalBackground, Inset: min(1, d.width/3), Gap: 4,
		Selected: "method-" + method, Focused: w.focus, Hovered: d.hover, Plain: m.monochrome(),
	}
	for _, method := range m.downloadMethods() {
		tabs.Items = append(tabs.Items, TextTab{ID: "method-" + method, Label: m.tr("wizard.method." + method)})
	}
	strip := tabs.layout(d.width)
	d.lines, d.targets = strip.lines, strip.targets
	d.space()
	panelStart := len(d.lines)

	var inputErr string
	address := func(id, label string, input *textinput.Model) {
		d.field(id, m.tr(label), input, w.focus)
		if input.Err != nil {
			inputErr = m.localizeError(input.Err)
			d.line(themed(inputErr, errorColor, modalBackground, false))
		}
	}
	switch method {
	case downloadnet.MethodDirect:
		d.line(m.tr("wizard.network.direct_help"))
	case downloadnet.MethodEnvironment:
		status, err := downloadnet.EnvironmentStatus()
		if err != nil {
			status = "invalid"
		}
		d.line(m.tr("wizard.environment." + status))
	case downloadnet.MethodAccelerated:
		address("prefix", "wizard.network.prefix", &w.prefix)
		label := m.tr("wizard.network.preview_toggle")
		if w.previewURL {
			label = m.tr("wizard.network.preview_hide")
		}
		d.control("url-preview", label, w.focus)
		if w.previewURL && inputErr == "" {
			original := w.release.URL
			if original == "" {
				original = "https://github.com/MetaCubeX/mihomo/releases/latest/download/version.txt"
			}
			if value, err := w.draft.Preview(original); err == nil {
				d.line(themed(value, muted, modalBackground, false))
			} else {
				d.line(themed(m.localizeError(err), errorColor, modalBackground, false))
			}
		}
	case downloadnet.MethodProxy:
		address("proxy-url", "wizard.network.proxy_url", &w.proxy)
		d.line(themed(m.tr("wizard.network.proxy_protocols"), muted, modalBackground, false))
	}

	// Reserve the address editor's rows so switching methods leaves the
	// dialog and its actions in place. Short viewports use every available row.
	if m.canFloatDocument() {
		for len(d.lines)-panelStart < 6 {
			d.space()
		}
	}
	testLabel := m.tr("wizard.test_connection")
	if m.job == "network" {
		testLabel = m.tr("wizard.network.stop_test")
		d.line(m.spinner.View() + " " + m.tr("wizard.network.testing"))
	} else if w.versionTest.Status == checkPassed || w.versionTest.Status == checkFailed {
		testLabel = m.tr("wizard.network.retest")
		m.downloadTestResult(&d)
	}
	if w.err != "" && w.err != inputErr {
		d.space()
		d.line(themed(clean(w.err), errorColor, modalBackground, false))
	}
	if m.canFloatDocument() {
		d.space()
	}
	if m.job == "save-network" {
		d.line(m.tr("wizard.network.saving"))
		d.targets = nil
	}
	return d, []wizardButton{
		{"back", m.tr("wizard.cancel")},
		{"test", testLabel},
		{"save-network", m.tr("wizard.network.save")},
	}, m.tr("wizard.network.title")
}

func (m *Model) downloadTestResult(d *wizardDocument) {
	w := &m.wizard
	summary, color := "wizard.network.tests_passed", success
	if w.versionTest.Status == checkFailed {
		summary, color = "wizard.network.version_failed", errorColor
	} else if w.fileTest.Status != checkPassed {
		summary, color = "wizard.network.package_failed", errorColor
	}
	marker := "▸ "
	if w.testDetails {
		marker = "▾ "
	}
	const id = "test-details"
	label := renderButton(marker+m.tr(summary), buttonOptions{
		Kind: buttonText, Surface: modalBackground, TextColor: color, Compact: true, Plain: d.plain,
		Focused: w.focus == id, Hovered: d.hover == id, Disabled: m.wizardControlDisabled(id),
	})
	y := len(d.lines)
	d.line(label)
	d.targets = append(d.targets, hitRegion{ID: id, Y: y, W: min(d.width, ansi.StringWidth(label)), H: len(d.lines) - y})
	if w.testDetails {
		d.check(m.tr("wizard.network.version_query"), w.versionTest)
		d.check(m.tr("wizard.network.file_download"), w.fileTest)
		d.line(themed(m.tr("wizard.network.test_limit"), muted, modalBackground, false))
	}
}
