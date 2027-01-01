package collage

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
)

func TestSampleThresholdAndExactPixels(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 400, 200))
	draw.Draw(img, img.Bounds(), image.Black, image.Point{}, draw.Src)
	base, exact := Sample(img, nil, false), Sample(img, nil, true)
	if base.Similar(ImageSample{}, 2) || base.Similar(exact, 2) || !exact.Similar(Sample(img, nil, true), 0) {
		t.Fatal("missing or incompatible reference")
	}
	img.Set(0, 0, color.White)
	if !base.Similar(Sample(img, nil, false), 2) || exact.Similar(Sample(img, nil, true), 0) {
		t.Fatal("exact mode did not distinguish a single changed pixel")
	}
	for i := 1; i <= 4; i++ {
		draw.Draw(img, image.Rect(0, 0, i*20, 20), image.White, image.Point{}, draw.Src)
		if base.Similar(Sample(img, nil, false), 2) != (i < 4) {
			t.Fatalf("threshold must be exclusive at 4 of 200 cells, got %d", i)
		}
	}
	alpha := image.NewNRGBA(img.Bounds())
	if base.Similar(Sample(alpha, nil, false), 2) || exact.Similar(Sample(alpha, nil, true), 0) {
		t.Fatal("a fully transparent image was treated as opaque black")
	}
}

func TestSampleWeightsContrastWithoutLosingBroadChanges(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 400, 200))
	draw.Draw(img, img.Bounds(), image.Black, image.Point{}, draw.Src)
	base := Sample(img, nil, false)
	for _, tc := range []struct {
		name             string
		cells            int
		delta            uint8
		threshold, score float64
		similar          bool
	}{
		{"noise", 200, 15, 0.1, 0, true},
		{"mild background over 12 percent", 24, 40, 2, 1.5, true},
		{"user chose more sensitivity", 24, 40, 1, 1.5, false},
		{"broad low contrast change", 32, 16, 2, 2, false},
		{"medium contrast below threshold", 15, 64, 2, 1.875, true},
		{"medium contrast at threshold", 16, 64, 2, 2, false},
		{"strong local change", 4, 128, 2, 2, false},
		{"saturation", 3, 255, 2, 1.5, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			draw.Draw(img, img.Bounds(), image.Black, image.Point{}, draw.Src)
			fill := image.NewUniform(color.RGBA{G: tc.delta, A: 255})
			for i := range tc.cells {
				origin := image.Pt(i%20*20, i/20*20)
				draw.Draw(img, image.Rect(0, 0, 20, 20).Add(origin), fill, image.Point{}, draw.Src)
			}
			now := Sample(img, nil, false)
			got := now.Compare(base, tc.threshold)
			if !got.Compared || got.Similar != tc.similar || got.ChangePercent != tc.score || got.Panel != 1 ||
				got != base.Compare(now, tc.threshold) || got.ChangePercent > got.AreaPercent {
				t.Fatalf("comparison = %+v", got)
			}
		})
	}
}

func TestSampleCompositeDoesNotRepostForSubtleDisplayChanges(t *testing.T) {
	l := Layout{Width: 1200, Height: 800,
		Panels: []Panel{{Path: "0", Zoom: 1}, {Path: "10", Zoom: 1}, {Path: "11", Zoom: 1}},
		Cuts:   []Cut{{Position: .6, Color: "#ffffff"}, {Path: "1", Position: .5, Color: "#ffffff", Horizontal: true}}}
	p, err := l.Compile()
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(p.size)
	draw.Draw(img, img.Bounds(), image.Black, image.Point{}, draw.Src)
	first := Sample(img, p, false)
	// The monitor can change color over a tenth of one panel of an otherwise still image.
	display := image.Rect(0, 0, 160, 140).Add(p.boxes[1].Min)
	for _, c := range []color.RGBA{{22, 36, 18, 255}, {15, 21, 42, 255}, {39, 18, 35, 255}} {
		draw.Draw(img, display, image.NewUniform(c), image.Point{}, draw.Src)
		d := Sample(img, p, false).Compare(first, 2)
		if !d.Similar || d.AreaPercent < 8 || d.Panel != 2 {
			t.Fatalf("background: %+v", d)
		}
	}
	// A visible change confined to a different small panel must still win.
	draw.Draw(img, image.Rect(20, 20, 100, 100).Add(p.boxes[2].Min), image.White, image.Point{}, draw.Src)
	d := Sample(img, p, false).Compare(first, 2)
	if d.Similar || d.Panel != 3 || d.ChangePercent < 2 {
		t.Fatalf("changed third panel: %+v", d)
	}
}

func TestSampleVisiblePanels(t *testing.T) {
	l := Layout{Width: 960, Height: 540, Panels: []Panel{{Path: "0", Zoom: 1}, {Path: "1", Zoom: 1}},
		Cuts: []Cut{{Position: .9, Tilt: .08, Width: 6, Color: "#112233"}}}
	p, err := l.Compile()
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(p.size)
	base, whole := Sample(img, p, false), Sample(img, nil, false)
	draw.Draw(img, image.Rect(910, 200, 950, 280), image.White, image.Point{}, draw.Src)
	if !whole.Similar(Sample(img, nil, false), 2) || base.Similar(Sample(img, p, false), 2) {
		t.Fatal("small panel change should survive comparison even if the full-frame change is too small")
	}
	for i, v := range p.mask {
		c := color.RGBA{}
		if int(v) >= len(l.Panels) {
			c = color.RGBA{R: 255, A: 255}
		}
		img.SetRGBA(i%l.Width, i/l.Width, c)
	}
	if !base.Similar(Sample(img, p, false), 2) {
		t.Fatal("divider entered a visible panel")
	}
}

func TestSampleExactIncludesTransparentPixelsAndIgnoresPadding(t *testing.T) {
	img := image.NewNRGBA(image.Rect(1, 1, 12, 12))
	sub := img.SubImage(image.Rect(3, 3, 8, 8))
	base := Sample(sub, nil, true)
	img.SetNRGBA(9, 4, color.NRGBA{R: 42})
	if !base.Similar(Sample(image.NewNRGBA(image.Rect(0, 0, 5, 5)), nil, true), 0) ||
		!base.Similar(Sample(sub, nil, true), 0) {
		t.Fatal("padding or offset changed the exact signature")
	}
	img.SetNRGBA(4, 4, color.NRGBA{R: 42})
	if base.Similar(Sample(sub, nil, true), 0) {
		t.Fatal("hidden RGB was ignored")
	}
}

func BenchmarkSample4K(b *testing.B) {
	img := image.NewRGBA(image.Rect(0, 0, 3840, 2160))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	for _, mode := range []string{"grid", "exact"} {
		b.Run(mode, func(b *testing.B) {
			exact := mode == "exact"
			b.ReportAllocs()
			for b.Loop() {
				Sample(img, nil, exact)
			}
		})
	}
}
