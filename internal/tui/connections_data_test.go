package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/internal/connections"
)

func connectionRateSnapshot(at time.Time, rows ...controller.Connection) app.RuntimeSnapshot {
	return app.RuntimeSnapshot{
		State: "ready", ObservedAt: at, RunningVersion: "v1.19.33", Service: service.Status{PID: 123},
		Connections: &controller.ConnectionSnapshot{UploadTotal: 10000, DownloadTotal: 20000, Connections: rows},
	}
}

func TestConnectionSortModesHaveStableIdentityTies(t *testing.T) {
	m := connectionsModel(t, &fakeBackend{})
	rows := []controller.Connection{
		{
			ID: "c", Start: time.Unix(30, 0), Upload: 30, Download: 10,
			Metadata: controller.ConnectionMetadata{Host: "Zulu", Network: "TCP", Process: " zeta "},
			Chains:   []string{"alpha", "Zulu"}, Rule: "RuleSet", RulePayload: "beta",
		},
		{
			ID: "b", Start: time.Unix(20, 0), Upload: 40, Download: 30,
			Metadata: controller.ConnectionMetadata{Host: "alpha", Network: "udp", Process: "Zeta"},
			Chains:   []string{"zulu", "alpha"}, Rule: "RuleSet", RulePayload: "zulu",
		},
		{
			ID: "a", Start: time.Unix(20, 0), Upload: 40, Download: 20,
			Metadata: controller.ConnectionMetadata{DestinationIP: "Alpha", Network: "tcp", Process: "alpha"},
			Chains:   []string{"DIRECT", "BETA"}, Rule: "RuleSet", RulePayload: "alpha",
		},
		{ID: "d", Download: -1, Upload: -1},
	}
	m.runtime.snapshot = connectionRateSnapshot(time.Unix(100, 0), rows...)
	at := m.runtime.snapshot.ObservedAt
	prior := slices.Clone(rows)
	prior[0].Upload = 0
	prior[1].Upload, prior[1].Download = 30, 10
	prior[2].Upload, prior[2].Download = 20, 0
	m.connections.rates.Observe(connectionRateSnapshot(at.Add(-time.Second), prior...), at)
	m.connections.rates.Observe(m.runtime.snapshot, at)
	tests := []struct {
		order           connectionSort
		first, reversed string
	}{
		{connectionSortNewest, "cabd", "abcd"},
		{connectionSortDownloadRate, "abcd", "cabd"},
		{connectionSortUploadRate, "cabd", "bacd"},
		{connectionSortDownloadTotal, "bacd", "cabd"},
		{connectionSortUploadTotal, "abcd", "cabd"},
		{connectionSortDuration, "abcd", "cabd"},
		{connectionSortDestination, "abcd", "cabd"},
		{connectionSortProtocol, "acbd", "bacd"},
		{connectionSortProcess, "abcd", "bcad"},
		{connectionSortChain, "bacd", "cabd"},
		{connectionSortRule, "acbd", "bcad"},
	}
	for _, test := range tests {
		t.Run(test.order.key(), func(t *testing.T) {
			m.connections.sort = test.order
			for i, want := range []string{test.first, test.reversed} {
				m.connections.sortReversed = i == 1
				var ids strings.Builder
				for _, c := range m.filteredConnections() {
					ids.WriteString(c.ID)
				}
				if ids.String() != want {
					t.Fatalf("reversed=%t: got %q, want %q", m.connections.sortReversed, ids.String(), want)
				}
			}
		})
	}
	if rows[0].ID != "c" || rows[1].ID != "b" {
		t.Fatal("sorting reordered the runtime snapshot")
	}
}

func TestConnectionSortArchiveUsesObservedEndForDurationAndNewest(t *testing.T) {
	m := connectionsModel(t, &fakeBackend{})
	m.connections.closedView, m.connections.paused = true, true
	m.connections.frozenClosed = connections.Rows{
		{Connection: controller.Connection{ID: "reused", Start: time.Unix(60, 0)}, ClosedAt: time.Unix(62, 0)},
		{Connection: controller.Connection{ID: "reused", Start: time.Unix(20, 0)}, ClosedAt: time.Unix(28, 0)},
		{Connection: controller.Connection{ID: "long", Start: time.Unix(1, 0)}, ClosedAt: time.Unix(70, 0)},
		{Connection: controller.Connection{ID: "invalid", Start: time.Unix(90, 0)}, ClosedAt: time.Unix(80, 0)},
	}
	for _, test := range []struct {
		order    connectionSort
		reversed bool
		starts   []int64
	}{
		{connectionSortDuration, false, []int64{1, 20, 60, 90}},
		{connectionSortDuration, true, []int64{60, 20, 1, 90}},
		{connectionSortNewest, false, []int64{90, 1, 60, 20}},
		{connectionSortNewest, true, []int64{20, 60, 1, 90}},
	} {
		m.connections.sort, m.connections.sortReversed = test.order, test.reversed
		var starts []int64
		for _, c := range m.filteredConnections() {
			starts = append(starts, c.Start.Unix())
		}
		if !slices.Equal(starts, test.starts) {
			t.Fatalf("%s reversed=%t: starts %v, want %v", test.order.key(), test.reversed, starts, test.starts)
		}
	}
}
