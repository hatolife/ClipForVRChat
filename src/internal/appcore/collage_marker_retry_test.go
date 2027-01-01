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
	"testing/synctest"
	"time"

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

func TestDollyMarkerBehindInteriorBand(t *testing.T) {
	shot, plan, images, clean := markerScene(t)
	// A lens wholly covered by a camera up against this sender. At 960px
	// the expected live lens is at x=660 and the two normal bands at
	// x=106 and x=854. A third gradient alone is insufficient.
	src := stripeFrame(960, 540, color.RGBA{64, 58, 52, 255})
	addGradient := func(x int) {
		for i := range 52 {
			g := byte(18 + min(i, 51-i)*2)
			addStripe(src, x+i, x+i+1, color.RGBA{0, g, g / 2, 255})
		}
	}
	addGradient(650)
	images[1] = src
	if len(shot.markerExposures(plan, images)) != 0 {
		t.Fatal("unrelated green with no outer bands")
	}
	for _, x := range []int{85, 830} {
		addStripe(src, x, x+45, color.RGBA{0, 65, 38, 255})
	}
	addStripe(src, 650, 702, color.RGBA{0, 65, 38, 255})
	if len(shot.markerExposures(plan, images)) != 0 {
		t.Fatal("flat green object")
	}
	addGradient(650)
	jobs := shot.markerExposures(plan, images)
	if len(jobs) != 1 || !jobs[0].innerBand {
		t.Fatal("covered camera missed", len(jobs))
	}
	if jobs[0].clean(plan, images, markerSamples(src, src, 190)) != nil {
		t.Fatal("accepted a remaining band")
	}
	corrected := stripeFrame(960, 540, color.RGBA{64, 58, 52, 255})
	for _, x := range []int{85, 830} {
		addStripe(corrected, x, x+45, color.RGBA{0, 65, 38, 255})
	}
	if jobs[0].clean(plan, images, markerSamples(corrected, corrected, 190)) == nil {
		t.Fatal("rejected clean replay")
	}
	for _, keep := range []bool{false, true} {
		shot.keepDollyPose = keep
		pos := shot.Views[1].Pose.Position
		calls := 0
		_, err := shot.readIsolated(jobs[0], 150, func(path string, indices []int, _ int64) (dollySamples, error) {
			calls++
			data, err := os.ReadFile(path)
			var points []dollyPoint
			if err != nil || json.Unmarshal(data, &points) != nil || len(points) != 6 {
				t.Fatal(err)
			}
			z := pos.Z
			if !keep {
				z += .105
			}
			if !slices.Equal(indices, []int{1}) || points[2].Position.Z != z || points[2].Position.Y != pos.Y {
				t.Fatal("wrong exposure", points[2].Position)
			}
			return markerSamples(clean, clean, 190), nil
		})
		if err != nil || calls != 1 || shot.Views[1].Pose.Position != pos {
			t.Fatal("changed original settings", err)
		}
	}
	// Both edges still match, but a gradient elsewhere has no camera.
	addStripe(src, 650, 702, color.RGBA{64, 58, 52, 255})
	addGradient(232)
	if len(shot.markerExposures(plan, images)) != 0 {
		t.Fatal("unrelated gradient away from the other cameras")
	}
	// A small head turn can shift the band away from either lens.
	// A gradient on an unrelated object must not shift the camera.
	for _, index := range []int{0, 2} {
		d, ok := projectDollyLens(src.Rect.Size(), shot.Views[1], shot.Views[index], 45, true)
		if !ok {
			t.Fatal("missing projection")
		}
		example := markerFixture(src.Rect.Size(), d, true, true)
		for y := d.area().Min.Y; y < d.area().Max.Y; y++ {
			for x := d.area().Min.X; x < d.area().Max.X; x++ {
				src.SetRGBA(x, y, example.RGBAAt(x, y))
			}
		}
	}
	jobs = shot.markerExposures(plan, images)
	if len(jobs) != 1 || len(jobs[0].lenses) != 2 || jobs[0].innerBand {
		t.Fatal("unrelated gradient on the outside")
	}
	// The inner obstruction can lie outside both markers, with the
	// same broad highlight as the two outer edges. Both sides were
	// observed when the player changed their direction.
	for _, x := range []int{232, 370, 731} {
		for j := range 52 {
			g := byte(min(66, 14+min(j, 51-j)*6))
			addStripe(src, x+j, x+j+1, color.RGBA{0, g, g / 2, 255})
		}
		jobs = shot.markerExposures(plan, images)
		if len(jobs) != 1 || !jobs[0].innerBand {
			t.Fatalf("missed matching band at %d", x)
		}
		addStripe(src, x, x+52, color.RGBA{64, 58, 52, 255})
	}
	addGradient(528)
	jobs = shot.markerExposures(plan, images)
	if len(jobs) != 1 || !jobs[0].innerBand {
		t.Fatal("missed band between two cameras")
	}
}

