package appcore

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"slices"
	"strings"

	"github.com/hatolife/ClipForVRChat/internal/collage"
)

// A previous multi-stream path can leave small idle camera models in
// Spout even when all current lenses have moved. Unlike a live camera,
// these don't have a known pose. Require the hollow lens, its pilot
// light and matching housing geometry before touching a dark background.
type idleLens struct {
	dollyLens
	pilot bool
	solid bool
	muted bool
	glow  *image.Alpha
}

// The connected bright rim is typically 7..20 pixels across at 4K.
// Reject broad lights and bound the total work on cyan scenes.
func idleRims(src *image.RGBA) []dollyLens {
	width, height := src.Rect.Dx(), src.Rect.Dy()
	glint := func(x, y int) bool {
		off := y*src.Stride + x*4
		return lensGlint(src.Pix[off : off+3])
	}
	const maxDiameter = 40
	seen := make(map[image.Point]bool)
	var rims []dollyLens
	var queue []image.Point
	for y := 0; y < height; y += 2 {
		for x := 0; x < width; x += 2 {
			start := image.Pt(x, y)
			if !glint(x, y) || seen[start] {
				continue
			}
			// Reject a bright screen before flooding its entire surface.
			end := x + 1
			for end < width && glint(end, y) {
				end++
			}
			if end-x > maxDiameter {
				x = end - 1
				continue
			}
			seen[start] = true
			queue = append(queue[:0], start)
			lo, hi, sum := start, start, image.Point{}
			n := 0
			for i := 0; i < len(queue); i++ {
				if len(seen) > 16384 {
					return nil
				}
				p := queue[i]
				// Dim cyan pixels bridge breaks in the illuminated ring.
				// Measure only its bright rim, not the glow around it.
				bright := glint(p.X, p.Y)
				if bright {
					lo = image.Pt(min(lo.X, p.X), min(lo.Y, p.Y))
					hi = image.Pt(max(hi.X, p.X), max(hi.Y, p.Y))
					sum = sum.Add(p)
					n++
				}
				for j := max(0, p.Y-1); j <= min(height-1, p.Y+1); j++ {
					for k := max(0, p.X-1); k <= min(width-1, p.X+1); k++ {
						v := image.Pt(k, j)
						off := j*src.Stride + k*4
						// Bridge a single dim pixel only. A solid patch of
						// cyan UI must not use up the budget for other rims.
						if !seen[v] && (glint(k, j) || bright && cyanLens(src.Pix[off:off+3])) {
							seen[v] = true
							queue = append(queue, v)
						}
					}
				}
			}
			w, h := hi.X-lo.X+1, hi.Y-lo.Y+1
			if n < 18 || min(w, h) < 6 || max(w, h) > maxDiameter || 4*max(w, h) > 5*min(w, h) || n*10 >= w*h*9 {
				continue
			}
			// Here radius represents the live lens size. The idle rim's
			// bright diameter is about that wide, with a dim edge on larger rims.
			r := (w + h + 1) / 2
			if r > 12 {
				r = (r*9 + 4) / 8
			}
			d := dollyLens{x: (sum.X + n/2) / n, y: (sum.Y + n/2) / n, radius: r}
			if !d.area().In(image.Rectangle{Max: src.Rect.Size()}) || r > height/28 {
				continue
			}
			hole, ring := 0, 0
			for _, v := range queue {
				if !glint(v.X, v.Y) {
					continue
				}
				dx, dy := v.X-d.x, v.Y-d.y
				q := dx*dx + dy*dy
				if q*36 <= r*r {
					hole++
				}
				if q*16 >= r*r && q*9 <= 4*r*r {
					ring++
				}
			}
			if hole*12 <= n && ring*3 >= 2*n {
				rims = append(rims, d)
				if len(rims) > 32 {
					return nil
				}
			}
		}
	}
	return rims
}

func housingGreen(c color.RGBA) bool {
	g, b := int(c.G)-int(c.R), int(c.B)-int(c.R)
	return g >= 10 && g-b >= 3 && 4*b >= g
}

