package appcore

import (
	"image"
	"image/color"
	"image/draw"
	"slices"
	"strings"
	"testing"

	"github.com/hatolife/ClipForVRChat/internal/collage"
)

var (
	night      = color.RGBA{3, 4, 5, 255}
	modelGreen = color.RGBA{4, 71, 42, 255}
	lensBlue   = color.RGBA{58, 159, 244, 255}
)

func idleTestSource(bg color.RGBA) *image.RGBA {
	full := stripeFrame(1030, 580, bg)
	return full.SubImage(image.Rect(39, 18, 999, 558)).(*image.RGBA)
}

// Late frames on a stopped path have a smaller hollow rim. An occluding
// mirror can cut off the pilot and the upper part of one of the housings.
func paintIdleCamera(src *image.RGBA, x, y int, pilot bool) {
	top := -8
	if pilot {
		top = -24
	}
	for j := top; j <= 20; j++ {
		for i := -24; i <= 24; i++ {
			q := i*i + j*j
			c := modelGreen
			if q < 36 {
				c = night
			}
			if q >= 4 && q <= 16 {
				c = lensBlue
			}
			src.SetRGBA(x+i, y+j, c)
		}
	}
	if pilot {
		src.SetRGBA(x, y-9, lensBlue)
	}
}

func idleCluster(src *image.RGBA) {
	paintIdleCamera(src, 364, 215, true)
	paintIdleCamera(src, 492, 233, true)
	paintIdleCamera(src, 446, 351, false)
}

func TestDollyIdleLensClusterPreservesForegroundAndBuffer(t *testing.T) {
	shot, plan, imgs, _ := markerScene(t)
	src := idleTestSource(night)
	idleCluster(src)
	face := color.RGBA{153, 116, 109, 255}
	clothing := color.RGBA{61, 145, 82, 255}
	// Overlap the left side of the camera. Keep fine foreground pixels
	// inside the housing, and a star between its thin parts.
	draw.Draw(src, image.Rect(311, 188, 348, 240), image.NewUniform(face), image.Point{}, draw.Src)
	src.SetRGBA(361, 232, clothing)
	src.SetRGBA(373, 217, color.RGBA{226, 227, 248, 255})
	before := slices.Clone(src.Pix)
	imgs[1] = src
	shot.clearIdleMarkers(plan, imgs, "")
	fixed := imgs[1].(*image.RGBA)
	if fixed == src || !strings.Contains(shot.Feedback, "枠2") || !slices.Equal(before, src.Pix) {
		t.Fatal("missing correction or receiver modified", shot.Feedback)
	}
	for _, p := range []image.Point{{364, 212}, {492, 230}, {446, 348}, {461, 369}, {374, 225}} {
		if c := fixed.RGBAAt(p.X, p.Y); c != night {
			t.Errorf("still visible at %v: %v", p, c)
		}
	}
	for y := src.Rect.Min.Y; y < src.Rect.Max.Y; y++ {
		for x := src.Rect.Min.X; x < src.Rect.Max.X; x++ {
			a, b := src.RGBAAt(x, y), fixed.RGBAAt(x, y)
			if a != b && a != modelGreen && a != lensBlue {
				t.Fatalf("foreground modified at %d,%d: %v -> %v", x, y, a, b)
			}
		}
	}
}

func TestDollyIdleLensRejectsLookalikesAndUnusableBackground(t *testing.T) {
	for _, tc := range []string{"one camera", "missing pilots", "solid circles", "bright scene", "green surroundings", "cyan panel", "retained", "manual sender", "outside crop"} {
		t.Run(tc, func(t *testing.T) {
			shot, plan, imgs, _ := markerScene(t)
			src := idleTestSource(night)
			switch tc {
			case "one camera":
				paintIdleCamera(src, 470, 210, true)
			case "missing pilots":
				idleCluster(src)
				src.SetRGBA(364, 206, modelGreen)
			case "solid circles":
				for _, x := range []int{390, 560} {
					paintIdleCamera(src, x, 215, true)
					draw.Draw(src, image.Rect(x-2, 213, x+3, 218), image.NewUniform(lensBlue), image.Point{}, draw.Src)
				}
			case "bright scene":
				src = idleTestSource(color.RGBA{145, 130, 148, 255})
				idleCluster(src)
			case "green surroundings":
				src = idleTestSource(modelGreen)
				idleCluster(src)
			case "cyan panel":
				src = idleTestSource(lensBlue)
			case "retained":
				idleCluster(src)
				shot.retained = []int{1}
			case "manual sender":
				idleCluster(src)
				shot.FirstPath = ""
			case "outside crop":
				paintIdleCamera(src, 120, 215, true)
				paintIdleCamera(src, 120, 346, true)
				l := collage.Layout{Width: 1024, Height: 576, Cuts: []collage.Cut{{Position: .75, Width: 4, Color: "#ffffff"}}, Panels: []collage.Panel{{Path: "0", View: "front", Zoom: 1}, {Path: "1", View: "back", Zoom: 2}}}
				var err error
				plan, err = l.Compile()
				if err != nil {
					t.Fatal(err)
				}
				shot.Plan = PlanFixedDolly([]string{"front", "back"})
				imgs = imgs[:2]
			}
			imgs[1] = src
			shot.clearIdleMarkers(plan, imgs, "")
			if imgs[1] != src || shot.Feedback != "" {
				t.Fatal("unexpected background substitution", shot.Feedback)
			}
		})
	}
}

