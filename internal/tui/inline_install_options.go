package tui

import (
	"path/filepath"
	"runtime"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/downloadnet"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/service"
)

func (m *Model) installDropdown(id string) dropdown {
	w := &m.wizard
	if id == "setup.method" {
		items := make([]menuItem, 0, 5)
		for _, method := range m.downloadMethods() {
			items = append(items, menuItem{ID: method, Label: m.tr("wizard.method." + method)})
		}
		items = append(items, menuItem{ID: "configure", Label: m.tr("dashboard.setup.configureMethod")})
		return dropdown{Value: m.inlineDownloadRoute().Method, Items: items, FieldFace: true}
	}
	value := "stable"
	if w.localMode {
		value = "local"
	} else if w.specific {
		value = "specific"
	}
	stable := m.tr("dashboard.setup.stable")
	if w.updateCheck.LatestVersion != "" {
		stable = m.tr("dashboard.setup.stableRelease", clean(w.updateCheck.LatestVersion))
	}
	return dropdown{Value: value, FieldFace: true, Items: []menuItem{
		{ID: "stable", Label: stable},
		{ID: "specific", Label: m.tr("dashboard.setup.pinned")},
		{ID: "local", Label: m.tr("dashboard.setup.file")},
	}}
}

func (m *Model) applyInstallChoice(trigger, choice string) tea.Cmd {
	w := &m.wizard
	if !w.inline || w.step != stepVersion || !m.pageSelectionMenuAvailable("overview") || choice == "" {
		return nil
	}
	control := m.installDropdown(trigger)
	if control.Value == choice {
		return nil
	}
	m.blurInlineInput()
	if trigger == "setup.method" {
		w.focus = "method"
		if choice == "configure" {
			m.openNetwork()
			return nil
		}
		m.selectDownloadMethod(choice)
		w.installRequested = false
		if !m.inlineRouteChanged() {
			w.resetDownloadDraft()
			if !w.specific && w.updateCheck.LatestVersion == "" {
				return m.checkInstallVersion()
			}
			return nil
		}
		if m.inlineDownloadRoute().ValidateForSave() != nil {
			switch choice {
			case downloadnet.MethodAccelerated:
				return m.focusInlineAddress("prefix")
			case downloadnet.MethodProxy:
				return m.focusInlineAddress("proxy-url")
			}
		}
		return m.saveInlineRoute()
	}
	if choice == "local" {
		return m.beginInlineInstall(true, false)
	}
	var cmd tea.Cmd
	if w.localMode {
		w.specific = choice == "specific"
		cmd = m.wizardActivate("local-mode")
	} else {
		cmd = m.wizardActivate("version-mode")
	}
	m.focus = trigger
	if w.specific {
		m.focus, w.focus = "setup.version-input", "version-input"
		w.version.Focus()
	}
	m.revealContentFocus()
	return cmd
}

func (m *Model) installManagerLabel() string {
	return managerLabel(m.locale, m.snapshot.Capabilities)
}

func managerLabel(locale i18n.Localizer, c app.Capabilities) string {
	if c.Runtime.Supported && (c.Backend == service.SystemdBackend || c.Backend == service.BuiltinBackend) {
		manager := locale.T("runtime.backend." + c.Backend)
		switch c.Scope {
		case "system":
			return locale.T("dashboard.setup.systemManager", manager)
		case "user":
			return locale.T("dashboard.setup.userManager", manager)
		}
	}
	return locale.T("dashboard.status.unavailable")
}

func (d *inlineInstallDocument) installOptions(o dashboardOptions) {
	m := d.model
	w := &m.wizard
	if reason := installPlatformReason(m.snapshot, m.locale); reason != "" {
		d.space()
		d.line(reason, warning)
		return
	}
	osName := runtime.GOOS
	if osName == "linux" {
		osName = "Linux"
	}
	d.line(osName+" / "+mihomo.RecommendedVariant()+" · "+m.installManagerLabel(), muted)
	d.space()
	d.line(strings.Repeat("─", d.width), divider)
	if err := m.snapshot.ReleaseDownloadDiagnostic; err != nil {
		d.line(m.localizeError(err), warning)
		d.space()
	}
	d.installFields(o)
	if !w.localMode && !w.specific {
		failed := w.failedKind == "install-check" && w.err != ""
		if failed {
			notice := inlineInstallDocument{model: m, width: d.width - 1}
			// Start the message at the first button face, after its focus gutter.
			notice.line(" "+m.tr("dashboard.setup.versionCheckFailed"), warning)
			notice.space()
			notice.buttons(
				wizardButton{"change-route", m.tr("dashboard.setup.changeRoute")},
				wizardButton{"choose-file", m.tr("dashboard.setup.chooseFile")},
				wizardButton{"resolve", m.tr("wizard.retry")},
			)
			marker := dashboardBlock{lines: make([]string, len(notice.lines))}
			for i := range marker.lines {
				marker.lines[i] = themed("▌", warning, panel, false)
			}
			d.space()
			d.append(joinDashboardBlocks(0, marker, notice.dashboardBlock))
			d.space()
		} else if !m.busy && !m.inlineRouteChanged() && m.inlineVersionCtx == nil && w.updateCheck.LatestVersion == "" && w.err == "" {
			d.control("resolve", m.tr("wizard.version.check_again"))
		}
	}
	if m.busy && (m.job == "resolve" || m.job == "prepare") {
		d.line(m.spinner.View()+" "+clean(m.message), muted)
	}
	if w.err != "" && w.failedKind != "install-check" {
		d.line(clean(w.err), errorColor)
		if w.failedKind != "save-network" {
			var actions []wizardButton
			if !w.localMode {
				actions = append(actions, wizardButton{"network", m.tr("dashboard.setup.changeRoute")})
			}
			d.buttons(append(actions, wizardButton{"resolve", m.tr("wizard.retry")})...)
		}
	}
	if w.installCancelled {
		d.space()
		d.line(m.tr("dashboard.setup.installCancelled"), muted)
	}
}

