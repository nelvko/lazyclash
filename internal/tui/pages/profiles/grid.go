package profiles

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const (
	profileCardMinWidth    = 48
	profileCardContentRows = 4 // Title, source, allowance and footer.
	profileColumnGap       = 2
	profileMaxColumns      = 4
)

type Grid struct {
	Names                                 []string
	Intro, Empty                          layout.Block
	width, Columns, CardWidth, CardHeight int
	emptyY, Total                         int
	failures                              map[string][]string
	extraRows                             []int // Cumulative error-detail rows before each grid row.
}

func (m View) TopPadding() int {
	if m.Height <= 24 {
		return 0
	}
	return 1
}

func (m View) Grid(width int) Grid {
	width = max(1, width)
	l := Grid{width: width, Columns: 1, CardHeight: profileCardContentRows + m.TopPadding()}
	if !m.Ready {
		body, targets := m.unavailableProfiles(width)
		l.Intro = layout.Block{Lines: strings.Split(body, "\n"), Targets: targets}
		l.Total = len(l.Intro.Lines)
		return l
	}
	l.Columns = max(1, min(profileMaxColumns, (width+profileColumnGap)/(profileCardMinWidth+profileColumnGap)))
	l.CardWidth = (width - profileColumnGap*(l.Columns-1)) / l.Columns
	l.Names = profileview.IDs(m.Snapshot.Profiles)
	if len(l.Names) == 0 && m.NeedsCore {
		l.Intro = m.globalOverrideCard(width)
		if len(l.Intro.Lines) > 0 {
			l.Intro.Blank()
		}
		l.emptyY = len(l.Intro.Lines)
		l.Empty = layout.Center(m.profilesInstallNotice(width, true), width, max(1, m.ViewportHeight-l.emptyY-2))
		l.Total = l.emptyY + len(l.Empty.Lines)
		return l
	}
	l.Intro = m.profilesIntro(width)
	if rows := l.RowCount(); rows > 0 {
		for _, info := range m.Snapshot.ProfileDetails {
			if lines := profileview.FailureLines(info, l.CardWidth, m.Locale); len(lines) > 0 {
				if l.failures == nil {
					l.failures = make(map[string][]string)
				}
				l.failures[info.ID] = lines
			}
		}
		if len(l.failures) > 0 {
			l.extraRows = make([]int, rows+1)
			for i, name := range l.Names {
				row := i/l.Columns + 1
				l.extraRows[row] = max(l.extraRows[row], len(l.failures[name]))
			}
			for row := 1; row <= rows; row++ {
				l.extraRows[row] += l.extraRows[row-1]
			}
		}
		l.Total = l.rowY(rows) - 1
		return l
	}
	l.emptyY = len(l.Intro.Lines)
	height := max(1, m.ViewportHeight-l.emptyY)
	l.Empty = m.empty(width, height, components.EmptyStateOptions{Title: m.Locale.T("empty.profiles.none")})
	l.Total = l.emptyY + len(l.Empty.Lines)
	return l
}

func (l Grid) RowCount() int {
	return (len(l.Names) + l.Columns - 1) / l.Columns
}

func (l Grid) rowY(row int) int {
	y := len(l.Intro.Lines) + row*(l.CardHeight+1)
	if l.extraRows != nil {
		y += l.extraRows[row]
	}
	return y
}

func (l Grid) Card(index int) layout.Region {
	row := index / l.Columns
	y := l.rowY(row)
	return layout.Region{ID: "profile." + strconv.Itoa(index), X: (index % l.Columns) * (l.CardWidth + profileColumnGap),
		Y: y, W: l.CardWidth, H: l.rowY(row+1) - y - 1}
}

func (m View) Paint(l Grid, start, end int) layout.Block {
	out := layout.Block{Lines: make([]string, end-start)}
	out.CopyVisible(l.Intro, 0, start)
	for row := 0; row < l.RowCount(); row++ {
		y := l.rowY(row)
		if y >= end {
			break
		}
		if l.rowY(row+1)-1 > start {
			out.CopyVisible(m.paintProfileRow(l, row*l.Columns), y, start)
		}
	}
	out.CopyVisible(l.Empty, l.emptyY, start)
	m.paintProfileDropArrow(&out, l, start)
	return out
}

// Only visible cards are painted. Tab and focus restoration keep the geometry
// of every card and inline action, including links below the viewport.
func (m View) Targets(width int) []layout.Region {
	l := m.Grid(width)
	targets := append([]layout.Region(nil), l.Intro.Targets...)
	widths := make(map[string]int, 2)
	for _, button := range m.profileCardControls("profiles.refresh.", "profiles.menu.", l.CardWidth) {
		widths[button.Label] = ansi.StringWidth(m.Button(button, theme.Panel))
	}
	retry := Button{ID: "profiles.validate.", Label: m.Locale.T("profiles.retry")}
	widths[retry.Label] = ansi.StringWidth(m.Button(retry, theme.Panel))
	for i, name := range l.Names {
		card := l.Card(i)
		index := strconv.Itoa(i)
		prefix := "profiles.refresh."
		if _, failed := l.failures[name]; failed {
			prefix = "profiles.validate."
		}
		controls := m.profileCardControls(prefix+index, "profiles.menu."+index, card.W)
		targets = append(targets, m.profileCardTargets(card, controls, widths)...)
	}
	for _, target := range l.Empty.Targets {
		target.Y += l.emptyY
		targets = append(targets, target)
	}
	return targets
}
func (l Grid) Move(key, focus string) (layout.Region, bool) {
	switch key {
	case "home", "end", "up", "k", "down", "j", "left", "h", "right", "l":
	default:
		return layout.Region{}, false
	}

	count := len(l.Names)
	global, hasGlobal := l.globalOverrideControl()
	index, ok := ActionIndex(focus, "profile.", count)
	if !ok {
		if key == "down" || key == "j" {
			switch focus {
			case "profiles.url", "profiles.add", "profiles.create", "add", "profiles.runtime", "profiles.update-all", "profiles.install":
				if hasGlobal && (focus != "profiles.install" || count > 0) {
					return global, true
				}
				if count > 0 {
					return l.Card(0), true
				}
			case GlobalOverrideID:
				if count > 0 {
					return l.Card(0), true
				}
				for _, target := range l.Empty.Targets {
					if target.ID == "profiles.install" {
						target.Y += l.emptyY
						return target, true
					}
				}
			}
		}
		if (key == "up" || key == "k") && focus == "profiles.install" && count == 0 && hasGlobal {
			return global, true
		}
		return layout.Region{}, false
	}
	next := index
	switch key {
	case "home":
		next = 0
	case "end":
		next = count - 1
	case "up", "k":
		if index >= l.Columns {
			next -= l.Columns
		} else if hasGlobal {
			return global, true
		}
	case "down", "j":
		if index+l.Columns < count {
			next += l.Columns
		}
	case "left", "h":
		if index%l.Columns > 0 {
			next--
		}
	case "right", "l":
		if index%l.Columns+1 < l.Columns && index+1 < count {
			next++
		}
	}
	card := l.Card(next)
	return card, true
}

func (l Grid) globalOverrideControl() (layout.Region, bool) {
	for _, target := range l.Intro.Targets {
		if target.ID == GlobalOverrideID {
			return target, true
		}
	}
	return layout.Region{}, false
}

func (grid Grid) Cards() []layout.Region {
	cards := make([]layout.Region, len(grid.Names))
	for index := range cards {
		cards[index] = grid.Card(index)
	}
	return cards
}
