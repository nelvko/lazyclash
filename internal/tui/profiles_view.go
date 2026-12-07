package tui

import (
	"github.com/nelvko/lazyclash/internal/tui/layout"
	profilepage "github.com/nelvko/lazyclash/internal/tui/pages/profiles"
)

func (m *Model) profileFooter(width int, buttons ...profilepage.Button) layout.Block {
	var actions []footerButton
	for _, b := range buttons {
		actions = append(actions, modalFooterButton(b.ID, b.Label, m.profileView().ButtonOptions(b, modalBackground)))
	}
	return renderFooterButtons(width, actions...)
}

func (m *Model) profileView() profilepage.View {
	viewport := dashboardGeometry(m.dashboardOptions())
	return profilepage.View{
		Model: &m.profilesUI, Snapshot: m.snapshot, Locale: m.locale,
		Focus: m.focus, Hover: m.hover, Spinner: m.spinner.View(),
		Height: m.height, ViewportHeight: viewport.height,
		Ready: m.snapshotReady, NeedsCore: m.profilesNeedCore(), Busy: m.busy, Quitting: m.quitting,
		Plain: m.buttonPlain(), Dim: m.dashboardDimmed(), DragAvailable: m.profileDragAvailable(),
		ImportActive: m.importingProfile(), Initial: m.initialSnapshotState(), Checking: m.checkingProfile,
	}
}
