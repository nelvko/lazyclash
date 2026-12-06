package tui

import (
	"image/color"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
)

const (
	mistCanvas    = "#eef2f5"
	mistSidebar   = "#e0e6eb"
	mistCard      = "#e2e8ee"
	mistSelection = "#d0e1ed"
	mistBody      = "#283746"
	mistMuted     = "#536373"
	mistBlue      = "#2c6293"
	mistGreen     = "#346a3a"
	mistRed       = "#993f42"
	mistAmber     = "#785313"
	mistLine      = "#ccd5dd"
)

type terminalSwatch struct {
	rgb     color.Color
	indexed ansi.IndexedColor
	basic   ansi.BasicColor
}

func (s terminalSwatch) forProfile(profile colorprofile.Profile) color.Color {
	switch profile {
	case colorprofile.ANSI:
		return s.basic
	case colorprofile.ANSI256:
		return s.indexed
	default:
		return s.rgb
	}
}

type themeSwatches struct {
	dark, light terminalSwatch
}

func rgba(c color.Color) color.RGBA {
	return color.RGBAModel.Convert(c).(color.RGBA)
}

var (
	// Mariana shares this foreground with its sidebar background. Mist uses
	// white ink on solid action buttons and a separate color for the sidebar.
	actionLabelSource = rgba(lipgloss.Color(primaryButtonForeground))
	mistActionLabel   = terminalSwatch{color.White, 231, 15}
)

// Index the canonical colors once. Each entry pairs Mariana and Mist, with
// explicit indices for 256-color and 16-color terminals respectively.
var interfaceSwatches = func() map[color.RGBA]themeSwatches {
	swatches := make(map[color.RGBA]themeSwatches)
	add := func(source string, dark256 ansi.IndexedColor, dark16 ansi.BasicColor, light string, light256 ansi.IndexedColor, light16 ansi.BasicColor) {
		dark := lipgloss.Color(source)
		swatches[rgba(dark)] = themeSwatches{
			dark:  terminalSwatch{dark, dark256, dark16},
			light: terminalSwatch{lipgloss.Color(light), light256, light16},
		}
	}
	add(bg, 236, 0, mistCanvas, 255, 15)
	add(shellBackground, 236, 0, mistCanvas, 255, 15)
	add(panel, 235, 0, mistCard, 254, 7)
	add(gridCardBackground, 235, 0, mistCard, 254, 7)
	add(raised, 237, 0, "#f8fafb", 231, 15)
	add(tooltipBackground, 233, 0, "#cfdae3", 252, 7)
	add(sidebarBackground, 234, 0, mistSidebar, 253, 7)
	add(inputBackground, 235, 0, "#f8fafb", 231, 15)
	add(text, 253, 15, mistBody, 237, 0)
	add(pageTitleForeground, 255, 15, mistBody, 237, 0)
	add(pageTitleMarker, 67, 8, mistBlue, 24, 4)
	// Basic gray, green and yellow lack contrast on ANSI16 silver. Use
	// black for ordinary/positive text and purple for the warning/focus cue.
	add(muted, 249, 7, mistMuted, 240, 0)
	add(disabled, 245, 8, "#697885", 241, 8)
	add(border, 244, 8, "#71828f", 243, 8)
	add(divider, 238, 8, mistLine, 252, 8)
	add(textTabDivider, 237, 8, "#d3dbe2", 253, 8)
	add(accent, 110, 14, mistBlue, 24, 4)
	add(overviewAddressColor, 211, 13, "#883965", 89, 5)
	add(websiteSlowLatency, 222, 11, "#756019", 58, 5)
	add(focus, 215, 11, mistAmber, 58, 5)
	add(selectionBackground, 240, 4, mistSelection, 189, 7)
	add(hoverBackground, 238, 0, "#d9e4eb", 253, 7)
	add(primaryButtonBackground, 68, 14, mistBlue, 24, 4)
	add(buttonSecondaryBackground, 239, 0, "#bbcddc", 251, 7)
	add(buttonSecondaryHoverBackground, 240, 0, "#d4e1ea", 253, 7)
	add(modalButtonSecondaryBackground, 240, 0, "#bac6cf", 250, 7)
	add(modalButtonSecondaryHoverBackground, 59, 0, "#aebbc6", 249, 7)
	add(buttonTextHoverForeground, 231, 15, "#172b3d", 235, 0)
	add(buttonAccentHoverForeground, 111, 14, "#20547f", 18, 12)
	add(success, 114, 10, mistGreen, 22, 0)
	add(errorColor, 210, 9, mistRed, 124, 1)
	add(buttonHoverBackground, 239, 0, "#d9e3eb", 253, 7)
	add(buttonSelectedBackground, 24, 4, mistSelection, 189, 7)
	add(buttonSelectedHoverBackground, 25, 4, "#bfd6e6", 152, 7)
	add(buttonPrimaryHoverBackground, 75, 14, "#255b89", 24, 4)
	add(buttonDangerForeground, 217, 9, "#702d32", 88, 1)
	add(buttonDangerHoverBackground, 238, 0, "#ecd9da", 224, 7)
	add(proxyNodeSelectedBackground, 24, 4, mistSelection, 189, 7)
	add(proxyCurrentMember, 251, 15, "#465766", 239, 0)
	add(proxyNodeEmphasizedBlue, 153, 14, mistBlue, 24, 4)
	add(proxyNodeEmphasizedMeta, 188, 7, mistMuted, 240, 0)
	add(proxyNodeEmphasizedFast, 157, 10, mistGreen, 22, 0)
	add(proxyNodeEmphasizedSlow, 222, 11, mistBlue, 24, 4)
	add(proxyNodeEmphasizedError, 224, 9, mistRed, 124, 1)
	add(switchOnThumb, 117, 6, mistBlue, 24, 4)
	add(noticeSlate, 24, 4, "#d0dce5", 253, 7)
	add(noticeText, 255, 15, mistBody, 237, 0)
	add(noticeCheck, 194, 10, mistGreen, 22, 0)
	add(noticeWarning, 223, 11, mistAmber, 58, 5)
	add(noticeErrorFill, 95, 1, "#efdcdd", 224, 7)
	add(noticeErrorText, 255, 15, "#663c42", 95, 0)
	add(noticeErrorMark, 255, 15, mistRed, 124, 1)

	// These accents previously used the terminal library's standard Mariana approximation.
	addApproximate := func(source, light string, indexed ansi.IndexedColor, basic ansi.BasicColor) {
		c := lipgloss.Color(source)
		add(source, ansi.Convert256(c), ansi.Convert16(c), light, indexed, basic)
	}
	addApproximate(settingsRowHighlight, "#d9e4eb", 253, 7)
	addApproximate(trafficDownloadColor, mistBlue, 24, 4)
	return swatches
}()