func drawMutedTabs(src *image.RGBA, x, y int) {
	for k, b := range []int{y - 110, y - 92} {
		for j := 0; j < 9-k*3; j++ {
			g := uint8(96 - 74*j/(8-3*k))
			for i := -5; i < 5; i++ {
				src.SetRGBA(x+i, b+j, color.RGBA{g - 9, g, g - 15, 255})
			}
		}
	}
}

func TestDollyMutedTabsRequireProjectionAndDarkSurround(t *testing.T) {
	d := dollyLens{400, 282, 20, true}
	for _, what := range []string{"pair", "single", "flat", "bright neighbor", "away"} {
		src := stripeFrame(1050, 720, night).SubImage(image.Rect(39, 18, 999, 680)).(*image.RGBA)
		x, y := d.x+src.Rect.Min.X, d.y+src.Rect.Min.Y
		drawMutedTabs(src, x, y)
		switch what {
		case "single":
			draw.Draw(src, image.Rect(x-6, y-94, x+6, y-84), image.NewUniform(night), image.Point{}, draw.Src)
		case "flat":
			draw.Draw(src, image.Rect(x-5, y-110, x+5, y-101), image.NewUniform(color.RGBA{81, 90, 74, 255}), image.Point{}, draw.Src)
		case "bright neighbor":
			src.SetRGBA(x+7, y-98, color.RGBA{115, 88, 75, 255})
		case "away":
			d.x += 110
		}
		if found := d.tabs(src); (len(found) == 1) != (what == "pair") {
			t.Errorf("%s: %v", what, found)
		}
	}
}

func TestDollyIdleLensRepeatsShareOnlyAcceptedSource(t *testing.T) {
	shot, plan, imgs, _ := markerScene(t)
	shot.Plan = PlanFixedDolly([]string{"front", "back", "back"})
	src := idleTestSource(night)
	idleCluster(src)
	imgs[1], imgs[2] = src, src
	shot.retained = []int{2}
	shot.clearIdleMarkers(plan, imgs, "")
	if imgs[1] != src || imgs[2] != src {
		t.Fatal("one retained duplicate must preserve both")
	}
	shot.retained = nil
	shot.clearIdleMarkers(plan, imgs, "")
	if imgs[1] == src || imgs[2] != imgs[1] {
		t.Fatal("different images on repeated panels")
	}
}
func TestDollyIdleThinHousingAndPilot(t *testing.T) {
	// A wireframe needs its pilot, base and top; it can't borrow evidence
	// from a nearby solid group. The horizontal base is below the rim.
	for _, omit := range []string{"", "base", "pilot", "top"} {
		src := idleTestSource(night)
		x, y := 486, 220
		for j := -4; j <= 4; j++ {
			for i := -4; i <= 4; i++ {
				q := i*i + j*j
				if q >= 4 && q <= 16 {
					src.SetRGBA(x+i, y+j, lensBlue)
				}
			}
		}
		if omit != "pilot" {
			src.SetRGBA(x, y-9, lensBlue)
		}
		if omit != "base" {
			draw.Draw(src, image.Rect(x-24, y+19, x+24, y+20), image.NewUniform(modelGreen), image.Point{}, draw.Src)
		}
		if omit != "top" {
			draw.Draw(src, image.Rect(x-4, y-46, x+2, y-37), image.NewUniform(modelGreen), image.Point{}, draw.Src)
		}
		for _, dx := range []int{-21, 21} {
			draw.Draw(src, image.Rect(x+dx, y-18, x+dx+1, y+19), image.NewUniform(modelGreen), image.Point{}, draw.Src)
		}
		if got := idleCameras(src); (len(got) == 1) != (omit == "") {
			t.Errorf("missing %q: %v", omit, got)
		}
	}
}

