package collage

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"testing"
)

func TestCropsTiltAndReload(t *testing.T) {
	l := Layout{Width: 128, Height: 64, Panels: []Panel{{Path: "0", Zoom: 3, X: -1}, {Path: "1", Zoom: 3, X: 1}}, Cuts: []Cut{{Position: .5, Tilt: .25, Width: 4, Color: "#00ff00"}}}
	photo := image.NewRGBA(image.Rect(0, 0, 128, 64))
	red, blue := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}
	for y := 0; y < 64; y++ {
		for x := 0; x < 128; x++ {
			c := red
			if x >= 64 {
				c = blue
			}
			photo.SetRGBA(x, y, c)
		}
	}
	data, _ := json.Marshal(l)
	var loaded Layout
	if err := json.Unmarshal(data, &loaded); err != nil {
		t.Fatal(err)
	}
	plan, err := loaded.Compile()
	if err != nil {
		t.Fatal(err)
	}
	out, err := plan.Render([]image.Image{photo, photo})
	if err != nil {
		t.Fatal(err)
	}
	if out.RGBAAt(64, 5) != blue || out.RGBAAt(64, 60) != red || out.RGBAAt(64, 32) != (color.RGBA{0, 255, 0, 255}) {
		t.Fatal("incorrect diagonal, divider color or independent crop")
	}
	if _, err = plan.Render([]image.Image{photo, nil}); err == nil {
		t.Fatal("missing panel accepted")
	}
}

func TestBadSplits(t *testing.T) {
	l := Layout{Width: 64, Height: 64, Panels: []Panel{{Path: "0", Zoom: 1}, {Path: "1", Zoom: 1}}, Cuts: []Cut{{Position: .5, Width: 100, Color: "#112233"}}}
	if _, err := l.Compile(); err == nil {
		t.Fatal("hidden panel accepted")
	}
	l.Cuts[0].Width = 0
	l.Panels[0].Path = "1"
	if _, err := l.Compile(); err == nil {
		t.Fatal("duplicate path accepted")
	}
}

