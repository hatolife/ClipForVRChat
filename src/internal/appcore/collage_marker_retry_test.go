package appcore

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/hatolife/ClipForVRChat/internal/collage"
)

func markerScene(t *testing.T) (*DollyShot, *collage.Plan, []image.Image, *image.RGBA) {
	t.Helper()
	ids := []string{"front", "back", "diagonal"}
	layout := collage.Layout{Width: 1024, Height: 576, Cuts: []collage.Cut{
		{Position: .6, Width: 4, Color: "#ffffff"},
		{Path: "1", Horizontal: true, Position: .5, Width: 4, Color: "#ffffff"},
	}, Panels: []collage.Panel{
		{Path: "0", View: ids[0], Zoom: 1},
		{Path: "10", View: ids[1], Zoom: 1},
		{Path: "11", View: ids[2], Zoom: 1},
	}}
	plan, err := layout.Compile()
	if err != nil {
		t.Fatal(err)
	}
	v := markerViews()
	size := image.Pt(960, 540)
	d, ok := projectDollyLens(size, v[1], v[2], 45, true)
	if !ok {
		t.Fatal("projection")
	}
	marked := markerFixture(size, d, true, true)
	clean := markerFixture(size, d, false, false)
	shot := &DollyShot{Plan: PlanFixedDolly(ids), Views: v, FirstPath: filepath.Join(t.TempDir(), "original.json")}
	return shot, plan, []image.Image{clean, marked, clean}, clean
}

func markerSamples(a, b image.Image, end int64) dollySamples {
	return dollySamples{first: []image.Image{a}, second: []image.Image{b}, end: end}
}

func TestDollyMarkerRetakeUsesSameSenderAndCleansUp(t *testing.T) {
	shot, plan, images, clean := markerScene(t)
	before := markerViews()
	shot.Feedback = "暗転検出　枠3は再受信で回復"
	original := images[1]
	var temp string
	read := func(path string, indices []int, after int64) (dollySamples, error) {
		if !slices.Equal(indices, []int{1}) || after != 144 || path == shot.FirstPath || filepath.Dir(path) != filepath.Dir(shot.FirstPath) || temp != "" {
			t.Fatal(indices, after, path)
		}
		temp = path
		data, err := os.ReadFile(path)
		var pts []dollyPoint
		if err != nil || json.Unmarshal(data, &pts) != nil || len(pts) != 6 {
			t.Fatal("invalid temporary path", err)
		}
		for j, p := range pts {
			if p.PathIndex != j/2 || p != pts[j/2*2] {
				t.Fatal("path must stay still")
			}
			if p.PathIndex == 1 {
				if p.Position != dollyVector(before[1].Pose.Position) || p.Rotation.X != 0 || p.Rotation.Z != 0 || p.Rotation.Y != before[1].Pose.Rotation.Y || p.Zoom != 45 {
					t.Fatal("target moved or optics changed", p)
				}
			} else if p.Position.Y > before[1].Pose.Position.Y-5 {
				t.Fatal("other lens still in shot", p)
			}
		}
		return markerSamples(clean, clean, 188), nil
	}
	end, err := shot.clearMarkers(t.Context(), plan, images, 144, read, "")
	if err != nil || end != 188 || temp == "" || !reflect.DeepEqual(shot.Views, before) || images[1] == original || !slices.Equal(images, []image.Image{clean, clean, clean}) {
		t.Fatal(err, end, temp)
	}
	if _, err := os.Stat(temp); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("temporary path left behind", err)
	}
	if !strings.HasPrefix(shot.Feedback, "暗転検出") || !strings.Contains(shot.Feedback, "枠2はカメラ") {
		t.Fatal(shot.Feedback)
	}
	if jobs := shot.markerExposures(plan, images); len(jobs) != 0 {
		t.Fatal("clean image still triggers a correction")
	}
}