// Source and route each own a column. Their optional editors appear underneath,
// so changing the source or route leaves the main controls in place.
func (d *inlineInstallDocument) installFields(o dashboardOptions) {
	m, w := d.model, &d.model.wizard
	source := m.installDropdown("setup.version")
	if source.Value == "stable" && (m.inlineVersionCtx != nil || m.job == "check-update") {
		source.Value, source.Placeholder = "", m.tr("dashboard.setup.checking")
	}
	install := m.tr("wizard.download_install")
	if w.localMode {
		install = m.tr("dashboard.setup.installLocal")
	}
	action := inlineInstallDocument{model: m, width: d.width}
	action.buttons(wizardButton{"install", install})
	actionWidth := ansi.StringWidth(action.lines[0])

	const gap = 1
	const localPathExample = "/usr/local/bin/mihomo"
	space := d.width - actionWidth - 2*gap
	minSource, minRoute := 21, 19
	if w.localMode {
		minSource = ansi.StringWidth(m.tr("dashboard.setup.file")) + 3
		// Account for the Bubbles cursor, the field padding and the clear action.
		minRoute = ansi.StringWidth(localPathExample) + 7
	}
	stack := space < minSource+minRoute
	sourceWidth, routeWidth := d.width, d.width
	if !stack {
		d.space()
		// Give the release number a little more room than the route name.
		sourceWidth = max(minSource, min(space*4/7, space-minRoute))
		routeWidth = space - sourceWidth
	}
	selector := func(id string, choice dropdown, width int) dashboardBlock {
		face, hit := choice.render(id, dashboardButtonOptions(id, o, false, panel), m.menu.dropdownOpen(id), width)
		return dashboardBlock{lines: []string{face}, targets: []hitRegion{hit}}
	}
	labeled := func(label string, width int, control dashboardBlock) dashboardBlock {
		b := dashboardBlock{lines: []string{cellPad(themed(label, muted, panel, false), width)}}
		b.append(control)
		return b
	}
	sourceFace := selector("setup.version", source, sourceWidth)
	if m.snapshot.ReleaseDownloadDiagnostic != nil {
		sourceFace = dashboardBlock{lines: []string{m.tr("dashboard.setup.file")}}
	}
	sourceField := labeled(m.tr("dashboard.setup.source"), sourceWidth, sourceFace)
	var tagField, routeField dashboardBlock
	if w.localMode {
		input := w.local
		input.Placeholder = localPathExample
		routeField = labeled(m.tr("dashboard.setup.coreFile"), routeWidth, d.field("local", input, routeWidth))
	} else {
		routeField = labeled(m.tr("dashboard.setup.downloadMethod"), routeWidth, selector("setup.method", m.installDropdown("setup.method"), routeWidth))
		if w.specific {
			input := w.version
			input.Placeholder = "v1.19.34"
			if w.updateCheck.LatestVersion != "" {
				input.Placeholder = clean(w.updateCheck.LatestVersion)
			}
			tagField = labeled(m.tr("dashboard.setup.tag"), sourceWidth, d.field("version-input", input, sourceWidth))
		}
	}
	if stack {
		d.append(sourceField)
		if len(tagField.lines) > 0 {
			d.space()
			d.append(tagField)
		}
		d.space()
		d.append(routeField)
		d.append(d.installRouteAddress(d.width))
		d.space()
		d.buttonGroup([]wizardButton{{"install", install}}, true)
	} else {
		button := dashboardBlock{lines: []string{""}}
		button.append(action.dashboardBlock)
		d.append(joinDashboardBlocks(gap, sourceField, routeField, button))
		address := d.installRouteAddress(d.width - sourceWidth - gap)
		if len(address.lines) > 0 || len(tagField.lines) > 0 {
			d.space()
			if len(tagField.lines) == 0 {
				tagField.lines = []string{strings.Repeat(" ", sourceWidth)}
			}
			d.append(joinDashboardBlocks(gap, tagField, address))
		}
	}
	if path := strings.TrimSpace(w.local.Value()); w.localMode && path != "" && !filepath.IsAbs(path) {
		d.line(m.tr("dashboard.setup.pathHint"), muted)
	}
}

func (d *inlineInstallDocument) installRouteAddress(width int) dashboardBlock {
	m, w := d.model, &d.model.wizard
	if w.localMode {
		return dashboardBlock{}
	}
	address := inlineInstallDocument{model: m, width: width}
	var id, label string
	input := w.prefix
	switch m.inlineDownloadRoute().Method {
	case downloadnet.MethodAccelerated:
		id, label = "prefix", m.tr("wizard.network.prefix")
		input.Placeholder = "https://mirror.example/"
	case downloadnet.MethodProxy:
		id, label, input = "proxy-url", m.tr("wizard.network.proxy_url"), w.proxy
		input.Placeholder = "http://127.0.0.1:7890"
	default:
		return dashboardBlock{}
	}
	address.line(label, muted)
	address.append(address.field(id, input, address.width))
	return address.dashboardBlock
}