// Isolate CPU compositing from Spout transfers, preview encoding and GPU costs.
func BenchmarkRender(b *testing.B) {
	for _, w := range []int{1280, 1920, 3840} {
		for _, n := range []int{2, 4} {
			b.Run(fmt.Sprintf("%dpx-%dviews", w, n), func(b *testing.B) {
				l := Layout{Width: w, Height: w * 9 / 16}
				inputs := make([]image.Image, n)
				path := ""
				for i := range n {
					leaf := path
					if i < n-1 {
						l.Cuts = append(l.Cuts, Cut{Path: path, Position: 1 / float64(n-i), Width: 5, Tilt: .1, Color: "#ffffff"})
						leaf += "0"
						path += "1"
					}
					l.Panels = append(l.Panels, Panel{Path: leaf, Zoom: 1})
					inputs[i] = image.NewRGBA(image.Rect(0, 0, 1920, 1080))
				}
				plan, err := l.Compile()
				if err != nil {
					b.Fatal(err)
				}
				for b.Loop() {
					if _, err := plan.Render(inputs); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

func TestVisibleAreaCenter(t *testing.T) {
	// Source coordinates encode the location of the image center independently of the mask.
	src := image.NewRGBA(image.Rect(0, 0, 200, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 200; x++ {
			src.SetRGBA(x, y, color.RGBA{byte(x + 1), byte(y + 1), 0, 255})
		}
	}
	for _, tilt := range []float64{-1, 1, -.4, .55, 0} {
		for _, horizontal := range []bool{true, false} {
			l := Layout{Width: 320, Height: 180, Panels: []Panel{{Path: "0", Zoom: 1}, {Path: "1", Zoom: 1}}, Cuts: []Cut{{Position: .5, Tilt: tilt, Horizontal: horizontal, Width: 6, Color: "#ffffff"}}}
			for i := range l.Panels {
				l.Panels[i].AreaCenter = true
			}
			p, err := l.Compile()
			if err != nil {
				t.Fatal(err)
			}
			out, err := p.Render([]image.Image{src, src})
			if err != nil {
				t.Fatal(err)
			}
			// A linear gradient averaged over the visible polygon should be centered.
			var sums [2]struct{ x, y, n int }
			for k, id := range p.mask {
				if id >= 2 {
					continue
				}
				pixel := out.RGBAAt(k%320, k/320)
				if pixel.R == 0 || pixel.G == 0 {
					t.Fatal("uncovered pixel", k)
				}
				sums[id].x += int(pixel.R)
				sums[id].y += int(pixel.G)
				sums[id].n++
			}
			for _, s := range sums {
				if s.x < 100*s.n || s.x > 101*s.n || s.y < 100*s.n || s.y > 101*s.n {
					t.Fatal(tilt, horizontal, s)
				}
			}
			if tilt == -1 && !horizontal {
				for _, pt := range []image.Point{{105, 59}, {214, 120}} {
					c := out.RGBAAt(pt.X, pt.Y)
					if c.R < 98 || c.R > 103 || c.G < 98 || c.G > 103 {
						t.Fatal("triangle center", pt, c)
					}
				}
			}
		}
	}
}

func TestCropOrigin(t *testing.T) {
	for _, pan := range []float64{-1, -.5, 0, .5, 1} {
		if got := cropOrigin(100, 60, 30, 1, pan, .5); got != 20*(1+pan) {
			t.Fatal("rectangular crop changed", got)
		}
	}
	for i, pan := range []float64{-1, 0, 1} {
		if got := cropOrigin(100, 60, 20, 1, pan, .5); got != []float64{0, 30, 40}[i] {
			t.Fatal("pan", pan, got)
		}
	}
}

func TestTrapezoidMiddleWidth(t *testing.T) {
	for _, tilt := range []float64{-.35, .35, -1, 1} {
		l := Layout{Width: 1920, Height: 1080, Panels: []Panel{{Path: "0", Zoom: 1}, {Path: "1", Zoom: 1}}, Cuts: []Cut{{Position: .5, Tilt: tilt, Width: 6, Color: "#ffffff"}}}
		p, err := l.Compile()
		if err != nil {
			t.Fatal(err)
		}
		for i, c := range p.centers[:len(l.Panels)] {
			x := int(c.x) + p.boxes[i].Min.X
			if tilt == 1 || tilt == -1 {
				if x < []int{630, 1270}[i] || x > []int{650, 1290}[i] {
					t.Fatal("triangle", tilt, x)
				}
			} else if x < []int{476, 1436}[i] || x > []int{484, 1444}[i] || int(c.y) != 540 {
				t.Fatal("trapezoid", tilt, x, c.y)
			}
		}
	}
}

func TestUsesSourceMatchesTiltedAndZoomedRender(t *testing.T) {
	l := Layout{Width: 96, Height: 64, Panels: []Panel{
		{Path: "0", Zoom: 2, X: -1, Y: .3}, {Path: "1", Zoom: 1.2, X: 1, Y: -.8},
	}, Cuts: []Cut{{Position: .5, Tilt: .31, Width: 6, Color: "#000000"}}}
	p, err := l.Compile()
	if err != nil {
		t.Fatal(err)
	}
	b := image.Rect(13, 7, 173, 97)
	for i := range l.Panels {
		for y := b.Min.Y - 12; y < b.Max.Y+12; y += 12 {
			for x := b.Min.X - 10; x < b.Max.X+10; x += 10 {
				area := image.Rect(x, y, x+10, y+12)
				inputs := []image.Image{image.NewRGBA(b), image.NewRGBA(b)}
				draw.Draw(inputs[i].(*image.RGBA), area, image.White, image.Point{}, draw.Src)
				out, err := p.Render(inputs)
				if err != nil {
					t.Fatal(err)
				}
				visible := false
				for off := 0; off < len(out.Pix); off += 4 {
					if out.Pix[off] == 255 {
						visible = true
						break
					}
				}
				if p.UsesSource(i, b, area) != visible {
					t.Fatalf("panel %d area %v, expected %t", i, area, visible)
				}
			}
		}
	}
}
