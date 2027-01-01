package appcore

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"strings"
	"testing"

	"github.com/hatolife/ClipForVRChat/internal/collage"
)

func stripeFrame(w, h int, fill color.RGBA) *image.RGBA {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(m, m.Rect, image.NewUniform(fill), image.Point{}, draw.Src)
	return m
}

func addStripe(m *image.RGBA, first, end int, c color.RGBA) {
	draw.Draw(m, image.Rect(first, 0, end, m.Rect.Max.Y), image.NewUniform(c), image.Point{}, draw.Src)
}

func TestDollyStripeFromSpout(t *testing.T) {
	for _, tc := range []struct {
		zoom                         float64
		left0, left1, right0, right1 int
	}{
		{45, 374, 470, 3335, 3489},
		{45, 361, 503, 3371, 3474},
		{40, 571, 640, 3174, 3318},
		{50, 225, 308, 3496, 3659},
	} {
		// Half-size copy of measured source geometry, without any player data.
		m := stripeFrame(1920, 1080, color.RGBA{84, 67, 49, 255})
		for _, green := range []color.RGBA{{0, 179, 131, 255}, {0, 66, 38, 255}, {93, 202, 165, 255}, {105, 204, 170, 255}, {0, 54, 45, 255}} {
			addStripe(m, tc.left0/2, tc.left1/2, green)
			addStripe(m, tc.right0/2, tc.right1/2, green)
			inset := dollyStripeInset(m, tc.zoom, 0, m.Rect.Dx())
			if dollyStripeInset(m, tc.zoom, 0, tc.left0/2) != 0 || dollyStripeInset(m, tc.zoom, tc.right1/2, 1920) != 0 || dollyStripeInset(m, tc.zoom, tc.left1/2, tc.right0/2) != 0 {
				t.Error("cropped a panned or zoomed panel with no visible stripe")
			}
			want := max(tc.left1/2, 1920-tc.right0/2)
			if inset < want || inset > want+22 {
				t.Errorf("zoom %.0f: inset %d for edge %d", tc.zoom, inset, want)
			}
		}
	}
}

func TestDollyStripeMixedLightAndTranslucent(t *testing.T) {
	m := stripeFrame(1920, 1080, color.RGBA{96, 85, 70, 255})
	// A darker translucent edge over a light and a dark part of the scene.
	for _, x := range []int{185, 1670} {
		addStripe(m, x, x+66, color.RGBA{0, 54, 45, 255})
		draw.Draw(m, image.Rect(x, 0, x+66, 270), image.NewUniform(color.RGBA{20, 63, 55, 255}), image.Point{}, draw.Src)
		draw.Draw(m, image.Rect(x, 500, x+66, 624), image.NewUniform(color.RGBA{74, 73, 80, 255}), image.Point{}, draw.Src)
	}
	if inset := dollyStripeInset(m, 45, 200, 1720); inset <= 251 {
		t.Fatalf("missed shaded edge: %d", inset)
	}
	// A light mint object shorter than the frame must not trigger a crop.
	for _, x := range []int{185, 1670} {
		addStripe(m, x, x+66, color.RGBA{93, 202, 165, 255})
		draw.Draw(m, image.Rect(x, 0, x+66, 345), image.White, image.Point{}, draw.Src)
	}
	if inset := dollyStripeInset(m, 45, 200, 1720); inset != 0 {
		t.Fatalf("short mint object: %d", inset)
	}
}

func TestDollyStripeOneDarkEdge(t *testing.T) {
	// In a dark world only the inner slope of one band remained visible.
	for _, right := range []bool{false, true} {
		m := stripeFrame(1024, 576, color.RGBA{75, 75, 75, 255})
		// Only the columns opposite the visible band are known to be dark.
		addStripe(m, 101, 137, color.RGBA{0, 0, 0, 255})
		addStripe(m, 1024-137, 1024-101, color.RGBA{0, 0, 0, 255})
		for i := range 15 {
			x := 121 + i
			if right {
				x = 1023 - x
			}
			addStripe(m, x, x+1, color.RGBA{0, byte(14 + i*2), byte(6 + i), 255})
		}
		addStripe(m, 180, 840, color.RGBA{38, 33, 25, 255})
		if inset := dollyStripeInset(m, 45, 0, m.Rect.Dx()); inset < 143 || inset > 150 {
			t.Errorf("inset %d with right=%v", inset, right)
		}
		if right {
			addStripe(m, 121, 136, color.RGBA{26, 32, 39, 255})
		} else {
			addStripe(m, 1024-136, 1024-121, color.RGBA{26, 32, 39, 255})
		}
		if got := dollyStripeInset(m, 45, 0, m.Rect.Dx()); got != 0 {
			t.Fatalf("unpaired dark edge trimmed %d", got)
		}
	}
}

