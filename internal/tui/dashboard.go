package tui

import (
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const (
	sidebarWidth     = 20
	sidebarMinWidth  = 115
	sidebarMinHeight = 9
)

func sidebarVisible(width, height int) bool {
	return width >= sidebarMinWidth && height >= sidebarMinHeight
}

type dashboardOptions struct {
	coreNumber           *settingspage.NumberEditor
	settingsTab          settingspage.Tab
	settingsPointerFocus bool

	Locale                          i18n.Localizer
	LanguagePreference              string
	Theme, EffectiveTheme           string
	StartPage                       string
	EditorCommand                   string
	DownloadMethod                  string
	MessageTransient                bool
	MessageInformational            bool
	Width, Height                   int
	Page                            string
	SelectedGroup                   string
	Snapshot                        app.Snapshot
	Focus                           string
	OpenDropdown                    string
	Hover                           string
	Scroll                          int
	Dim                             bool
	Message, Failure                string
	heldNotice                      *notificationOverlay
	Notifications                   []notificationItem
	Spinner                         string
	Help                            string
	EditingInput                    bool
	OverlayOwnsKeys                 bool
	tooltips                        *tooltipState
	HideKeyHints                    bool
	KeyHintsPending                 bool
	SidebarOpen                     bool
	Sidebar                         *sidebarState
	LogoFrame                       int
	LogoIntroFrame                  int
	Busy                            bool
	PendingOperation                string
	CoreAction                      string
	geoMaintenanceBusy              bool
	Now                             time.Time
	PlainButtons                    bool
	Monochrome                      bool
	StateUnavailable                bool
	initialSnapshot                 components.EmptyStateOptions
	Header                          pageHeader
	Runtime                         app.RuntimeSnapshot
	RuntimeReceived, RuntimePending bool
	TrafficHistory                  []trafficPoint
	TrafficNow                      time.Time
	TrafficScale                    trafficChartScale
	overviewCardHeight              int // Zero for content-sized cards.
	ipInfo                          overviewIPState
	websiteTests                    websiteTestState
	websiteSpinnerFrame             string
	websiteDrag                     overviewWebsiteDragState
	websites                        []preferences.Website
	// Body and its targets are relative to the first content row beneath the
	// page header. They are used by the Proxies, Profiles, Connections, Rules and Logs pages.
	Body          string
	BodyTargets   []layout.Region
	BodyRange     bool
	InlineInstall bool
	// BodyTop stays above the scrolling body; its rows share the body width.
	BodyTopRows int
	BodyTop     layout.Block
	// A windowed body supplies only these logical rows, while targets retain
	// their positions in the complete body for clipping and keyboard navigation.
	BodyStart, BodyTotal int
	BodyPinned           layout.Block // Overlays the first rows of the scrolling viewport.
	ProxyRangeLabel      string
	installClock         inlineInstallClock
}

type dashboardLayout struct {
	x, width, y, height   int
	headerX, headerWidth  int
	headerY, headerHeight int
	contentY              int // Top of the content area before any fixed toolbars.
	sidebar               bool
}

func dashboardGeometry(o dashboardOptions) dashboardLayout {
	sidebar := sidebarVisible(o.Width, o.Height)
	width := max(1, o.Width-4)
	left := 2
	if sidebar {
		left = sidebarWidth + 2
		width = max(1, o.Width-left-3)
	}
	headerX, headerWidth := left, width
	if o.Page == "" || o.Page == "overview" {
		left = (o.Width - width) / 2
		if sidebar {
			left = sidebarWidth + (o.Width-sidebarWidth-width)/2
		}
		if !sidebar && o.InlineInstall && o.Width < 38 {
			// The compact setup notice needs the full row at very small sizes.
			width, left = o.Width, 0
		}
	}
	headerY, headerHeight := 0, 1
	if o.Height >= 24 {
		headerY, headerHeight = 1, 3
	}
	hasHeaderActions := o.Page != "" && o.Page != "overview" && o.Page != "settings"
	if o.Page == "profiles" {
		hasHeaderActions = o.Snapshot.ConfigReady || profileview.HasSaved(o.Snapshot.Profiles) && (o.Snapshot.Installed || o.StateUnavailable)
	}
	narrowHeader := o.Width < 70 || o.Page == "proxies" && o.Width < sidebarMinWidth
	if o.Height < 24 && hasHeaderActions && narrowHeader {
		headerHeight++
	}
	contentY := headerHeight
	if o.Height < 24 {
		// Short headers have no lower padding, so retain one separating row.
		contentY++
	}
	bodyY := contentY + o.BodyTopRows
	height := max(0, dashboardContentBottom(o)-bodyY)
	if o.BodyRange && height > 1 {
		height--
	}
	return dashboardLayout{
		x: left, width: width, y: bodyY, height: height,
		headerX: headerX, headerWidth: headerWidth, headerY: headerY, headerHeight: headerHeight,
		contentY: contentY, sidebar: sidebar,
	}
}
func dashboardBodyWidth(o dashboardOptions) int { return dashboardGeometry(o).width }

func dashboardContentBottom(o dashboardOptions) int {
	if o.HideKeyHints {
		return o.Height
	}
	return o.Height - 1
}

type dashboardHeading struct {
	titleX, menuX int
	title, menu   string
}

// If a separate Menu button would truncate the page name, use the page name
// as the menu button and leave the remaining cells for the core status.
func dashboardHeaderTitle(o dashboardOptions, g dashboardLayout, page string) dashboardHeading {
	if g.sidebar {
		return dashboardHeading{titleX: g.headerX, title: page}
	}
	options := dashboardButtonOptions("menu", o, false, theme.Background)
	titleX := max(12, g.headerX)
	if o.Width >= 50 {
		page = logoText(theme.Background, o.Dim) + " " + page
	} else {
		statusWidth := 0
		if !o.Header.coreStatusInBody {
			_, compact, _ := headerCoreState(o)
			statusWidth = ansi.StringWidth(compact) + 1
		}
		right := g.headerX + g.headerWidth
		if titleX+ansi.StringWidth(page)+statusWidth > right {
			options.Compact = true
			const arrow = " ▾"
			// The button's own focus gutter supplies the left inset.
			room := right - statusWidth - ansi.StringWidth(components.Button(arrow, options))
			label := layout.Crop(pageTitle(o.Page, o.Locale), room)
			menu := components.Button(label+arrow, options)
			return dashboardHeading{menu: menu, titleX: ansi.StringWidth(menu) + 1}
		}
	}
	return dashboardHeading{titleX: titleX, title: page, menuX: 1, menu: components.Button(o.Locale.T("dashboard.menu"), options)}
}

func drawDashboard(o dashboardOptions) (string, []layout.Region, int, []notificationOverlay) {
	tr := o.Locale.T
	if o.tooltips == nil {
		o.tooltips = &tooltipState{}
	}
	o.tooltips.anchors, o.tooltips.offscreen = o.tooltips.anchors[:0], layout.Region{}
	if o.Width <= 0 || o.Height <= 0 {
		o.tooltips.dismiss()
		return "", nil, 0, nil
	}
	if o.Page == "" {
		o.Page = "overview"
	}
	g := dashboardGeometry(o)
	rows := make([]string, o.Height)
	for i := range rows {
		rows[i] = theme.Render(strings.Repeat(" ", o.Width), theme.Foreground, theme.Background, o.Dim)
	}
	put := func(x, y int, s string) { layout.PutRows(rows, x, y, s, o.Width) }
	var targets []layout.Region
	tipsEnabled := !o.Dim && !o.SidebarOpen && !o.OverlayOwnsKeys
	add := func(r layout.Region) {
		if !tipsEnabled || o.EditingInput && !r.Tooltip.OnFocus && r.Tooltip.MessageKey == "" {
			if r.TooltipOnly() {
				return
			}
			r.Tooltip = layout.Tooltip{}
		}
		if r, ok := layout.Clip(r, 0, 0, o.Width, o.Height); ok {
			targets = append(targets, r)
		}
	}
	pageText := theme.Render("▎ ", theme.PageTitleMarker, theme.Background, o.Dim) +
		theme.Render(lipgloss.NewStyle().Bold(true).Render(pageTitle(o.Page, o.Locale)), theme.PageTitleForeground, theme.Background, o.Dim)
	if o.Height < 7 || o.Width < 20 {
		o.tooltips.dismiss()
		put(0, 0, dashboardTitle(o, logoText(theme.Background, o.Dim)+" "+pageText, pageText, o.Width))
		if o.Height > 1 {
			put(0, o.Height-1, theme.Render(layout.Pad(tr("dashboard.menuCompact"), o.Width), theme.Muted, theme.ShellBackground, o.Dim))
			add(layout.Region{ID: "menu", X: 0, Y: o.Height - 1, W: min(ansi.StringWidth(tr("dashboard.menu")), o.Width), H: 1})
		}
		return strings.Join(rows, "\n"), targets, 0, nil
	}
	heading := dashboardHeaderTitle(o, g, pageText)
	titleX, titleText := heading.titleX, heading.title
	if heading.menu != "" {
		put(heading.menuX, g.headerY, heading.menu)
		add(layout.Region{ID: "menu", X: heading.menuX, Y: g.headerY, W: ansi.StringWidth(heading.menu), H: 1})
	}
	header, headerX, headerY, headerTargets := renderPageHeader(o, g, titleX, ansi.StringWidth(titleText))
	titleRight := g.headerX + g.headerWidth
	if headerY == g.headerY && header != "" {
		titleRight = min(titleRight, headerX-1)
	}
	titleAction := renderPageTitleAction(o)
	actionWidth := ansi.StringWidth(titleAction)
	titleWidth := max(0, titleRight-titleX)
	if actionWidth+2 >= titleWidth {
		titleAction = ""
	}
	if titleAction != "" {
		titleWidth -= actionWidth + 2
	}
	title := dashboardTitle(o, titleText, pageText, titleWidth)
	put(titleX, g.headerY, title)
	if titleAction != "" {
		x := titleX + ansi.StringWidth(title) + 2
		put(x, g.headerY, titleAction)
		if o.Header.titleAction.enabled && !o.Busy {
			add(layout.Region{ID: o.Header.titleAction.id, X: x, Y: g.headerY, W: actionWidth, H: 1})
		}
	}
	put(headerX, headerY, header)
	for _, hit := range headerTargets {
		add(hit)
	}
	for i, line := range o.BodyTop.Lines {
		if i < o.BodyTopRows {
			put(g.x, g.contentY+i, layout.Pad(line, g.width))
		}
	}
	for _, hit := range o.BodyTop.Targets {
		hit.X += g.x
		hit.Y += g.contentY
		if hit, ok := layout.Clip(hit, g.x, g.contentY, g.width, o.BodyTopRows); ok {
			add(hit)
		}
	}

	var body string
	var bodyTargets []layout.Region
	switch o.Page {
	case "overview":
		if o.InlineInstall {
			body, bodyTargets = o.Body, o.BodyTargets
		} else {
			body, bodyTargets = overviewContent(o, g.width)
		}
	case "settings":
		body, bodyTargets = o.settingsView().Content(g.width)
	default:
		body, bodyTargets = o.Body, o.BodyTargets
	}
	bodyLines := strings.Split(body, "\n")
	if body == "" {
		bodyLines = nil
	}
	total := len(bodyLines)
	if o.BodyTotal > 0 {
		total = o.BodyTotal
	}
	scroll := max(0, min(o.Scroll, max(0, total-g.height)))
	o.Scroll = scroll
	// Pin just the clock when its card heading scrolls out of view.
	if c := o.installClock; c.label != "" && (c.y < scroll || c.y >= scroll+g.height) {
		put(g.x+c.x, g.contentY-1, theme.Render(c.label, theme.Muted, theme.Background, o.Dim))
	}
	pinned := len(o.BodyPinned.Lines)
	for i, line := range o.BodyPinned.Lines {
		put(g.x, g.y+i, line)
	}
	for _, r := range o.BodyPinned.Targets {
		r.X += g.x
		r.Y += g.y
		add(r)
	}
	for i := pinned; i < g.height && scroll+i < total; i++ {
		index := scroll + i - o.BodyStart
		if index >= 0 && index < len(bodyLines) {
			put(g.x, g.y+i, layout.Pad(bodyLines[index], g.width))
		}
	}
	for _, r := range bodyTargets {
		bodyHit := r
		r.X += g.x
		r.Y += g.y - scroll
		r, visible := layout.Clip(r, g.x, g.y+pinned, g.width, g.height-pinned)
		if visible {
			add(r)
		}
		if tipsEnabled && !o.EditingInput && (!visible || r.Tooltip.Owner == "") && bodyHit.Tooltip.Owner != "" && bodyHit.Tooltip.Owner == o.Focus {
			o.tooltips.offscreen = bodyHit
		}
	}
	if total > g.height && g.height > 0 {
		// The marker occupies the outer margin and never consumes card contents.
		marker := "↓"
		if scroll > 0 {
			marker = "↕"
		}
		if scroll+g.height >= total {
			marker = "↑"
		}
		put(min(o.Width-1, g.x+g.width), g.y+g.height-1, theme.Render(marker, theme.Accent, theme.Background, o.Dim))
	}
	if o.BodyRange && g.y+g.height < dashboardContentBottom(o) {
		label := o.ProxyRangeLabel
		if o.BodyTotal == 0 {
			label = proxyVisibleRange(o.Locale, bodyTargets, scroll+pinned, g.height-pinned, g.width)
		}
		put(g.x+max(0, g.width-ansi.StringWidth(label)), g.y+g.height, theme.Render(layout.Crop(label, g.width), theme.Muted, theme.Background, o.Dim))
	}

	if g.sidebar {
		targets = append(targets, drawSidebar(rows, o, false)...)
	}
	if !g.sidebar && o.SidebarOpen {
		menuWidth := min(sidebarWidth, o.Width)
		menuBounds := layout.Region{Y: g.contentY, W: menuWidth, H: max(0, dashboardContentBottom(o)-g.contentY)}
		// Underlying buttons must not receive a click through the navigation menu.
		kept := targets[:0]
		for _, r := range targets {
			if !layout.Overlap(r, menuBounds) {
				kept = append(kept, r)
			}
		}
		targets = append(kept, drawSidebar(rows, o, true)...)
	}
	notifications := notificationLayout(o, headerTargets...)
	for _, notification := range notifications {
		bounds := notification.Bounds
		put(bounds.X, bounds.Y, notification.Content)
		// A Toast owns every cell it covers, including its padding and border.
		// Remove underlying controls so a click cannot pass through the card.
		kept := targets[:0]
		for _, target := range targets {
			if !layout.Overlap(target, bounds) {
				kept = append(kept, target)
			}
		}
		targets = kept
		for _, target := range notification.Targets {
			add(target)
		}
	}

	o.tooltips.sync(targets, o.Focus, o.Hover, o.Locale)
	if !o.HideKeyHints && !o.Dim {
		footer, searchHint := dashboardKeyHints(o)
		put(0, o.Height-1, theme.Render(layout.Pad("  "+footer, o.Width), theme.Foreground, theme.ShellBackground, o.Dim))
		if searchHint.ID != "" {
			searchHint.X += 2
			searchHint.Y = o.Height - 1
			add(searchHint)
		}
	}
	return strings.Join(rows, "\n"), targets, total, notifications
}

// The sidebar and the 1–7 shortcuts follow the start page options.
func navPages() []string {
	return preferences.StartPages()
}

func pageTitle(page string, locales ...i18n.Localizer) string {
	tr := dashboardLocale(locales).T
	switch page {
	case "proxies":
		return tr("dashboard.page.proxies")
	case "profiles":
		return tr("dashboard.page.profiles")
	case "settings":
		return tr("dashboard.page.settings")
	case "rules":
		return tr("dashboard.page.rules")
	case "connections":
		return tr("dashboard.page.connections")
	case "logs":
		return tr("dashboard.page.logs")
	default:
		return tr("dashboard.page.overview")
	}
}

func coreSummary(s app.Snapshot, locales ...i18n.Localizer) (string, string) {
	tr := dashboardLocale(locales).T
	if s.Service.State == "unknown" && s.ServiceError != "" {
		return tr("dashboard.status.unknown"), theme.Error
	}
	if !s.Installed {
		return tr("dashboard.status.notInstalled"), theme.Muted
	}
	if s.ServiceError != "" {
		return tr("dashboard.status.unavailable"), theme.Error
	}
	if s.Service.Active {
		return tr("dashboard.status.running"), theme.Success
	}
	switch s.Service.State {
	case "activating":
		return tr("dashboard.status.starting"), theme.Warning
	case "deactivating":
		return tr("dashboard.status.stopping"), theme.Warning
	case "reloading":
		return tr("dashboard.status.reloading"), theme.Warning
	case "failed":
		return tr("dashboard.status.failed"), theme.Error
	case "unknown", "unsupported":
		return tr("dashboard.status.unavailable"), theme.Error
	}
	return tr("dashboard.status.stopped"), theme.Muted
}

func panelFrame(lines []string, width, height int, o dashboardOptions, edge ...string) []string {
	edgeColor := theme.Divider
	if len(edge) > 0 {
		edgeColor = edge[0]
	}
	if width < 4 {
		result := make([]string, max(1, height))
		for i := range result {
			if i < len(lines) {
				result[i] = layout.Crop(lines[i], width)
			}
		}
		return result
	}
	height = max(height, len(lines)+2)
	result := make([]string, height)
	result[0] = theme.Render("┌"+strings.Repeat("─", width-2)+"┐", edgeColor, theme.Panel, o.Dim)
	for i := 1; i < height-1; i++ {
		content := ""
		if i-1 < len(lines) {
			content = lines[i-1]
		}
		result[i] = theme.Render("│ ", edgeColor, theme.Panel, o.Dim) + theme.Render(layout.Pad(content, width-4), theme.Foreground, theme.Panel, o.Dim) + theme.Render(" │", edgeColor, theme.Panel, o.Dim)
	}
	result[height-1] = theme.Render("└"+strings.Repeat("─", width-2)+"┘", edgeColor, theme.Panel, o.Dim)
	return result
}

func overviewContent(o dashboardOptions, width int) (string, []layout.Region) {
	body := overviewLayout(o, width)
	return strings.Join(body.Lines, "\n"), body.Targets
}

func overviewSetupVisible(o dashboardOptions) bool {
	return !o.StateUnavailable && !o.Snapshot.Installed
}

func dashboardModeLabel(mode string, locale i18n.Localizer) string {
	switch mode {
	case "rule", "global", "direct":
		return locale.T("dashboard.mode." + mode)
	default:
		return layout.Clean(mode)
	}
}

func dashboardLocale(locales []i18n.Localizer) i18n.Localizer {
	if len(locales) > 0 {
		return locales[0]
	}
	return i18n.Localizer{}
}
