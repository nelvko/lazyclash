package connections

import (
	"time"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

type Source struct {
	Live       *controller.ConnectionSnapshot
	Archive    Rows
	Closed     bool
	Rates      Rates
	ObservedAt time.Time
}

func RowKey(c controller.Connection, closed bool) string {
	if closed {
		return "closed." + c.ID + "." + c.Start.UTC().Format(time.RFC3339Nano)
	}
	return c.ID
}

func (s Source) Time(c controller.Connection) time.Time {
	if s.Closed {
		if entry, ok := s.Archive.Find(c); ok {
			return entry.ClosedAt
		}
	}
	return s.ObservedAt
}

func (s Source) Rate(c controller.Connection) Rate {
	if s.Closed {
		return Rate{Upload: -1, Download: -1}
	}
	return s.Rates.For(c.ID)
}

func (s Source) Filter(filter Filter, order Sort, reversed bool) []controller.Connection {
	match, err := filter.Matcher()
	if err != nil {
		return nil
	}
	now := s.ObservedAt
	rates := s.Rates
	var rows []connectionSortRow
	add := func(c *controller.Connection, closedAt time.Time) {
		if match(*c) {
			rows = append(rows, order.row(c, now, closedAt, rates))
		}
	}
	if s.Closed {
		// A live rate for a reused ID does not belong to a historical row.
		rates = Rates{}
		entries := s.Archive
		for i := range entries {
			add(&entries[i].Connection, entries[i].ClosedAt)
		}
	} else if snapshot := s.Live; snapshot != nil {
		for i := range snapshot.Connections {
			add(&snapshot.Connections[i], time.Time{})
		}
	}
	return order.sorted(rows, reversed)
}
