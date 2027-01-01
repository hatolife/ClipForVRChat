// Package collage shares the same raster layout across previews, photos and Spout.
package collage

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strconv"
)

// Placement specifies where the image center lands in the visible panel's
// bounding box. A nil placement follows the automatic center as cuts move.
type Placement struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type Panel struct {
	Target     *Placement `json:"target,omitempty"`
	SafeCenter bool       `json:"safeCenter,omitempty"`
	FocusX     float64    `json:"focusX,omitempty"`
	FocusY     float64    `json:"focusY,omitempty"`
	AreaCenter bool       `json:"areaCenter,omitempty"`
	Path       string     `json:"path"`
	File       string     `json:"file"`
	View       string     `json:"view"`
	Sender     string     `json:"sender"`
	Zoom       float64    `json:"zoom"`
	X          float64    `json:"x"`
	Y          float64    `json:"y"`
}

type Cut struct {
	Path       string  `json:"path"`
	Horizontal bool    `json:"horizontal"`
	Position   float64 `json:"position"`
	Tilt       float64 `json:"tilt"`
	Width      int     `json:"width"`
	Color      string  `json:"color"`
}

type Layout struct {
	Width         int     `json:"width"`
	Height        int     `json:"height"`
	Panels        []Panel `json:"panels"`
	Cuts          []Cut   `json:"cuts"`
	OnlyComposite bool    `json:"onlyComposite"`
	KeepDollyPose bool    `json:"keepDollyPose,omitempty"`
}

type center struct{ x, y float64 }

type Plan struct {
	size    image.Rectangle
	panels  []Panel
	boxes   []image.Rectangle
	centers [7]center
	// Each pixel belongs to a panel or a divider, independent of the input frames.
	mask   []byte
	colors []color.RGBA
}

func (l Layout) Compile() (*Plan, error) {
	n := len(l.Panels)
	if n < 2 || n > 7 || len(l.Cuts) != n-1 || l.Width < 64 || l.Height < 64 || l.Width > 4096 || l.Height > 4096 || l.Width*l.Height > 4096*2160 {
		return nil, fmt.Errorf("出力サイズまたはパネル数が不正です")
	}
	p := &Plan{size: image.Rect(0, 0, l.Width, l.Height), panels: l.Panels, boxes: make([]image.Rectangle, n), mask: make([]byte, l.Width*l.Height), colors: make([]color.RGBA, n-1)}
	// Temporary region IDs begin above the permanent panel and divider IDs.
	edges := map[string][]edge{}
	regions := map[string]byte{"": 0}
	boxes := map[string]image.Rectangle{"": p.size}
	for i, c := range l.Cuts {
		id, ok := regions[c.Path]
		if !ok || c.Position < 0.05 || c.Position > 0.95 || math.Abs(c.Tilt) > 1 || c.Width < 0 || c.Width > 100 || len(c.Color) != 7 || c.Color[0] != '#' {
			return nil, fmt.Errorf("境界線 %d の設定が不正です", i+1)
		}
		rgb, err := strconv.ParseUint(c.Color[1:], 16, 24)
		if err != nil {
			return nil, err
		}
		p.colors[i] = color.RGBA{byte(rgb >> 16), byte(rgb >> 8), byte(rgb), 255}
		r := boxes[c.Path]
		delete(regions, c.Path)
		w, h := float64(r.Dx()), float64(r.Dy())
		if c.Horizontal {
			w, h = h, w
		}
		slope := c.Tilt * w / h
		radius := float64(c.Width) * math.Hypot(1, slope) / 2
		first := byte(16 + 2*i)
		var halves [2]image.Rectangle
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				k := y*l.Width + x
				if p.mask[k] != id {
					continue
				}
				u, v := float64(x-r.Min.X)+.5, float64(y-r.Min.Y)+.5
				if c.Horizontal {
					u, v = v, u
				}
				d := u - w*c.Position - slope*(v-h/2)
				if math.Abs(d) < radius {
					p.mask[k] = byte(n + i)
					continue
				}
				side := 0
				if d >= 0 {
					side = 1
				}
				p.mask[k] = first + byte(side)
				halves[side] = halves[side].Union(image.Rect(x, y, x+1, y+1))
			}
		}
		for j, box := range halves {
			if box.Empty() {
				return nil, fmt.Errorf("境界線 %d が枠を隠しています", i+1)
			}
			path := c.Path + strconv.Itoa(j)
			edges[path] = append(append([]edge(nil), edges[c.Path]...), cutEdge(r, c, slope, j))
			regions[path] = first + byte(j)
			boxes[path] = box
		}
	}
	var lookup [256]byte
	for i := range lookup {
		lookup[i] = byte(i)
	}
	for i, s := range l.Panels {
		id, ok := regions[s.Path]
		if s.Target != nil && !(s.Target.X >= 0 && s.Target.X <= 1 && s.Target.Y >= 0 && s.Target.Y <= 1) {
			return nil, fmt.Errorf("枠 %d の配置位置が不正です", i+1)
		}
		if !ok || s.Zoom < 1 || s.Zoom > 10 || math.Abs(s.X) > 1 || math.Abs(s.Y) > 1 || math.Abs(s.FocusX) > .49 || math.Abs(s.FocusY) > .49 {
			return nil, fmt.Errorf("枠 %d の設定が不正です", i+1)
		}
		delete(regions, s.Path)
		lookup[id] = byte(i)
		p.boxes[i] = boxes[s.Path]
	}
	// Measure the visible area after all nested cuts and divider widths.
	// Pixel centers, relative to the panel box, are independent of the feed.
	var moments [7]struct{ x, y, count int64 }
	for y := 0; y < l.Height; y++ {
		row := p.mask[y*l.Width : (y+1)*l.Width]
		for x, v := range row {
			id := lookup[v]
			row[x] = id
			if int(id) < n {
				m := &moments[id]
				m.x += int64(x)
				m.y += int64(y)
				m.count++
			}
		}
	}
	for i, box := range p.boxes {
		m := moments[i]
		p.centers[i] = center{
			float64(m.x)/float64(m.count) + .5 - float64(box.Min.X),
			float64(m.y)/float64(m.count) + .5 - float64(box.Min.Y),
		}
		if m.count == int64(box.Dx()*box.Dy()) {
			// Exact pixel-edge midpoint for every rectangular leaf, even with odd widths.
			p.centers[i] = center{float64(box.Dx()) / 2, float64(box.Dy()) / 2}
		} else if p.panels[i].SafeCenter {
			p.centers[i] = clearanceCenter(box, edges[p.panels[i].Path], p.centers[i])
		} else if !p.panels[i].AreaCenter {
			p.centers[i] = p.balanceWidth(i, box, p.centers[i])
		}
		if t := p.panels[i].Target; t != nil {
			p.centers[i] = p.placement(i, box, p.centers[i], *t)
		}
	}
	return p, nil
}