func (d dollyLens) housing(src *image.RGBA) (idleLens, bool) {
	a := src.Rect.Min.Add(image.Pt(d.x, d.y))
	r := d.radius
	// A dark wireframe model has a wide base and two top tabs.
	// A more distant, solid model fills all four quadrants.
	var quad [4]int
	var pilot, upper, base int
	for y := -6 * r; y <= 3*r; y++ {
		row := 0
		for x := -4 * r; x <= 4*r; x++ {
			c := src.RGBAAt(a.X+x, a.Y+y)
			if y*4 <= -3*r && y*4 >= -5*r && x*3 >= -r && x*3 <= r && lensGlint([]byte{c.R, c.G, c.B}) {
				pilot++
			}
			if !housingGreen(c) {
				continue
			}
			if y < -3*r && x >= -2*r && x <= 2*r {
				upper++
			}
			if y > r*3/2 {
				row++
			}
			if x >= -3*r && x <= 3*r && y >= -3*r {
				q := 0
				if x > 0 {
					q++
				}
				if y > 0 {
					q += 2
				}
				quad[q]++
			}
		}
		base = max(base, row)
	}
	n := r * r
	solid := slices.Min(quad[:]) >= n/2 && quad[0]+quad[1]+quad[2]+quad[3] >= 10*n
	flash := pilot > 0 && pilot <= max(4, n/18)
	return idleLens{dollyLens: d, pilot: flash, solid: solid}, solid && base >= 2*r || flash && base >= 2*r && upper >= n/3 && slices.Min(quad[:]) >= n/12
}

// The two muted tabs are sometimes the only part visible above a head.
// Check the colour drop down both short strokes and the gap between them.
// Only look near a projected camera or an independently measured rim.
func mutedGreen(c color.RGBA) bool {
	g, b := int(c.G)-int(c.R), int(c.B)-int(c.R)
	return c.A == 255 && c.R >= 6 && c.G <= 130 && g >= 3 && g <= 27 && b <= 6 && b >= -17 && g-b >= 4
}

func (d dollyLens) tabs(src *image.RGBA) []image.Rectangle {
	r := d.radius
	if r < 10 || r > src.Rect.Dy()/28 {
		return nil
	}
	a := src.Rect.Min.Add(image.Pt(d.x, d.y))
	area := image.Rect(a.X-3*r, a.Y-6*r, a.X+3*r, a.Y-3*r).Intersect(src.Rect)
	var found []image.Rectangle
	for y := area.Min.Y; y < area.Max.Y-r; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			p := src.RGBAAt(x, y)
			if p.G < 55 || !mutedGreen(p) || mutedGreen(src.RGBAAt(x-1, y)) || mutedGreen(src.RGBAAt(x, y-1)) {
				continue
			}
			// Model a slanted pair as two thin, parallel bands.
			q := image.Rect(x-r/2, y-r/5, x+r+1, y+3*r/2)
			if !q.In(src.Rect) || slices.ContainsFunc(found, func(b image.Rectangle) bool { return b.Overlaps(q) }) {
				continue
			}
			var bands [2]image.Rectangle
			var peak [2]uint8
			valid := true
			for j := q.Min.Y; j < q.Max.Y && valid; j++ {
				for i := q.Min.X; i < q.Max.X; i++ {
					c := src.RGBAAt(i, j)
					if c.A != 255 {
						valid = false
						break
					}
					if max(c.R, c.G, c.B) <= 12 {
						continue
					}
					if i == q.Min.X {
						valid = false
						break
					}
					if !mutedGreen(c) {
						if j == y-1 && x-1 <= i && i <= x+r && housingGreen(c) {
							continue
						}
						valid = false
						break
					}
					b := 0
					if 3*(j-y) > 2*r {
						b = 1
					}
					bands[b] = bands[b].Union(image.Rect(i, j, i+1, j+1))
					peak[b] = max(peak[b], c.G)
				}
			}
			gap := bands[1].Min.Y - bands[0].Min.Y
			if !valid || gap*4 < 3*r || gap*10 > 11*r || bands[0].Dy() < r/3 || bands[1].Dy() < r/5 {
				continue
			}
			for k, v := range bands {
				if 3*v.Dx() < r || v.Dx() > r || v.Dy()*5 > 3*r || peak[k] < 60 {
					valid = false
					break
				}
				mid := (v.Min.X + v.Max.X) / 2
				if c := src.RGBAAt(mid, v.Max.Y-1); c.G > peak[k]/2 {
					valid = false
					break
				}
			}
			if valid {
				found = append(found, q)
			}
			if len(found) == 2 {
				return found
			}
		}
	}
	return found
}

func (l idleLens) dimBase(src *image.RGBA) bool {
	if !l.pilot || len(l.tabs(src)) == 0 {
		return false
	}
	a := src.Rect.Min.Add(image.Pt(l.x, l.y))
	r := l.radius
	count := 0
	for y := a.Y + r*3/2; y <= a.Y+3*r; y++ {
		for x := a.X - 3*r; x <= a.X+3*r; x++ {
			if mutedGreen(src.RGBAAt(x, y)) {
				count++
			}
		}
	}
	return count >= 2*r
}

