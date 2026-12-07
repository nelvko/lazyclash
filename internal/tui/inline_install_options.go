package tui

import (
	"path/filepath"
	"runtime"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func (m *Model) installDropdown(id string) components.Dropdown {
	w := &m.wizard
	if id == "setup.method" {
		items := make([]components.MenuItem, 0, 5)
		for _, method := range m.downloadMethods() {
			items = append(items, components.MenuItem{ID: method, Label: m.tr("wizard.method." + method)})
		}
		items = append(items, components.MenuItem{ID: "configure", Label: m.tr("dashboard.setup.configureMethod")})
		return components.Dropdown{Value: m.inlineDownloadRoute().Method, Items: items, FieldFace: true}
	}
	value := "stable"
	if w.localMode {
		value = "local"
	} else if w.specific {
		value = "specific"
	}
	stable := m.tr("dashboard.setup.stable")
	if w.updateCheck.LatestVersion != "" {
		stable = m.tr("dashboard.setup.stableRelease", layout.Clean(w.updateCheck.LatestVersion))
	}
	return components.Dropdown{Value: value, FieldFace: true, Items: []components.MenuItem{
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
			case download.MethodAccelerated:
				return m.focusInlineAddress("prefix")
			case download.MethodProxy:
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
		d.line(reason, theme.Warning)
		return
	}
	osName := runtime.GOOS
	if osName == "linux" {
		osName = "Linux"
	}
	d.line(osName+" / "+release.RecommendedVariant()+" · "+m.installManagerLabel(), theme.Muted)
	d.space()
	d.line(strings.Repeat("─", d.width), theme.Divider)
	if err := m.snapshot.ReleaseDownloadDiagnostic; err != nil {
		d.line(m.localizeError(err), theme.Warning)
		d.space()
	}
	d.installFields(o)
	if !w.localMode && !w.specific {
		failed := w.failedKind == "install-check" && w.err != ""
		if failed {
			notice := inlineInstallDocument{model: m, width: d.width - 1}
			// Start the message at the first button face, after its focus gutter.
			notice.line(" "+m.tr("dashboard.setup.versionCheckFailed"), theme.Warning)
			notice.space()
			notice.buttons(
				wizardButton{"change-route", m.tr("dashboard.setup.changeRoute")},
				wizardButton{"choose-file", m.tr("dashboard.setup.chooseFile")},
				wizardButton{"resolve", m.tr("wizard.retry")},
			)
			marker := layout.Block{Lines: make([]string, len(notice.Lines))}
			for i := range marker.Lines {
				marker.Lines[i] = theme.Render("▌", theme.Warning, theme.Panel, false)
			}
			d.space()
			d.Append(components.Join(0, marker, notice.Block))
			d.space()
		} else if !m.busy && !m.inlineRouteChanged() && m.inlineVersionCtx == nil && w.updateCheck.LatestVersion == "" && w.err == "" {
			d.control("resolve", m.tr("wizard.version.check_again"))
		}
	}
	if m.busy && (m.job == "resolve" || m.job == "prepare") {
		d.line(m.spinner.View()+" "+layout.Clean(m.message), theme.Muted)
	}
	if w.err != "" && w.failedKind != "install-check" {
		d.line(layout.Clean(w.err), theme.Error)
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
		d.line(m.tr("dashboard.setup.installCancelled"), theme.Muted)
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
	actionWidth := ansi.StringWidth(action.Lines[0])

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
	selector := func(id string, choice components.Dropdown, width int) layout.Block {
		face, hit := choice.Render(id, dashboardButtonOptions(id, o, false, theme.Panel), m.menu.DropdownOpen(id), width)
		return layout.Block{Lines: []string{face}, Targets: []layout.Region{hit}}
	}
	labeled := func(label string, width int, control layout.Block) layout.Block {
		b := layout.Block{Lines: []string{layout.Pad(theme.Render(label, theme.Muted, theme.Panel, false), width)}}
		b.Append(control)
		return b
	}
	sourceFace := selector("setup.version", source, sourceWidth)
	if m.snapshot.ReleaseDownloadDiagnostic != nil {
		sourceFace = layout.Block{Lines: []string{m.tr("dashboard.setup.file")}}
	}
	sourceField := labeled(m.tr("dashboard.setup.source"), sourceWidth, sourceFace)
	var tagField, routeField layout.Block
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
				input.Placeholder = layout.Clean(w.updateCheck.LatestVersion)
			}
			tagField = labeled(m.tr("dashboard.setup.tag"), sourceWidth, d.field("version-input", input, sourceWidth))
		}
	}
	if stack {
		d.Append(sourceField)
		if len(tagField.Lines) > 0 {
			d.space()
			d.Append(tagField)
		}
		d.space()
		d.Append(routeField)
		d.Append(d.installRouteAddress(d.width))
		d.space()
		d.buttonGroup([]wizardButton{{"install", install}}, true)
	} else {
		button := layout.Block{Lines: []string{""}}
		button.Append(action.Block)
		d.Append(components.Join(gap, sourceField, routeField, button))
		address := d.installRouteAddress(d.width - sourceWidth - gap)
		if len(address.Lines) > 0 || len(tagField.Lines) > 0 {
			d.space()
			if len(tagField.Lines) == 0 {
				tagField.Lines = []string{strings.Repeat(" ", sourceWidth)}
			}
			d.Append(components.Join(gap, tagField, address))
		}
	}
	if path := strings.TrimSpace(w.local.Value()); w.localMode && path != "" && !filepath.IsAbs(path) {
		d.line(m.tr("dashboard.setup.pathHint"), theme.Muted)
	}
}

func (d *inlineInstallDocument) installRouteAddress(width int) layout.Block {
	m, w := d.model, &d.model.wizard
	if w.localMode {
		return layout.Block{}
	}
	address := inlineInstallDocument{model: m, width: width}
	var id, label string
	input := w.prefix
	switch m.inlineDownloadRoute().Method {
	case download.MethodAccelerated:
		id, label = "prefix", m.tr("wizard.network.prefix")
		input.Placeholder = "https://mirror.example/"
	case download.MethodProxy:
		id, label, input = "proxy-url", m.tr("wizard.network.proxy_url"), w.proxy
		input.Placeholder = "http://127.0.0.1:7890"
	default:
		return layout.Block{}
	}
	address.line(label, theme.Muted)
	address.Append(address.field(id, input, address.width))
	return address.Block
}
