package tui

import (
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

const (
	yamlToolZoom   = "yaml-editor.zoom"
	yamlToolPaste  = "yaml-editor.paste"
	yamlToolFormat = "yaml-editor.format"

	yamlZoomGlyph          = "⛶"
	yamlRestoreGlyph       = "❐"
	yamlPasteGlyph         = "⎘"
	yamlFormatGlyph        = "✧"
	yamlFormatEngagedGlyph = "✦"
	yamlExternalGlyph      = "⍈"
)

func isYAMLTool(id string) bool {
	return id == yamlToolZoom || id == yamlToolPaste || id == yamlToolFormat
}

func (m *Model) appendYAMLToolFocus(ids []string) []string {
	for _, hit := range m.targets {
		if isYAMLTool(hit.ID) || hit.ID == profileEditorExternal && hit.Tooltip.MessageKey != "" {
			ids = append(ids, hit.ID)
		}
	}
	return ids
}

type yamlFooterTools struct {
	editable, showZoom, zoomed, external bool
}

func (m *Model) yamlFooter(width int, focus string, options yamlFooterTools, actions ...components.FooterButton) layout.Block {
	type tool struct{ id, key, icon string }
	var tools []tool
	if options.editable {
		if options.showZoom {
			if options.zoomed {
				tools = append(tools, tool{yamlToolZoom, "yaml_editor.unzoom", yamlRestoreGlyph})
			} else {
				tools = append(tools, tool{yamlToolZoom, "yaml_editor.zoom", yamlZoomGlyph})
			}
		}
		tools = append(tools, tool{yamlToolPaste, "yaml_editor.paste", yamlPasteGlyph}, tool{yamlToolFormat, "yaml_editor.format", yamlFormatGlyph})
	}
	if options.external {
		tools = append(tools, tool{profileEditorExternal, "profile_menu.edit_config_external", yamlExternalGlyph})
	}
	// Reserve a uniform face even if the glyphs are not all measured equally.
	iconWidth := max(ansi.StringWidth(yamlZoomGlyph), ansi.StringWidth(yamlRestoreGlyph),
		ansi.StringWidth(yamlPasteGlyph), ansi.StringWidth(yamlFormatGlyph), ansi.StringWidth(yamlFormatEngagedGlyph))
	if options.external {
		iconWidth = max(iconWidth, ansi.StringWidth(yamlExternalGlyph))
	}
	var buttons []components.FooterButton
	groupWidth := max(0, len(tools)-1) // One cell between the compact actions.
	for _, tool := range tools {
		button := m.modalButton(tool.id, tool.icon, components.ButtonInlineIcon, focus)
		button.Options.Compact = true
		button.Options.Width = iconWidth
		if tool.id == yamlToolFormat && (button.Options.Hovered || button.Options.Focused) {
			button.Label = yamlFormatEngagedGlyph
		}
		buttons = append(buttons, button)
		groupWidth += button.Width()
	}
	left := components.FooterButtons(min(width, groupWidth), buttons...)
	for i, hit := range left.Targets {
		left.Targets[i] = hit.WithTooltip(tools[i].key)
	}
	return splitWorkspaceFooter(width, left, actions...)
}

func (m *Model) formatEditableYAML(editor *yamlEditor) bool {
	changed, key := editor.format()
	if key != "" {
		// A valid document that cannot be formatted faithfully stays
		// untouched; syntax and size errors still explain what happened.
		if key != yamlEditorFormatUnsafe {
			m.failure = m.tr(key)
		}
		return false
	}
	m.failure = ""
	return changed
}
