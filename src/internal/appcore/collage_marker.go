package appcore

import (
	"image"
	"math"
	"slices"
)

// Each playing Dolly lens can appear in the other streams. A marker has a
// cyan lens and green housing, projected at another *active* camera. Colour
// anywhere else in the scene must not cause a camera move.
type dollyLens struct {
	x, y, radius int
	level        bool
}

func projectDollyLens(size image.Point, from, other CameraViewConfig, zoom float64, level bool) (dollyLens, bool) {
	if from.ID == other.ID || from.CoordinateSpace != other.CoordinateSpace {
		return dollyLens{}, false
	}
	a, b := from.Pose.Position, other.Pose.Position
	dx, dy, dz := b.X-a.X, b.Y-a.Y, b.Z-a.Z
	rotation := from.Pose.Rotation
	const rad = math.Pi / 180
	sn, cs := math.Sincos(rotation.Y * rad)
	right, up, depth := dx*cs-dz*sn, dy, dx*sn+dz*cs
	if !level {
		sn, cs = math.Sincos(rotation.X * rad)
		up, depth = up*cs+depth*sn, depth*cs-up*sn
		sn, cs = math.Sincos(rotation.Z * rad)
		right, up = right*cs+up*sn, up*cs-right*sn
	}
	// Spout measurements at zoom 35..60 give a focal distance of
	// height * zoom / 40 pixels, and a lens radius of about 25 mm.
	if depth <= .1 {
		return dollyLens{}, false
	}
	scale := float64(size.Y) * zoom / (40 * depth)
	r := scale * .025
	x, y := float64(size.X)/2+right*scale, float64(size.Y)/2-up*scale
	if !(r >= 2 && r <= float64(size.Y)/6 && x >= 0 && x < float64(size.X) && y >= 0 && y < float64(size.Y)) {
		return dollyLens{}, false
	}
	return dollyLens{int(math.Round(x)), int(math.Round(y)), int(math.Round(r)), level}, true
}

func (d dollyLens) area() image.Rectangle {
	return image.Rect(d.x-5*d.radius, d.y-7*d.radius, d.x+5*d.radius+1, d.y+4*d.radius+1)
}

func cyanLens(p []byte) bool {
	return int(p[2])-int(p[1]) >= 5 && int(p[1])-int(p[0]) >= 16 && p[2] >= 50
}

func lensGlint(p []byte) bool {
	return p[2] >= 145 && int(p[2])-int(p[1]) >= 32 && int(p[1])-int(p[0]) >= 43
}

func (d dollyLens) visible(src *image.RGBA) bool {
	return d.visibleBeside(src, dollyLens{})
}

// When two outlines overlap, the larger lens contributes cyan pixels to
// the smaller one's surround. Discount only that already confirmed disc.
func (d dollyLens) visibleBeside(src *image.RGBA, neighbor dollyLens) bool {
	// Only scan the predicted lens and its immediate surroundings. Use
	// source-relative offsets, including for a nonzero-origin subimage.
	area := d.area().Intersect(image.Rectangle{Max: src.Rect.Size()})
	step := max(1, d.radius/32)
	var rim, glint, outside, body int
	rr := d.radius * d.radius
	for y := area.Min.Y; y < area.Max.Y; y += step {
		for x := area.Min.X; x < area.Max.X; x += step {
			offset := y*src.Stride + x*4
			rgb := src.Pix[offset : offset+3]
			red, green, blue := int(rgb[0]), int(rgb[1]), int(rgb[2])
			if green-red >= 10 && green-blue >= 3 && (blue-red)*4 >= green-red {
				body++
			}
			if !cyanLens(rgb) {
				continue
			}
			dist := (x-d.x)*(x-d.x) + (y-d.y)*(y-d.y)
			if dist*4 <= rr*9 {
				rim++
				if lensGlint(rgb) {
					glint++
				}
			} else if dist <= rr*9 && (neighbor.radius == 0 ||
				(x-neighbor.x)*(x-neighbor.x)+(y-neighbor.y)*(y-neighbor.y) > 2*neighbor.radius*neighbor.radius) {
				outside++
			}
		}
	}
	// A solid cyan surface or a green patch on its own is not a lens.
	n := max(1, rr/(step*step))
	return body >= n && rim*20 >= n && rim < 4*n && outside <= rim && glint >= max(1, n/220)
}

// Seen head-on, a partly hidden camera can have only its narrow
// green tab above the subject. Its tip starts four lens radii above
// the projected centre. Test its top, sides and colour falloff. Do not
// infer a lens from the green of the subject itself.
func (d dollyLens) topVisible(src *image.RGBA) bool {
	r := d.radius
	if r < 5 || r > src.Rect.Dy()/28 {
		return false
	}
	x, y := d.x+src.Rect.Min.X, d.y+src.Rect.Min.Y
	if !image.Rect(x-r, y-5*r, x+r+1, y+1).In(src.Rect) {
		return false
	}
	green := func(x, y int) int {
		c := src.RGBAAt(x, y)
		return int(c.G) - int(c.R)
	}
	if green(x, y-5*r) >= 24 || green(x, y-r) >= 24 {
		return false
	}
	// A projection can be about half a radius off vertically at
	// higher zoom. Require a continuous narrow, bright centre.
	run := 0
	for j := y - 9*r/2; j <= y-2*r; j++ {
		p := src.RGBAAt(x, j)
		g, b := int(p.G)-int(p.R), int(p.B)-int(p.R)
		if g >= 44 && 3*b >= g && 4*b <= 3*g &&
			max(green(x-r*2/3, j), green(x+r*2/3, j)) <= g/2 {
			if run == 0 && j > y-7*r/2 {
				return false
			}
			run++
			if run*4 >= 3*r {
				return true
			}
		} else {
			run = 0
		}
	}
	return false
}

