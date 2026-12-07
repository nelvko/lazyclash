package connections

import (
	"time"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

// Capture owns observations and the optional paused display. Close operations
// use the shell's separately verified live connection sample.
type Capture struct {
	history History
	rates   Rates
	paused  *pausedDisplay
}

type pausedDisplay struct {
	snapshot controller.ConnectionSnapshot
	archive  Rows
	rates    Rates
	at       time.Time
	pid      int
	version  string
}

// Observe reports whether the history generation changed.
func (c *Capture) Observe(s app.RuntimeSnapshot, at time.Time, installation string) bool {
	generation := c.history.Generation()
	c.history.Observe(s, at, installation)
	changed := generation != c.history.Generation()
	if p := c.paused; p != nil {
		stale := changed || s.State != "ready" || s.Connections == nil || p.pid != s.Service.PID || p.version != s.RunningVersion
		if !stale {
			stale = s.Connections.UploadTotal < p.snapshot.UploadTotal ||
				s.Connections.DownloadTotal < p.snapshot.DownloadTotal || c.rates.CountersReset(s.Connections)
		}
		if stale {
			c.Resume()
		}
	}
	c.rates.Observe(s, at)
	return changed
}

func (c *Capture) Pause(s app.RuntimeSnapshot, at time.Time) {
	if s.Connections == nil || c.paused != nil {
		return
	}
	p := pausedDisplay{
		snapshot: *s.Connections, archive: c.history.Snapshot(), rates: c.rates,
		at: at, pid: s.Service.PID, version: s.RunningVersion,
	}
	p.snapshot.Connections = append([]controller.Connection(nil), s.Connections.Connections...)
	for i, item := range p.snapshot.Connections {
		p.snapshot.Connections[i] = cloneConnection(item)
	}
	c.paused = &p
}

func (c *Capture) Paused() bool { return c.paused != nil }

func (c *Capture) Resume() { c.paused = nil }

func (c *Capture) Snapshot(live *controller.ConnectionSnapshot) *controller.ConnectionSnapshot {
	if live != nil && c.paused != nil {
		return &c.paused.snapshot
	}
	return live
}

func (c *Capture) DisplayTime(live time.Time) time.Time {
	if c.paused != nil {
		return c.paused.at
	}
	return live
}

func (c *Capture) DisplayRates() Rates {
	if c.paused != nil {
		return c.paused.rates
	}
	return c.rates
}

func (c *Capture) LiveRate(id string) Rate { return c.rates.For(id) }

func (c *Capture) Generation() uint64 { return c.history.Generation() }

func (c *Capture) LiveArchive() Rows { return c.history.Rows() }

func (c *Capture) Archive() Rows {
	if c.paused != nil {
		return c.paused.archive
	}
	return c.history.Rows()
}

func (c *Capture) CanClearArchive() bool {
	return len(c.history.Rows()) != 0 || len(c.Archive()) != 0
}

func (c *Capture) ClearArchive() {
	c.history.Clear()
	if c.paused != nil {
		c.paused.archive = nil
	}
}
