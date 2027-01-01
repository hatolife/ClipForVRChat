package appcore

import (
	"image"
	"image/color"
	"testing"
)

// Synthetic camera at the measured position of view 3 in the back view,
// with the same lens proportion, without depending on a saved photo.
func markerFixture(size image.Point, d dollyLens, housing, ring bool) *image.RGBA {
	im := stripeFrame(size.X, size.Y, color.RGBA{64, 58, 52, 255})
	r := d.radius
	for y := -4 * r; y <= 3*r; y++ {
		for x := -3 * r; x <= 3*r; x++ {
			if housing {
				im.SetRGBA(d.x+x, d.y+y, color.RGBA{0, 58, 34, 255})
			}
			if ring && 100*(x*x+y*y) >= 60*r*r && x*x+y*y <= r*r {
				im.SetRGBA(d.x+x, d.y+y, color.RGBA{28, 122, 217, 255})
			}
		}
	}
	return im
}

func markerViews() []CameraViewConfig {
	v := defaultCameraViews()
	v[0].Pose.Position.Z = 1.5
	return v
}

func TestDollyLensProjection(t *testing.T) {
	v := markerViews()
	size := image.Pt(3840, 2160)
	for _, tc := range []struct {
		i, j int
		zoom float64
		want dollyLens
	}{
		{1, 2, 45, dollyLens{2640, 1215, 23, true}},
		{2, 1, 45, dollyLens{1107, 944, 23, true}},
		{1, 2, 35, dollyLens{2480, 1185, 18, true}},
		{1, 2, 60, dollyLens{2880, 1260, 30, true}},
	} {
		got, ok := projectDollyLens(size, v[tc.i], v[tc.j], tc.zoom, true)
		if !ok || got != tc.want {
			t.Fatalf("level view got %v, want %v", got, tc.want)
		}
	}
	tilted, ok := projectDollyLens(size, v[1], v[2], 45, false)
	if !ok || tilted.y != 703 {
		t.Fatalf("tilt %+v", tilted)
	}
	behind := v[2]
	behind.Pose.Position.Z = -3
	other := v[2]
	other.CoordinateSpace = "world"
	for _, obj := range []CameraViewConfig{v[1], behind, other} {
		if _, ok := projectDollyLens(size, v[1], obj, 45, true); ok {
			t.Fatal("camera not in the same frustum")
		}
	}
}

func TestDollyLensRequiresActiveCameraAtObservedPosition(t *testing.T) {
	v := markerViews()
	size := image.Pt(960, 540)
	route := dollyRoute{v, []string{"front", "back", "diagonal"}}
	d, ok := projectDollyLens(size, v[1], v[2], 45, true)
	if !ok {
		t.Fatal("missing lens")
	}
	for _, tc := range []struct {
		name       string
		body, ring bool
		dx         int
		want       int
	}{
		{"both", true, true, 0, 1},
		{"ordinary green", true, false, 0, 0},
		{"cyan detail", false, true, 0, 0},
		{"similar object elsewhere", true, true, 130, 0},
		{"clear", false, false, 0, 0},
	} {
		shape := d
		shape.x += tc.dx
		im := markerFixture(size, shape, tc.body, tc.ring)
		got := route.markers(im, "back", 45, image.Rectangle{})
		if len(got) != tc.want {
			t.Fatalf("%s: %v", tc.name, got)
		}
		absent := dollyRoute{v, route.ids[:2]}
		if n := len(absent.markers(im, "back", 45, image.Rectangle{})); n != 0 {
			t.Fatal("camera not in current pass")
		}
	}
	im := markerFixture(size, d, true, true)
	full := image.NewRGBA(image.Rect(0, 0, 1040, 700))
	sub := full.SubImage(image.Rectangle{Min: image.Pt(23, 54), Max: image.Pt(23, 54).Add(size)}).(*image.RGBA)
	for y := range size.Y {
		copy(sub.Pix[y*sub.Stride:y*sub.Stride+size.X*4], im.Pix[y*im.Stride:])
	}
	if !d.visible(sub) {
		t.Fatal("lens in nonzero origin")
	}
}
