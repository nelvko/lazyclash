package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const (
	customizationWideWidth     = 110
	customizationPreviewPrefix = "customization.preview."
	customizationRailPrefix    = "customization.rail."
)

func customizationRailAction(home bool, index int) string {
	if home {
		return customizationAction(index)
	}
	return customizationRailPrefix + strconv.Itoa(index)
}

var customizationPreviewTabs = [...]string{"rules", "source", "effective", "diff", "diagnostics"}

func (c *customizationEditor) scope() bool {
	return c.page.name == inheritedGlobalPage || c.page.name == "profile" || c.page.name == globalOverridePage
}

func (c *customizationEditor) railVisible(wide bool) bool {
	if c.draft.Token == "" {
		return false
	}
	switch c.page.name {
	case "hub":
		return true
	case inheritedGlobalPage, "profile", "rules", "proxies", "groups":
		return wide
	default:
		return false
	}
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
	rows := m.customizationItems(inheritedGlobalPage, "profile", "rules", "proxies", "groups")
	rows[0].label = m.tr("customization.scope.global")
	rows[1].label = m.tr("customization.scope.profile")
	for i := range 2 {
		_, present, enabled := c.currentOverride(i == 0)
		rows[i].note = m.customizationOverrideStatus(present, enabled)
	}
	edits := c.draft.Edits
	rows[2].note = m.tr("customization.edit_count", edits.Rules.Count())
	rows[3].label = m.tr("customization.workspace.nodes")
	rows[3].note = m.tr("customization.edit_count", len(edits.Proxies))
	rows[4].label = m.tr("customization.workspace.groups")
	rows[4].note = m.tr("customization.edit_count", len(edits.Groups))
	return rows
}

func (m *Model) overrideScopeDescription(global bool) string {
	if global {
		return m.tr("customization.scope.global_description")
	}
	return m.tr("customization.scope.profile_description", m.customizationProfileName())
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
		delta = -5
	case "end":
		delta = 5
	default:
		return false
	}
	if tab, ok := strings.CutPrefix(c.page.focus, customizationPreviewPrefix); ok {
		i := max(0, slices.Index(customizationPreviewTabs[:], tab))
		c.page.focus = customizationPreviewPrefix + customizationPreviewTabs[min(max(0, i+delta), len(customizationPreviewTabs)-1)]
		return true
	}
	rows := m.customizationRail()
	if len(rows) == 0 {
		return false
	}
	c.page.selected = min(max(0, c.page.selected+delta), len(rows)-1)
	c.page.focus = customizationAction(c.page.selected)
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
	if c.page.name != "hub" {
		return "", nil, false
	}
	switch c.previewTab {
	case "source":
		return "source", c.draft.Source, len(c.draft.Source) != 0
	case "effective":
		return "effective", c.draft.Effective, len(c.draft.Effective) != 0
	case "diff":
		return "diff", nil, len(c.draft.Effective) != 0
	case "diagnostics":
		return "diagnostics", nil, m.workspaceDiagnosticCount() > 0
	}
	return "", nil, false
}

func (m *Model) openWorkspaceDocument() tea.Cmd {
	title, raw, available := m.workspaceDocument()
	if !available {
		return nil
	}
	if title == "diagnostics" {
		raw = []byte(m.customizationDiagnostics())
	}
	return m.openCustomizationPreview(title, raw)
}

