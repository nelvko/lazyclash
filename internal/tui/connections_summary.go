package tui

import (
	"strings"

	"github.com/nelvko/lazyclash/internal/termtext"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// Totals belong to the observed core, independent of the active/closed tab and
// its search. Pause keeps the same observation on screen.
func (m *Model) connectionTotals(compact bool) string {
	down, up := "--", "--"
	if snapshot := m.connectionSnapshot(); snapshot != nil {
		down, up = termtext.Bytes(snapshot.DownloadTotal), termtext.Bytes(snapshot.UploadTotal)
	}
	download, upload := m.tr("connections.summary_download")+": ", m.tr("connections.summary_upload")+": "
	if compact {
		download, upload = "↓ ", "↑ "
	}
	return strings.Join([]string{
		theme.Render(download, theme.Muted, theme.Background, false) + theme.Render(down, theme.Accent, theme.Background, false),
		theme.Render(upload, theme.Muted, theme.Background, false) + theme.Render(up, theme.Warning, theme.Background, false),
	}, theme.Render("  ", theme.Foreground, theme.Background, false))
}