// If a dark view was recovered, its camera position (and occasionally
// sender) is different from that of the original shot. Keep the exact
// successful route for the final check, without changing the saved setup.
type dollyRoute struct {
	views []CameraViewConfig
	ids   []string
}

func (s *DollyShot) rememberRoute(r dollyRoute, panels []int) {
	for _, i := range panels {
		if s.correctedRoutes == nil {
			s.correctedRoutes = make(map[string]dollyRoute)
		}
		s.correctedRoutes[s.Plan.ids[i]] = r
	}
}

func (s *DollyShot) markerRoute(i int) dollyRoute {
	if r, ok := s.correctedRoutes[s.Plan.ids[i]]; ok {
		return r
	}
	ids := s.Plan.First
	if s.Plan.slots[i] >= 4 {
		ids = s.Plan.Second
	}
	return dollyRoute{s.Views, ids}
}

func (r dollyRoute) view(id string) (CameraViewConfig, bool) {
	for _, v := range r.views {
		if v.ID == id && slices.Contains(r.ids, id) {
			return v, true
		}
	}
	return CameraViewConfig{}, false
}

// Check both the requested rotation and the horizon-levelled rotation
// observed on streaming cameras. Duplicate layout panels share a lens.
func (r dollyRoute) markers(src *image.RGBA, id string, zoom float64, band image.Rectangle) []dollyLens {
	from, ok := r.view(id)
	if !ok {
		return nil
	}
	var result []dollyLens
	for _, other := range r.views {
		if !slices.Contains(r.ids, other.ID) || other.ID == from.ID {
			continue
		}
		for _, level := range []bool{true, false} {
			d, ok := projectDollyLens(src.Rect.Size(), from, other, zoom, level)
			if ok && d.topVisible(src) {
				result = append(result, d)
				break
			}
			if ok && (d.visible(src) || !band.Empty() && d.area().Overlaps(band)) {
				result = append(result, d)
				result = append(result, d.nearby(src)...)
				break
			}
			if from.Pose.Rotation.X == 0 && from.Pose.Rotation.Z == 0 {
				break
			}
		}
	}
	return result
}

// A stopped camera can stay behind as the player turns. Its ring is about
// half as wide as the live lens on the same housing. Restrict this search
// to the vicinity of an already confirmed active camera. Do not scan faces
// elsewhere in the photo for matching colours.
func (d dollyLens) nearby(src *image.RGBA) []dollyLens {
	r := d.radius
	if r < 5 || r > src.Rect.Dy()/28 {
		return nil
	}
	bounds := image.Rectangle{Max: src.Rect.Size()}
	area := image.Rect(d.x-16*r, d.y-10*r, d.x+16*r, d.y+10*r).Intersect(bounds)
	var found []dollyLens
	var visited []image.Point
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			offset := y*src.Stride + x*4
			rgb := src.Pix[offset : offset+3]
			if !lensGlint(rgb) || (x-d.x)*(x-d.x)+(y-d.y)*(y-d.y) < 4*r*r {
				continue
			}
			if slices.ContainsFunc(visited, func(p image.Point) bool { return (p.X-x)*(p.X-x)+(p.Y-y)*(p.Y-y) < 4*r*r }) {
				continue
			}
			// A screen or a large, bright subject cannot be a collection of
			// small cameras. Bound the cost of testing a complex scene.
			if len(visited) == 12 {
				return nil
			}
			visited = append(visited, image.Pt(x, y))
			candidate, ok := d.smallRing(src, x, y)
			if ok {
				found = append(found, candidate)
			}
		}
	}
	return found
}

func (d dollyLens) smallRing(src *image.RGBA, x, y int) (dollyLens, bool) {
	r := d.radius
	half := r * 3 / 2
	area := image.Rect(x-half, y-half, x+half+1, y+half+1).Intersect(image.Rectangle{Max: src.Rect.Size()})
	var totalX, totalY, count int
	for j := area.Min.Y; j < area.Max.Y; j++ {
		for i := area.Min.X; i < area.Max.X; i++ {
			off := j*src.Stride + i*4
			p := src.Pix[off : off+3]
			if cyanLens(p) {
				totalX += i
				totalY += j
				count++
			}
		}
	}
	if count < max(6, r*r/10) || count > r*r {
		return dollyLens{}, false
	}
	candidate := dollyLens{(totalX + count/2) / count, (totalY + count/2) / count, r, d.level}
	var arcs uint8
	var hole, ring int
	for j := area.Min.Y; j < area.Max.Y; j++ {
		for i := area.Min.X; i < area.Max.X; i++ {
			off := j*src.Stride + i*4
			p := src.Pix[off : off+3]
			if !cyanLens(p) {
				continue
			}
			dx, dy := i-candidate.x, j-candidate.y
			dist := dx*dx + dy*dy
			if dist*16 <= r*r {
				hole++
			}
			if dist*10 >= r*r && dist*2 <= r*r {
				ring++
				if dx > 0 && dy > 0 {
					arcs |= 1
				}
				if dx > 0 && dy < 0 {
					arcs |= 2
				}
				if dx < 0 && dy > 0 {
					arcs |= 4
				}
				if dx < 0 && dy < 0 {
					arcs |= 8
				}
			}
		}
	}
	return candidate, arcs == 15 && hole*8 < count && ring*3 >= count*2 && candidate.visibleBeside(src, d)
}
