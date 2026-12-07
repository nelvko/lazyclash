package overview

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/netprobe"
	"github.com/nelvko/lazyclash/internal/preferences"
)

const maxActiveWebsiteTests = 3

func WebsiteActionID(site preferences.Website) string { return "website.site." + site.URL }

func WebsiteColumns(inner int) int {
	switch {
	case inner >= 62:
		return 3
	case inner >= 40:
		return 2
	default:
		return 1
	}
}

func WebsiteCapacity(inner int) int { return 2 * WebsiteColumns(inner) }

type websiteTests struct {
	rows    map[string]websiteTestRow // keyed by normalized URL
	running map[uint64]bool           // canceled probes retain their slot until their command returns
	request uint64
	batch   bool
}

type websiteTestRow struct {
	request uint64
	cancel  context.CancelFunc
	queued  bool
	result  netprobe.WebsiteResult
	err     error
}

func (r websiteTestRow) pending() bool { return r.queued || r.cancel != nil }

type WebsiteTestResult struct {
	url     string
	request uint64
	result  netprobe.WebsiteResult
	err     error
}

func (s websiteTests) canTestAll(sites []preferences.Website) bool {
	if !s.batch {
		for _, site := range sites {
			if !s.rows[site.URL].pending() {
				return true
			}
		}
	}
	return false
}

func (m *Model) SetSites(sites []preferences.Website) {
	kept := make(map[string]bool, len(sites))
	for _, site := range sites {
		kept[site.URL] = true
	}
	for _, site := range m.websites {
		if !kept[site.URL] {
			row := m.websiteTests.rows[site.URL]
			if row.cancel != nil {
				row.cancel()
			}
			delete(m.websiteTests.rows, site.URL)
		}
	}
	m.websites = sites
	m.websiteTests.finishBatch()
}

func (m *Model) TestWebsites(ctx context.Context, test func(context.Context, preferences.Website) (netprobe.WebsiteResult, error), target string) (tea.Cmd, bool) {
	s := &m.websiteTests
	if ctx.Err() != nil || target == "website.all" && !s.canTestAll(m.websites) {
		return nil, false
	}
	if s.rows == nil {
		s.rows = make(map[string]websiteTestRow)
	}
	for _, site := range m.websites {
		if (target == WebsiteActionID(site) || target == "website.all") && !s.rows[site.URL].pending() {
			s.rows[site.URL] = websiteTestRow{queued: true}
		}
	}
	if target == "website.all" {
		s.batch = true
	}
	return m.nextWebsiteTests(ctx, test), target == "website.all"
}

func (m *Model) nextWebsiteTests(ctx context.Context, test func(context.Context, preferences.Website) (netprobe.WebsiteResult, error)) tea.Cmd {
	s := &m.websiteTests
	var commands []tea.Cmd
	for _, site := range m.websites {
		if len(s.running) >= maxActiveWebsiteTests {
			break
		}
		if !s.rows[site.URL].queued {
			continue
		}
		ctx, cancel := context.WithCancel(ctx)
		s.request++
		id := s.request
		if s.running == nil {
			s.running = make(map[uint64]bool)
		}
		s.running[id] = true
		s.rows[site.URL] = websiteTestRow{request: id, cancel: cancel}
		commands = append(commands, func() tea.Msg {
			result, err := test(ctx, site)
			return WebsiteTestResult{url: site.URL, request: id, result: result, err: err}
		})
	}
	return tea.Batch(commands...)
}

func (m *Model) AcceptWebsiteTest(ctx context.Context, test func(context.Context, preferences.Website) (netprobe.WebsiteResult, error), msg WebsiteTestResult) tea.Cmd {
	s := &m.websiteTests
	delete(s.running, msg.request)
	row := s.rows[msg.url]
	if row.cancel != nil && row.request == msg.request {
		row.cancel()
		s.rows[msg.url] = websiteTestRow{result: msg.result, err: msg.err}
	}
	// A removed site's canceled request also releases a slot for queued sites.
	s.finishBatch()
	return m.nextWebsiteTests(ctx, test)
}

func (s websiteTests) pending() bool {
	for _, row := range s.rows {
		if row.pending() {
			return true
		}
	}
	return false
}

func (s *websiteTests) finishBatch() {
	if !s.pending() {
		s.batch = false
	}
}

func (s *websiteTests) clear() {
	for _, row := range s.rows {
		if row.cancel != nil {
			row.cancel()
		}
	}
	s.rows, s.batch = nil, false
}
