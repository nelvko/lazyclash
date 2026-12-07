package connections

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/termtext"
)

func TestConnectionTableNumbersAlignWithTheirHeaders(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{85, 95, 125, 155, 200} {
			t.Run(fmt.Sprintf("%s/%d", language, width), func(t *testing.T) {
				v := ListView{Locale: i18n.New(language)}
				c := fixtureConnection("aligned", "destination.example", 0)
				v.ObservedAt = c.Start.Add(65 * time.Second)
				c.Download += 2048
				prior := c
				prior.Download -= 2048
				at := v.ObservedAt
				v.Rates.Observe(connectionRateSnapshot(at.Add(-time.Second), prior), at)
				v.Rates.Observe(connectionRateSnapshot(at, c), at)
				columns, _, numericColumn := columns(width, v.Locale)
				lines := v.Table([]controller.Connection{c}, width).Lines
				values := []string{"2.0 KiB/s", "0 B/s"}
				if width >= 155 {
					values = append(values, termtext.Bytes(c.Download), termtext.Bytes(c.Upload))
				}
				values = append(values, "1m05s")
				x := 0
				for index, column := range columns {
					if index >= numericColumn {
						for row, want := range []string{strings.TrimSpace(column.Title), values[index-numericColumn]} {
							cell := ansi.Strip(ansi.Cut(lines[row], x, x+column.Width))
							if strings.TrimSpace(cell) != want || !strings.HasSuffix(cell, want) {
								t.Fatalf("column %d row %d is not right aligned: got %q, want %q", index, row, cell, want)
							}
						}
					}
					x += column.Width + 1
				}
				if x != width || ansi.StringWidth(lines[0]) != width || ansi.StringWidth(lines[1]) != width {
					t.Fatal("header and row widths diverged")
				}
			})
		}
	}
}

func TestConnectionTablePrioritizesHostAndPreservesOutbound(t *testing.T) {
	v := ListView{}
	c := fixtureConnection("long", "abcdefghijklmnopqrstuvw.xy", 0)
	c.Chains = []string{"东京出口", "中间选择组", "入口策略组"}
	lines := v.Table([]controller.Connection{c}, 95).Lines
	plain := ansi.Strip(lines[1])
	if !strings.Contains(plain, Destination(c)) || !strings.Contains(plain, "… → 东京出口") {
		t.Fatalf("host or final outbound was clipped before intermediate groups: %q", plain)
	}
	if got := Chain(c); got != "入口策略组 → 中间选择组 → 东京出口" {
		t.Fatal("table shortening changed the complete routing path", got)
	}
	for _, width := range []int{1, 2, 8, 12, 20} {
		value := chainCell(c, width)
		if ansi.StringWidth(value) > width {
			t.Fatalf("wide outbound escaped %d cells: %q", width, value)
		}
		if width >= 8 && !strings.Contains(value, "东京出口") {
			t.Fatalf("outbound was lost although its name fits: %q", value)
		}
	}
}

func fixtureConnection(id, host string, offset int) controller.Connection {
	return controller.Connection{
		ID: id, Start: time.Unix(1000+int64(offset), 0), Upload: 123, Download: 456,
		Metadata: controller.ConnectionMetadata{Host: host, Network: "tcp", DestinationPort: "443", Process: "fixture"},
		Chains:   []string{"DIRECT", "PROXY"}, Rule: "MATCH",
	}
}