// A reflected object or coloured clothing can contain a cyan circle.
// Require several matching cameras with their own pilot lights before
// accepting a solid green group. One may be occluded at the top.
func idleCameras(src *image.RGBA) []idleLens {
	var solid, found []idleLens
	for _, d := range idleRims(src) {
		l, ok := d.housing(src)
		if ok && l.solid {
			solid = append(solid, l)
		} else if ok {
			found = append(found, l)
		} else if l.dimBase(src) {
			l.muted = true
			found = append(found, l)
		}
	}
	for _, l := range solid {
		count := 0
		for _, other := range solid {
			if !other.pilot || 2*max(l.radius, other.radius) > 3*min(l.radius, other.radius) {
				continue
			}
			dx, dy := l.x-other.x, l.y-other.y
			if dx*dx+dy*dy <= 40*40*l.radius*l.radius {
				count++
			}
		}
		if count >= 2 {
			l.glow = l.upperGlow(src)
			found = append(found, l)
		}
	}
	return found
}

func unlitPixel(c color.RGBA) bool {
	return c.A == 255 && max(c.R, c.G, c.B) <= 18 && int(c.G)-int(c.R) <= 1 && max(c.R, c.B)-min(c.R, c.B) <= 6
}

// Find a continuous strip of dark, nearly neutral background on the
// same scanline. Skip coloured pixels, bright subjects and flat green.
func unlitStrip(src *image.RGBA, x, y, step, r int) int {
	run := 0
	for k := 0; k < 5*r; k++ {
		u := x + step*k
		if u < src.Rect.Min.X || u >= src.Rect.Max.X {
			break
		}
		c := src.RGBAAt(u, y)
		if unlitPixel(c) {
			run++
			if run == r {
				return k + 1 - r
			}
		} else {
			run = 0
		}
	}
	return -1
}

func idleGreen(c color.RGBA) bool {
	g, b := int(c.G)-int(c.R), int(c.B)-int(c.R)
	return c.A == 255 && c.R <= 36 && c.G <= 115 && g >= 3 && b >= -2 && b <= g+3
}

// The top of a thin housing can extend higher than a live lens.
// Keep the tighter bounds for crowded groups on a mirror edge.
func (l idleLens) area() image.Rectangle {
	box := l.dollyLens.area()
	if !l.solid {
		box.Min.Y = max(0, l.y-8*l.radius)
	}
	return box
}

// Follow the sides of the tab even when a foreground edge hides part
// of a row. Never jump a gap to an unrelated green object.
func (l idleLens) upperGlow(src *image.RGBA) *image.Alpha {
	a := src.Rect.Min.Add(image.Pt(l.x, l.y))
	r := l.radius
	box := image.Rect(a.X-4*r, a.Y-8*r, a.X+4*r+1, a.Y-3*r).Intersect(src.Rect)
	mask := image.NewAlpha(box)
	var queue []image.Point
	add := func(x, y int) {
		p := image.Pt(x, y)
		if p.In(box) && mask.AlphaAt(x, y).A == 0 && idleGreen(src.RGBAAt(x, y)) {
			mask.SetAlpha(x, y, color.Alpha{A: 255})
			queue = append(queue, p)
		}
	}
	for y := box.Min.Y; y < box.Max.Y; y++ {
		add(a.X-2*r, y)
		add(a.X+2*r, y)
	}
	for i := 0; i < len(queue); i++ {
		p := queue[i]
		add(p.X-1, p.Y)
		add(p.X+1, p.Y)
		add(p.X, p.Y-1)
		add(p.X, p.Y+1)
	}
	return mask
}

func (l idleLens) coversIdle(src *image.RGBA, x, y int) bool {
	c := src.RGBAAt(x, y)
	dx, dy := x-src.Rect.Min.X-l.x, y-src.Rect.Min.Y-l.y
	if c.A != 255 {
		return false
	}
	r := l.radius
	if dx*dx+dy*dy <= r*r || dx*dx+(dy+r)*(dy+r) <= r*r/5 {
		if int(c.B)-int(c.R) >= 3 && int(c.G)-int(c.R) >= 2 {
			return true
		}
	}
	if l.muted && (dy < -3*r || dy > r) && dx >= -3*r && dx <= 3*r && mutedGreen(c) {
		return true
	}
	if !idleGreen(c) {
		return false
	}
	if dy < -4*r && (dx < -2*r || dx > 2*r) {
		return l.glow != nil && l.glow.AlphaAt(x, y).A != 0
	}
	return true
}