func TestDollyStripeRejectsOrdinaryGreen(t *testing.T) {
	green := color.RGBA{0, 179, 131, 255}
	for _, kind := range []string{"wall", "single", "green on black", "dim on black", "two thin lines", "wrong zoom", "short", "texture", "too wide", "plain green", "cyan", "warm", "off center", "wide angle"} {
		t.Run(kind, func(t *testing.T) {
			m := stripeFrame(960, 540, color.RGBA{54, 36, 23, 255})
			zoom := 45.
			addStripe(m, 92, 119, green)
			addStripe(m, 835, 872, green)
			switch kind {
			case "wall":
				m = stripeFrame(960, 540, green)
			case "single":
				addStripe(m, 835, 872, color.RGBA{54, 36, 23, 255})
			case "green on black", "dim on black":
				m = stripeFrame(960, 540, color.RGBA{0, 0, 0, 255})
				c := green
				if kind == "dim on black" {
					c = color.RGBA{0, 42, 22, 255}
				}
				addStripe(m, 92, 119, c)
			case "two thin lines":
				m = stripeFrame(960, 540, color.RGBA{28, 27, 51, 255})
				addStripe(m, 106, 108, green)
				addStripe(m, 854, 856, green)
			case "wrong zoom":
				zoom = 50
			case "wide angle":
				zoom = 24
			case "short":
				draw.Draw(m, image.Rect(0, 0, 960, 120), image.White, image.Point{}, draw.Src)
			case "texture":
				for y := range 540 {
					if y%27 >= 12 {
						draw.Draw(m, image.Rect(0, y, 960, y+1), image.NewUniform(color.RGBA{0, 68, 45, 255}), image.Point{}, draw.Src)
					}
				}
			case "too wide":
				addStripe(m, 0, 151, green)
				addStripe(m, 808, 960, green)
			case "plain green":
				addStripe(m, 92, 119, color.RGBA{0, 190, 0, 255})
			case "cyan":
				addStripe(m, 92, 119, color.RGBA{92, 202, 201, 255})
			case "warm":
				addStripe(m, 92, 119, color.RGBA{188, 202, 165, 255})
			case "off center":
				m = stripeFrame(960, 540, color.RGBA{0, 0, 0, 255})
				addStripe(m, 138, 158, green)
				addStripe(m, 802, 822, green)
			}
			if got := dollyStripeInset(m, zoom, 0, m.Rect.Dx()); got != 0 {
				t.Fatalf("unexpected crop %d", got)
			}
		})
	}
}

func TestDollyStripeOnlyWhereVisible(t *testing.T) {
	ids := []string{"a", "b", "c"}
	l := collage.Layout{Width: 1024, Height: 576, Cuts: []collage.Cut{
		{Position: .6, Width: 4, Color: "#ffffff"},
		{Path: "1", Horizontal: true, Position: .5, Width: 4, Color: "#ffffff"},
	}, Panels: []collage.Panel{
		{Path: "0", View: "a", Zoom: 1},
		{Path: "10", View: "b", Zoom: 1, Target: &collage.Placement{X: .491, Y: .49}},
		{Path: "11", View: "c", Zoom: 1},
	}}
	plan, err := l.Compile()
	if err != nil {
		t.Fatal(err)
	}
	marked := stripeFrame(1920, 1080, color.RGBA{63, 44, 35, 255})
	for _, x := range []int{185, 1670} {
		addStripe(marked, x, x+66, color.RGBA{0, 179, 131, 255})
	}
	addStripe(marked, 955, 965, color.RGBA{255, 0, 0, 255})
	clean := stripeFrame(1920, 1080, color.RGBA{0, 179, 131, 255})
	original := []image.Image{marked, marked, clean}
	before, err := plan.Render(original)
	if err != nil {
		t.Fatal(err)
	}
	kept := 0
	shot := DollyShot{Plan: PlanFixedDolly(ids), Feedback: "暗転検出　枠3は暗いまま元の画像を維持", retained: []int{2}}
	pair := shot.Plan.WithPreview(func(in []image.Image) {
		kept++
		if in[0] != marked || in[1] == marked || in[2] != clean || in[1].Bounds().Min.X < 251 {
			t.Fatal("preview crop or unaffected frames differ")
		}
	})
	pair.beforeRender = func(p *collage.Plan, in []image.Image, end int64) (int64, error) {
		shot.trimDollyStripes(p, in, "")
		return end, nil
	}
	img, span, err := pair.render(plan, append([]image.Image(nil), original...), 1000, 1057)
	if err != nil || span != 57 || kept != 1 || img.Rect != before.Rect || !strings.Contains(shot.Feedback, "枠2の緑の帯") || !strings.HasPrefix(shot.Feedback, "暗転検出") {
		t.Fatalf("render %v %v %v %s", err, span, kept, shot.Feedback)
	}
	greenBefore := 0
	for y := range img.Rect.Dy() {
		for x := range img.Rect.Dx() {
			a, b := before.RGBAAt(x, y), img.RGBAAt(x, y)
			if x < 616 || y >= 286 || (a.R == 255 && a.G == 255) {
				if a != b {
					t.Fatalf("changed unaffected panel or divider at %d,%d", x, y)
				}
				continue
			}
			if a.G == 179 {
				greenBefore++
			}
			if b.G == 179 {
				t.Fatalf("green remained at %d,%d", x, y)
			}
			if a.R == 255 && a.G == 0 && b.R != 255 {
				t.Fatalf("center moved at %d,%d", x, y)
			}
		}
	}
	ordinary, _, err := (&CollageStream{plan: plan}).render(original, 57, nil)
	if greenBefore == 0 || err != nil || !bytes.Equal(ordinary.Pix, before.Pix) {
		t.Fatal("missing green control or changed regular stream")
	}
	keptDark := []image.Image{clean, clean, marked}
	shot.trimDollyStripes(plan, keptDark, "")
	if keptDark[2] != marked {
		t.Fatal("modified a retained dark frame")
	}
}

