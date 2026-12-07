package proxies

const (
	nodeMinWidth         = 29
	proxyNodeContentRows = 2
	ColumnGap            = 1
	proxyMaxColumns      = 4
	CompactMaxHeight     = 24
)

type Grid struct {
	Indent, Columns, CardWidth int
	CardPadding, RowGap        int
}

func (m *Frame) CompactCards() bool {
	return m.Narrow() || m.Height <= CompactMaxHeight
}

func (m *Frame) HeaderPadding() int {
	if m.CompactCards() {
		return 0
	}
	return 1
}

func (m *Frame) CardPadding() int {
	if m.CompactCards() || m.Plain {
		return 0
	}
	return 1
}

// bodyWidth already excludes the sidebar and the dashboard's outer margins.
// Keep the same slots for short groups and incomplete final rows.
func layoutGrid(bodyWidth, indent int) Grid {
	available := max(1, bodyWidth-indent)
	columns := min(proxyMaxColumns, max(1, (available+ColumnGap)/(nodeMinWidth+ColumnGap)))
	return Grid{
		Indent:    indent,
		Columns:   columns,
		CardWidth: (available - (columns-1)*ColumnGap) / columns,
	}
}

func (m *Frame) Grid(bodyWidth int) Grid {
	indent := 2
	if m.Narrow() {
		indent = 0
	}
	grid := layoutGrid(bodyWidth, indent)
	grid.CardPadding = m.CardPadding()
	if grid.CardPadding == 0 && !m.CompactCards() {
		grid.RowGap = 1
	}
	return grid
}

func CardHeight(padding int) int {
	return proxyNodeContentRows + 2*padding
}

func (g Grid) stride() int {
	return CardHeight(g.CardPadding) + g.RowGap
}