// Keep all non-marker pixels, including foreground hair, even when
// a model is cut in half by a mirror. Reject rather than copying a
// missing scanline from the avatar.
func (l idleLens) darkRows(src *image.RGBA) []image.Point {
	box := l.area().Add(src.Rect.Min)
	r := l.radius
	// Dark strips just outside the marker aren't sufficient if the
	// model itself is on a bright or green subject.
	quiet := 0
	for y := box.Min.Y; y < box.Max.Y; y += 2 {
		for x := box.Min.X; x < box.Max.X; x += 2 {
			if unlitPixel(src.RGBAAt(x, y)) {
				quiet++
			}
		}
	}
	if quiet*4*16 < box.Dx()*box.Dy() {
		return nil
	}
	rows := make([]image.Point, box.Dy())
	for j := range rows {
		y := box.Min.Y + j
		left := unlitStrip(src, box.Min.X-1, y, -1, r)
		right := unlitStrip(src, box.Max.X, y, 1, r)
		if left < 0 && right < 0 {
			for x := box.Min.X; x < box.Max.X; x++ {
				if l.coversIdle(src, x, y) {
					return nil
				}
			}
		}
		rows[j] = image.Pt(left, right)
	}
	return rows
}

func (l idleLens) replace(src, out *image.RGBA, rows []image.Point) {
	a := src.Rect.Min.Add(image.Pt(l.x, l.y))
	box := l.area().Add(src.Rect.Min)
	for j, v := range rows {
		y := box.Min.Y + j
		for x := box.Min.X; x < box.Max.X; x++ {
			if !l.coversIdle(src, x, y) {
				continue
			}
			u := box.Min.X - 1 - v.X - (x-box.Min.X)%l.radius
			if v.X < 0 || v.Y >= 0 && x >= a.X {
				u = box.Max.X + v.Y + (box.Max.X-1-x)%l.radius
			}
			out.SetRGBA(x, y, src.RGBAAt(u, y))
		}
	}
}

func (r dollyRoute) cameraTabs(src *image.RGBA, id string, zoom float64) []image.Rectangle {
	from, ok := r.view(id)
	if !ok {
		return nil
	}
	var result []image.Rectangle
	for _, other := range r.views {
		if !slices.Contains(r.ids, other.ID) || other.ID == id {
			continue
		}
		for _, level := range []bool{true, false} {
			d, ok := projectDollyLens(src.Rect.Size(), from, other, zoom, level)
			if !ok {
				continue
			}
			tabs := d.tabs(src)
			x := src.Rect.Min.X + d.x
			if slices.ContainsFunc(tabs, func(b image.Rectangle) bool { return b.Min.X <= x && x < b.Max.X }) {
				result = append(result, tabs...)
				break
			}
		}
	}
	return result
}

// A layout may use different portions of the same receiver several times.
// Copy only a source for which a visible, verified correction is possible.
// The receiver's buffer and the times of all the exposures stay unchanged.
func (s *DollyShot) clearIdleMarkers(plan *collage.Plan, images []image.Image, log string) {
	if s.FirstPath == "" || len(s.Views) < 2 || s.Plan == nil || len(images) != len(s.Plan.ids) {
		return
	}
	var changed []string
	for i, id := range s.Plan.ids {
		src, ok := images[i].(*image.RGBA)
		if !ok || src == nil || slices.Index(s.Plan.ids, id) != i {
			continue
		}
		panels := s.markerPanels(id)
		if len(panels) == 0 {
			continue
		}
		var out *image.RGBA
		visible := func(box image.Rectangle) bool {
			return slices.ContainsFunc(panels, func(j int) bool { return plan.UsesSource(j, src.Rect, box) })
		}
		clone := func() *image.RGBA {
			if out == nil {
				out = image.NewRGBA(src.Rect)
				draw.Draw(out, out.Rect, src, src.Rect.Min, draw.Src)
			}
			return out
		}
		rings, tabs := 0, 0
		for _, l := range idleCameras(src) {
			if !visible(l.area().Add(src.Rect.Min)) {
				continue
			}
			if rows := l.darkRows(src); rows != nil {
				l.replace(src, clone(), rows)
				rings++
			}
		}
		for _, b := range s.markerRoute(i).cameraTabs(src, id, s.viewZoom(id)) {
			if !visible(b) {
				continue
			}
			dst := clone()
			for y := b.Min.Y; y < b.Max.Y; y++ {
				for x := b.Min.X; x < b.Max.X; x++ {
					if c := src.RGBAAt(x, y); mutedGreen(c) || housingGreen(c) {
						dst.SetRGBA(x, y, src.RGBAAt(b.Min.X, y))
					}
				}
			}
			tabs++
		}
		if out != nil {
			for _, k := range panels {
				images[k] = out
				changed = append(changed, fmt.Sprint(k+1))
			}
			AppendDiagnosticLog(log, "collage dolly idle marker: panel=%d rings=%d tabs=%d", i+1, rings, tabs)
		}
	}
	if len(changed) > 0 {
		s.Feedback = strings.TrimSpace(s.Feedback + "　枠" + strings.Join(changed, "・") + "に残ったカメラ表示を周囲の暗い背景で補正")
	}
}
