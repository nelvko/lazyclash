package theme

import (
	"fmt"
	"image/color"
	"math"

	"charm.land/lipgloss/v2"
)

const (
	WordmarkPrefix        = "la"
	WordmarkSuffix        = "yClash"
	WordmarkCenterColumns = 2 // The animated center can occupy two terminal cells.
	logoColumns           = len(WordmarkPrefix) + WordmarkCenterColumns + len(WordmarkSuffix)
	logoGradientStart     = "#8fc9ef"
	logoGradientEnd       = "#c4a7e7"
	WordmarkIntroFrames   = 20
)

var (
	logoGradient      = lipgloss.Blend1D(logoColumns, lipgloss.Color(logoGradientStart), lipgloss.Color(logoGradientEnd))
	logoIntroGradient = lipgloss.Blend1D(logoColumns, lipgloss.Color("#c5efff"), lipgloss.Color("#ead7ff"))
)

func WordmarkColor(column, intro int) string {
	column = max(0, min(column, len(logoGradient)-1))
	return blendedLogoColor(logoGradient[column], logoIntroGradient[column], intro)
}

func blendedLogoColor(base, peak color.Color, intro int) string {
	var amount float64
	if intro > 0 && intro < WordmarkIntroFrames {
		amount = math.Pow(math.Sin(math.Pi*float64(intro)/WordmarkIntroFrames), 2)
	}
	r, g, b, _ := base.RGBA()
	pr, pg, pb, _ := peak.RGBA()
	mix := func(base, peak uint32) uint8 {
		return uint8(math.Round((float64(base) + (float64(peak)-float64(base))*amount) / 257))
	}
	return fmt.Sprintf("#%02x%02x%02x", mix(r, pr), mix(g, pg), mix(b, pb))
}
