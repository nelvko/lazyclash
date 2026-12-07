// Package connections tracks observations for the terminal connections page.
package connections

import (
	"sort"
	"time"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

const historyLimit = 500

type Entry struct {
	Connection controller.Connection
	ClosedAt   time.Time
}

// History contains only connections observed ending in this TUI session. The
// core does not return closed connections or their final counters.
type History struct {
	active                     map[string]controller.Connection
	closed                     []Entry
	at                         time.Time
	observed                   bool
	installation               string
	pid                        int
	version                    string
	generation                 uint64
	hasTotals                  bool
	uploadTotal, downloadTotal int64
}

func (s *History) Observe(snapshot app.RuntimeSnapshot, receivedAt time.Time, installation string) {
	at := snapshot.ObservedAt
	if at.IsZero() {
		at = receivedAt
	}
	identityChanged := (installation != "" && s.installation != "" && installation != s.installation) ||
		(snapshot.Service.PID > 0 && s.pid > 0 && snapshot.Service.PID != s.pid) ||
		(snapshot.RunningVersion != "" && s.version != "" && snapshot.RunningVersion != s.version)
	available := snapshot.State == "ready" && snapshot.Connections != nil
	if available && !identityChanged && s.observed && !at.After(s.at) {
		return
	}
	totalsReset := available && s.hasTotals && (snapshot.Connections.UploadTotal < s.uploadTotal || snapshot.Connections.DownloadTotal < s.downloadTotal)
	if identityChanged || totalsReset {
		s.reset()
	}
	if installation != "" {
		s.installation = installation
	}
	if snapshot.Service.PID > 0 {
		s.pid = snapshot.Service.PID
	}
	if snapshot.RunningVersion != "" {
		s.version = snapshot.RunningVersion
	}
	if !available {
		// A failed observation cannot establish that any connection ended.
		s.active = nil
		if !s.observed || at.After(s.at) {
			s.at, s.observed = at, true
		}
		return
	}
	next := make(map[string]controller.Connection, len(snapshot.Connections.Connections))
	for _, c := range snapshot.Connections.Connections {
		next[c.ID] = cloneConnection(c)
	}
	var ended []Entry
	for id, c := range s.active {
		if current, present := next[id]; !present || !current.Start.Equal(c.Start) {
			ended = append(ended, Entry{Connection: c, ClosedAt: at})
		}
	}
	// Connections ending in one observation share a timestamp. Give them a
	// deterministic order independent of map iteration.
	sort.Slice(ended, func(i, j int) bool { return ended[i].Connection.ID < ended[j].Connection.ID })
	if len(ended) > 0 {
		endedStarts := make(map[string]time.Time, len(ended))
		for _, entry := range ended {
			endedStarts[entry.Connection.ID] = entry.Connection.Start
		}
		retained := make([]Entry, 0, min(historyLimit, len(ended)+len(s.closed)))
		retained = append(retained, ended[:min(historyLimit, len(ended))]...)
		for _, entry := range s.closed {
			if len(retained) == historyLimit {
				break
			}
			// A lifetime that reappears updates its existing history entry.
			if start, repeated := endedStarts[entry.Connection.ID]; repeated && start.Equal(entry.Connection.Start) {
				continue
			}
			retained = append(retained, entry)
		}
		s.closed = retained
	}
	s.active, s.at, s.observed = next, at, true
	s.uploadTotal, s.downloadTotal, s.hasTotals = snapshot.Connections.UploadTotal, snapshot.Connections.DownloadTotal, true
}

func (s *History) reset() {
	*s = History{generation: s.generation + 1}
}

// Snapshot gives a paused view an independent copy of the archive.
func (s History) Snapshot() Rows {
	out := make([]Entry, len(s.closed))
	for i, entry := range s.closed {
		out[i] = Entry{Connection: cloneConnection(entry.Connection), ClosedAt: entry.ClosedAt}
	}
	return out
}

// Rows is a read-only view of the archive, ordered by observed close time.
type Rows []Entry

func (s History) Rows() Rows { return s.closed }

func (s History) Generation() uint64 { return s.generation }

// Clear removes completed connections while preserving live observations.
func (s *History) Clear() { s.closed = nil }

func (rows Rows) Find(c controller.Connection) (Entry, bool) {
	for _, entry := range rows {
		if entry.Connection.ID == c.ID && entry.Connection.Start.Equal(c.Start) {
			return entry, true
		}
	}
	return Entry{}, false
}

func cloneConnection(c controller.Connection) controller.Connection {
	c.Chains = append([]string(nil), c.Chains...)
	return c
}