func TestDollyMarkerRejectsUnconfirmedFrames(t *testing.T) {
	shot, plan, images, clean := markerScene(t)
	original := images[1]
	black := stripeFrame(960, 540, color.RGBA{A: 255})
	other := stripeFrame(960, 540, color.RGBA{205, 201, 200, 255})
	for _, tc := range []struct {
		name    string
		samples dollySamples
		err     error
	}{
		{"read failed", markerSamples(clean, clean, 170), errors.New("closed")},
		{"stale", markerSamples(clean, clean, 110), nil},
		{"missing", dollySamples{}, nil},
		{"black", markerSamples(black, black, 190), nil},
		{"initial marker", markerSamples(original, clean, 190), nil},
		{"last marker", markerSamples(clean, original, 190), nil},
		{"unstable", markerSamples(other, clean, 190), nil},
		{"unrelated", markerSamples(other, other, 190), nil},
		{"missing first", markerSamples(nil, clean, 190), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			shot.Feedback = ""
			var path string
			end, err := shot.clearMarkers(t.Context(), plan, images, 110, func(p string, _ []int, _ int64) (dollySamples, error) { path = p; return tc.samples, tc.err }, "")
			if err != nil || end != 110 || images[1] != original || !strings.Contains(shot.Feedback, "元の画像を維持") || path == "" {
				t.Fatalf("retained end=%d err=%v feedback=%s", end, err, shot.Feedback)
			}
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("failed path left behind")
			}
		})
	}
}

func TestDollyMarkerSkipsRetainedAndCancels(t *testing.T) {
	shot, plan, images, clean := markerScene(t)
	original := images[1]
	shot.retained = []int{1}
	read := func(string, []int, int64) (dollySamples, error) {
		t.Fatal("unexpected read")
		return dollySamples{}, nil
	}
	if end, err := shot.clearMarkers(t.Context(), plan, images, 101, read, ""); err != nil || end != 101 || images[1] != original || shot.Feedback != "" {
		t.Fatal(end, err)
	}
	shot.retained = nil
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	end, err := shot.clearMarkers(ctx, plan, images, 101, func(string, []int, int64) (dollySamples, error) {
		cancel()
		return markerSamples(clean, clean, 150), nil
	}, "")
	if !errors.Is(err, context.Canceled) || end != 101 || images[1] != original {
		t.Fatal(err, end)
	}
}

func TestDollyMarkerCorrectedSenderAndDuplicatePanel(t *testing.T) {
	shot, plan, images, clean := markerScene(t)
	shot.Plan = PlanFixedDolly([]string{"back", "back", "diagonal"})
	images[0] = images[1]
	shot.rememberRoute(dollyRoute{shot.Views, []string{"diagonal", "back"}}, []int{1})
	var calls int
	end, err := shot.clearMarkers(t.Context(), plan, images, 109, func(_ string, indices []int, _ int64) (dollySamples, error) {
		calls++
		if !slices.Equal(indices, []int{2}) {
			t.Fatal("incorrect spare", indices)
		}
		return markerSamples(clean, clean, 180), nil
	}, "")
	if err != nil || end != 180 || calls != 1 || !slices.Equal(images, []image.Image{clean, clean, clean}) {
		t.Fatal(end, calls, err)
	}
}

func TestDollyMarkerRefreshKeepsValidExposures(t *testing.T) {
	_, plan, images, clean := markerScene(t)
	if !validMarkerRefresh(plan, images, []image.Image{clean, clean, clean}) {
		t.Fatal("rejected warm set")
	}
	if validMarkerRefresh(plan, images, images[:2]) {
		t.Fatal("accepted incomplete set")
	}
	for _, bad := range []image.Image{nil, stripeFrame(960, 540, color.RGBA{A: 255}), stripeFrame(960, 540, color.RGBA{255, 255, 255, 255})} {
		if validMarkerRefresh(plan, images, []image.Image{clean, bad, clean}) {
			t.Fatal("replaced a valid panel")
		}
	}
}

func TestDollyMarkerIsolatedLookingDown(t *testing.T) {
	v := markerViews()
	v[1].Pose.Rotation.X = 86
	route := dollyRoute{v, []string{"front", "back", "diagonal"}}
	isolated, index := route.isolate("back", false)
	if index != 1 || isolated[index].Pose != v[1].Pose {
		t.Fatal("target changed")
	}
	for _, i := range []int{0, 2} {
		if _, visible := projectDollyLens(image.Pt(960, 540), isolated[1], isolated[i], 45, false); visible {
			t.Fatal("unused lens in downward view")
		}
	}
}
