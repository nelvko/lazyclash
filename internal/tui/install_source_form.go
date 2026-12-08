package tui

import (
	"path/filepath"
	"strings"

	"charm.land/bubbles/v2/textinput"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// The overview includes its install button in the form. The replacement
// dialog uses the same fields and keeps its actions in the modal footer.
type installSourceForm struct {
	model       *Model
	width       int
	inline, dim bool
}

func (f installSourceForm) render(action layout.Block) layout.Block {
	m, w := f.model, &f.model.wizard
	source := m.installDropdown(f.id(replacementSourceID))
	if source.Value == "stable" && (m.inlineVersionCtx != nil || m.job == "check-update") {
		source.Value, source.Placeholder = "", m.tr("dashboard.setup.checking")
	}

	const gap = 1
	const localPathExample = "/usr/local/bin/mihomo"
	space := f.width - gap
	if len(action.Lines) > 0 {
		space -= ansi.StringWidth(action.Lines[0]) + gap
	}
	minSource, minRoute := 21, 19
	if w.localMode {
		minSource = ansi.StringWidth(m.tr("dashboard.setup.file")) + 3
		minRoute = ansi.StringWidth(localPathExample) + 7
	}
	stack := space < minSource+minRoute
	sourceWidth, routeWidth := f.width, f.width
	if !stack {
		sourceWidth = max(minSource, min(space*4/7, space-minRoute))
		routeWidth = space - sourceWidth
	}

	sourceFace := f.selector(replacementSourceID, source, sourceWidth)
	if m.snapshot.ReleaseDownloadDiagnostic != nil {
		sourceFace = layout.Block{Lines: []string{m.tr("dashboard.setup.file")}}
	}
	sourceField := f.labeled("dashboard.setup.source", sourceWidth, sourceFace)
	var tagField, routeField layout.Block
	if w.localMode {
		input := w.local
		input.Placeholder = localPathExample
		routeField = f.labeled("dashboard.setup.coreFile", routeWidth, f.field("local", input, routeWidth))
	} else {
		routeField = f.labeled("dashboard.setup.downloadMethod", routeWidth, f.downloadMethod(routeWidth))
		if w.specific {
			input := w.version
			if w.updateCheck.LatestVersion != "" {
				input.Placeholder = layout.Clean(w.updateCheck.LatestVersion)
			}
			tagField = f.labeled("dashboard.setup.tag", sourceWidth, f.field("version-input", input, sourceWidth))
		}
	}

	var body layout.Block
	if stack {
		body.Append(sourceField)
		if len(tagField.Lines) > 0 {
			body.Blank()
			body.Append(tagField)
		}
		body.Blank()
		body.Append(routeField)
		body.Append(f.routeAddress(f.width))
		if len(action.Lines) > 0 {
			body.Blank()
			offset := max(0, f.width-ansi.StringWidth(action.Lines[0]))
			for i := range action.Targets {
				action.Targets[i].X += offset
			}
			action.Lines[0] = layout.Pair("", action.Lines[0], f.width)
			body.Append(action)
		}
	} else {
		if f.inline {
			body.Blank()
		}
		columns := []layout.Block{sourceField, routeField}
		if len(action.Lines) > 0 {
			button := layout.Block{Lines: []string{""}}
			button.Append(action)
			columns = append(columns, button)
		}
		body.Append(components.Join(gap, columns...))
		address := f.routeAddress(f.width - sourceWidth - gap)
		if len(address.Lines) > 0 || len(tagField.Lines) > 0 {
			body.Blank()
			if len(tagField.Lines) == 0 {
				tagField.Lines = []string{strings.Repeat(" ", sourceWidth)}
			}
			body.Append(components.Join(gap, tagField, address))
		}
	}
	if path := strings.TrimSpace(w.local.Value()); w.localMode && path != "" && !filepath.IsAbs(path) {
		body.Lines = append(body.Lines, strings.Split(layout.Wrap(theme.Render(m.tr("dashboard.setup.pathHint"), theme.Muted, f.surface(), f.dim), f.width), "\n")...)
	}
	return body
}

func (f installSourceForm) id(action string) string {
	if f.inline {
		return "setup." + action
	}
	return action
}

func (f installSourceForm) surface() string {
	if f.inline {
		return theme.Panel
	}
	return modalBackground
}

func (f installSourceForm) buttonOptions(id string) components.ButtonOptions {
	m := f.model
	focus := m.wizard.focus
	if f.inline {
		focus = m.focus
	}
	return components.ButtonOptions{Surface: f.surface(), Focused: focus == id, Hovered: m.hover == id,
		Disabled: m.quitting || m.busy && (!f.inline || m.job != "check-update"), Plain: m.buttonPlain(), Dim: f.dim}
}

func (f installSourceForm) selector(action string, choice components.Dropdown, width int) layout.Block {
	id := f.id(action)
	face, hit := choice.Render(id, f.buttonOptions(id), f.model.menu.DropdownOpen(id), width)
	block := layout.Block{Lines: []string{face}}
	if hit.ID != "" {
		block.Targets = []layout.Region{hit}
	}
	return block
}

func (f installSourceForm) labeled(label string, width int, control layout.Block) layout.Block {
	heading := theme.Render(f.model.tr(label), theme.Muted, f.surface(), f.dim)
	b := layout.Block{Lines: []string{layout.Pad(heading, width)}}
	b.Append(control)
	return b
}

func (f installSourceForm) downloadMethod(width int) layout.Block {
	m := f.model
	if f.inline {
		return f.selector("method", m.installDropdown("setup.method"), width)
	}
	options := f.buttonOptions("network")
	options.Kind = components.ButtonModalSecondary
	method := layout.Crop(m.wizardSourceName(m.wizard.cfg), width-6)
	face := components.Button(method+" ❯", options)
	b := layout.Block{Lines: []string{face}}
	if !options.Disabled {
		b.Targets = []layout.Region{{ID: "network", W: ansi.StringWidth(face), H: 1}}
	}
	return b
}

func (f installSourceForm) field(action string, input textinput.Model, width int) layout.Block {
	id := f.id(action)
	options := f.buttonOptions(id)
	if options.Focused && !options.Disabled {
		input.Focus()
	} else {
		input.Blur()
	}
	surface := theme.FilledFieldSurface(options.Hovered, options.Disabled)
	focus := f.model.wizard.focus
	if f.inline {
		focus = f.model.focus
	}
	b := components.InputField(input, components.InputFieldOptions{
		ID: id, ClearID: id + ".clear", ClearHovered: f.model.hover == id+".clear", ClearFocused: focus == id+".clear",
		Width: min(width, components.MaxInputWidth), Surface: surface, Focused: options.Focused,
		Hovered: options.Hovered, FieldFace: true, Plain: options.Plain, Invalid: input.Err != nil, Disabled: options.Disabled,
	})
	if options.Disabled && !f.inline {
		b.Targets = nil
	}
	return b
}

func (f installSourceForm) routeAddress(width int) layout.Block {
	m, w := f.model, &f.model.wizard
	if !f.inline || w.localMode {
		return layout.Block{}
	}
	switch m.inlineDownloadRoute().Method {
	case download.MethodAccelerated:
		input := w.prefix
		input.Placeholder = "https://mirror.example/"
		return f.labeled("wizard.network.prefix", width, f.field("prefix", input, width))
	case download.MethodProxy:
		input := w.proxy
		input.Placeholder = "http://127.0.0.1:7890"
		return f.labeled("wizard.network.proxy_url", width, f.field("proxy-url", input, width))
	default:
		return layout.Block{}
	}
}