func TestDollyMarkerOccludedFrontCamera(t *testing.T) {
	shot, plan, images, _ := markerScene(t)
	size := image.Pt(960, 540)
	lens, ok := projectDollyLens(size, shot.Views[1], shot.Views[0], 45, true)
	if !ok || lens.radius != 5 {
		t.Fatal(lens)
	}
	// The user is in front of a camera. Its top is just above their hat.
	// A background patch would replace the hat as well as the camera.
	frame := func(dx, center, half, height int, c color.RGBA) *image.RGBA {
		src := stripeFrame(size.X, size.Y, color.RGBA{4, 3, 3, 255})
		for y := lens.y - center; y < lens.y-center+height; y++ {
			for x := lens.x + dx - half; x <= lens.x+dx+half; x++ {
				src.SetRGBA(x, y, c)
			}
		}
		return src
	}
	green := color.RGBA{3, 82, 49, 255}
	for _, invalid := range []*image.RGBA{
		frame(7, 20, 1, 7, green), frame(0, 15, 1, 8, green),
		frame(0, 20, 5, 7, green), frame(0, 20, 1, 2, green),
		frame(0, 40, 1, 39, green), frame(0, 20, 1, 7, color.RGBA{4, 180, 2, 255}),
	} {
		images[1] = invalid
		if jobs := shot.markerExposures(plan, images); len(jobs) != 0 {
			t.Fatal("unrelated detail triggered retake", jobs)
		}
	}
	clean := frame(0, 0, 0, 0, green)
	marked := frame(0, 20, 1, 7, green)
	images[1] = marked
	jobs := shot.markerExposures(plan, images)
	if len(jobs) != 1 || len(jobs[0].lenses) != 1 || jobs[0].lenses[0] != lens {
		t.Fatal("missed camera top", jobs)
	}
	job := jobs[0]
	if job.canUseBackground(marked, nil, nil) || job.fromBackground(marked, clean, clean) != nil {
		t.Fatal("would overwrite occluding subject")
	}
	if job.clean(plan, images, markerSamples(clean, marked, 200)) != nil {
		t.Fatal("camera top remained in second read")
	}
	if job.clean(plan, images, markerSamples(clean, clean, 200)) != clean {
		t.Fatal("missed clear shot")
	}
}

func TestFastMarkerStopRequiresPhysicalMotionAndBothReplies(t *testing.T) {
	var echo, confirmed bool
	seq := uint64(10)
	now := time.Now()
	var pose CameraPoseConfig
	f := CameraFeedback{
		Sequence:                func() uint64 { return seq },
		Pose:                    func() (CameraPoseConfig, time.Time, uint64) { return pose, now, seq },
		DollyStoppedSince:       func(time.Time) bool { return echo },
		DollyStopConfirmedSince: func(start time.Time) bool { return confirmed && !now.Before(start) },
	}
	before := f.beforeMarkerStop()
	if before.sent.IsZero() {
		t.Fatal("initial position missing")
	}
	echo = true
	pose.Position.Y = 1
	now = time.Now()
	if f.markerStopped(before) {
		t.Fatal("one stop echo")
	}
	confirmed = true
	if f.markerStopped(before) {
		t.Fatal("reused pose sequence")
	}
	seq++
	now = before.sent.Add(-time.Millisecond)
	if f.markerStopped(before) {
		t.Fatal("reply before this stop")
	}
	now = time.Now()
	pose.Position.Y = .04
	if f.markerStopped(before) {
		t.Fatal("jitter")
	}
	pose.Position.Y = 1
	if !f.markerStopped(before) {
		t.Fatal("missing verified early stop")
	}
	now = now.Add(-3 * time.Second)
	if !f.beforeMarkerStop().sent.IsZero() {
		t.Fatal("old position accepted")
	}
	if (CameraFeedback{}).markerStopped(before) {
		t.Fatal("missing feedback")
	}
}

func TestFastMarkerStopRechecksLateEvidenceWithinNormalBudget(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		motion, stop, cancel, want time.Duration
	}{
		{"early", 20, 10, 0, 60},
		{"late pose", 62, 20, 0, 65},
		{"late confirmation", 40, 93, 0, 95},
		{"missing confirmation", 40, 250, 0, 200},
		{"missing movement", 250, 70, 0, 200},
		{"cancel while waiting", 142, 60, 83, 83},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				start := time.Now()
				if tc.cancel != 0 {
					time.AfterFunc(tc.cancel*time.Millisecond, cancel)
				}
				f := CameraFeedback{
					Sequence: func() uint64 { return 1 },
					Pose: func() (CameraPoseConfig, time.Time, uint64) {
						if time.Since(start) < tc.motion*time.Millisecond {
							return CameraPoseConfig{}, start, 1
						}
						return CameraPoseConfig{Position: CameraVector3Config{X: 1}}, time.Now(), 2
					},
					DollyStopConfirmedSince: func(at time.Time) bool { return at == start && time.Since(at) >= tc.stop*time.Millisecond },
				}
				o := dollyReload{fast: true, marker: &f}
				err := o.waitForStop(ctx, f.beforeMarkerStop())
				if (tc.cancel == 0 && err != nil) || (tc.cancel != 0 && !errors.Is(err, context.Canceled)) || time.Since(start) != tc.want*time.Millisecond {
					t.Fatalf("elapsed=%s, want %dms, err=%v", time.Since(start), tc.want, err)
				}
			})
		})
	}
}

func TestDollyReloadStopKeepsOtherWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, tc := range []struct {
			opts dollyReload
			want time.Duration
		}{
			{dollyReload{}, 200 * time.Millisecond},
			{dollyReload{fast: true}, fastDollyStop},
			{dollyReload{fast: true, marker: &CameraFeedback{}}, 200 * time.Millisecond},
		} {
			begin := time.Now()
			if err := tc.opts.waitForStop(context.Background(), cameraMove{}); err != nil || time.Since(begin) != tc.want {
				t.Fatalf("elapsed=%s want=%s err=%v", time.Since(begin), tc.want, err)
			}
		}
	})
}
