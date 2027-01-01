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
