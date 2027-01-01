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
	return dollyLens{int(math.Round(x)), int(math.Round(y)), int(math.Round(r))}, true
}

func (d dollyLens) area() image.Rectangle {
	return image.Rect(d.x-5*d.radius, d.y-7*d.radius, d.x+5*d.radius+1, d.y+4*d.radius+1)
}

func (d dollyLens) visible(src *image.RGBA) bool {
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
			if blue-green < 5 || green-red < 16 || blue < 50 {
				continue
			}
			dist := (x-d.x)*(x-d.x) + (y-d.y)*(y-d.y)
			if dist*4 <= rr*9 {
				rim++
				if blue-green >= 32 && green-red >= 43 && blue >= 145 {
					glint++
				}
			} else if dist <= rr*9 {
				outside++
			}
		}
	}
	// A solid cyan surface or a green patch on its own is not a lens.
	n := max(1, rr/(step*step))
	return body >= n && rim*20 >= n && rim < 4*n && outside <= rim && glint >= max(1, n/220)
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
func (r dollyRoute) markers(src *image.RGBA, id string, zoom float64) []dollyLens {
	from, ok := r.view(id)
	if !ok {
		return nil
	}
	var result []dollyLens
	for _, other := range r.views {
		if !slices.Contains(r.ids, other.ID) || other.ID == id {
			continue
		}
		for _, level := range []bool{true, false} {
			d, ok := projectDollyLens(src.Rect.Size(), from, other, zoom, level)
			if ok && d.visible(src) {
				result = append(result, d)
				break
			}
			if from.Pose.Rotation.X == 0 && from.Pose.Rotation.Z == 0 {
				break
			}
		}
	}
	return result
}
