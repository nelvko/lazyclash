package tui

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const (
	customizationWideWidth     = 110
	customizationPreviewPrefix = "customization.preview."
	customizationRailPrefix    = "customization.rail."
	customizationRailPreview   = "customization.rail-preview"
	workspacePreviewByteLimit  = 96 << 10
)

const (
	workspaceGlobalItem = iota
	workspaceProfileItem
	workspaceRulesItem
	workspaceProxiesItem
	workspaceGroupsItem
)

const (
	workspacePreviewItem = -1 - iota
	workspaceProfileHeading
	workspaceGlobalDivider
)

// Keep display, hit testing and keyboard navigation in the same order.
// Headings and separators are not focus targets.
var workspaceRailRows = [...]int{
	workspacePreviewItem, workspaceProfileHeading, workspaceProfileItem,
	workspaceRulesItem, workspaceProxiesItem, workspaceGroupsItem,
	workspaceGlobalDivider, workspaceGlobalItem,
}

func workspaceRailID(home bool, row int) string {
	switch row {
	case workspacePreviewItem:
		if home {
			return customizationRailPreview
		}
		return customBack
	case workspaceProfileHeading, workspaceGlobalDivider:
		return ""
	default:
		return customizationRailAction(home, row)
	}
}

func customizationRailAction(home bool, index int) string {
	if home {
		return customizationAction(index)
	}
	return customizationRailPrefix + strconv.Itoa(index)
}

var customizationPreviewTabs = [...]string{"source", "effective", "diff", "diagnostics"}

func incrementalPreviewKind(page string) string {
	if kind, ok := strings.CutPrefix(page, "delta-"); ok && isIncrementalPage(kind) {
		return kind
	}
	return ""
}

// Use the same concise type in the rail, a narrow detail, and the expanded
// document. The editor's action title remains separate.
func workspaceIncrementalTitle(kind string) string {
	if kind == "groups" {
		return "workspace.proxy_groups"
	}
	return kind
}

func (c *customizationEditor) incrementalPreview() bool {
	return incrementalPreviewKind(c.page.name) != ""
}

func (c *customizationEditor) aggregatePreview(wide bool) bool {
	return c.page.name == "preview" || wide && c.page.name == "hub"
}

func (c *customizationEditor) savedIncrementalYAML() string {
	switch incrementalPreviewKind(c.page.name) {
	case "rules":
		return c.savedDocuments.Rules
	case "proxies":
		return c.savedDocuments.Proxies
	case "groups":
		return c.savedDocuments.Groups
	}
	return ""
}

// workspacePage identifies the readonly workbench panes and its narrow list.
func (c *customizationEditor) workspacePage() bool {
	switch c.page.name {
	case "hub", "preview", "profile":
		return true
	default:
		return c.incrementalPreview()
	}
}

func (c *customizationEditor) scope() bool {
	return c.page.name == "profile" || c.page.name == globalOverridePage
}

func (c *customizationEditor) railVisible(wide bool) bool {
	if c.draft.Token == "" {
		return false
	}
	switch c.page.name {
	case "hub":
		return true
	case "profile", "preview":
		return wide
	default:
		return wide && c.incrementalPreview()
	}
}

func (m *Model) customizationWide() bool {
	return m.width >= customizationWideWidth && m.modalHeight() >= 15
}

// A wide workspace can already be browsing the aggregate pane inline.
// Keep that pane active on resize, instead of dropping back to the narrow list.
func (m *Model) keepWorkspacePreviewOnResize(wasWide bool) {
	c := &m.profileDialogs.customization
	if !wasWide || m.customizationWide() || c.page.name != "hub" || m.form != customizationForm && c.viewerTitle == "" {
		return
	}
	focus := c.page.focus
	if focus != customDocument && focus != customOpenDocument && focus != customClose && !workspaceDiffScopeID(focus) && !strings.HasPrefix(focus, customizationPreviewPrefix) {
		return
	}
	c.page.focus = customizationRailPreview
	c.open("preview")
	c.page.focus = focus
}

func (m *Model) workspacePreviewInRail() bool {
	c := &m.profileDialogs.customization
	return m.customizationWide() && c.railVisible(true)
}

