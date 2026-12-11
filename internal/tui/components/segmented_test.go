package components

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func TestSegmentedKeepsMarkersInFirstCellAndLabelsCentered(t *testing.T) {
	control := Segmented{
		Items:    []Segment{{ID: "short", Label: "规则"}, {ID: "long", Label: "Long label"}},
		Selected: "short",
	}
	base := control.Layout(32)
	if len(base.Targets) != 2 || base.Targets[0].W != 12 || base.Targets[1].X != 12 {
		t.Fatalf("segments should remain equal with no separator: %+v", base.Targets)
	}
	plain := ansi.Strip(base.Lines[0])
	if !strings.HasPrefix(plain, "    规则") {
		t.Fatalf("short label must remain centered: %q", plain)
	}
	for _, focused := range []string{"short", "long"} {
		control.Focused = focused
		block := control.Layout(32)
		marked := ansi.Strip(block.Lines[0])
		x := 0
		if focused == "long" {
			x = 12
		}
		if ansi.Cut(marked, x, x+1) != "›" || strings.ReplaceAll(marked, "›", " ") != plain {
			t.Fatalf("%s focus must paint its first cell without moving labels: %q", focused, marked)
		}
	}
	control.Plain, control.Focused = true, "long"
	if line := ansi.Strip(control.Layout(32).Lines[0]); ansi.Cut(line, 0, 1) != "*" || ansi.Cut(line, 12, 13) != "›" {
		t.Fatalf("plain selection and focus must keep their own first cell: %q", line)
	}
	control.Focused = "short"
	if line := ansi.Strip(control.Layout(32).Lines[0]); ansi.Cut(line, 0, 1) != "+" {
		t.Fatalf("plain focused selection must use the first cell: %q", line)
	}
}

func TestSegmentedWrapsWholeSegmentsAndKeepsCountReserve(t *testing.T) {
	control := Segmented{
		Items:   []Segment{{ID: "active", Label: "活动中", Count: "9"}, {ID: "closed", Label: "已关闭", Count: "0"}},
		Focused: "closed",
	}
	want := []layout.Region{{ID: "active", W: 11, H: 1}, {ID: "closed", Y: 1, W: 11, H: 1}}
	for _, count := range []string{"9", "10"} {
		control.Items[0].Count = count
		result := control.Layout(14)
		if len(result.Lines) != 2 || len(result.Targets) != 2 || result.Targets[0] != want[0] || result.Targets[1] != want[1] ||
			!strings.HasPrefix(ansi.Strip(result.Lines[1]), "›") || !strings.Contains(ansi.Strip(result.Lines[0]), " "+count) {
			t.Fatalf("count, focus or wrapped hit geometry shifted: %+v; %q", result.Targets, result.Lines)
		}
	}
	for _, line := range control.Layout(1).Lines {
		if ansi.StringWidth(line) != 1 || strings.Contains(ansi.Strip(line), "10") {
			t.Fatalf("extreme width must prioritize a clipped label over its marker/count: %q", line)
		}
	}
}