func (m *Model) paintWorkspaceRail(surface components.Surface, x, y, width int, wide bool) (int, []layout.Region) {
	c := &m.profileDialogs.customization
	items := m.customizationRail()
	if len(items) == 0 {
		return y, nil
	}
	heading := func(row int, key string) {
		text := lipgloss.NewStyle().Bold(true).Render(layout.Crop(m.tr("customization.workspace."+key), width))
		surface.Put(x, row, theme.Render(text, theme.Accent, modalBackground, false))
	}
	heading(y, "overrides")
	y++
	var hits []layout.Region
	tile := func(index, left, top, w int, scope bool) {
		item := items[index]
		id := customizationRailAction(c.page.name == "hub", index)
		selected := c.page.focus == id || c.page.name == item.action
		bg, icon := theme.GridCardBackground, " "
		if selected {
			bg, icon = theme.ButtonSelectedBackground, "›"
		} else if m.hover == id {
			bg = theme.SelectionBackground
		}
		marker := theme.Render(icon, theme.Focus, bg, false)
		noteInk := theme.Muted
		if scope {
			if _, _, enabled := c.currentOverride(index == 0); enabled {
				noteInk = theme.Success
			}
		}
		line := func(row int, body string) {
			surface.Put(left, top+row, theme.Render(layout.Pad(layout.Crop(body, w), w), theme.Foreground, bg, false))
		}
		titleWidth := w - 4
		noteLabel := item.note
		if !scope && ansi.StringWidth(item.label)+ansi.StringWidth(noteLabel)+1 > titleWidth {
			noteLabel, _, _ = strings.Cut(noteLabel, " ")
			if ansi.StringWidth(item.label)+ansi.StringWidth(noteLabel)+1 > titleWidth {
				noteLabel = ""
			}
		}
		note := theme.Render(layout.Crop(noteLabel, max(0, titleWidth)), noteInk, bg, false)
		if scope && w < 24 {
			line(0, " "+marker+" "+layout.Crop(item.label, titleWidth))
			line(1, "   "+note)
		} else {
			body := layout.Pair(item.label, note, titleWidth)
			if scope {
				gap := 1
				labelWidth := max(0, titleWidth-ansi.StringWidth(note)-gap)
				body = layout.Crop(item.label, labelWidth) + strings.Repeat(" ", gap) + note
			}
			line(0, " "+marker+" "+body)
			if scope {
				line(1, "   "+theme.Render(layout.Crop(m.overrideScopeDescription(index == 0), titleWidth), theme.Muted, bg, false))
			}
		}
		if !m.busy {
			height := 1
			if scope {
				height = 2
			}
			hits = append(hits, surface.Screen(layout.Region{ID: id, X: left, Y: top, W: w, H: height}))
		}
	}
	if wide {
		tile(0, x, y, width, true)
		tile(1, x, y+3, width, true)
		y += 6
	} else {
		left := (width - 1) / 2
		tile(0, x, y, left, true)
		tile(1, x+left+1, y, width-left-1, true)
		y += 2
	}
	if wide || m.height >= 19 {
		y++
	}
	heading(y, "edits")
	y++
	if wide {
		for i := range 3 {
			tile(i+2, x, y+i, width, false)
		}
		y += 3
	} else {
		for i := range 3 {
			start, end := i*(width+1)/3, (i+1)*(width+1)/3
			tile(i+2, x+start, y, end-start-1, false)
		}
		y++
	}
	return y, hits
}