func TestDollyIdleTabPositionAndExposure(t *testing.T) {
	shot, plan, imgs, _ := markerScene(t)
	// Keep the same focal ratio as the observed shot at half resolution.
	src := stripeFrame(1920, 1080, night)
	d, ok := projectDollyLens(src.Rect.Size(), shot.Views[0], shot.Views[1], shot.viewZoom("front"), true)
	if !ok || d.radius != 10 {
		t.Fatal(d)
	}
	for _, x := range []int{d.x, d.x - 128} {
		for k, y := range []int{d.y - 55, d.y - 46} {
			for j := 0; j < 5-k; j++ {
				g := uint8(92 - 70*j/(4-k))
				draw.Draw(src, image.Rect(x-2, y+j, x+3, y+j+1), image.NewUniform(color.RGBA{g - 9, g, g - 15, 255}), image.Point{}, draw.Src)
			}
		}
	}
	imgs[0] = src
	shot.clearIdleMarkers(plan, imgs, "")
	dst := imgs[0].(*image.RGBA)
	if dst == src || dst.RGBAAt(d.x, d.y-55) != night || dst.RGBAAt(d.x-128, d.y-55) == night {
		t.Fatal("tabs must stay limited to the projected view")
	}
}

func TestDollyIdleUpperGlowRequiresContinuity(t *testing.T) {
	src := idleTestSource(night)
	lens := idleLens{dollyLens: dollyLens{x: 407, y: 210, radius: 8}, solid: true}
	cx, y := src.Rect.Min.X+lens.x, src.Rect.Min.Y+lens.y-45
	for _, sign := range []int{-1, 1} {
		for dx := 12; dx <= 25; dx++ {
			src.SetRGBA(cx+sign*dx, y, color.RGBA{0, 38, 20, 255})
		}
		src.SetRGBA(cx+sign*27, y, modelGreen)
		lens.glow = lens.upperGlow(src)
		if !lens.coversIdle(src, cx+sign*25, y) || lens.coversIdle(src, cx+sign*27, y) {
			t.Fatalf("incorrect glow boundary: side=%d", sign)
		}
		src.SetRGBA(cx+sign*19, y, night)
		lens.glow = lens.upperGlow(src)
		if lens.coversIdle(src, cx+sign*20, y) {
			t.Fatal("copied across dark gap")
		}
		for dx := 16; dx <= 20; dx++ {
			src.SetRGBA(cx+sign*dx, y+1, modelGreen)
		}
		lens.glow = lens.upperGlow(src)
		if !lens.coversIdle(src, cx+sign*21, y) || lens.coversIdle(src, cx+sign*19, y) {
			t.Fatal("missed glow wrapping around foreground, or crossed its edge")
		}
	}
}

func TestDollyIdleRimConnectedThroughDimCyan(t *testing.T) {
	for _, bridge := range []bool{false, true} {
		src := idleTestSource(night)
		for y := -9; y <= 9; y++ {
			for x := -9; x <= 9; x++ {
				q := x*x + y*y
				if q < 36 || q > 81 {
					continue
				}
				c := lensBlue
				if x == 0 || y == 0 {
					if !bridge {
						continue
					}
					c = color.RGBA{12, 61, 100, 255}
				}
				src.SetRGBA(480+x, 220+y, c)
			}
		}
		rims := idleRims(src)
		if !bridge && len(rims) > 0 || bridge && (len(rims) != 1 || rims[0].x != 480-src.Rect.Min.X || rims[0].radius < 18) {
			t.Fatalf("dim cyan bridge=%t rims=%v", bridge, rims)
		}
	}
}

func TestDollyIdleBrightPanelDoesNotHideOtherLenses(t *testing.T) {
	for _, panel := range []color.RGBA{{60, 155, 184, 255}, lensBlue} {
		shot, plan, imgs, _ := markerScene(t)
		src := idleTestSource(night)
		// The open camera panel can cover a large cyan area in a different
		// part of a stream. Neither erase it nor discard unrelated candidates.
		box := image.Rect(550, 145, 730, 271)
		draw.Draw(src, box, image.NewUniform(panel), image.Point{}, draw.Src)
		draw.Draw(src, image.Rect(550, 145, 559, 271), image.NewUniform(lensBlue), image.Point{}, draw.Src)
		idleCluster(src)
		imgs[1] = src
		shot.clearIdleMarkers(plan, imgs, "")
		dst := imgs[1].(*image.RGBA)
		if dst == src || dst.RGBAAt(492, 230) != night || dst.RGBAAt(446, 348) != night {
			t.Fatal("a large cyan panel hid unrelated camera lenses")
		}
		for y := box.Min.Y; y < box.Max.Y; y++ {
			for x := box.Min.X; x < box.Max.X; x++ {
				if dst.RGBAAt(x, y) != src.RGBAAt(x, y) {
					t.Fatal("camera control panel altered")
				}
			}
		}
	}
}
