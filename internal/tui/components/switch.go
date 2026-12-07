package components

import (
	"cmp"
	"strings"
	"unicode"

	bubbleskey "charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type SwitchVariant uint8

const (
	SwitchSlider SwitchVariant = iota
	SwitchStatus
)

// Switch is a controlled input. On is supplied by the owner from its latest
// observation. An input event only requests the opposite value.
type Switch struct {
	Variant               SwitchVariant
	On, Disabled, Pending bool

	// Status labels omit the indicator. Message replaces the binary face for
	// observations such as an unavailable service or a shell awaiting activation.
	OnLabel, OffLabel, Message, Color string
	CenterStatus                      bool // Split the focus gutter around a centered status label.
}

func (s Switch) Enabled() bool { return !s.Disabled && !s.Pending }

// Intent is shared by pointer activation, shortcuts and focused keyboard input.
func (s Switch) Intent() (on, ok bool) {
	if !s.Enabled() {
		return false, false
	}
	return !s.On, true
}

var switchActivateKey = bubbleskey.NewBinding(bubbleskey.WithKeys("enter", "space", " "))

func (s Switch) KeyIntent(k tea.KeyPressMsg, focused bool) (on, ok bool) {
	if !focused || k.IsRepeat || !bubbleskey.Matches(k, switchActivateKey) {
		return false, false
	}
	return s.Intent()
}

type SwitchOptions struct {
	Surface                      string
	Focused, Hovered, Plain, Dim bool
	Width                        int // Exact total cell width when positive.
}

func (s Switch) View(o SwitchOptions) string {
	o.Surface = cmp.Or(o.Surface, theme.Background)
	enabled := s.Enabled()
	marker := " "
	if o.Focused && enabled {
		marker = "›"
	}
	var face string
	if s.Variant == SwitchStatus {
		label, ink := s.StatusFace()
		if enabled && (o.Focused || o.Hovered) {
			label = ansi.NewStyle().Underline(true).UnderlineColor(lipgloss.Color(theme.Focus)).Styled(label)
		}
		left, right := " ", " "
		if enabled && o.Plain {
			left, right = "[", "]"
		}
		if s.CenterStatus {
			right += " "
		} else {
			marker = " " + marker
		}
		face = theme.Render(marker+left, theme.Focus, o.Surface, o.Dim) + theme.Render(label, ink, o.Surface, o.Dim) + theme.Render(right, theme.Muted, o.Surface, o.Dim)
	} else {
		face = theme.Render(marker+" ", theme.Focus, o.Surface, o.Dim) + s.sliderFace(o)
	}
	if o.Width > 0 {
		face = layout.Pad(face, o.Width)
	}
	return face
}

func (s Switch) StatusFace() (string, string) {
	// Strip terminal controls and collapse whitespace before measuring or styling.
	label := func(value string) string {
		words := strings.FieldsFunc(ansi.Strip(value), func(r rune) bool {
			return unicode.IsSpace(r) || unicode.IsControl(r)
		})
		return strings.Join(words, " ")
	}
	message := label(s.Message)
	switch {
	case s.Pending:
		return "◌ " + cmp.Or(message, "切换中…"), cmp.Or(s.Color, theme.Accent)
	case message != "":
		return message, cmp.Or(s.Color, theme.Disabled)
	case s.On:
		return "● " + cmp.Or(label(s.OnLabel), "已开启"), cmp.Or(s.Color, theme.Success)
	default:
		return "○ " + cmp.Or(label(s.OffLabel), "已关闭"), cmp.Or(s.Color, theme.Muted)
	}
}

func (s Switch) sliderFace(o SwitchOptions) string {
	railColor, thumbColor := theme.Divider, theme.Muted
	if s.On {
		railColor, thumbColor = theme.ButtonSelectedBackground, theme.SwitchOnThumb
	}
	if !s.Enabled() {
		railColor, thumbColor = theme.Divider, theme.Disabled
	}
	railBG, thumbBG := railColor, thumbColor
	if o.Plain {
		railBG, thumbBG = o.Surface, o.Surface
	}
	rail := theme.Render("░░░░", railColor, railBG, o.Dim)
	thumb := theme.Render("██", thumbColor, thumbBG, o.Dim)
	if s.Pending {
		// Mark the last observed thumb position in color and monochrome.
		thumb = theme.Render("◌ ", theme.Accent, o.Surface, o.Dim)
	}
	if s.On {
		return rail + thumb
	}
	return thumb + rail
}
