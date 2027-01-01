package appcore

import (
	"fmt"
	"image"
	"math"
	"slices"
	"strings"

	"github.com/hatolife/ClipForVRChat/internal/collage"
)

// 固定DollyのSpout原画に、レンズの左右を縦断する細い緑の帯が
// 写り込むことがある。合成後では片側や暗い部分しか残らないため、
// 受信したままの画像で判定する。通常のSpoutやファイルは対象外。
type dollyStripe struct {
	start, end int // 外端からの距離
	low, peak  int
}

func dollyColumn(src *image.RGBA, x int) (green int, black bool) {
	const samples = 24
	var hits, dark int
	low, high := 255, 0
	for i := range samples {
		y := (2*i + 1) * src.Rect.Dy() / (2 * samples)
		off := y*src.Stride + x*4
		pix := src.Pix[off : off+3]
		r, g, b := int(pix[0]), int(pix[1]), int(pix[2])
		if max(r, g, b) <= 4 {
			dark++
		}
		// 明るいワールドでは帯のRGBが (93,202,165) 程度まで白くなる。
		// 各成分に共通する明るさを除き、緑と青の差の割合で照合する。
		chroma, blue := g-r, b-r
		if g >= 12 && chroma >= max(10, g/4) && blue*4 >= chroma && blue*10 <= chroma*9 {
			hits++
			low, high = min(low, g), max(high, g)
		}
	}
	// 緑の服や木々とは異なり、同じ列内では明るさがほぼ一定。
	if hits >= samples-4 && high-low <= max(12, high/12) {
		green = high
	}
	return green, dark >= samples-1
}

// 周辺の背景が明るくても、反対側の帯と重なる列だけを照合する。
func (band dollyStripe) oppositeBlack(src *image.RGBA, side int) bool {
	dark := 0
	for i := band.start; i < band.end; i++ {
		x := i
		if side == 1 {
			x = src.Rect.Dx() - 1 - i
		}
		if _, black := dollyColumn(src, x); black {
			dark++
		}
	}
	return dark*3 >= (band.end-band.start)*2
}

func (band dollyStripe) dimSlope() bool {
	return band.peak <= 40 && band.peak-band.low >= 10
}

// 3840x2160・ズーム45で中心から約1495px。40と50でも
// 高さ×ズームに比例して移動した。対応する左右の狭い範囲だけを調べる。
func dollyStripeInset(src *image.RGBA, zoom float64, left, right int) int {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	offset := int(math.Round(float64(h) * zoom / 65))
	if w < 256 || h < 128 || offset < w/3 || offset > w/2 {
		return 0
	}
	center, radius := w/2-offset, offset/12
	first, last := max(0, center-radius), center+radius
	// 狭い枠や拡大済みの枠で、両側とも範囲外なら原画をそのまま使う。
	if (left >= last && right <= w-last) || right <= first || left >= w-first {
		return 0
	}
	var bands [2]dollyStripe
	for side := range bands {
		var run dollyStripe
		for i := first; i < last; i++ {
			x := i
			if side == 1 {
				x = w - 1 - i
			}
			g, _ := dollyColumn(src, x)
			if g == 0 {
				run = dollyStripe{}
				continue
			}
			if run.end == 0 {
				run.start, run.low = i, g
			}
			run.end = i + 1
			run.low, run.peak = min(run.low, g), max(run.peak, g)
			if old := bands[side]; run.end-run.start > old.end-old.start {
				bands[side] = run
			}
		}
	}
	minWidth, maxStart := w/125, center+radius/2
	// Very dim paired bands can be black at the expected centre.
	// Accept just the narrow inner gradients only if we see a black
	// core and a range of greens at both predicted positions.
	core := dollyStripe{start: max(0, center-radius/3), end: center}
	if core.end > core.start && bands[0].dimSlope() && bands[1].dimSlope() &&
		core.oppositeBlack(src, 0) && core.oppositeBlack(src, 1) {
		minWidth, maxStart = max(5, w/256), center+radius*2/3
	}
	// Two camera edges can overlap and reach beyond the normal search
	// window. Only allow that extra width on one side, with the same
	// peak colour and fading inner edge as the other side.
	a, b := bands[0], bands[1]
	overlap := (a.start == first) != (b.start == first) &&
		min(a.end-a.start, b.end-b.start) >= radius &&
		max(a.peak, b.peak) <= 70 && min(a.peak-a.low, b.peak-b.low) >= 22 &&
		max(a.peak, b.peak)-min(a.peak, b.peak) <= 5 && max(a.end, b.end)-min(a.end, b.end) <= radius/5
	margin, visible := 0, false
	for side, b := range bands {
		// 暗い部屋では一方の帯が完全に黒くなる場合がある。
		// 黒い領域が反対側の暗い緑と対応するか、両側の予測位置で一致するか確認する。
		other := bands[1-side]
		if b.end == 0 && other.peak <= 70 && other.peak-other.low >= 12 {
			if other.oppositeBlack(src, side) {
				continue
			}
			// A dim gradient may begin just inside the black core on
			// one side. Check both cores around the expected position.
			middle := dollyStripe{start: max(0, center-radius/5), end: center + radius/5}
			// In a dim scene the peak still varies with exposure. Also
			// accept a steeper fade to near black if the first third
			// of the band still faces a black edge.
			start := dollyStripe{start: other.start, end: other.start + (other.end-other.start+2)/3}
			fades := other.dimSlope() || other.low <= 20 && other.low*2 <= other.peak && start.oppositeBlack(src, side)
			if fades && other.start >= center && middle.end > middle.start &&
				middle.oppositeBlack(src, 0) && middle.oppositeBlack(src, 1) {
				continue
			}
		}
		tooWide := b.end-b.start > w/18 && (!overlap || b.start != first)
		if b.end-b.start < minWidth || tooWide || b.end == last || b.start > maxStart || b.end < center-radius/2 {
			return 0
		}
		lo, hi := b.start, b.end
		if side == 1 {
			lo, hi = w-hi, w-lo
		}
		if left < hi && right > lo {
			visible = true
		}
		margin = max(margin, b.end)
	}
	if !visible {
		return 0
	}
	// 色が薄れる境界も含め、左右を同じだけ除いて中心を保つ。
	padding := max(2, w/192)
	if max(bands[0].peak, bands[1].peak) <= 70 {
		padding *= 2
	}
	return margin + padding
}

