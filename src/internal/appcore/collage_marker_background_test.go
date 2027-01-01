package appcore

import (
	"encoding/json"
	"image"
	"image/color"
	"os"
	"slices"
	"strings"
	"testing"
)

func markerOnWall(size image.Point, d dollyLens) *image.RGBA {
	src := markerFixture(size, d, true, true)
	for y := 0; y < size.Y; y++ {
		for x := 0; x < size.X; x++ {
			if src.RGBAAt(x, y).R == 64 {
				src.SetRGBA(x, y, color.RGBA{4, 3, 2, 255})
			}
		}
	}
	return src
}

func TestDollyMarkerBackgroundOnePassForBothViews(t *testing.T) {
	shot, plan, images, _ := markerScene(t)
	before := slices.Clone(shot.Views)
	size := image.Pt(960, 540)
	d, _ := projectDollyLens(size, shot.Views[1], shot.Views[2], 45, true)
	e, _ := projectDollyLens(size, shot.Views[2], shot.Views[1], 45, true)
	marked := markerOnWall(size, d)
	star := image.Pt(d.x-4*d.radius, d.y-4*d.radius)
	marked.SetRGBA(star.X, star.Y, color.RGBA{29, 27, 21, 255})
	images[1], images[2] = marked, markerOnWall(size, e)
	main := images[0]
	a := stripeFrame(size.X, size.Y, color.RGBA{5, 4, 3, 255})
	b := stripeFrame(size.X, size.Y, color.RGBA{3, 2, 1, 255})
	// A moving subject away from the markers must stay in its first frame.
	a.SetRGBA(480, 270, color.RGBA{250, 10, 5, 255})
	calls := 0
	var tmp string
	end, err := shot.clearMarkers(t.Context(), plan, images, 100, func(path string, panels []int, after int64) (dollySamples, error) {
		calls++
		if after != 100 || !slices.Equal(panels, []int{1, 2}) {
			t.Fatalf("unexpected reads %d %v", after, panels)
		}
		tmp = path
		data, err := os.ReadFile(path)
		var pts []dollyPoint
		if err != nil || json.Unmarshal(data, &pts) != nil || len(pts) != 6 {
			t.Fatal("missing path", err)
		}
		if pts[0].Position != dollyVector(before[0].Pose.Position) || pts[2].Position.X != before[1].Pose.Position.X+.46 || pts[4].Position == dollyVector(before[2].Pose.Position) {
			t.Fatal("incorrect background positions")
		}
		pair := []image.Image{a, b}
		return dollySamples{first: pair, second: pair, end: 170}, nil
	}, "")
	if err != nil || end != 170 || calls != 1 || images[0] != main || images[1] == marked || !strings.Contains(shot.Feedback, "別撮りの背景") {
		t.Fatal(end, err, calls, shot.Feedback)
	}
	if _, err := os.Stat(tmp); !os.IsNotExist(err) {
		t.Fatal("temporary background route left behind")
	}
	if !d.visible(marked) || d.visible(images[1].(*image.RGBA)) || e.visible(images[2].(*image.RGBA)) {
		t.Fatal("missed lens or modified the source")
	}
	if images[1].At(d.x, d.y) != a.At(d.x, d.y) || images[2].At(e.x, e.y) != b.At(e.x, e.y) {
		t.Fatal("wrong sender")
	}
	if images[1].At(star.X, star.Y) != marked.At(star.X, star.Y) {
		t.Fatal("star overwritten")
	}
	for y := range size.Y {
		for x := range size.X {
			if !d.covers(x, y, marked.RGBAAt(x, y)) && images[1].At(x, y) != marked.At(x, y) {
				t.Fatal("changed original", x, y)
			}
		}
	}
	for i, v := range before {
		if shot.Views[i].Pose != v.Pose {
			t.Fatal("changed configured pose")
		}
	}
}