func (m *Model) workspaceRailIDs() []string {
	c := &m.profileDialogs.customization
	if !c.railVisible(m.customizationWide()) {
		return nil
	}
	var ids []string
	home := c.page.name == "hub"
	for _, row := range workspaceRailRows {
		if id := workspaceRailID(home, row); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

func (c *customizationEditor) currentOverride(global bool) (raw []byte, present, enabled bool) {
	if global {
		if c.page.name == globalOverridePage {
			if c.global == nil {
				return nil, false, false
			}
			return c.global.Bytes, len(c.global.Bytes) != 0, c.global.OverrideEnabled
		}
		return c.draft.GlobalOverride, c.draft.HasGlobalOverride, c.draft.GlobalOverrideEnabled
	}
	return c.draft.ProfileOverride, c.draft.HasProfileOverride, c.draft.ProfileOverrideEnabled
}

func (m *Model) customizationRail() []customizationItem {
	c := &m.profileDialogs.customization
	if c.draft.Token == "" {
		return nil
	}
	rows := m.customizationItems(globalOverridePage, "profile", "rules", "proxies", "groups")
	rows[workspaceGroupsItem].label = m.tr("customization." + workspaceIncrementalTitle("groups"))
	rows[workspaceGlobalItem].label = m.tr("customization.global_menu")
	rows[workspaceProfileItem].label = m.tr("customization.workspace.profile_yaml")
	for _, i := range []int{workspaceGlobalItem, workspaceProfileItem} {
		_, present, enabled := c.currentOverride(i == workspaceGlobalItem)
		if i == workspaceGlobalItem && present {
			rows[i].note = m.customizationOverrideStatus(true, enabled)
		} else {
			rows[i].note = m.localOverrideStatus(present, enabled)
		}
	}
	return rows
}

func (c *customizationEditor) syncRailFocus() {
	if raw, ok := strings.CutPrefix(c.page.focus, "customization.row."); ok {
		if index, err := strconv.Atoi(raw); err == nil {
			c.page.selected = index
		}
	}
}

func (m *Model) customizationHomeDirection(key string) bool {
	c := &m.profileDialogs.customization
	delta := 0
	switch key {
	case "up", "k", "left", "h":
		delta = -1
	case "down", "j", "right", "l":
		delta = 1
	case "home":
		delta = -len(m.customizationRail()) - 1
	case "end":
		delta = len(m.customizationRail()) + 1
	default:
		return false
	}
	if tab, ok := strings.CutPrefix(c.page.focus, customizationPreviewPrefix); ok {
		i := max(0, slices.Index(customizationPreviewTabs[:], tab))
		c.page.focus = customizationPreviewPrefix + customizationPreviewTabs[min(max(0, i+delta), len(customizationPreviewTabs)-1)]
		return true
	}
	ids := m.workspaceRailIDs()
	if len(ids) == 0 {
		return false
	}
	i := slices.Index(ids, c.page.focus)
	if i < 0 {
		return false
	}
	next := min(max(0, i+delta), len(ids)-1)
	if m.customizationWide() && i != next {
		if ids[next] == workspaceRailID(c.page.name == "hub", workspaceGlobalItem) {
			c.page.focus = ids[next] // A link opens only on activation.
			return true
		}
		if next > 0 {
			for _, row := range workspaceRailRows {
				if row >= 0 && workspaceRailID(c.page.name == "hub", row) == ids[next] {
					m.selectWorkspaceDetail(row, true)
					return true
				}
			}
		}
		if c.page.name != "hub" {
			c.back()
			c.page.focus = customizationRailPreview
			return true
		}
	}
	c.page.focus = ids[next]
	if c.page.name == "hub" {
		c.syncRailFocus()
	}
	return true
}

func (m *Model) workspaceDiagnosticCount() int {
	c := &m.profileDialogs.customization
	count := len(c.draft.View.Notices) + len(c.draft.View.Managed)
	if c.draft.BuildError != nil {
		count++
	}
	return count
}

// The full viewer uses the same byte source, including a disabled layer's saved YAML.
func (m *Model) workspaceDocument() (title string, raw []byte, available bool) {
	c := &m.profileDialogs.customization
	if c.scope() {
		raw, available, _ = c.currentOverride(c.page.name != "profile")
		return "workspace.saved_yaml", raw, available
	}
	if kind := incrementalPreviewKind(c.page.name); kind != "" {
		raw = []byte(c.savedIncrementalYAML())
		return workspaceIncrementalTitle(kind), raw, len(raw) != 0
	}
	if !c.aggregatePreview(m.customizationWide()) {
		return "", nil, false
	}
	switch c.previewTab {
	case "source":
		return "source", c.draft.Source, len(c.draft.Source) != 0
	case "effective":
		return "effective", c.draft.Effective, len(c.draft.Effective) != 0
	case "diff":
		_, _, _, available := m.workspaceDiffInputs()
		return "diff", nil, available
	case "diagnostics":
		return "diagnostics", nil, m.workspaceDiagnosticCount() > 0
	}
	return "", nil, false
}

// An enlarged viewer is useful for diffs or configs actually cut by the
// preview's byte cap. Ordinary viewport scrolling does not need another view.
func (m *Model) workspaceFullDocumentLabel() string {
	title, raw, available := m.workspaceDocument()
	if !available {
		return ""
	}
	switch title {
	case "workspace.saved_yaml":
		return "workspace.open_document"
	case "diff":
		return "workspace.expand_view"
	default:
		if workspacePreviewLimited(len(raw)) {
			return "workspace.expand_view"
		}
	}
	return ""
}

func (m *Model) workspaceTargetVisible(id string) bool {
	return slices.ContainsFunc(m.targets, func(target layout.Region) bool { return target.ID == id })
}

func (m *Model) openWorkspaceDocument() tea.Cmd {
	if m.workspaceFullDocumentLabel() == "" ||
		!m.profileDialogs.customization.scope() && !m.workspaceTargetVisible(customOpenDocument) {
		return nil
	}
	title, raw, _ := m.workspaceDocument()
	return m.openCustomizationPreview(title, raw)
}

func (m *Model) paintWorkspaceRail(surface components.Surface, x, y, width, height int) []layout.Region {
	c := &m.profileDialogs.customization
	items := m.customizationRail()
	if len(items) == 0 || height < 1 {
		return nil
	}
	home := c.page.name == "hub"
	var hits []layout.Region
	tile := func(index, top int) {
		id := workspaceRailID(home, index)
		var item customizationItem
		var selected bool
		if index == workspacePreviewItem {
			item.label = m.tr("customization.workspace.preview")
			selected = c.aggregatePreview(m.customizationWide())
		} else {
			item = items[index]
			selected = c.page.name == item.action || incrementalPreviewKind(c.page.name) == item.action
		}
		bg, icon := theme.GridCardBackground, " "
		if selected {
			bg = theme.ButtonSelectedBackground
		} else if c.page.focus == id || m.hover == id {
			bg = theme.SelectionBackground
		}
		if c.page.focus == id {
			icon = "›"
		} else if selected && m.buttonPlain() {
			icon = "*"
		}
		marker := theme.Render(icon, theme.Focus, bg, false)
		titleWidth := width - 4
		if index == workspaceGlobalItem {
			titleWidth-- // The trailing margin supplies the other cell beside the chevron.
		}
		label, note := item.label, ""
		fits := func(left, right string) bool {
			return ansi.StringWidth(left)+ansi.StringWidth(right)+1 <= titleWidth
		}
		switch index {
		case workspacePreviewItem:
			if count := m.workspaceDiagnosticCount(); count > 0 {
				badge := strconv.Itoa(count)
				if fits(label, badge) {
					note = theme.Render(badge, theme.Warning, bg, false)
				}
			}
		case workspaceGlobalItem, workspaceProfileItem:
			ink := theme.Muted
			if _, _, enabled := c.currentOverride(index == workspaceGlobalItem); enabled {
				ink = theme.Success
			}
			if !fits(label, item.note) {
				if index == workspaceGlobalItem {
					label = m.tr("customization.scope.global")
				} else {
					label = "YAML"
				}
			}
			note = theme.Render(layout.Crop(item.note, max(0, titleWidth)), ink, bg, false)
		default:
			note = m.workspaceOperationNote(c.savedCounts[index-workspaceRulesItem], label, bg, titleWidth)
		}
		body := " " + marker + " " + layout.Pair(label, note, titleWidth)
		if index == workspaceGlobalItem {
			body += " " + theme.Render("›", theme.Muted, bg, false)
		}
		surface.Put(x, top, theme.Render(layout.Pad(layout.Crop(body, width), width), theme.Foreground, bg, false))
		if !m.busy {
			hits = append(hits, surface.Screen(layout.Region{ID: id, X: x, Y: top, W: width, H: 1}))
		}
	}
	for i, item := range workspaceRailRows {
		if id := workspaceRailID(home, item); id != "" && id == c.page.focus {
			c.railTop = min(max(c.railTop, i-height+1), i)
			break
		}
	}
	c.railTop = min(max(0, c.railTop), max(0, len(workspaceRailRows)-height))
	for i, item := range workspaceRailRows[c.railTop:min(len(workspaceRailRows), c.railTop+height)] {
		switch item {
		case workspaceProfileHeading:
			heading := layout.Crop(m.tr("customization.scope.profile"), width)
			text := lipgloss.NewStyle().Bold(true).Render(heading)
			surface.Put(x, y+i, theme.Render(text, theme.Accent, modalBackground, false))
		case workspaceGlobalDivider:
			surface.Put(x+2, y+i, theme.Render(strings.Repeat("─", max(0, width-4)), theme.Divider, modalBackground, false))
		default:
			tile(item, y+i)
		}
	}
	return hits
}

func (m *Model) paintWorkspacePreview(surface components.Surface, x, y, width, height int) []layout.Region {
	if height <= 0 {
		return nil
	}
	c := &m.profileDialogs.customization
	tabs := components.Tabs{
		Selected: customizationPreviewPrefix + c.previewTab, Focused: c.page.focus, Hovered: m.hover,
		Variant: components.LineTabs, Surface: modalBackground,
		Plain: m.buttonPlain(), Gap: 2,
	}
	if height <= 8 {
		tabs.Variant, tabs.Compact = components.MinimalTabs, true
	}
	for _, tab := range customizationPreviewTabs {
		item := components.Tab{ID: customizationPreviewPrefix + tab, Label: m.tr("customization.preview." + tab), Disabled: m.busy}
		if tab == "diagnostics" {
			if count := m.workspaceDiagnosticCount(); count > 0 {
				item.Count = strconv.Itoa(count)
			}
		}
		tabs.Items = append(tabs.Items, item)
	}
	block := tabs.Layout(width)
	if len(block.Lines)+1 >= height {
		tabs.Variant, tabs.Compact, tabs.Gap = components.MinimalTabs, true, 1
		for i, tab := range customizationPreviewTabs {
			tabs.Items[i].Label = m.tr("customization.preview_short." + tab)
		}
		block = tabs.Layout(width)
	}
	block.Lines = block.Lines[:min(height, len(block.Lines))]
	block.Targets = slices.DeleteFunc(block.Targets, func(target layout.Region) bool { return target.Y >= height })
	hits := surface.PutBlock(x, y, block)
	y += len(block.Lines)
	if remaining := height - len(block.Lines); remaining > 0 {
		hits = append(hits, m.paintWorkspaceDocument(surface, x, y, width, remaining)...)
	}
	return hits
}

func (m *Model) paintOverrideScope(surface components.Surface, x, y, width, height int) []layout.Region {
	c := &m.profileDialogs.customization
	global := c.page.name != "profile"
	_, present, enabled := c.currentOverride(global)
	if !present {
		// Keep the existing empty-state headings. The wide rail already
		// labels the local scope; leave a narrow title only when it fits.
		if !global && !m.customizationWide() && height > 1 {
			title := m.tr("customization.workspace.profile_yaml")
			surface.Put(x, y, theme.Render(layout.Crop(title, width), theme.Accent, modalBackground, false))
			y++
			height--
		}
		if height < 1 {
			return nil
		}
		if c.page.name == globalOverridePage && c.global == nil {
			// An unavailable snapshot isn't proof that the global YAML is empty.
			description := m.tr("customization.scope.global_description")
			surface.Put(x, y, theme.Render(layout.Crop(description, width), theme.Muted, modalBackground, false))
			return nil
		}
		hint := ""
		if global {
			hint = m.tr("customization.workspace.empty_global_hint")
		}
		paintCustomizationEmpty(surface, x, y, width, height, m.tr("customization.workspace.no_yaml"), hint)
		return nil
	}
	if !global && !c.railVisible(m.customizationWide()) {
		title := m.tr("customization.workspace.local_title")
		status := theme.Render(m.localOverrideStatus(true, enabled), overrideStatusColor(enabled), modalBackground, false)
		surface.Put(x, y, layout.Pair(theme.Render(title, theme.Accent, modalBackground, false), status, width))
		y++
		height--
	}
	return m.paintWorkspaceDocument(surface, x, y, width, height)
}

func (m *Model) localOverrideStatus(present, enabled bool) string {
	if !present {
		return m.tr("customization.workspace.unset")
	}
	if !enabled {
		return m.tr("customization.disabled")
	}
	return m.tr("customization.workspace.configured")
}

func overrideStatusColor(enabled bool) string {
	if enabled {
		return theme.Success
	}
	return theme.Muted
}

func (m *Model) overridePreviewStatus(enabled bool) string {
	return theme.Render(m.customizationOverrideStatus(true, enabled), overrideStatusColor(enabled), modalBackground, false)
}

// Center one row above the middle of the document body, leaving the
// footer in its own position even in a short terminal.
func paintCustomizationEmpty(surface components.Surface, x, y, width, height int, label, hint string) {
	if width <= 0 || height <= 0 {
		return
	}
	content := layout.Block{Lines: []string{theme.Render(layout.Crop(label, width), theme.Muted, modalBackground, false)}}
	if hint != "" {
		lines := strings.Split(layout.Wrap(hint, width), "\n")
		if len(lines) < height {
			for _, line := range lines {
				content.Lines = append(content.Lines, theme.Render(line, theme.Muted, modalBackground, false))
			}
		}
	}
	top := max(0, (height-len(content.Lines))/2-1)
	surface.PutBlock(x, y+top, layout.Center(content, width, len(content.Lines)))
}

func (m *Model) paintWorkspaceDocument(surface components.Surface, x, y, width, height int) []layout.Region {
	if width < 6 || height <= 0 {
		return nil
	}
	c := &m.profileDialogs.customization
	v := m.workspaceInline()
	focus := c.page.focus == customDocument
	if c.inlineLimited && height > 1 {
		hint := "customization.workspace.preview_limit"
		if c.aggregatePreview(m.customizationWide()) {
			hint = "customization.workspace.config_preview_limit"
			if c.previewTab == "diff" {
				hint = "customization.workspace.diff_preview_limit"
			}
		}
		surface.Put(x, y+height-1, theme.Render(layout.Crop(m.tr(hint), width), theme.Muted, modalBackground, false))
		height--
	}
	v.setSize(width-1, height)
	// A numbered YAML document already has a gutter divider. Preserve
	// the inset (and hit/scroll geometry) but not the duplicate rule.
	bg, marker, ink := theme.GridCardBackground, "│", theme.Border
	markerBackground := bg
	if focus {
		ink = theme.Focus
	}
	var document string
	if v.lines != nil && !m.workspaceDiffShown() {
		marker, markerBackground = " ", v.documentSurface()
		document = v.yamlDocumentView(focus)
	} else {
		document = v.documentView()
	}
	lines := strings.Split(document, "\n")
	for i, line := range lines[:min(len(lines), height)] {
		surface.Put(x, y+i, theme.Render(marker, ink, markerBackground, false)+theme.Render(layout.Pad(layout.Crop(line, width-1), width-1), theme.Foreground, bg, false))
	}
	if !m.busy {
		return []layout.Region{surface.Screen(layout.Region{ID: customDocument, X: x, Y: y, W: width, H: height})}
	}
	return nil
}

func (m *Model) workspaceInline() *runtimeConfigViewer {
	c := &m.profileDialogs.customization
	key := c.page.name + "/" + c.previewTab
	if c.aggregatePreview(m.customizationWide()) {
		key = "preview/" + c.previewTab
	}
	if m.workspaceDiffShown() {
		if c.fullDiff {
			key += "/all"
		} else {
			key += "/local"
		}
	}
	if c.inlineKey == key && !c.inlineStale {
		return &c.inline
	}
	preserveScroll := c.inlineKey == key
	x, y, width, height := c.inline.view.XOffset(), c.inline.view.YOffset(), c.inline.view.Width(), c.inline.view.Height()
	c.inlineKey, c.inlineStale = key, false
	c.inlineLimited = false
	title, raw, available := m.workspaceDocument()
	switch {
	case title == "diff":
		c.inline = m.workspaceDiffInline()
	case title == "diagnostics":
		text := m.customizationDiagnostics()
		if text == "" {
			text = m.tr("customization.workspace.no_diagnostics")
		}
		c.inline = plainWorkspaceViewport(strings.TrimSuffix(cleanMultiline(text), "\n"))
	case available:
		c.inline = newRuntimeConfigViewer(m.workspaceInlineText(string(raw)))
	default:
		c.inline = plainWorkspaceViewport(m.tr("customization.workspace.preview_unavailable"))
	}
	if preserveScroll {
		// Width excludes the gutter. Restore offsets before the next paint
		// clamps them to the actual pane size and possibly shorter content.
		c.inline.view.SetWidth(width)
		c.inline.view.SetHeight(height)
		c.inline.view.SetXOffset(x)
		c.inline.view.SetYOffset(y)
	}
	return &c.inline
}

func workspacePreviewLimited(bytes int) bool {
	return bytes > workspacePreviewByteLimit
}

func (m *Model) workspaceInlineText(text string) string {
	c := &m.profileDialogs.customization
	if workspacePreviewLimited(len(text)) {
		end := workspacePreviewByteLimit
		for end > 0 && !utf8.RuneStart(text[end]) {
			end--
		}
		text = text[:end]
		c.inlineLimited = true
	}
	return strings.TrimSuffix(cleanMultiline(text), "\n")
}

func plainWorkspaceViewport(text string) runtimeConfigViewer {
	v := runtimeConfigViewer{view: viewport.New()}
	v.view.SetContent(text)
	return v
}
