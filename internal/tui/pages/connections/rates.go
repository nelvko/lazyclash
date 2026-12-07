package connections

import (
	"math"
	"time"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

type Rate struct {
	Upload, Download int64
	Valid            bool
}

type connectionSample struct {
	upload, download int64
	start            time.Time
}

// Rates are derived only from consecutive successful observations of the same
// connection. They are never integrated into the core's cumulative totals.
type Rates struct {
	samples                    map[string]connectionSample
	values                     map[string]Rate
	at                         time.Time
	pid                        int
	version                    string
	uploadTotal, downloadTotal int64
}

func (s *Rates) Observe(snapshot app.RuntimeSnapshot, receivedAt time.Time) {
	if snapshot.State != "ready" || snapshot.Connections == nil {
		*s = Rates{}
		return
	}
	at := snapshot.ObservedAt
	if at.IsZero() {
		at = receivedAt
	}
	elapsed := at.Sub(s.at)
	continuous := !s.at.IsZero() && elapsed > 0 && s.pid == snapshot.Service.PID && s.version == snapshot.RunningVersion && !s.CountersReset(snapshot.Connections)
	samples := make(map[string]connectionSample, len(snapshot.Connections.Connections))
	values := make(map[string]Rate, len(snapshot.Connections.Connections))
	for _, c := range snapshot.Connections.Connections {
		previous, found := s.samples[c.ID]
		if continuous && found && previous.start.Equal(c.Start) && previous.upload >= 0 && previous.download >= 0 && c.Upload >= previous.upload && c.Download >= previous.download {
			values[c.ID] = Rate{Upload: connectionBytesPerSecond(c.Upload-previous.upload, elapsed), Download: connectionBytesPerSecond(c.Download-previous.download, elapsed), Valid: true}
		}
		samples[c.ID] = connectionSample{upload: c.Upload, download: c.Download, start: c.Start}
	}
	s.samples, s.values, s.at, s.pid = samples, values, at, snapshot.Service.PID
	s.version = snapshot.RunningVersion
	s.uploadTotal, s.downloadTotal = snapshot.Connections.UploadTotal, snapshot.Connections.DownloadTotal
}

func (s Rates) For(id string) Rate {
	if value, found := s.values[id]; found && value.Valid {
		return value
	}
	return Rate{Upload: -1, Download: -1}
}

func connectionBytesPerSecond(delta int64, elapsed time.Duration) int64 {
	value := float64(delta) / elapsed.Seconds()
	if value >= float64(math.MaxInt64) {
		return math.MaxInt64
	}
	return int64(value)
}

// CountersReset detects a reset of the core's cumulative counters.
func (s Rates) CountersReset(sample *controller.ConnectionSnapshot) bool {
	return sample.UploadTotal < s.uploadTotal || sample.DownloadTotal < s.downloadTotal
}