// The logo's generated colors are looked up after semantic colors, so an
// intermediate animation frame cannot override an interface token.
var mistWordmark = func() map[color.RGBA]terminalSwatch {
	colors := make(map[color.RGBA]terminalSwatch)
	base := lipgloss.Blend1D(logoColumns, lipgloss.Color(mistBlue), lipgloss.Color("#566583"))
	peak := lipgloss.Blend1D(logoColumns, lipgloss.Color("#204d76"), lipgloss.Color("#413e70"))
	for frame := 0; frame < logoIntroFrames; frame++ {
		for column := 0; column < logoColumns; column++ {
			dark := lipgloss.Color(logoGradientColor(column, frame))
			light := lipgloss.Color(blendedLogoColor(base[column], peak[column], frame))
			colors[rgba(dark)] = terminalSwatch{light, ansi.Convert256(light), 4}
		}
	}
	return colors
}()

func (p framePalette) color(c color.Color, role int) color.Color {
	if p.profile == colorprofile.Unknown {
		p.profile = colorprofile.TrueColor
	}
	if c == nil || p.profile <= colorprofile.ASCII {
		return nil
	}
	if !p.light && p.profile == colorprofile.TrueColor {
		return c
	}
	// Indexed colors may be customized by the terminal. Only RGB tokens belong
	// to the application's palette, even if an index happens to have the same RGB.
	switch c.(type) {
	case ansi.BasicColor, ansi.IndexedColor:
		return p.profile.Convert(c)
	}
	key := rgba(c)
	if p.light && role == 38 && key == actionLabelSource {
		return mistActionLabel.forProfile(p.profile)
	}
	if swatches, ok := interfaceSwatches[key]; ok {
		if p.light {
			return swatches.light.forProfile(p.profile)
		}
		return swatches.dark.forProfile(p.profile)
	}
	if p.light {
		if swatch, ok := mistWordmark[key]; ok {
			return swatch.forProfile(p.profile)
		}
	}
	return p.profile.Convert(c)
}
