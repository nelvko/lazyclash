package tui

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/internal/connections"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

type connectionSort uint8

const (
	connectionSortNewest connectionSort = iota
	connectionSortDownloadRate
	connectionSortUploadRate
	connectionSortDownloadTotal
	connectionSortUploadTotal
	connectionSortDuration
	connectionSortDestination
	connectionSortProtocol
	connectionSortProcess
	connectionSortChain
	connectionSortRule
	connectionSortCount
)

func (s connectionSort) key() string {
	switch s {
	case connectionSortDownloadRate:
		return "connections.sort_download_rate"
	case connectionSortUploadRate:
		return "connections.sort_upload_rate"
	case connectionSortDownloadTotal:
		return "connections.sort_download_total"
	case connectionSortUploadTotal:
		return "connections.sort_upload_total"
	case connectionSortDuration:
		return "connections.sort_duration"
	case connectionSortDestination:
		return "connections.destination"
	case connectionSortProtocol:
		return "connections.protocol"
	case connectionSortProcess:
		return "connections.process"
	case connectionSortChain:
		return "connections.chain"
	case connectionSortRule:
		return "connections.rule"
	default:
		return "connections.sort_newest"
	}
}

func (s connectionSort) textField() bool {
	switch s {
	case connectionSortDestination, connectionSortProtocol, connectionSortProcess, connectionSortChain, connectionSortRule:
		return true
	default:
		return false
	}
}

func (s connectionSort) descending(reversed bool) bool {
	if s.textField() {
		return reversed
	}
	return !reversed
}

// Compute the displayed column's key once per match. In particular, sorting
// chains should not rebuild the route or shorten it to the current cell width
// during each comparison.
type connectionSortRow struct {
	connection *controller.Connection
	text       string
	number     int64
	recent     time.Time
	missing    bool
}

func (s connectionSort) row(c *controller.Connection, now, closedAt time.Time, rates connections.Rates) connectionSortRow {
	row := connectionSortRow{connection: c, recent: closedAt}
	switch s {
	case connectionSortDestination:
		row.text = connectionDestination(*c)
	case connectionSortProtocol:
		row.text = layout.Clean(c.Metadata.Network)
	case connectionSortProcess:
		row.text = layout.Clean(c.Metadata.Process)
	case connectionSortChain:
		row.text = connectionChain(*c)
	case connectionSortRule:
		row.text = connectionRule(*c)
	case connectionSortDownloadRate:
		row.number = rates.For(c.ID).Download
	case connectionSortUploadRate:
		row.number = rates.For(c.ID).Upload
	case connectionSortDownloadTotal:
		row.number = c.Download
	case connectionSortUploadTotal:
		row.number = c.Upload
	case connectionSortDuration:
		if !closedAt.IsZero() {
			now = closedAt
		}
		row.number = int64(now.Sub(c.Start))
		row.missing = c.Start.IsZero()
	case connectionSortNewest:
		if row.recent.IsZero() {
			row.recent = c.Start
		}
		row.missing = row.recent.IsZero()
	}
	if s.textField() {
		row.text = strings.ToLower(strings.TrimSpace(row.text))
		row.missing = row.text == "" || row.text == "--"
	} else {
		row.missing = row.missing || row.number < 0
	}
	return row
}

func (s connectionSort) sorted(rows []connectionSortRow, reversed bool) []controller.Connection {
	descending := s.descending(reversed)
	slices.SortFunc(rows, func(a, b connectionSortRow) int {
		if a.missing != b.missing {
			if a.missing {
				return 1
			}
			return -1
		}
		if !a.missing {
			primary := cmp.Or(cmp.Compare(a.number, b.number), strings.Compare(a.text, b.text))
			if s == connectionSortNewest {
				primary = a.recent.Compare(b.recent)
			}
			if primary != 0 {
				if descending {
					return -primary
				}
				return primary
			}
		}
		// Preserve the archive's newest-closure tie break, then identity,
		// independently of the selected field's direction.
		return cmp.Or(b.recent.Compare(a.recent), strings.Compare(a.connection.ID, b.connection.ID),
			a.connection.Start.Compare(b.connection.Start))
	})
	list := make([]controller.Connection, len(rows))
	for i := range rows {
		list[i] = *rows[i].connection
	}
	return list
}
