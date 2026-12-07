package tui

import (
	"strings"

	"charm.land/bubbles/v2/textinput"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	profilepage "github.com/nelvko/lazyclash/internal/tui/pages/profiles"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func (m *Model) renderWebsiteEditor(base string) (string, []layout.Region) {
	if m.width < 24 || m.modalHeight() < 10 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	width := min(58, m.width)
	inner := width - 2*components.DialogPadding
	e := &m.websiteEditor
	title := m.tr("websiteEditor.add")
	var body layout.Block
	if e.original.URL != "" {
		title = m.tr("websiteEditor.edit")
	}
	for _, field := range []struct {
		id    string
		input *textinput.Model
	}{{"websiteEditor.address", &e.address}, {"websiteEditor.name", &e.name}} {
		body.Lines = append(body.Lines, theme.Render(m.tr(field.id), theme.Muted, modalBackground, false))
		*field.input = components.PrepareInput(*field.input, components.InputFieldTextWidth(inner, 0, true), modalBackground, false)
		body.Append(components.InputField(*field.input, components.InputFieldOptions{ID: field.id, ClearID: field.id + ".clear",
			Width: inner, Surface: modalBackground, Focused: m.focus == field.id, Hovered: m.hover == field.id,
			ClearHovered: m.hover == field.id+".clear", Disabled: m.busy, Compact: m.modalHeight() < 17}))
	}
	footer := m.profileFooter(inner,
		profilepage.Button{ID: "websiteEditor.cancel", Label: m.tr("websiteEditor.cancel")},
		profilepage.Button{ID: "websiteEditor.save", Label: m.tr("websiteEditor.save"), Primary: true},
	)
	if e.err != "" || e.canceled || m.busy {
		message, color := e.err, theme.Error
		if e.canceled && e.err == "" {
			message, color = m.tr("websiteEditor.notSaved"), theme.Muted
		}
		if m.busy {
			message, color = m.tr("websiteEditor.saving"), theme.Muted
			if m.opCtx.Err() != nil {
				message = m.tr("model.canceling")
			}
		}
		rows := strings.Split(layout.Wrap(message, inner), "\n")
		space := max(1, m.modalHeight()-4-len(body.Lines)-len(footer.Lines))
		if len(rows) > space {
			rows = rows[:space]
			rows[space-1] = layout.Crop(rows[space-1], inner-1) + "…"
		}
		for _, line := range rows {
			body.Lines = append(body.Lines, theme.Render(line, color, modalBackground, false))
		}
	}
	if 4+len(body.Lines)+len(footer.Lines) < m.modalHeight() {
		body.Blank()
	}
	body.Append(footer)
	surface := m.newModalSurface(width, 4+len(body.Lines))
	accessHeader(surface, title, "", components.DialogPadding)
	for i, line := range body.Lines {
		surface.Put(components.DialogPadding, 3+i, line)
	}
	for i, hit := range body.Targets {
		hit.X, hit.Y = hit.X+components.DialogPadding, hit.Y+3
		body.Targets[i] = surface.Screen(hit)
	}
	if m.busy {
		body.Targets = nil
	}
	return surface.Render(base), body.Targets
}
