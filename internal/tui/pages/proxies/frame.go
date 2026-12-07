package proxies

import (
	"context"
	"strings"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

// Frame holds the shell inputs for one page render or interaction. Model owns
// the directory, search, sort and latency state across frames.
type Frame struct {
	*Model
	Context                                              context.Context
	Snapshot                                             app.Snapshot
	Locale                                               i18n.Localizer
	DelayBackend                                         DelayBackend
	CoreEmpty                                            components.EmptyStateOptions
	Visible                                              []layout.Region
	CoreState                                            string
	Page                                                 string
	Focus, Hover                                         string
	Theme                                                string
	Spinner                                              string
	Dropdown                                             string
	Width, Height                                        int
	WideWidth                                            int
	BodyWidth                                            int
	BodyTop                                              int
	BodyHeight                                           int
	Scroll                                               int
	SnapshotReady, SnapshotStale, CoreIdle, HasCoreEmpty bool
	Busy, Quitting, Dim, Plain, Monochrome               bool
	SidebarOpen, MenuOpen, RevealBlocked                 bool

	Bookmark        Bookmark
	BookmarkChanged bool
	Selection       Selection
	Reports         []LatencyReport
	RefreshNeeded   bool
	ScopeChanged    bool
	ObservedScope   bool
}

type Bookmark struct {
	Group, Node, Focus string
	Scroll             int
}

type Selection struct {
	Group controller.Group
	Node  string
}

type LatencyReport struct {
	Group                     string
	Total, Failures, Timeouts int
	Err                       error
}

func (m *Frame) tr(key string, args ...any) string { return m.Locale.T(key, args...) }

func (m *Frame) localizeError(err error) string { return layout.Clean(m.Locale.Error(err)) }

func (m *Frame) actionHelp(label string) string { return m.tr("navigation.controls.activate", label) }

func (m *Frame) buttonOptions(id, surface string) components.ButtonOptions {
	return components.ButtonOptions{Kind: components.ButtonSecondary, Surface: surface, Focused: m.Focus == id,
		Hovered: m.Hover == id, Plain: m.Plain, Dim: m.Dim}
}

func (m *Frame) empty(width, height int, state components.EmptyStateOptions) layout.Block {
	state.Disabled = state.Disabled || m.Quitting
	options := m.buttonOptions(state.ActionID, state.Surface)
	options.Disabled = m.Busy
	return components.EmptyState(width, height, state, options)
}

func (m *Frame) ShowRange() bool {
	return m.Page == "proxies" && m.Ready() && !m.Direct() && m.HasExpandedGroups()
}

func (m *Frame) availableHeight(toolbarRows int) int {
	height := max(0, m.BodyHeight-toolbarRows)
	if m.ShowRange() && height > 1 {
		height--
	}
	return height
}

func (m *Frame) viewport() (height, top int) {
	rows := m.FixedRows()
	return m.availableHeight(rows), m.BodyTop + rows
}

func (m *Frame) remember() {
	if m.Model.SearchReturn != nil {
		return
	}
	state := m.Bookmark
	state.Scroll = m.Scroll
	if m.Focus != "menu" && !strings.HasPrefix(m.Focus, "nav.") && !strings.HasPrefix(m.Focus, "notification.") {
		state.Focus = m.Focus
		state.Group, state.Node = "", ""
		if !m.Direct() {
			identity := m.FocusIdentity()
			state.Group, state.Node = identity.Group, identity.Node
		}
	}
	m.Bookmark, m.BookmarkChanged = state, true
}

func (m *Frame) revealFocus() {
	if m.RevealBlocked {
		return
	}
	for _, hit := range m.Targets(m.BodyWidth, false) {
		if hit.ID == m.Focus {
			m.Reveal(hit)
			return
		}
	}
}

func (m *Frame) Reveal(hit layout.Region) {
	height, _ := m.viewport()
	height = max(1, height)
	inset := 0
	if !m.Narrow() && m.Scroll > 0 {
		if strings.HasPrefix(CardFocus(hit.ID), "node.") {
			// Leave room for the group heading when moving up through its grid.
			inset = min(1+2*m.HeaderPadding(), max(0, height-hit.H))
		} else if hit.Y < m.Scroll {
			body := m.LayoutBody(m.BodyWidth)
			start := min(m.Scroll, max(0, body.Total-height))
			for _, action := range body.PinnedHeader(start, height).Targets {
				if action.ID == hit.ID && action.H == hit.H {
					return
				}
			}
		}
	}
	m.Scroll = layout.RevealScroll(m.Scroll, height, inset, hit)
}

func listTarget(id string) bool {
	return strings.HasPrefix(id, "group.") || strings.HasPrefix(id, "node.")
}
