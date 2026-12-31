package collage

import (
	"image"
	"image/color"
	"math"
	"testing"
)

func TestCollageFourColumnsFocus(t *testing.T) {
	l := Layout{Width: 1920, Height: 1080}
	path := ""
	for i := 0; i < 4; i++ {
		leaf := path
		if i < 3 {
			leaf += "0"
			l.Cuts = append(l.Cuts, Cut{Path: path, Position: 1 / float64(4-i), Width: 6, Color: "#ffffff"})
			path += "1"
		}
		l.Panels = append(l.Panels, Panel{Path: leaf, Zoom: 1})
	}
	src := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	p, err := l.Compile()
	if err != nil {
		t.Fatal(err)
	}
	for i, b := range p.boxes {
		m := p.Mapping(i, src.Bounds())
		if m.CenterX != float64(b.Min.X+b.Max.X)/3840 || m.CenterY != .5 {
			t.Fatal(i, b, m)
		}
		// Pick a face 20% of the panel width left of the visible center.
		click := m.CenterX - .2*float64(b.Dx())/1920
		l.Panels[i].FocusX = m.Left + click*m.ScaleX - .5
		l.Panels[i].FocusY = -.1
	}
	p, err = l.Compile()
	if err != nil {
		t.Fatal(err)
	}
	for i, s := range l.Panels {
		m := p.Mapping(i, src.Bounds())
		if math.Abs(m.Left+m.CenterX*m.ScaleX-.5-s.FocusX) > 1e-8 || math.Abs(m.Top+m.CenterY*m.ScaleY-.4) > 1e-8 {
			t.Fatal(i, m)
		}
	}
	l.Panels[0].FocusX = .51
	if _, err = l.Compile(); err == nil {
		t.Fatal("out of range")
	}
}

func TestCollageClearanceAndCoverage(t *testing.T) {
	for _, horizontal := range []bool{false, true} {
		l := Layout{Width: 400, Height: 400, Panels: []Panel{{Path: "0", SafeCenter: true, Zoom: 1, FocusX: -.49, FocusY: .49}, {Path: "1", SafeCenter: true, Zoom: 1, FocusX: .49, FocusY: -.49}}, Cuts: []Cut{{Position: .5, Tilt: -1, Horizontal: horizontal, Color: "#ffffff"}}}
		p, err := l.Compile()
		if err != nil {
			t.Fatal(err)
		}
		r := 400 - 200*math.Sqrt2
		for i, b := range p.boxes {
			want := r
			if i == 1 {
				want = 400 - r
			}
			if math.Abs(p.centers[i].x+float64(b.Min.X)-want) > 1 || math.Abs(p.centers[i].y+float64(b.Min.Y)-want) > 1 {
				t.Fatal(i, p.centers[i])
			}
		}
		src := image.NewRGBA(image.Rect(0, 0, 151, 271))
		for y := 0; y < 271; y++ {
			for x := 0; x < 151; x++ {
				src.SetRGBA(x, y, color.RGBA{128, 20, 30, 255})
			}
		}
		img, err := p.Render([]image.Image{src, src})
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < len(img.Pix); i += 4 {
			if img.Pix[i] != 128 {
				t.Fatal(i)
			}
		}
	}
}

func TestCollagePlacement(t *testing.T) {
	for _, tilt := range []float64{0, -1} {
		for _, width := range []int{480, 1920} {
			l := Layout{Width: width, Height: width / 2, Panels: []Panel{
				{Path: "0", Zoom: 1, Target: &Placement{X: .2, Y: .3}},
				{Path: "1", Zoom: 2, Target: &Placement{X: .85, Y: .7}},
			}, Cuts: []Cut{{Position: .5, Width: 6, Tilt: tilt, Color: "#ffffff"}}}
			p, err := l.Compile()
			if err != nil {
				t.Fatal(err)
			}
			for i, b := range p.boxes {
				for _, src := range []image.Rectangle{image.Rect(0, 0, 1920, 1080), image.Rect(0, 0, 300, 900)} {
					m := p.Mapping(i, src)
					t0 := l.Panels[i].Target
					x := (float64(b.Min.X) + float64(b.Dx())*t0.X) / float64(width)
					y := (float64(b.Min.Y) + float64(b.Dy())*t0.Y) / float64(l.Height)
					if math.Abs(m.Left+x*m.ScaleX-.5) > 1e-8 || math.Abs(m.Top+y*m.ScaleY-.5) > 1e-8 || math.Abs(m.CenterX-x) > 1e-8 || math.Abs(m.CenterY-y) > 1e-8 {
						t.Fatal(i, b, m)
					}
				}
			}
			if tilt != 0 {
				l.Panels[0].Target = &Placement{X: .95, Y: .95}
				p, err = l.Compile()
				if err != nil {
					t.Fatal(err)
				}
				c := p.centers[0]
				if p.mask[int(c.y)*width+int(c.x)] != 0 {
					t.Fatal("placement crossed diagonal", c)
				}
			}
			l.Panels[0].Target = &Placement{X: 1.01}
			if _, err = l.Compile(); err == nil {
				t.Fatal("invalid placement accepted")
			}
		}
	}
}
