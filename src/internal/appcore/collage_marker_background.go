package appcore

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"os"
	"path/filepath"
	"slices"
)

// A stopped auxiliary camera can leave a smaller lens at its old position,
// even on a single-sender replay. Look past it from a short horizontal
// baseline. This path supplies only the background, never a new framing.
func (s *DollyShot) backgroundRoute(jobs []markerExposure) ([]CameraViewConfig, []int) {
	if len(s.Plan.Second) != 0 || len(s.correctedRoutes) != 0 {
		return nil, nil
	}
	views := slices.Clone(s.Views)
	var indices []int
	for _, job := range jobs {
		i := job.panels[0]
		for j := range views {
			v := &views[j]
			if v.ID != s.Plan.ids[i] {
				continue
			}
			indices = append(indices, i)
			sn, cs := math.Sincos(v.Pose.Rotation.Y * math.Pi / 180)
			v.Pose.Position.X += .46 * cs
			v.Pose.Position.Z -= .46 * sn
			if job.lenses[0].level {
				v.Pose.Rotation.X, v.Pose.Rotation.Z = 0, 0
			}
			break
		}
	}
	return views, indices
}

// Keep stars, text and other non-camera pixels between the thin parts
// of a housing. The glass itself can contain bright white highlights.
func (d dollyLens) covers(x, y int, p color.RGBA) bool {
	if !image.Pt(x, y).In(d.area()) {
		return false
	}
	dist := (x-d.x)*(x-d.x) + (y-d.y)*(y-d.y)
	return dist <= 2*d.radius*d.radius ||
		int(p.G)-int(p.R) >= 3 && int(p.B)-int(p.R) >= -3 && (p.G >= p.B || dist <= 4*d.radius*d.radius)
}

// Require a quiet border all around a small, observed lens. Inside, any
// detail outside the lens and its green housing rules out a background
// substitution. A textured surface needs a full, same-pose retake.
func (d dollyLens) plain(src *image.RGBA, a, b *image.RGBA, lenses []dollyLens) bool {
	if d.radius < 3 || d.radius > src.Rect.Dy()/28 {
		return false
	}
	box := d.area()
	border := max(2, d.radius/2)
	outer := box.Inset(-border)
	inside := box.Inset(border)
	if !outer.In(image.Rectangle{Max: src.Rect.Size()}) {
		return false
	}
	ref := src.RGBAAt(outer.Min.X+src.Rect.Min.X, outer.Min.Y+src.Rect.Min.Y)
	// An unlit wall or sky must agree with its surroundings. Keep
	// bright or saturated scenery intact even when a sample clips.
	if max(ref.R, ref.G, ref.B) > 40 {
		return false
	}
	var samples, edgeDelta, motion, specks int
	for y := outer.Min.Y; y < outer.Max.Y; y++ {
		for x := outer.Min.X; x < outer.Max.X; x++ {
			px := src.RGBAAt(x+src.Rect.Min.X, y+src.Rect.Min.Y)
			if !similarBackground(ref, px) && !slices.ContainsFunc(lenses, func(l dollyLens) bool { return l.covers(x, y, px) }) {
				// A few dim isolated points are common in night skies.
				// They are not copied from the second frame.
				specks++
				if specks > max(1, d.radius/4) || backgroundDelta(ref, px) > 32 || px.A != 255 {
					return false
				}
			}
			if a == nil || !image.Pt(x, y).In(box) {
				continue
			}
			u, v := a.RGBAAt(x+a.Rect.Min.X, y+a.Rect.Min.Y), b.RGBAAt(x+b.Rect.Min.X, y+b.Rect.Min.Y)
			motion += backgroundDelta(u, v)
			if !image.Pt(x, y).In(inside) && !slices.ContainsFunc(lenses, func(l dollyLens) bool { return l != d && image.Pt(x, y).In(l.area()) }) {
				edgeDelta += backgroundDelta(px, v)
				samples++
			}
			// Check the two replacement pixels strictly. Unused gaps
			// between the reel and the lens may include a point of light.
			if !similarBackground(u, v) || d.covers(x, y, px) && (!similarBackground(ref, u) || !similarBackground(ref, v)) {
				return false
			}
		}
	}
	// Reject a visible seam or motion even when every individual
	// difference is small enough to be a star or a sensor fluctuation.
	return a == nil || samples >= border*(box.Dx()+box.Dy())/2 && edgeDelta <= 3*samples && motion <= 2*box.Dx()*box.Dy()
}

func backgroundDelta(a, b color.RGBA) int {
	return int(max(max(a.R, b.R)-min(a.R, b.R), max(a.G, b.G)-min(a.G, b.G), max(a.B, b.B)-min(a.B, b.B)))
}

func similarBackground(a, b color.RGBA) bool {
	return backgroundDelta(a, b) <= 22 && a.A == 255 && b.A == 255
}

func (job markerExposure) canUseBackground(src, a, b *image.RGBA) bool {
	if a != nil && (b == nil || src.Rect != a.Rect || src.Rect != b.Rect) {
		return false
	}
	for _, d := range job.lenses {
		// A visible tab above a hidden lens is usually just above the
		// subject's head. Keep the outline intact with a full retake.
		if d.topVisible(src) || !d.plain(src, a, b, job.lenses) || a != nil && (d.visible(a) || d.visible(b)) {
			return false
		}
	}
	return true
}

// Preserve the simultaneous exposure outside the measured marker, including
// moving avatars. Copy pixels from the same sender in this shot only. Do
// not change a shared receiver buffer or partially repair a rejected view.
func (job markerExposure) fromBackground(src *image.RGBA, first, second image.Image) *image.RGBA {
	a, _ := first.(*image.RGBA)
	b, _ := second.(*image.RGBA)
	if a == nil || b == nil || !job.canUseBackground(src, a, b) {
		return nil
	}
	out := image.NewRGBA(src.Rect)
	draw.Draw(out, out.Rect, src, src.Rect.Min, draw.Src)
	for _, d := range job.lenses {
		box := d.area()
		for y := box.Min.Y; y < box.Max.Y; y++ {
			for x := box.Min.X; x < box.Max.X; x++ {
				px, py := x+src.Rect.Min.X, y+src.Rect.Min.Y
				if d.covers(x, y, src.RGBAAt(px, py)) {
					out.SetRGBA(px, py, b.RGBAAt(px, py))
				}
			}
		}
	}
	return out
}

func (s *DollyShot) readBackground(jobs []markerExposure, images []image.Image, after int64, read sampleDolly, log string) (map[int]*image.RGBA, int64) {
	var plain []markerExposure
	for _, job := range jobs {
		src := images[job.panels[0]].(*image.RGBA)
		if !job.innerBand && job.canUseBackground(src, nil, nil) {
			plain = append(plain, job)
		}
	}
	if len(plain) == 0 {
		return nil, after
	}
	views, indices := s.backgroundRoute(plain)
	if len(indices) != len(plain) {
		return nil, after
	}
	path, err := WriteCollageDolly(filepath.Dir(s.FirstPath), views, s.Plan.First)
	if err != nil {
		return nil, after
	}
	defer os.Remove(path.Path)
	pair, err := read(path.Path, indices, after)
	last := max(after, pair.end)
	if err != nil || pair.end <= after || len(pair.first) != len(plain) || len(pair.second) != len(plain) || s.checkPlayer(log, "background_after") != nil {
		return nil, last
	}
	result := map[int]*image.RGBA{}
	for k, i := range indices {
		result[i] = plain[k].fromBackground(images[i].(*image.RGBA), pair.first[k], pair.second[k])
	}
	return result, last
}
