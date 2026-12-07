package connections

import (
	"math"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/service"
)

func connectionRateSnapshot(at time.Time, rows ...controller.Connection) app.RuntimeSnapshot {
	return app.RuntimeSnapshot{
		State: "ready", ObservedAt: at, RunningVersion: "v1.19.33", Service: service.Status{PID: 123},
		Connections: &controller.ConnectionSnapshot{UploadTotal: 10000, DownloadTotal: 20000, Connections: rows},
	}
}

func TestConnectionRatesUseConsecutiveSourceObservations(t *testing.T) {
	at := time.Unix(1000, 0)
	c := controller.Connection{ID: "one", Upload: 100, Download: 200, Start: at.Add(-time.Minute)}
	var rates Rates
	rates.Observe(connectionRateSnapshot(at, c), at.Add(time.Hour))
	if got := rates.For(c.ID); got.Valid || got.Upload != -1 || got.Download != -1 {
		t.Fatalf("first observation fabricated rates: %+v", got)
	}
	c.Upload, c.Download = 400, 1100
	rates.Observe(connectionRateSnapshot(at.Add(1500*time.Millisecond), c), at.Add(2*time.Hour))
	if got := rates.For(c.ID); !got.Valid || got.Upload != 200 || got.Download != 600 {
		t.Fatalf("rate did not use source observation interval: %+v", got)
	}
	// Saving a value copy freezes the display even as later observations arrive.
	frozen := rates
	rates.Observe(connectionRateSnapshot(at.Add(2500*time.Millisecond), c), at)
	if got := rates.For(c.ID); !got.Valid || got.Upload != 0 || got.Download != 0 {
		t.Fatalf("idle connection did not retain known zero rates: %+v", got)
	}
	if got := frozen.For(c.ID); got.Upload != 200 || got.Download != 600 {
		t.Fatalf("new observation mutated frozen rate maps: %+v", got)
	}
	if got := rates.For("missing"); got.Valid || got.Upload != -1 || got.Download != -1 {
		t.Fatalf("unknown connection inherited zero rate: %+v", got)
	}
}

func TestConnectionRatesResetDiscontinuousObservations(t *testing.T) {
	at := time.Unix(1000, 0)
	base := controller.Connection{ID: "one", Upload: 100, Download: 200, Start: at.Add(-time.Minute)}
	tests := []struct {
		name   string
		change func(*app.RuntimeSnapshot)
	}{
		{"stopped", func(s *app.RuntimeSnapshot) { s.State = "stopped" }},
		{"unavailable", func(s *app.RuntimeSnapshot) { s.State = "unavailable" }},
		{"missing connections", func(s *app.RuntimeSnapshot) { s.Connections = nil }},
		{"removed", func(s *app.RuntimeSnapshot) { s.Connections.Connections = nil }},
		{"same timestamp", func(s *app.RuntimeSnapshot) { s.ObservedAt = at }},
		{"backward timestamp", func(s *app.RuntimeSnapshot) { s.ObservedAt = at.Add(-time.Second) }},
		{"new process", func(s *app.RuntimeSnapshot) { s.Service.PID++ }},
		{"new version", func(s *app.RuntimeSnapshot) { s.RunningVersion = "v1.20.0" }},
		{"core upload reset", func(s *app.RuntimeSnapshot) { s.Connections.UploadTotal = 0 }},
		{"core download reset", func(s *app.RuntimeSnapshot) { s.Connections.DownloadTotal = 0 }},
		{"upload reset", func(s *app.RuntimeSnapshot) { s.Connections.Connections[0].Upload = 50 }},
		{"download reset", func(s *app.RuntimeSnapshot) { s.Connections.Connections[0].Download = 50 }},
		{"negative upload", func(s *app.RuntimeSnapshot) { s.Connections.Connections[0].Upload = -1 }},
		{"negative download", func(s *app.RuntimeSnapshot) { s.Connections.Connections[0].Download = -1 }},
		{"reused identifier", func(s *app.RuntimeSnapshot) { s.Connections.Connections[0].Start = at }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var rates Rates
			rates.Observe(connectionRateSnapshot(at, base), at)
			c := base
			c.Upload, c.Download = 200, 400
			next := connectionRateSnapshot(at.Add(time.Second), c)
			test.change(&next)
			rates.Observe(next, at.Add(time.Second))
			if got := rates.For(c.ID); got.Valid || got.Upload != -1 || got.Download != -1 {
				t.Fatalf("discontinuity exposed stale or invalid rate: %+v", got)
			}
			if next.Connections == nil || next.State != "ready" {
				if len(rates.samples) != 0 || len(rates.values) != 0 || !rates.at.IsZero() {
					t.Fatal("unavailable snapshot retained rate baseline")
				}
			}
		})
	}
}

func TestConnectionRatesRecoverAfterGapAndPruneRemovedRows(t *testing.T) {
	at := time.Unix(1000, 0)
	one := controller.Connection{ID: "one", Upload: 100, Download: 200, Start: at}
	two := controller.Connection{ID: "two", Upload: 100, Download: 200, Start: at}
	var rates Rates
	rates.Observe(connectionRateSnapshot(at, one, two), at)
	rates.Observe(app.RuntimeSnapshot{State: "unavailable"}, at.Add(time.Second))
	one.Upload, one.Download = 1000, 2000
	rates.Observe(connectionRateSnapshot(at.Add(5*time.Second), one), at)
	if rates.For(one.ID).Valid {
		t.Fatal("recovery computed rate across unavailable gap")
	}
	one.Upload, one.Download = 1300, 2600
	rates.Observe(connectionRateSnapshot(at.Add(8*time.Second), one), at)
	if got := rates.For(one.ID); !got.Valid || got.Upload != 100 || got.Download != 200 {
		t.Fatalf("consecutive observations after recovery stayed unavailable: %+v", got)
	}
	if _, found := rates.samples[two.ID]; found || len(rates.samples) != 1 {
		t.Fatal("closed connection retained rate history")
	}
	// Fixtures without source timestamps use receipt times instead.
	one.Upload, one.Download = 1500, 3000
	rates.Observe(connectionRateSnapshot(time.Time{}, one), at.Add(10*time.Second))
	if got := rates.For(one.ID); !got.Valid || got.Upload != 100 || got.Download != 200 {
		t.Fatalf("zero source timestamp did not use receipt time: %+v", got)
	}
}

func TestConnectionRateSaturatesLargeRates(t *testing.T) {
	if got := connectionBytesPerSecond(math.MaxInt64, time.Nanosecond); got != math.MaxInt64 {
		t.Fatalf("overflowing positive rate became %d", got)
	}
}