func (s *DollyShot) trimDollyStripes(plan *collage.Plan, images []image.Image, log string) {
	var corrected []string
	for i, img := range images {
		src, ok := img.(*image.RGBA)
		if !ok || src == nil || slices.Contains(s.retained, i) {
			continue
		}
		b := src.Bounds()
		left, right := plan.SourceColumns(i, b)
		margin := dollyStripeInset(src, s.viewZoom(s.Plan.ids[i]), left, right)
		if margin == 0 {
			continue
		}
		b.Min.X += margin
		b.Max.X -= margin
		images[i] = src.SubImage(b)
		corrected = append(corrected, fmt.Sprint(i+1))
		AppendDiagnosticLog(log, "collage dolly stripe: panel=%d width=%d inset_px=%d", i+1, src.Rect.Dx(), margin)
	}
	if len(corrected) > 0 {
		s.Feedback = strings.TrimSpace(s.Feedback + "　枠" + strings.Join(corrected, "・") + "の緑の帯を除外")
	}
}

// A very close camera can put a third vertical band across the lens of
// a more distant one. Look only between the two known outer bands. The
// inner band has the same colour range, covers the full height and fades
// at its edge. It must terminate on both sides inside the image.
func innerDollyStripe(src *image.RGBA, zoom float64) image.Rectangle {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	margin := dollyStripeInset(src, zoom, 0, w)
	if margin == 0 {
		return image.Rectangle{}
	}
	var run dollyStripe
	for x := margin; x < w-margin; x++ {
		g, _ := dollyColumn(src, x)
		if g == 0 {
			if run.start > margin && run.end-run.start >= w/45 && run.end-run.start <= w/8 &&
				run.peak >= 36 && run.peak-run.low >= 20 {
				return image.Rect(run.start, 0, run.end, h)
			}
			run = dollyStripe{}
			continue
		}
		if run.end == 0 {
			run.start, run.low = x, g
		}
		run.end = x + 1
		run.low, run.peak = min(run.low, g), max(run.peak, g)
	}
	return image.Rectangle{}
}

// The same near-camera obstruction can move to the far side of both
// lenses. There we require the width, broad bright centre and intensity
// of a real camera edge, in addition to the gradient and two outer bands
// checked by innerDollyStripe. An isolated green column is not enough.
func matchesDollyEdge(src *image.RGBA, zoom float64, band image.Rectangle) bool {
	offset := int(math.Round(float64(src.Rect.Dy()) * zoom / 65))
	width := band.Dx()
	if offset <= 0 || width*10 < offset || width*5 > offset || !band.In(image.Rectangle{Max: src.Rect.Size()}) {
		return false
	}
	mid, _ := dollyColumn(src, band.Min.X+width/2)
	if mid < 36 {
		return false
	}
	for _, x := range []int{band.Min.X + width/4, band.Max.X - width/4} {
		light, _ := dollyColumn(src, x)
		if light*4 < 3*mid || light*4 > 5*mid {
			return false
		}
	}
	w := src.Rect.Dx()
	for _, x := range []int{w/2 - offset, w/2 + offset} {
		if x < 0 || x >= w {
			continue
		}
		peak, _ := dollyColumn(src, x)
		if max(peak, mid)-min(peak, mid) <= max(5, mid/10) {
			return true
		}
	}
	return false
}
