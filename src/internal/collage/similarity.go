package collage

import (
	"crypto/sha256"
	"image"
	"image/color"
)

// ImageSample keeps only a digest or the mean color of each visible cell.
// A sample is valid only for the same layout and image dimensions.
type ImageSample struct {
	size   image.Point
	digest [32]byte
	panels [][]color.RGBA
}

// Sample takes the final composite, so pixels cropped out of a panel and
// dividers cannot affect that panel. A nil plan denotes a single camera.
func Sample(img image.Image, plan *Plan, exact bool) ImageSample {
	if img == nil || img.Bounds().Empty() || (plan != nil && img.Bounds() != plan.size) {
		return ImageSample{}
	}
	b := img.Bounds()
	sample := ImageSample{size: b.Size()}
	if exact {
		sample.digest = exactPixelDigest(img)
		return sample
	}
	if plan == nil {
		sample.panels = [][]color.RGBA{samplePanel(img, nil, 0, b)}
	} else {
		for i, box := range plan.boxes {
			sample.panels = append(sample.panels, samplePanel(img, plan, i, box))
		}
	}
	return sample
}

// Hash just the visible rows, without any stride padding or file metadata.
// Preserve even the RGB values behind transparent pixels in straight-alpha PNGs.
func exactPixelDigest(img image.Image) (digest [32]byte) {
	sum := sha256.New()
	b := img.Bounds()
	var pix []byte
	var stride int
	width := b.Dx() * 4
	switch src := img.(type) {
	case *image.RGBA:
		pix, stride = src.Pix, src.Stride
	case *image.NRGBA:
		pix, stride = src.Pix, src.Stride
		if !src.Opaque() {
			sum.Write([]byte{1}) // straight and premultiplied colors differ at partial alpha
		}
	case *image.NRGBA64:
		pix, stride, width = src.Pix, src.Stride, b.Dx()*8
		if !src.Opaque() {
			sum.Write([]byte{1})
		}
	}
	if pix != nil {
		for y := range b.Dy() {
			sum.Write(pix[y*stride : y*stride+width])
		}
	} else {
		row := make([]byte, b.Dx()*8)
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				c := pixelAt(img, x, y)
				i := (x - b.Min.X) * 8
				for _, v := range [...]uint16{c.R, c.G, c.B, c.A} {
					row[i], row[i+1] = byte(v>>8), byte(v)
					i += 2
				}
			}
			sum.Write(row)
		}
	}
	sum.Sum(digest[:0])
	return digest
}

func pixelAt(img image.Image, x, y int) color.RGBA64 {
	if src, ok := img.(image.RGBA64Image); ok {
		return src.RGBA64At(x, y)
	}
	r, g, b, a := img.At(x, y).RGBA()
	return color.RGBA64{R: uint16(r), G: uint16(g), B: uint16(b), A: uint16(a)}
}

func samplePanel(img image.Image, plan *Plan, panel int, box image.Rectangle) []color.RGBA {
	// Keep cells large enough that a one-pixel shift has little weight.
	cols, rows := min(96, max(1, box.Dx()/20)), min(54, max(1, box.Dy()/20))
	out := make([]color.RGBA, 0, cols*rows)
	rgba, _ := img.(*image.RGBA)
	for j := range rows {
		top, bottom := box.Min.Y+j*box.Dy()/rows, box.Min.Y+(j+1)*box.Dy()/rows
		for i := range cols {
			left, right := box.Min.X+i*box.Dx()/cols, box.Min.X+(i+1)*box.Dx()/cols
			var r, g, b, a, n int
			for y := top; y < bottom; y++ {
				for x := left; x < right; x++ {
					if plan != nil && plan.mask[y*plan.size.Dx()+x] != byte(panel) {
						continue
					}
					if rgba != nil {
						k := rgba.PixOffset(x, y)
						p := rgba.Pix[k : k+4]
						r += int(p[0])
						g += int(p[1])
						b += int(p[2])
						a += int(p[3])
					} else {
						c := pixelAt(img, x, y)
						r += int(c.R >> 8)
						g += int(c.G >> 8)
						b += int(c.B >> 8)
						a += int(c.A >> 8)
					}
					n++
				}
			}
			if n > 0 {
				out = append(out, color.RGBA{R: uint8(r / n), G: uint8(g / n), B: uint8(b / n), A: uint8(a / n)})
			}
		}
	}
	return out
}

// ImageComparison reports the largest change of any visible panel. The raw
// area is kept separately so a softer posting rule cannot recycle more originals.
// Panel is one-based. Percentages apply only to non-exact comparisons.
type ImageComparison struct {
	Compared, Similar          bool
	ChangePercent, AreaPercent float64
	Panel                      int
}

func (s ImageSample) Similar(other ImageSample, threshold float64) bool {
	return s.Compare(other, threshold).Similar
}

// Compare requires every panel to be below the threshold. An incompatible
// reference or an unmeasurable panel always keeps the shot.
func (s ImageSample) Compare(other ImageSample, threshold float64) ImageComparison {
	if s.size.X == 0 || s.size != other.size || len(s.panels) != len(other.panels) {
		return ImageComparison{}
	}
	if threshold == 0 && len(s.panels) == 0 {
		return ImageComparison{Compared: true, Similar: s.digest == other.digest}
	}
	if len(s.panels) == 0 || !(threshold > 0 && threshold <= 100) {
		return ImageComparison{}
	}
	result := ImageComparison{Compared: true}
	delta := func(a, b uint8) int { return int(max(a, b) - min(a, b)) }
	for j, panel := range s.panels {
		if len(panel) == 0 || len(panel) != len(other.panels[j]) {
			return ImageComparison{}
		}
		// A subtle shift on an in-world display should contribute much less
		// than a new subject. A half-range change is already one full cell.
		const noise, full = 16, 128
		var changed, energy int
		for i, c := range panel {
			d := other.panels[j][i]
			peak := max(delta(c.R, d.R), delta(c.G, d.G), delta(c.B, d.B), delta(c.A, d.A))
			if peak >= noise {
				changed++
				energy += min(peak*peak, full*full)
			}
		}
		area := 100 * float64(changed) / float64(len(panel))
		weighted := 100 * float64(energy) / float64(len(panel)*full*full)
		// Preserve low-contrast changes across a wide area too: at the
		// default 2%, a shift covering 16% of a panel still counts.
		score := max(weighted, area/8)
		result.AreaPercent = max(result.AreaPercent, area)
		if j == 0 || score > result.ChangePercent {
			result.ChangePercent, result.Panel = score, j+1
		}
	}
	result.Similar = result.ChangePercent < threshold
	return result
}
