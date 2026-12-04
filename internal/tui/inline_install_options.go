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
		return dropdown{Value: w.cfg.Normalized().Method, Items: items, FillWidth: true}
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
	return dropdown{Value: value, FillWidth: true, Items: []menuItem{
		{ID: "stable", Label: stable},
		{ID: "specific", Label: m.tr("dashboard.setup.pinned")},
		{ID: "local", Label: m.tr("dashboard.setup.file")},
	}}
}

func (m *Model) applyInstallChoice(trigger, choice string) tea.Cmd {
	w := &m.wizard
	if !w.inline || w.step != stepVersion || !w.more || !m.pageSelectionMenuAvailable("overview") || choice == "" {
		return nil
	}
	control := m.installDropdown(trigger)
	if control.Value == choice {
		return nil
	}
	if trigger == "setup.method" {
		w.focus = "method"
		m.openNetwork()
		if choice == "configure" {
			return nil
		}
		m.selectDownloadMethod(choice)
		if w.cfg.WithRoute(w.draft).ValidateForSave() != nil {
			// The existing editor owns custom addresses, validation and testing.
			if choice == downloadnet.MethodAccelerated {
				w.focus = "prefix"
			} else if choice == downloadnet.MethodProxy {
				w.focus = "proxy-url"
			}
			if input := m.wizardInput(); input != nil {
				return input.Focus()
			}
			return nil
		}
		return m.saveNetwork()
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

// The summary and the form share one grid. Editing replaces the value
// with its control, leaving read-only rows in the same order and position.
func (parent *inlineInstallDocument) installOptions(o dashboardOptions) {
	m := parent.model
	w := &m.wizard
	d := inlineInstallDocument{model: m, width: min(parent.width, 47)}
	if reason := installPlatformReason(m.snapshot, m.locale); reason != "" {
		d.line(reason, warning)
		parent.append(d.dashboardBlock)
		return
	}
	if err := m.snapshot.ReleaseDownloadDiagnostic; err != nil {
		d.line(m.localizeError(err), warning)
		d.space()
	}
	release, platform := m.tr("dashboard.setup.release"), m.tr("dashboard.setup.platform")
	manager, method := m.tr("dashboard.setup.manager"), m.tr("dashboard.setup.downloadMethod")
	pathLabel, tag := m.tr("dashboard.setup.coreFile"), m.tr("dashboard.setup.tag")
	labelWidth, columnGap := 10, 2
	if m.width <= 50 {
		labelWidth, columnGap = 8, 1
	}
	labelWidth = max(labelWidth, ansi.StringWidth(release), ansi.StringWidth(platform), ansi.StringWidth(manager), ansi.StringWidth(method), ansi.StringWidth(pathLabel), ansi.StringWidth(tag))
	stack := w.more && (m.width <= 41 || d.width < labelWidth+columnGap+16)
	valueWidth := d.width
	if !stack {
		valueWidth -= labelWidth + columnGap
	}
	row := func(label string, value dashboardBlock) {
		if w.more && len(d.lines) != 0 && d.lines[len(d.lines)-1] != "" {
			d.space()
		}
		title := themed(label, muted, panel, false)
		if stack {
			d.lines = append(d.lines, title)
		} else {
			left := dashboardBlock{lines: []string{cellPad(title, labelWidth)}}
			if len(value.targets) != 0 && len(value.lines) > 1 {
				left.lines = append([]string{""}, left.lines...)
			}
			value = joinDashboardBlocks(columnGap, left, value)
		}
		d.append(value)
	}
	readout := func(value string) dashboardBlock {
		return dashboardBlock{lines: strings.Split(wrapText(value, valueWidth), "\n")}
	}
	selector := func(id string, control dropdown) dashboardBlock {
		face, hit := control.render(id, dashboardButtonOptions(id, o, false, panel), m.menu.dropdownOpen(id), valueWidth)
		return dashboardBlock{lines: []string{face}, targets: []hitRegion{hit}}
	}

	version := m.installDropdown("setup.version")
	if w.more && m.snapshot.ReleaseDownloadDiagnostic == nil {
		row(release, selector("setup.version", version))
	} else {
		value := version.label()
		if w.localMode {
			value = m.tr("dashboard.setup.localRelease")
		} else if w.specific {
			value = clean(strings.TrimSpace(w.version.Value()))
			if value == "" {
				value = m.tr("dashboard.setup.noVersion")
			} else {
				value = "Mihomo " + value
			}
		}
		row(release, readout(value))
	}
	if !w.localMode && !w.specific {
		pending := m.job == "check-update"
		failed := w.failedKind == "install-check" && w.err != ""
		if pending || failed {
			notice := inlineInstallDocument{model: m, width: d.width - 1}
			message := m.tr("dashboard.setup.versionCheckFailed")
			color, railColor := warning, warning
			if pending {
				message = m.tr("dashboard.setup.checking")
				color, railColor = muted, pageTitleMarker
			}
			// Start the message at the first button face, after its focus gutter.
			notice.line(" "+message, color)
			if !pending {
				notice.space()
				notice.buttons(
					wizardButton{"change-route", m.tr("dashboard.setup.changeRoute")},
					wizardButton{"choose-file", m.tr("dashboard.setup.chooseFile")},
					wizardButton{"resolve", m.tr("wizard.retry")},
				)
			}
			marker := dashboardBlock{lines: make([]string, len(notice.lines))}
			for i := range marker.lines {
				marker.lines[i] = themed("▌", railColor, panel, false)
			}
			d.space()
			d.append(joinDashboardBlocks(0, marker, notice.dashboardBlock))
			d.space()
		} else if !m.busy && w.updateCheck.LatestVersion == "" && w.err == "" {
			d.control("resolve", m.tr("wizard.version.check_again"))
		}
	}
	if w.localMode {
		path := strings.TrimSpace(w.local.Value())
		if w.more {
			input := w.local
			input.Placeholder = "/usr/local/bin/mihomo"
			field := inlineInstallDocument{dashboardBlock: d.field("local", input, valueWidth), model: m, width: valueWidth}
			if path != "" && !filepath.IsAbs(path) {
				field.line(m.tr("dashboard.setup.pathHint"), muted)
			}
			row(pathLabel, field.dashboardBlock)
		} else {
			if path == "" {
				path = m.tr("dashboard.setup.noFile")
			}
			row(pathLabel, readout(clean(path)))
		}
	} else if w.specific && w.more {
		input := w.version
		input.Placeholder = "v1.19.34"
		if w.updateCheck.LatestVersion != "" {
			input.Placeholder = clean(w.updateCheck.LatestVersion)
		}
		row(tag, d.field("version-input", input, valueWidth))
	}
	row(platform, readout(runtime.GOOS+" / "+mihomo.RecommendedVariant()))
	row(manager, readout(m.installManagerLabel()))
	if !w.localMode {
		if w.more {
			row(method, selector("setup.method", m.installDropdown("setup.method")))
		} else {
			row(method, readout(m.wizardSourceName(w.cfg)))
		}
	}
	if m.busy && (m.job == "resolve" || m.job == "prepare") {
		d.line(m.spinner.View()+" "+clean(m.message), muted)
	}
	if w.err != "" && w.failedKind != "install-check" {
		d.line(clean(w.err), errorColor)
		if w.localMode {
			d.buttons(wizardButton{"resolve", m.tr("wizard.retry")})
		} else {
			d.buttons(wizardButton{"network", m.tr("dashboard.setup.changeRoute")}, wizardButton{"resolve", m.tr("wizard.retry")})
		}
	}
	if w.installCancelled {
		d.space()
		d.line(m.tr("dashboard.setup.installCancelled"), muted)
	}
	edit, install := m.tr("dashboard.setup.more"), m.tr("wizard.download_install")
	if w.more {
		edit = m.tr("dashboard.setup.less")
	}
	if w.localMode {
		install = m.tr("dashboard.setup.installLocal")
	}
	var actions []wizardButton
	if m.snapshot.ReleaseDownloadDiagnostic == nil {
		actions = append(actions, wizardButton{"more", edit})
	}
	d.actionFooter(append(actions, wizardButton{"install", install})...)
	parent.append(d.dashboardBlock)
}