// Balance left/right margins on the middle scanline of a trapezoid. Fade
// back to the area centroid as the narrower end approaches a triangle.
func (p *Plan) balanceWidth(id int, box image.Rectangle, area center) center {
	span := func(y int) (int, int) {
		row := p.mask[y*p.size.Dx()+box.Min.X : y*p.size.Dx()+box.Max.X]
		a, b := 0, len(row)
		for a < b && int(row[a]) != id {
			a++
		}
		for b > a && int(row[b-1]) != id {
			b--
		}
		return a, b
	}
	a, b := span(box.Min.Y)
	c, d := span(box.Max.Y - 1)
	narrow := min(b-a, d-c)
	if narrow <= 1 || (a == c && b == d) {
		return area
	}
	mid := box.Min.Y + box.Dy()/2
	x0, x1 := span(mid)
	x2, x3 := span(box.Max.Y - 1 - box.Dy()/2)
	if x0 == x1 || x2 == x3 {
		return area
	}
	weight := math.Min(1, float64(narrow-1)/(.45*float64(box.Dx())))
	x := float64(x0+x1+x2+x3) / 4
	return center{area.x + (x-area.x)*weight, area.y + (float64(box.Dy())/2-area.y)*weight}
}

// Diagonal cuts can move across a saved target. Stay on the visible
// side by walking back towards the automatic center of this convex panel.
func (p *Plan) placement(i int, box image.Rectangle, auto center, t Placement) center {
	dx, dy := float64(box.Dx()), float64(box.Dy())
	goal := center{max(.5, min(dx-.5, t.X*dx)), max(.5, min(dy-.5, t.Y*dy))}
	inside := func(c center) bool {
		return p.mask[(box.Min.Y+int(c.y))*p.size.Dx()+box.Min.X+int(c.x)] == byte(i)
	}
	if inside(goal) {
		return goal
	}
	for j := 0; j < 16; j++ {
		mid := center{(auto.x + goal.x) / 2, (auto.y + goal.y) / 2}
		if inside(mid) {
			auto = mid
		} else {
			goal = mid
		}
	}
	return auto
}

// Render requires a complete set. Missing frames are never copied from a previous batch.
func (p *Plan) Render(images []image.Image) (*image.RGBA, error) {
	if len(images) != len(p.panels) {
		return nil, fmt.Errorf("画像が不足しています")
	}
	return p.RenderSources(func(i int) (image.Image, error) { return images[i], nil })
}

// At zero pan the chosen source point lands on the panel target. The two ends of
// the slider still reach the edges of the source, even for asymmetric crops.
func cropOrigin(size, span, mid, step, pan, focus float64) float64 {
	limit := math.Max(0, size-span*step)
	origin := math.Max(0, math.Min(limit, size*focus-mid*step))
	if pan < 0 {
		return origin * (1 + pan)
	}
	return origin + (limit-origin)*pan
}

// Mapping converts a normalized output coordinate to a normalized source
// coordinate. PanelX and PanelY locate the target within its own box.
type Mapping struct {
	PanelX  float64 `json:"panelX"`
	PanelY  float64 `json:"panelY"`
	CenterX float64 `json:"centerX"`
	CenterY float64 `json:"centerY"`
	Left    float64 `json:"left"`
	Top     float64 `json:"top"`
	ScaleX  float64 `json:"scaleX"`
	ScaleY  float64 `json:"scaleY"`
}

