package tui

import (
	"context"
	"strings"

	"github.com/nelvko/lazyclash/internal/netprobe"
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	overview "github.com/nelvko/lazyclash/internal/tui/pages/overview"
)

func overviewFrame(o dashboardOptions) overview.View {
	return o.overviewView(dashboardGeometry(o))
}

func renderOverview(o dashboardOptions, width int) (string, []layout.Region) {
	p := overviewFrame(o).Page(width)
	return strings.Join(p.Lines, "\n"), p.Targets
}

func setWebsiteResult(m *Model, site preferences.Website, result netprobe.WebsiteResult) {
	probe := func(context.Context, preferences.Website) (netprobe.WebsiteResult, error) { return result, nil }
	cmd, _ := m.overview.TestWebsites(m.ctx, probe, overview.WebsiteActionID(site))
	m.overview.AcceptWebsiteTest(m.ctx, probe, cmd().(overview.WebsiteTestResult))
}
