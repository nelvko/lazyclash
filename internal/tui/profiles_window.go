package tui

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

const (
	profileCardMinWidth    = 48
	profileCardContentRows = 4 // Title, source, allowance and footer.
	profileColumnGap       = 2
	profileMaxColumns      = 4
)

type profileGridLayout struct {
	names                                 []string
	intro, empty                          dashboardBlock
	width, columns, cardWidth, cardHeight int
	emptyY, total                         int
	failures                              map[string][]string
	extraRows                             []int // Cumulative error-detail rows before each grid row.
}

func (m *Model) profileCardTopPadding() int {
	if m.height <= 24 {
		return 0
	}
	return 1
}

func (m *Model) layoutProfiles(width int) profileGridLayout {
	width = max(1, width)
	l := profileGridLayout{width: width, columns: 1, cardHeight: profileCardContentRows + m.profileCardTopPadding()}
	if !m.snapshotReady {
		body, targets := m.unavailableProfiles(width)
		l.intro = dashboardBlock{lines: strings.Split(body, "\n"), targets: targets}
		l.total = len(l.intro.lines)
		return l
	}
	l.columns = max(1, min(profileMaxColumns, (width+profileColumnGap)/(profileCardMinWidth+profileColumnGap)))
	l.cardWidth = (width - profileColumnGap*(l.columns-1)) / l.columns
	l.names = m.profiles()
	if len(l.names) == 0 && m.profilesNeedCore() {
		height := dashboardGeometry(m.dashboardOptions()).height
		l.empty = centerContentBlock(m.profilesInstallNotice(width, true), width, max(1, height-2))
		l.total = len(l.empty.lines)
		return l
	}
	l.intro = m.profilesIntro(width)
	if rows := l.rowCount(); rows > 0 {
		for _, info := range m.snapshot.ProfileDetails {
			if lines := m.profileFailureLines(info, l.cardWidth); len(lines) > 0 {
				if l.failures == nil {
					l.failures = make(map[string][]string)
				}
				l.failures[info.ID] = lines
			}
		}
		if len(l.failures) > 0 {
			l.extraRows = make([]int, rows+1)
			for i, name := range l.names {
				row := i/l.columns + 1
				l.extraRows[row] = max(l.extraRows[row], len(l.failures[name]))
			}
			for row := 1; row <= rows; row++ {
				l.extraRows[row] += l.extraRows[row-1]
			}
		}
		l.total = l.rowY(rows) - 1
		return l
	}
	l.emptyY = len(l.intro.lines)
	height := max(1, dashboardGeometry(m.dashboardOptions()).height-l.emptyY)
	l.empty = m.emptyState(width, height, emptyStateOptions{Title: m.tr("empty.profiles.none")})
	l.total = l.emptyY + len(l.empty.lines)
	return l
}

func (l profileGridLayout) rowCount() int {
	return (len(l.names) + l.columns - 1) / l.columns
}

func (l profileGridLayout) rowY(row int) int {
	y := len(l.intro.lines) + row*(l.cardHeight+1)
	if l.extraRows != nil {
		y += l.extraRows[row]
	}
	return y
}

func (l profileGridLayout) card(index int) hitRegion {
	row := index / l.columns
	y := l.rowY(row)
	return hitRegion{ID: "profile." + strconv.Itoa(index), X: (index % l.columns) * (l.cardWidth + profileColumnGap),
		Y: y, W: l.cardWidth, H: l.rowY(row+1) - y - 1}
}

func (m *Model) paintProfiles(l profileGridLayout, start, end int) dashboardBlock {
	out := dashboardBlock{lines: make([]string, end-start)}
	out.copyVisibleBlock(l.intro, 0, start)
	for row := 0; row < l.rowCount(); row++ {
		y := l.rowY(row)
		if y >= end {
			break
		}
		if l.rowY(row+1)-1 > start {
			out.copyVisibleBlock(m.paintProfileRow(l, row*l.columns), y, start)
		}
	}
	out.copyVisibleBlock(l.empty, l.emptyY, start)
	m.paintProfileDropArrow(&out, l, start)
	return out
}

// Only visible cards are painted. Tab and focus restoration keep the geometry
// of every card and inline action, including links below the viewport.
func (m *Model) profilesTargets(width int) []hitRegion {
	l := m.layoutProfiles(width)
	targets := append([]hitRegion(nil), l.intro.targets...)
	widths := make(map[string]int, 2)
	for _, button := range m.profileCardControls("profiles.refresh.", "profiles.menu.", l.cardWidth) {
		widths[button.label] = ansi.StringWidth(m.profileButtonView(button, panel))
	}
	retry := profileButton{id: "profiles.validate.", label: m.tr("profiles.retry")}
	widths[retry.label] = ansi.StringWidth(m.profileButtonView(retry, panel))
	for i, name := range l.names {
		card := l.card(i)
		index := strconv.Itoa(i)
		prefix := "profiles.refresh."
		if _, failed := l.failures[name]; failed {
			prefix = "profiles.validate."
		}
		controls := m.profileCardControls(prefix+index, "profiles.menu."+index, card.W)
		targets = append(targets, m.profileCardTargets(card, controls, widths)...)
	}
	for _, target := range l.empty.targets {
		target.Y += l.emptyY
		targets = append(targets, target)
	}
	return targets
}