func (m *Model) paintWorkspacePreview(surface components.Surface, x, y, width, height int) []layout.Region {
	if height <= 0 {
		return nil
	}
	c := &m.profileDialogs.customization
	tabs := components.TextTabs{
		Selected: customizationPreviewPrefix + c.previewTab, Focused: c.page.focus, Hovered: m.hover,
		Variant: components.LineTabs, Surface: modalBackground,
		Plain: m.buttonPlain(), Gap: 2,
	}
	if height <= 8 {
		tabs.Variant, tabs.Compact = components.MinimalTabs, true
	}
	for _, tab := range customizationPreviewTabs {
		item := components.TextTab{ID: customizationPreviewPrefix + tab, Label: m.tr("customization.preview." + tab), Disabled: m.busy}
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
	if len(block.Lines)+1 < height {
		surface.Put(x, y, theme.Render(m.tr("customization.workspace.preview"), theme.Accent, modalBackground, false))
		y++
		height--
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
	ink := theme.Muted
	if enabled {
		ink = theme.Success
	}
	heading := theme.Render(layout.Crop(m.customizationTitle(), width), theme.Accent, modalBackground, false)
	if c.page.name != globalOverridePage {
		surface.Put(x, y, heading)
		y++
		height--
	}
	if height < 1 {
		return nil
	}
	description := m.overrideScopeDescription(global)
	if c.page.name == globalOverridePage && c.global == nil {
		surface.Put(x, y, theme.Render(layout.Crop(description, width), theme.Muted, modalBackground, false))
		return nil
	}
	status := theme.Render(m.customizationOverrideStatus(present, enabled), ink, modalBackground, false)
	surface.Put(x, y, layout.Pair(description, status, width))
	y++
	height--
	if height < 1 {
		return nil
	}
	if !present {
		surface.Put(x, y, theme.Render(layout.Crop(m.tr("customization.workspace.no_yaml"), width), theme.Muted, modalBackground, false))
		return nil
	}
	if height >= 3 {
		label := m.tr("customization.workspace.saved_yaml")
		if !enabled {
			label += " · " + m.tr("customization.workspace.disabled_retains_yaml")
		}
		surface.Put(x, y, theme.Render(layout.Crop(label, width), theme.Muted, modalBackground, false))
		y++
		height--
	}
	return m.paintWorkspaceDocument(surface, x, y, width, height)
}

func (m *Model) paintWorkspaceDocument(surface components.Surface, x, y, width, height int) []layout.Region {
	if width < 6 || height <= 0 {
		return nil
	}
	c := &m.profileDialogs.customization
	v := m.workspaceInline(width)
	focus := c.page.focus == customDocument
	if c.inlineLimited && height > 1 {
		hint := "customization.workspace.preview_limit"
		if c.page.name == "hub" && c.previewTab == "rules" {
			hint = "customization.workspace.rules_limit"
		}
		surface.Put(x, y+height-1, theme.Render(layout.Crop(m.tr(hint), width), theme.Muted, modalBackground, false))
		height--
	}
	v.setSize(width-1, height)
	lines := strings.Split(v.documentView(), "\n")
	for i, line := range lines[:min(len(lines), height)] {
		bg, marker, ink := theme.GridCardBackground, "│", theme.Border
		if focus {
			ink = theme.Focus
		}
		surface.Put(x, y+i, theme.Render(marker, ink, bg, false)+theme.Render(layout.Pad(layout.Crop(line, width-1), width-1), theme.Foreground, bg, false))
	}
	if !m.busy {
		return []layout.Region{surface.Screen(layout.Region{ID: customDocument, X: x, Y: y, W: width, H: height})}
	}
	return nil
}

func (m *Model) workspaceInline(width int) *runtimeConfigViewer {
	c := &m.profileDialogs.customization
	key := c.page.name + "/" + c.previewTab
	if c.page.name == "hub" && c.previewTab == "rules" {
		key += strconv.Itoa(width)
	}
	if c.inlineKey == key {
		return &c.inline
	}
	c.inlineKey = key
	c.inlineLimited = false
	title, raw, available := m.workspaceDocument()
	switch {
	case c.page.name == "hub" && c.previewTab == "rules":
		c.inline = m.workspaceRulesPreview(width)
	case title == "diff" && available && len(c.draft.Source)+len(c.draft.Effective) > 384<<10:
		c.inline = plainWorkspaceViewport(m.tr("customization.workspace.large_diff"))
	case title == "diff" && available:
		c.inline = newRuntimeConfigViewer(m.workspaceInlineText(customizationDiff(c.draft.Source, c.draft.Effective, m.tr("customization.no_diff"))))
		c.inline.styled = styleCustomizationDiff(c.inline.lines)
	case title == "diagnostics":
		text := m.customizationDiagnostics()
		if text == "" {
			text = m.tr("customization.workspace.no_diagnostics")
		}
		c.inline = plainWorkspaceViewport(m.workspaceInlineText(text))
	case available:
		c.inline = newRuntimeConfigViewer(m.workspaceInlineText(string(raw)))
	default:
		c.inline = plainWorkspaceViewport(m.tr("customization.workspace.preview_unavailable"))
	}
	return &c.inline
}

func (m *Model) workspaceInlineText(text string) string {
	c := &m.profileDialogs.customization
	const maxPreviewBytes = 96 << 10
	if len(text) > maxPreviewBytes {
		end := maxPreviewBytes
		for end > 0 && !utf8.RuneStart(text[end]) {
			end--
		}
		text = text[:end]
		c.inlineLimited = true
	}
	return strings.TrimSuffix(cleanMultiline(text), "\n")
}

func (m *Model) workspaceRulesPreview(width int) runtimeConfigViewer {
	const maxRows = 256
	c := &m.profileDialogs.customization
	rows := c.draft.View.Rules
	if len(rows) == 0 {
		return plainWorkspaceViewport(m.tr("customization.workspace.no_rules"))
	}
	c.inlineLimited = len(rows) > maxRows
	lines := make([]string, 0, min(len(rows), maxRows))
	digits := len(strconv.Itoa(min(len(rows), maxRows)))
	for i, row := range rows[:min(len(rows), maxRows)] {
		source := layout.Crop(m.customizationSource(row.Source), max(0, width/3))
		ink := theme.Muted
		if row.Source == mihomo.EditSourceCustom {
			ink = theme.Accent
		}
		note := theme.Render(source, ink, theme.GridCardBackground, false)
		number := theme.Render(fmt.Sprintf("%*d ", digits, i+1), theme.Muted, theme.GridCardBackground, false)
		lines = append(lines, number+layout.Pair(layout.Clean(row.Text), note, max(1, width-digits-3)))
	}
	return plainWorkspaceViewport(strings.Join(lines, "\n"))
}

func plainWorkspaceViewport(text string) runtimeConfigViewer {
	v := runtimeConfigViewer{view: viewport.New()}
	v.view.SetContent(text)
	return v
}