func TestDollyStripePairedDimSlopes(t *testing.T) {
	// At 4K the remaining gradients were only 18–21 and 40 pixels wide.
	m := stripeFrame(3840, 2160, color.RGBA{51, 39, 36, 255})
	for side, b := range [][2]int{{490, 508}, {480, 520}} {
		for i := b[0]; i < b[1]; i++ {
			x := i
			if side == 1 {
				x = 3839 - x
			}
			g := byte(16 + 11*(i-b[0])/(b[1]-b[0]-1))
			addStripe(m, x, x+1, color.RGBA{0, g, g / 2, 255})
		}
	}
	if got := dollyStripeInset(m, 45, 0, 3840); got != 0 {
		t.Fatalf("no black edge, cropped %d", got)
	}
	for _, x := range []int{378, 3840 - 450} {
		addStripe(m, x, x+72, color.RGBA{A: 255})
	}
	if got := dollyStripeInset(m, 45, 0, 3840); got < 551 || got > 565 {
		t.Fatalf("missed dim bands %d", got)
	}
	if got := dollyStripeInset(m, 45, 600, 3240); got != 0 {
		t.Fatalf("cropped hidden slopes %d", got)
	}
	addStripe(m, 490, 508, color.RGBA{0, 24, 12, 255})
	if got := dollyStripeInset(m, 45, 0, 3840); got != 0 {
		t.Fatalf("accepted flat green columns %d", got)
	}
}

func TestDollyStripeOverlappingEdges(t *testing.T) {
	// 4K Spout with two overlapping bands at one edge of the frame.
	fill := color.RGBA{61, 41, 30, 255}
	for _, flip := range []bool{false, true} {
		m := stripeFrame(3840, 2160, fill)
		add := func(side bool, start, end int, peak byte) {
			for x := start; x < end; x++ {
				g := byte(13 + (int(peak)-13)*min(55, end-1-x)/min(55, end-start-1))
				px := x
				if side != flip {
					px = 3839 - x
				}
				addStripe(m, px, px+1, color.RGBA{0, g, g / 2, 255})
			}
		}
		add(false, 181, 529, 67)
		add(true, 335, 530, 67)
		if got := dollyStripeInset(m, 45, 0, 3840); got < 550 || got > 578 {
			t.Fatalf("missed overlapped edge %v %d", flip, got)
		}
		if got := dollyStripeInset(m, 45, 560, 3280); got != 0 {
			t.Fatalf("invisible edges %d", got)
		}
		add(true, 335, 530, 33)
		if got := dollyStripeInset(m, 45, 0, 3840); got != 0 {
			t.Fatalf("unrelated gradients %d", got)
		}
		// A dark stripe on one side can be slightly offset from the
		// green part on the other. Require the two matching black cores.
		m = stripeFrame(3840, 2160, fill)
		add(true, 458, 528, 36)
		dark := func(side bool, start, end int) {
			if side != flip {
				start, end = 3840-end, 3840-start
			}
			addStripe(m, start, end, color.RGBA{A: 255})
		}
		dark(false, 400, 487)
		if got := dollyStripeInset(m, 45, 0, 3840); got != 0 {
			t.Fatalf("only one black core %d", got)
		}
		dark(true, 361, 445)
		if got := dollyStripeInset(m, 45, 0, 3840); got < 550 || got > 578 {
			t.Fatalf("offset dark edge %d", got)
		}
		// The other sender can peak above 40 after a stream restart.
		add(true, 452, 534, 44)
		if got := dollyStripeInset(m, 45, 0, 3840); got != 574 {
			t.Fatalf("offset gradient after restart %d", got)
		}
		dark(true, 452, 534)
		for i := 452; i < 534; i++ {
			px := i
			if !flip {
				px = 3839 - i
			}
			g := byte(27 + 17*(i-452)/81)
			addStripe(m, px, px+1, color.RGBA{0, g, g / 2, 255})
		}
		if got := dollyStripeInset(m, 45, 0, 3840); got != 0 {
			t.Fatalf("shallow green background %d", got)
		}
	}
}
