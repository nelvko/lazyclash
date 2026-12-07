package layout

import (
	"image"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

type Region struct {
	ID         string
	X, Y, W, H int
	Tooltip    Tooltip `json:"-"`
	// Nonzero only for a complete shared input frame. The editor starts two
	// cells from its left edge and one row below its top edge.
	InputWidth int
	// A trailing dropdown aligns its popup to the right edge of its face.
	DropdownRight bool
}

func Clip(r Region, x, y, w, h int) (Region, bool) {
	original := r
	right, bottom := min(r.X+r.W, x+w), min(r.Y+r.H, y+h)
	r.X, r.Y = max(r.X, x), max(r.Y, y)
	r.W, r.H = right-r.X, bottom-r.Y
	if r.X != original.X || r.Y != original.Y || r.W != original.W || r.H != original.H {
		r.InputWidth = 0
		if !r.Tooltip.TextAnchor.Empty() {
			visible := original.TooltipTextRect().Intersect(image.Rectangle{Min: image.Pt(r.X, r.Y), Max: image.Pt(right, bottom)})
			if visible.Empty() {
				r.Tooltip = Tooltip{}
			} else {
				r.Tooltip.TextAnchor = visible.Sub(image.Pt(r.X, r.Y))
			}
		}
	}
	return r, r.W > 0 && r.H > 0
}
func Overlap(a, b Region) bool {
	return a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H
}

type Block struct {
	Lines   []string
	Targets []Region
}

func (b *Block) Append(block Block) {
	offset := len(b.Lines)
	b.Lines = append(b.Lines, block.Lines...)
	for _, r := range block.Targets {
		r.Y += offset
		b.Targets = append(b.Targets, r)
	}
}

// CopyVisible places the intersection with the viewport into its line
// buffer, keeping hit rectangles in logical body coordinates for clipping.
func (b *Block) CopyVisible(block Block, y, start int) {
	end := start + len(b.Lines)
	first, last := max(start, y), min(end, y+len(block.Lines))
	if first >= last {
		return
	}
	copy(b.Lines[first-start:last-start], block.Lines[first-y:last-y])
	for _, target := range block.Targets {
		target.Y += y
		if target.Y < end && target.Y+target.H > start {
			b.Targets = append(b.Targets, target)
		}
	}
}

func (b *Block) Blank() { b.Lines = append(b.Lines, "") }

// Place each text row and its hit regions together, including wide characters.
func Center(block Block, width, height int) Block {
	if width <= 0 || height <= 0 {
		return Block{}
	}
	top := max(0, (height-len(block.Lines))/2)
	rows := make([]string, max(height, len(block.Lines)))
	shifts := make([]int, len(block.Lines))
	for i := range rows {
		rows[i] = strings.Repeat(" ", width)
	}
	for i, line := range block.Lines {
		line = Crop(line, width)
		left := max(0, (width-ansi.StringWidth(line))/2)
		shifts[i] = left
		rows[top+i] = strings.Repeat(" ", left) + Pad(line, width-left)
	}
	var targets []Region
	for _, target := range block.Targets {
		if target.Y < 0 || target.Y >= len(shifts) {
			continue
		}
		target.X += shifts[target.Y]
		target.Y += top
		if clipped, ok := Clip(target, 0, 0, width, len(rows)); ok {
			targets = append(targets, clipped)
		}
	}
	return Block{Lines: rows, Targets: targets}
}
