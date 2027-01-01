package collage

import (
	"image"
	"math"
)

// PanelLight describes the pixels actually visible after placement, pan,
// zoom and cuts. Bright areas outside a narrow panel must not hide a blockage.
type PanelLight struct {
	Samples                 int
	Mean, StdDev, DarkRatio float64
	UniformColor            bool // Every sampled RGB channel spans at most four 8-bit levels.
}

func (p *Plan) PanelLight(i int, src image.Image) PanelLight {
	if src == nil || src.Bounds().Empty() || i < 0 || i >= len(p.boxes) {
		return PanelLight{}
	}
	b, box := src.Bounds(), p.boxes[i]
	left, top, step := p.crop(i, b)
	cols, rows := min(64, box.Dx()), min(64, box.Dy())
	var sum, squares, dark float64
	low := [3]uint32{255, 255, 255}
	var high [3]uint32
	count := 0
	for row := range rows {
		y := (2*row + 1) * box.Dy() / (2 * rows)
		sy := b.Min.Y + int(top+(float64(y)+.5)*step)
		for col := range cols {
			x := (2*col + 1) * box.Dx() / (2 * cols)
			if p.mask[(y+box.Min.Y)*p.size.Dx()+x+box.Min.X] != byte(i) {
				continue
			}
			sx := b.Min.X + int(left+(float64(x)+.5)*step)
			r, g, blue, _ := src.At(sx, sy).RGBA()
			for k, v := range [...]uint32{r >> 8, g >> 8, blue >> 8} {
				low[k] = min(low[k], v)
				high[k] = max(high[k], v)
			}
			lum := (.2126*float64(r) + .7152*float64(g) + .0722*float64(blue)) / 257
			count++
			sum += lum
			squares += lum * lum
			if lum <= 12 {
				dark++
			}
		}
	}
	if count == 0 {
		return PanelLight{}
	}
	n := float64(count)
	mean := sum / n
	return PanelLight{
		Samples: count, Mean: mean, StdDev: math.Sqrt(max(0, squares/n-mean*mean)), DarkRatio: dark / n,
		UniformColor: max(high[0]-low[0], high[1]-low[1], high[2]-low[2]) <= 4,
	}
}
