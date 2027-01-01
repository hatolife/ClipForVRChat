package appcore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/collage"
)

func TestDollyZoomTransition(t *testing.T) {
	shot, _, _ := fixedFixture(t, "aabcdef")
	if shot.zoomChange().read != nil {
		t.Fatal("no feedback")
	}
	from, to := 145., 53.
	value, at, seq := from, time.Now(), uint64(9)
	shot.ReadZoom = func() (float64, time.Time, uint64) { return value, at, seq }
	shot.Views[0].Zoom = &from
	shot.Views[4].Zoom = &from
	if z := shot.zoomChange(); z.read != nil || z.unconfirmed {
		t.Fatal("unchanged zoom must not wait for a reply")
	}
	shot.Views[4].Zoom = &to
	value = to
	if z := shot.zoomChange(); z.read != nil || !z.unconfirmed {
		t.Fatal("different starting value")
	}
	value, at = 144.99998, time.Now().Add(-2*CollagePathDuration)
	if z := shot.zoomChange(); z.read != nil || !z.unconfirmed {
		t.Fatal("stale starting value")
	}
	at = time.Now()
	z := shot.zoomChange()
	if z.read == nil || z.before != 9 || z.target != 53 || z.unconfirmed {
		t.Fatal("wrong sender or transition", z)
	}
	shot.Views[4].Zoom = nil
	if shot.zoomChange().target != 45 {
		t.Fatal("default zoom differs from the generated route")
	}
	// Reproduce a matching pose but late lens update. Neither the cached
	// value nor a fresh intermediate value should release the wait.
	played := time.Now().Add(-500 * time.Millisecond)
	reply := time.Now().Add(30 * time.Millisecond)
	shot.ReadZoom = nil
	z.read = func() (float64, time.Time, uint64) {
		now := time.Now()
		if now.Before(reply) {
			return 94, played.Add(150 * time.Millisecond), 10
		}
		return 52.999996, reply, 11
	}
	if err := z.settle(t.Context(), played, ""); err != nil || time.Since(reply) < 64*time.Millisecond {
		t.Fatalf("did not wait for the frame after the lens reply: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := z.settle(ctx, played, ""); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	played = time.Now().Add(-time.Second)
	z.read = func() (float64, time.Time, uint64) { return value, at, seq }
	at = played
	if err := z.settle(t.Context(), played, ""); err != nil {
		t.Fatal("same-tick cached sample mistaken for a conflicting response", err)
	}
	seq++
	if err := z.settle(t.Context(), played, ""); err == nil || !strings.Contains(err.Error(), "ズーム") {
		t.Fatal("published a conflicting lens response", err)
	}
	at = time.Now().Add(time.Second)
	if err := z.settle(t.Context(), played, ""); err != nil {
		t.Fatal("future timestamp used", err)
	}
	reads := 0
	z.read = func() (float64, time.Time, uint64) {
		reads++
		if reads == 1 {
			return to, time.Now(), 11
		}
		return from, time.Now(), 12
	}
	if err := z.settle(t.Context(), played, ""); err == nil || reads != 2 {
		t.Fatal("lens changed while rendering", err, reads)
	}
}

func TestDollyWaitForFirstViewFromParking(t *testing.T) {
	shot, _, _ := fixedFixture(t, "ab")
	view := shot.Views[0]
	played := time.Now().Add(-350 * time.Millisecond)
	var samples int
	var start time.Time
	feedback := func() (CameraPoseConfig, time.Time, uint64) {
		samples++
		current := view.Pose
		// After returning from 100 m below the camera reports intermediate
		// positions, even with smooth movement off.
		if samples == 12 {
			current.Position.Y -= .2
		} else {
			current.Position.Y -= 100 / float64(uint(1)<<min(samples, 16))
		}
		return current, start, uint64(samples)
	}
	shot.Camera.Pose = feedback
	start = played.Add(-time.Millisecond)
	if err := shot.waitMain(t.Context(), view.ID, played, ""); err != nil || samples != 1 {
		t.Fatal("previous move blocked the first shot", err, samples)
	}
	samples = 0
	start = played.Add(time.Millisecond)
	if err := shot.waitMain(t.Context(), view.ID, played, ""); err != nil || samples < 14 {
		t.Fatal("first frame taken during return from parking", err, samples)
	}
	samples = 0
	if err := shot.waitMain(t.Context(), view.ID, played.Add(-3*time.Second), ""); !errors.Is(err, ErrDollyMoved) {
		t.Fatal("a known incorrect position must not be used", err)
	}
	// Keep the evidence from the original command while allowing the
	// rewind time to bring the body back into place.
	samples = 0
	shot.AttemptStartedAt = played
	if err := shot.waitMain(t.Context(), view.ID, played.Add(-3*time.Second), ""); err != nil || samples < 14 {
		t.Fatal("new attempt inherited an expired deadline", err, samples)
	}
	shot.AttemptStartedAt = time.Time{}
	shot.Views[0].CoordinateSpace = "player_local"
	samples = 0
	if err := shot.waitMain(t.Context(), view.ID, played, ""); err != nil || samples != 0 {
		t.Fatal("local route compared against world response", err, samples)
	}
	shot.Views[0].CoordinateSpace = "world"
	ctx, cancel := context.WithCancel(t.Context())
	shot.Camera.Pose = func() (CameraPoseConfig, time.Time, uint64) {
		cancel()
		return feedback()
	}
	if err := shot.waitMain(ctx, view.ID, played, ""); !errors.Is(err, context.Canceled) {
		t.Fatal("expected cancellation during camera movement", err)
	}
}

func TestDollyWorldPositionDuringCapture(t *testing.T) {
	shot, _, _ := fixedFixture(t, "abcdef")
	pose, at, seq := shot.Views[4].Pose, time.Now(), uint64(12)
	shot.Camera = CameraFeedback{
		Pose:     func() (CameraPoseConfig, time.Time, uint64) { return pose, at, seq },
		Sequence: func() uint64 { return seq },
	}
	check := shot.watchMain("e", "")
	pose.Position.Z += .62
	if check == nil || check() {
		t.Fatal("saved pose must not reject a route")
	}
	seq++
	at = time.Now().Add(time.Hour)
	if check() {
		t.Fatal("future report")
	}
	at = time.Now()
	if !check() {
		t.Fatal("fresh displacement missed")
	}
	at = time.Time{}
	if !check() {
		t.Fatal("lost reply cleared a known displacement")
	}
	at, seq = time.Now(), seq+1
	pose.Position.Z = .002
	if check() {
		t.Fatal("sub-centimetre error")
	}
	shot.FirstPlayedAt = at.Add(-time.Millisecond)
	if !shot.watchMain("a", "")() {
		t.Fatal("missed position reported during receiver startup")
	}
	shot.FirstPlayedAt = at.Add(time.Millisecond)
	if shot.watchMain("a", "")() {
		t.Fatal("accepted position from an earlier shot")
	}
	shot.Views[4].CoordinateSpace = "player_local"
	if shot.watchMain("e", "") != nil {
		t.Fatal("local position compared with a world position")
	}
}

func TestDollyUnconfirmedLens(t *testing.T) {
	for _, mode := range []string{"moving lens", "slow receiver", "late route", "black probe", "no reply", "cancel", "stale"} {
		t.Run(mode, func(t *testing.T) {
			shot, _, im := fixedFixture(t, "aabcdee")
			p := shot.Plan
			target := 53.0
			shot.Views[4].Zoom = &target
			p.unconfirmedZoom = shot.zoomChange().unconfirmed
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			calls := 0
			final := fixedImage(65, 110)
			started := time.Now()
			l := collage.Layout{Panels: make([]collage.Panel, len(im))}
			l.Panels[5].Sender = "VRCSender1"
			next := namedPass(func(names ...string) ([]image.Image, int64, int64, error) {
				calls++
				if calls == 1 {
					if !slices.Equal(names, []string{"VRCSender1"}) {
						t.Fatal("wrong probe", names)
					}
					view := fixedImage(110, 150)
					switch mode {
					case "slow receiver":
						time.Sleep(80 * time.Millisecond)
						started = time.Now()
					case "black probe":
						return []image.Image{nil}, 71, 71, nil
					case "late route":
						view = im[0]
					case "no reply":
						return nil, 0, 0, io.ErrUnexpectedEOF
					case "cancel":
						cancel()
					}
					return []image.Image{view}, 71, 71, nil
				}
				if len(names) != 0 {
					t.Fatal("all views must be requested together")
				}
				at := int64(105)
				if mode == "stale" {
					at = 71
				}
				frames := slices.Clone(im)
				frames[5], frames[6] = final, final
				return frames, at, at + 7, nil
			})
			frames, a, b, err := p.readNext(ctx, l, nil, next, im, 62)
			if want := map[string]error{"no reply": io.ErrUnexpectedEOF, "cancel": context.Canceled, "stale": ErrDollyUnchanged}[mode]; want != nil {
				if !errors.Is(err, want) {
					t.Fatal("incorrect failure", err)
				}
				return
			}
			wait := 340 * time.Millisecond
			if mode == "late route" || mode == "black probe" {
				wait = 680 * time.Millisecond
			}
			if err != nil || calls != 2 || a != 105 || b != 112 || frames[5] != final || frames[6] != final || time.Since(started) < wait-time.Millisecond {
				t.Fatal("published probe or read too soon", err, calls, a, b)
			}
		})
	}
}

func TestCollageFastStationaryRoutes(t *testing.T) {
	for _, ids := range []string{"abcde", "abcdef", "abcdefg"} {
		plan := PlanDollyPair(strings.Split(ids, ""))
		var views []CameraViewConfig
		for i, id := range strings.Split(ids, "") {
			v := CameraViewConfig{ID: id, CoordinateSpace: "world"}
			v.Pose.Position.X = float64(i)
			views = append(views, v)
		}
		for pass, selected := range [][]string{plan.First, plan.Second} {
			setup, err := WriteCollageDolly(t.TempDir(), views, selected)
			if err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(setup.Path)
			var pts []dollyPoint
			if err != nil || json.Unmarshal(b, &pts) != nil || len(pts) != 8 || setup.Count != 4 {
				t.Fatal(setup, err)
			}
			for i := 0; i < 4; i++ {
				want := i
				if pass == 1 && i+4 < len(ids) {
					want += 4
				}
				p := pts[i*2]
				if p != pts[i*2+1] || p.PathIndex != i || p.Position.X != float64(want) || p.Duration != CollagePathDuration.Seconds() {
					t.Fatal(ids, pass, i, p)
				}
			}
		}
	}
}

// A receiver can keep the old main camera texture across an import. The
// retry must close it before reloading and sample a new connection once.
type trackedPass struct {
	mockPass
	closes int
}

func (p *trackedPass) Close() { p.closes++ }

func TestCollageFastSwitch(t *testing.T) {
	for _, scenario := range []string{"success", "stale frame", "old timestamp", "unchanged", "retry error", "open failure", "read failure"} {
		t.Run(scenario, func(t *testing.T) {
			ids := strings.Split("aabcdef", "")
			p := PlanDollyPair(ids)
			layout := collage.Layout{Width: 700, Height: 100}
			path := ""
			for i, id := range ids {
				leaf := path
				if i < len(ids)-1 {
					layout.Cuts = append(layout.Cuts, collage.Cut{Path: path, Position: 1 / float64(len(ids)-i), Color: "#ffffff"})
					leaf += "0"
					path += "1"
				}
				layout.Panels = append(layout.Panels, collage.Panel{Path: leaf, View: id, Zoom: 1, Sender: fmt.Sprintf("VRCSender%d", p.slots[i]%4+1)})
			}
			changes, retries, reads, kept := 0, 0, 0, 0
			p = p.WithPreview(func(images []image.Image) {
				kept++
				if images[0] != images[1] || images[6].At(0, 0) == images[2].At(0, 0) {
					t.Fatal("incorrect cached pass")
				}
			})
			lost := errors.New("lost")
			var opened []*trackedPass
			open := func(l collage.Layout) (passInput, error) {
				if len(opened) == 2 && scenario == "open failure" {
					return (*trackedPass)(nil), lost
				}
				pass := &trackedPass{}
				opened = append(opened, pass)
				pass.mockPass = func() ([]image.Image, int64, int64, error) {
					reads++
					if reads > len(opened) || opened[reads-1] != pass || pass.closes != 0 {
						t.Fatal("stale receiver reused", reads, len(opened), pass.closes)
					}
					if reads == 3 && scenario == "read failure" {
						return nil, 0, 0, lost
					}
					bySender := map[string]image.Image{}
					var images []image.Image
					for _, panel := range l.Panels {
						if bySender[panel.Sender] == nil {
							tile := image.NewRGBA(image.Rect(0, 0, 128, 72))
							if reads > 1 && !(panel.Sender == "VRCSender2" && (scenario == "unchanged" || reads == 2 && scenario != "success" && scenario != "old timestamp")) {
								for i := range tile.Pix {
									tile.Pix[i] = 180
								}
							}
							bySender[panel.Sender] = tile
						}
						images = append(images, bySender[panel.Sender])
					}
					at := int64(500 * reads)
					if scenario == "old timestamp" && reads == 2 {
						at = 490
					}
					return images, at, at + 22, nil
				}
				return pass, nil
			}
			img, delta, err := p.capture(t.Context(), layout, open, func() error { changes++; return nil }, func(reason string) error {
				retries++
				want := "unchanged_sender_2"
				if scenario == "old timestamp" {
					want = "timestamp"
				}
				if reason != want {
					t.Fatal("unexpected retry reason", reason)
				}
				if len(opened) != 2 || opened[1].closes != 1 {
					t.Fatal("stale receiver still connected during reload")
				}
				if scenario == "retry error" {
					return lost
				}
				return nil
			})
			for _, pass := range opened {
				if pass.closes != 1 {
					t.Fatal("expected one close per input", pass.closes)
				}
			}
			if changes != 1 || retries != map[bool]int{false: 1, true: 0}[scenario == "success"] {
				t.Fatal(changes, retries)
			}
			switch scenario {
			case "unchanged":
				if !errors.Is(err, ErrDollyUnchanged) || img != nil || kept != 0 {
					t.Fatal("published repeated view", err, kept)
				}
			case "retry error", "open failure", "read failure":
				if !errors.Is(err, lost) || img != nil || kept != 0 {
					t.Fatal("published partial shot", err, kept)
				}
			default:
				if err != nil || img == nil || kept != 1 || delta != int64((1+retries)*500+22) {
					t.Fatal(err, kept, delta)
				}
			}
		})
	}
}

func TestCollageFastCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := switchDollyPass(ctx, Config{}, "test.json", true, dollyZoomChange{}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestCollageTimedSameView(t *testing.T) {
	a := image.NewRGBA(image.Rect(0, 0, 128, 72))
	b := image.NewRGBA(a.Bounds())
	for i := range b.Pix {
		b.Pix[i] = 5
	}
	if !sameDollyFrame(a, b) {
		t.Fatal("small noise should not count as camera movement")
	}
	for i := range b.Pix {
		b.Pix[i] = 120
	}
	if sameDollyFrame(a, b) {
		t.Fatal("distinct views rejected")
	}
}

func TestDollyRetryRequiresArrivalAfterNewPlay(t *testing.T) {
	cfg := retentionConfig(t)
	shot, _, _ := fixedFixture(t, "ab")
	view := shot.Views[0]
	shot.FirstPath = "test.json"
	var at time.Time
	var seq uint64
	shot.Camera.Sequence = func() uint64 { return seq }
	shot.Camera.Pose = func() (CameraPoseConfig, time.Time, uint64) { return view.Pose, at, seq }
	t.Cleanup(SetOSCTraceHandler(func(e OSCTraceEvent) {
		if e.Direction == "send" && e.Address == "/dolly/Import" {
			seq++
			at = time.Now()
		}
	}))
	if err := shot.ReloadAfterMove(t.Context(), cfg.AutoCapture.OSC, true); err != nil {
		t.Fatal(err)
	}
	if seq == 0 || !shot.FirstPlayedAt.After(at) {
		t.Fatal("Play mark taken before import")
	}
	wait := func(ctx context.Context) error { return shot.waitMain(ctx, view.ID, shot.FirstPlayedAt, "") }
	// A matching position before Play and one cached in the same clock
	// tick with the previous receive sequence are both stale.
	for _, when := range []time.Time{at, shot.FirstPlayedAt} {
		at = when
		ctx, cancel := context.WithTimeout(t.Context(), 35*time.Millisecond)
		err := wait(ctx)
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal("accepted old position", err)
		}
	}
	seq++
	if err := wait(t.Context()); err != nil {
		t.Fatal("rejected current position", err)
	}
	shot.Camera.Pose = nil
	ctx, cancel := context.WithTimeout(t.Context(), 35*time.Millisecond)
	defer cancel()
	if err := wait(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("accepted missing position", err)
	}
}