func TestDollyMarkerBackgroundRejectsSubjectsAndMismatches(t *testing.T) {
	d := dollyLens{180, 110, 6, true}
	size := image.Pt(380, 220)
	job := markerExposure{lenses: []dollyLens{d}}
	for _, name := range []string{"border", "text", "seam", "movement", "blackout", "missing", "same lens", "wrong size", "offscreen"} {
		t.Run(name, func(t *testing.T) {
			src := markerOnWall(size, d)
			a := stripeFrame(size.X, size.Y, color.RGBA{4, 3, 2, 255})
			b := stripeFrame(size.X, size.Y, color.RGBA{4, 3, 2, 255})
			switch name {
			case "border":
				src.SetRGBA(d.area().Min.X-1, d.y, color.RGBA{150, 100, 90, 255})
			case "text":
				src.SetRGBA(d.x+2*d.radius, d.y, color.RGBA{225, 225, 225, 255})
			case "seam":
				a = stripeFrame(size.X, size.Y, color.RGBA{15, 14, 13, 255})
				b = a
			case "movement":
				b = stripeFrame(size.X, size.Y, color.RGBA{10, 9, 8, 255})
			case "blackout":
				src = markerOnWall(size, d)
				for j := range src.Pix {
					if src.Pix[j] == 4 || src.Pix[j] == 3 || src.Pix[j] == 2 {
						src.Pix[j] = 35
					}
				}
				a = stripeFrame(size.X, size.Y, color.RGBA{A: 255})
				b = a
			case "missing":
				a = nil
			case "same lens":
				b = src
			case "wrong size":
				b = image.NewRGBA(image.Rect(0, 0, 40, 40))
			case "offscreen":
				src = src.SubImage(image.Rect(0, 0, d.x, 150)).(*image.RGBA)
				a = src
				b = src
			}
			if job.fromBackground(src, a, b) != nil {
				t.Fatal("unexpected repair")
			}
		})
	}
}

func TestDollyMarkerSmallerLingeringRing(t *testing.T) {
	size := image.Pt(960, 540)
	active := dollyLens{630, 300, 12, true}
	old := active
	old.x -= 6 * active.radius
	old.y += active.radius
	src := markerOnWall(size, active)
	left := markerOnWall(size, old)
	for y := old.y - 4*old.radius; y <= old.y+3*old.radius; y++ {
		for x := old.x - 3*old.radius; x <= old.x+3*old.radius; x++ {
			px := left.RGBAAt(x, y)
			dist := (x-old.x)*(x-old.x) + (y-old.y)*(y-old.y)
			if px.B > 100 {
				px = color.RGBA{0, 58, 34, 255}
			}
			if dist >= 16 && dist <= 36 {
				px = color.RGBA{28, 122, 217, 255}
			}
			src.SetRGBA(x, y, px)
		}
	}
	if got := active.nearby(src); len(got) != 1 || got[0] != old {
		t.Fatalf("small ring %v", got)
	}
	job := markerExposure{lenses: []dollyLens{active, old}}
	donor := stripeFrame(size.X, size.Y, color.RGBA{3, 2, 1, 255})
	out := job.fromBackground(src, donor, donor)
	if out == nil || active.visible(out) || old.visible(out) {
		t.Fatal("overlapping camera bounds")
	}
	for y := -4; y <= 4; y++ {
		for x := -4; x <= 4; x++ {
			src.SetRGBA(old.x+x, old.y+y, color.RGBA{28, 122, 217, 255})
		}
	}
	if found := active.nearby(src); len(found) != 0 {
		t.Fatal("solid blue patch", found)
	}
}

func TestDollyMarkerOverlappingLensRims(t *testing.T) {
	// The small lens sits close enough for the bright ring of the
	// active lens to fall inside its surrounding area.
	size := image.Pt(1280, 720)
	active := dollyLens{220, 200, 23, true}
	old := dollyLens{280, 207, 23, true}
	im := markerOnWall(size, active)
	for j := -10; j <= 10; j++ {
		for i := -10; i <= 10; i++ {
			q := i*i + j*j
			if q >= 64 && q <= 100 {
				im.SetRGBA(old.x+i, old.y+j, color.RGBA{28, 122, 217, 255})
			}
		}
	}
	if old.visible(im) {
		t.Fatal("test needs overlapping cyan rings")
	}
	if got := active.nearby(im); !slices.Equal(got, []dollyLens{old}) {
		t.Fatal("small lens next to active one", got)
	}
	job := markerExposure{lenses: []dollyLens{active, old}}
	clean := stripeFrame(size.X, size.Y, color.RGBA{3, 2, 1, 255})
	out := job.fromBackground(im, clean, clean)
	if out == nil || out.RGBAAt(old.x, old.y-9) != clean.RGBAAt(old.x, old.y-9) {
		t.Fatal("small lens remains")
	}
	// A neighbouring blue decoration that extends beyond the known
	// lens must still disqualify the candidate.
	for y := -14; y <= 14; y++ {
		for x := 40; x <= 57; x++ {
			im.SetRGBA(old.x+x, old.y+y, color.RGBA{28, 122, 217, 255})
		}
	}
	if got := active.nearby(im); len(got) != 0 {
		t.Fatal("unrelated blue object", got)
	}
}
