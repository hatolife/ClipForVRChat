package appcore

import "image"

const (
	streamGridWidth  = 64
	streamGridHeight = 36
)

// Compare only a single batch. A stationary camera can still receive numbered
// frames with small differences from effects, animation and renderer noise.
// Keep only a sparse reference in memory, never in metadata or diagnostics.
type streamViewComparison struct {
	size    image.Point
	first   [streamGridWidth * streamGridHeight][3]uint8
	count   int
	changed bool
}

func (c *streamViewComparison) observe(img image.Image) {
	if c == nil || c.changed {
		return
	}
	b := img.Bounds()
	if c.count == 0 {
		c.size = b.Size()
	}
	if c.size != b.Size() || b.Dx() < streamGridWidth || b.Dy() < streamGridHeight {
		c.changed = true
		return
	}
	diff, changed := 0, 0
	for i := range c.first {
		x := b.Min.X + (2*(i%streamGridWidth)+1)*b.Dx()/(2*streamGridWidth)
		y := b.Min.Y + (2*(i/streamGridWidth)+1)*b.Dy()/(2*streamGridHeight)
		r, g, blue, _ := img.At(x, y).RGBA()
		rgb := [3]uint8{uint8(r >> 8), uint8(g >> 8), uint8(blue >> 8)}
		if c.count == 0 {
			c.first[i] = rgb
			continue
		}
		d := 0
		for j, v := range rgb {
			d += int(max(v, c.first[i][j]) - min(v, c.first[i][j]))
		}
		diff += d
		if d > 3*12 {
			changed++
		}
	}
	c.count++
	// Allow a mean channel delta of 2 levels (of 255), with at most
	// 3% of samples differing by more than 12. This is only a hint.
	c.changed = diff > len(c.first)*3*2 || changed*100 > len(c.first)*3
}

func (c *streamViewComparison) unchanged(want int) bool {
	return c != nil && !c.changed && want > 1 && c.count == want
}