func (p *Plan) crop(i int, b image.Rectangle) (left, top, step float64) {
	s, box, c := p.panels[i], p.boxes[i], p.centers[i]
	w, h := float64(b.Dx()), float64(b.Dy())
	dx, dy := float64(box.Dx()), float64(box.Dy())
	// Fit the four sides independently so the chosen point lands on the
	// target even at 1x without empty edges, stretching or clipping to black.
	fx, fy := .5+s.FocusX, .5+s.FocusY // Older layouts selected a source point.
	if s.Target != nil {
		fx, fy = .5, .5
	}
	step = min(w*fx/c.x, w*(1-fx)/(dx-c.x), h*fy/c.y, h*(1-fy)/(dy-c.y)) / s.Zoom
	left = cropOrigin(w, dx, c.x, step, s.X, fx)
	top = cropOrigin(h, dy, c.y, step, s.Y, fy)
	return
}

// SourceColumns returns the smallest interval [start, end) of source
// columns sampled by a panel box, relative to b.Min.X.
func (p *Plan) SourceColumns(i int, b image.Rectangle) (start, end int) {
	left, _, step := p.crop(i, b)
	return int(left + .5*step), int(left+(float64(p.boxes[i].Dx())-.5)*step) + 1
}

// UsesSource reports whether any visible pixel of panel i samples area.
// Both rectangles are in source coordinates. Account for diagonal dividers,
// focus and zoom so a hidden camera does not trigger a second exposure.
func (p *Plan) UsesSource(i int, bounds, area image.Rectangle) bool {
	area = area.Intersect(bounds).Sub(bounds.Min)
	if area.Empty() {
		return false
	}
	left, top, step := p.crop(i, bounds)
	box := p.boxes[i]
	firstX := max(0, int((float64(area.Min.X)-left)/step)-1)
	firstY := max(0, int((float64(area.Min.Y)-top)/step)-1)
	for y := firstY; y < box.Dy(); y++ {
		sy := int(top + (float64(y)+.5)*step)
		if sy >= area.Max.Y {
			break
		}
		if sy < area.Min.Y {
			continue
		}
		for x := firstX; x < box.Dx(); x++ {
			sx := int(left + (float64(x)+.5)*step)
			if sx >= area.Max.X {
				break
			}
			if sx >= area.Min.X && int(p.mask[(box.Min.Y+y)*p.size.Dx()+box.Min.X+x]) == i {
				return true
			}
		}
	}
	return false
}

func (p *Plan) Mapping(i int, b image.Rectangle) Mapping {
	left, top, step := p.crop(i, b)
	x, y := float64(p.boxes[i].Min.X), float64(p.boxes[i].Min.Y)
	w, h := float64(b.Dx()), float64(b.Dy())
	dx, dy := float64(p.size.Dx()), float64(p.size.Dy())
	c := p.centers[i]
	return Mapping{PanelX: c.x / float64(p.boxes[i].Dx()), PanelY: c.y / float64(p.boxes[i].Dy()),
		CenterX: (x + c.x) / dx, CenterY: (y + c.y) / dy, Left: (left - x*step) / w, Top: (top - y*step) / h, ScaleX: dx * step / w, ScaleY: dy * step / h}
}

// RenderSources can release each full-resolution file before decoding the next.
func (p *Plan) RenderSources(load func(int) (image.Image, error)) (*image.RGBA, error) {
	out := image.NewRGBA(p.size)
	for k, id := range p.mask {
		if int(id) >= len(p.panels) {
			c := p.colors[int(id)-len(p.panels)]
			dst := out.Pix[k*4 : k*4+4]
			dst[0], dst[1], dst[2], dst[3] = c.R, c.G, c.B, c.A
		}
	}
	for i := range p.panels {
		src, err := load(i)
		if err != nil {
			return nil, fmt.Errorf("枠 %d: %w", i+1, err)
		}
		if src == nil || src.Bounds().Empty() {
			return nil, fmt.Errorf("枠 %d に画像がありません", i+1)
		}
		b, box := src.Bounds(), p.boxes[i]
		left, top, step := p.crop(i, b)
		rgba, _ := src.(*image.RGBA)
		for y := box.Min.Y; y < box.Max.Y; y++ {
			sy := int(top + (float64(y-box.Min.Y)+.5)*step)
			for x := box.Min.X; x < box.Max.X; x++ {
				k := y*p.size.Dx() + x
				if int(p.mask[k]) != i {
					continue
				}
				sx := int(left + (float64(x-box.Min.X)+.5)*step)
				dst := out.Pix[k*4 : k*4+4]
				if rgba != nil {
					off := sy*rgba.Stride + sx*4
					copy(dst, rgba.Pix[off:off+4])
				} else {
					r, g, bv, _ := src.At(b.Min.X+sx, b.Min.Y+sy).RGBA()
					dst[0], dst[1], dst[2] = byte(r>>8), byte(g>>8), byte(bv>>8)
				}
				dst[3] = 255
			}
		}
	}
	return out, nil
}
