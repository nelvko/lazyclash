package theme

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	// Components use Mariana colors. The renderer maps them to the active
	// terminal palette. See docs/theme-mariana.md for the color roles.
	Background              = "#2e3842"
	ShellBackground         = "#303841"
	Panel                   = "#262d34"
	YAMLEditorBackground    = "#2d3842"
	GridCardBackground      = "#29323a"
	Raised                  = "#3a424a"
	ModalBackground         = "#313b46"
	TooltipBackground       = "#171d24"
	SidebarBackground       = "#1d2227"
	InputBackground         = "#282b2f"
	Foreground              = "#d8dee9"
	PageTitleForeground     = "#f2f4f8"
	PageTitleMarker         = "#708ca8"
	Muted                   = "#a9afbc"
	Disabled                = "#7b8896"
	Border                  = "#647382"
	Divider                 = "#444c54"
	TextTabDivider          = "#353d46"
	Accent                  = "#85b3e0"
	OverviewAddressColor    = "#ed96c5"
	WebsiteSlowLatency      = "#e9cf76"
	Focus                   = "#f9ae58"
	SelectionBackground     = "#4c5864"
	SelectionForeground     = Foreground
	HoverBackground         = "#3c444c"
	PrimaryButtonBackground = "#5c99d6"
	PrimaryButtonForeground = SidebarBackground
	Success                 = "#99c794"
	Warning                 = Focus
	Error                   = "#f28d92"
	Info                    = Accent

	// Buttons keep their own interaction colors so changing an action does not
	// also restyle list rows, navigation or other selected surfaces.
	ButtonSecondaryBackground      = "#414c57"
	ButtonSecondaryHoverBackground = "#4f5f6d"
	ButtonTextHoverForeground      = "#ffffff"
	ButtonAccentHoverForeground    = "#9ac1e7"
	ButtonHoverBackground          = "#46515c"
	ButtonSelectedBackground       = "#425d78"
	ButtonSelectedHoverBackground  = "#46617b"
	ButtonPrimaryHoverBackground   = "#6aa4df"
	ButtonDangerForeground         = "#f5a3a8"
	ButtonDangerHoverBackground    = "#493940"

	ModalButtonSecondaryBackground      = "#4e5b67"
	ModalButtonSecondaryHoverBackground = "#54616d"

	ModalButtonAccentBackground      = "#3c536a"
	ModalButtonAccentHoverBackground = "#455e77"
	ModalButtonAccentForeground      = "#cee2fa"

	ProxyNodeSelectedBackground = "#3d546b"
	ProxyCurrentMember          = "#c0c7d2"
	ProxyNodeEmphasizedBlue     = "#b8cfec"
	ProxyNodeEmphasizedMeta     = "#cfd5df"
	ProxyNodeEmphasizedFast     = "#b8dfb3"
	ProxyNodeEmphasizedSlow     = "#ffcc83"
	ProxyNodeEmphasizedError    = "#f8b5b8"

	SwitchOnThumb = "#a8cff2"
)

const (
	BackdropBackground = SidebarBackground
	BackdropText       = Disabled
)

func FilledFieldSurface(hovered, inactive bool) string {
	if inactive {
		return Panel
	}
	if hovered {
		return ButtonSecondaryHoverBackground
	}
	return Raised
}

func Render(s, foreground, background string, dimmed bool) string {
	if dimmed {
		return Backdrop(s)
	}
	style := lipgloss.NewStyle().Foreground(lipgloss.Color(foreground)).Background(lipgloss.Color(background))
	// Nested spans reset all SGR attributes. Restore the enclosing surface after
	// each span so padding and plain text keep their card/modal background.
	probe := style.Render("x")
	open, _, _ := strings.Cut(probe, "x")
	if open != "" {
		s = strings.NewReplacer("\x1b[0m", "\x1b[0m"+open, "\x1b[m", "\x1b[m"+open).Replace(s)
	}
	return style.Render(s)
}

// Flatten the dashboard's nested styles to an opaque backdrop before compositing the dialog.
func Backdrop(screen string) string {
	return Render(ansi.Strip(screen), BackdropText, BackdropBackground, false)
}

const SettingsRowHighlight = "#353d45"

const (
	IncrementalRuleAddedBackground   = "#2c473c"
	IncrementalRuleRemovedBackground = "#53393f"
)
