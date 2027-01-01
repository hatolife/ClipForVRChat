package appcore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func exportedParkingData(t *testing.T, edit func([]map[string]any)) []byte {
	t.Helper()
	var points []map[string]any
	for i := 0; i < 2; i++ {
		points = append(points, map[string]any{
			"Index": i, "PathIndex": 0, "Position": dollyVector{X: 2, Y: -99}, "Rotation": dollyVector{Y: 12},
			"IsLocal": false, "Zoom": 45, "Exposure": 0, "Speed": 3, "Duration": 60, "FocalDistance": 1.5, "Aperture": 15, "Hue": 120, "Saturation": 100, "Lightness": 50,
			"LookAtMeXOffset": 0, "LookAtMeYOffset": 0,
		})
	}
	if edit != nil {
		edit(points)
	}
	b, err := json.Marshal(points)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRecoveryOnlyAcceptsExportedPark(t *testing.T) {
	head := CameraVector3Config{Y: 1}
	if p, ok := streamParkingPath(exportedParkingData(t, nil), head); !ok || p.Position.Y != -99 {
		t.Fatal("park not recognized")
	}
	for name, v := range map[string]any{"Position": dollyVector{X: 2, Y: -98}, "Rotation": dollyVector{X: 20}, "Duration": 59, "Speed": 2, "Index": 0, "PathIndex": 1, "IsLocal": true, "Zoom": 33, "LookAtMeXOffset": 1, "NewProperty": true} {
		data := exportedParkingData(t, func(p []map[string]any) { p[1][name] = v })
		if _, ok := streamParkingPath(data, head); ok {
			t.Fatalf("accepted edited %s", name)
		}
	}
	for _, p := range []dollyVector{{Y: 0}, {X: 20, Y: -99}, {Y: -150}} {
		data := exportedParkingData(t, func(points []map[string]any) {
			for _, pt := range points {
				pt["Position"] = p
			}
		})
		if _, ok := streamParkingPath(data, head); ok {
			t.Fatalf("accepted unrelated stationary path %v", p)
		}
	}
}

func TestRecoveryWaitsForPositionAndRotation(t *testing.T) {
	var pose CameraPoseConfig
	pose.Rotation.Y = 359.9
	if rotationGap(pose.Rotation, CameraVector3Config{}) > .11 {
		t.Fatal("yaw wrap")
	}
	for _, test := range []string{"old sequence", "stale", "wrong direction", "far", "interrupted", "old stop", "arrived"} {
		t.Run(test, func(t *testing.T) {
			cfg := pose
			seq := uint64(8)
			now := time.Now()
			move := cameraMove{sent: now, before: 7}
			at := now
			switch test {
			case "old sequence":
				seq = 7
			case "stale":
				at = now.Add(-time.Millisecond)
			case "wrong direction":
				cfg.Rotation.Y = 45
			case "far":
				cfg.Position.Z = .3
			}
			f := CameraFeedback{Pose: func() (CameraPoseConfig, time.Time, uint64) { return cfg, at, seq }, DollyStoppedSince: func(time.Time) bool {
				return test == "interrupted" || test == "old stop" && time.Since(now) < 50*time.Millisecond
			}}
			want := test == "arrived" || test == "old stop"
			timeout := 180 * time.Millisecond
			if want {
				timeout = time.Second
			}
			ctx, cancel := context.WithTimeout(t.Context(), timeout)
			defer cancel()
			if err := f.waitStreamArrival(ctx, move, move.sent, ""); (err == nil) != want {
				t.Fatalf("arrival %v", err)
			}
		})
	}
}

func TestRecoveryViewUsesCurrentBasisAndKeepsExactOffsets(t *testing.T) {
	r := AutoCaptureRunner{Config: DefaultConfig()}
	local := &r.Config.AutoCapture.PlayerLocal
	local.BasisSource = PlayerLocalBasisSourceAvatarOSC
	r.RefreshPlayerLocalBasis = func() (CameraPoseConfig, string, error) {
		return CameraPoseConfig{Position: CameraVector3Config{X: 5, Y: 1}, Rotation: CameraVector3Config{Y: 90}}, "current", nil
	}
	v := CameraViewConfig{ID: "test", CoordinateSpace: "player_local"}
	v.Pose.Position = CameraVector3Config{Z: 1, Y: 1}
	v.Pose.Rotation.Y = 15
	for _, tracking := range []bool{false, true} {
		got, err := r.recoveryView(v, tracking)
		if err != nil || got.CoordinateSpace != "world" || cameraDistance(got.Pose.Position, CameraVector3Config{X: 6, Y: 2}) > 1e-4 {
			t.Fatalf("position %v %v", got.Pose, err)
		}
		if tracking && rotationGap(got.Pose.Rotation, CameraVector3Config{X: 45, Y: -90}) > .001 {
			t.Fatal("wrong look direction")
		}
		if !tracking && math.Abs(got.Pose.Rotation.Y-105) > .001 {
			t.Fatal("overrode explicit direction")
		}
	}
	state := AutoCaptureUserCameraState{Zoom: floatStatePtr(67), Aperture: floatStatePtr(15)}
	v.Aperture = floatStatePtr(5)
	trial := v
	inheritStreamLens(&trial, &state)
	if v.Zoom != nil || *trial.Zoom != 67 || *state.Aperture != 5 {
		t.Fatal("lens settings lost or mutated")
	}
}

// Model the VRChat failure: OSC acknowledges other controls but Pose never
// gets a response, and five numbered frames all show the same viewpoint.
func TestStuckStreamRecovery(t *testing.T) {
	for _, stage := range []string{"recover", "park on import", "arrival retry", "still displaced", "off target", "partial after park", "partial with arrival", "two changed after park", "animated", "still animated", "unrelated pose", "matched pose", "nearby animation", "different layout", "cancel", "user path", "already playing", "fresh pose", "scene changed", "same target", "wrong sender", "helper without comparison", "still frozen"} {
		t.Run(stage, func(t *testing.T) {
			preserveBatchTestHooks(t)
			cfg := retentionConfig(t)
			ac := &cfg.AutoCapture
			ac.Restore.Enabled = false
			for i := 1; i < 5; i++ {
				v := ac.Views[0]
				v.ID = fmt.Sprint(i)
				if stage != "same target" {
					v.Pose.Position.X = float64(i)
					if stage == "nearby animation" {
						v.Pose.Position.X *= .2
					}
				}
				ac.Views = append(ac.Views, v)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			r := AutoCaptureRunner{Config: cfg, RequireSession: true}
			partial := stage == "partial after park" || stage == "partial with arrival" || stage == "two changed after park"
			if partial {
				ac.Schedule.Enabled = true
				r.Config = cfg
				r.CollageParkingPose = func() *CameraPoseConfig { return &CameraPoseConfig{Position: CameraVector3Config{Y: -99}} }
			}
			if stage == "off target" {
				// A missing middle frame must not shift the session indices used
				// for recovery. LookAtMe is enabled for this view only.
				ac.Views[2].LookAtMe = boolStatePtr(true)
				ac.Views[3].LookAtMe = boolStatePtr(false)
				r.CollageParkingPose = func() *CameraPoseConfig { return &CameraPoseConfig{Position: CameraVector3Config{Y: -99}} }
			}
			export := make(chan string, 1)
			listening, playing, released := false, false, false
			var route, pose CameraPoseConfig
			var at, stop time.Time
			var seq uint64
			sessions, exports, imports, aborts, finishes, shots := 0, 0, 0, 0, 0, 0
			var flying string
			importOnly := func() bool {
				return stage == "park on import" && imports == 6 || stage == "arrival retry" && imports == 2
			}
			r.StreamRecovery = &StreamRecovery{
				Idle:   func(context.Context) bool { return stage != "already playing" && !playing },
				Listen: func() (<-chan string, func()) { listening = true; return export, func() { listening = false } },
			}
			r.Feedback = CameraFeedback{
				Sequence:          func() uint64 { return seq },
				Head:              func() (CameraPoseConfig, bool) { return CameraPoseConfig{}, true },
				Pose:              func() (CameraPoseConfig, time.Time, uint64) { return pose, at, seq },
				DollyStoppedSince: func(start time.Time) bool { return !stop.Before(start) },
			}
			r.OnCameraReleased = func() { released = true }
			path := filepath.Join(t.TempDir(), "VRChat", "CameraPaths", "VRChat_CameraPath_World_test.json")
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(SetOSCTraceHandler(func(e OSCTraceEvent) {
				if e.Direction != "send" || e.Status != "ok" {
					return
				}
				switch e.Address {
				case "/usercamera/Streaming", "/usercamera/Close":
					t.Error("unexpected stream transition")
				case "/usercamera/Flying":
					flying = e.TypeTags
				case "/usercamera/Pose":
					if stage == "unrelated pose" || stage == "matched pose" || stage == "off target" && sessions == 1 {
						pose.Position.X = 10
						if stage == "matched pose" && seq == 0 {
							pose.Position.X = 0
						}
						seq++
						at = time.Now()
					}
					if stage == "fresh pose" || stage == "partial with arrival" {
						seq++
						at = time.Now()
					}
				case "/dolly/Export":
					if !listening || playing {
						t.Fatal("export when not reserved")
					}
					exports++
					data := exportedParkingData(t, func(pts []map[string]any) {
						if stage == "user path" {
							pts[1]["Zoom"] = 61
						}
					})
					if err := os.WriteFile(path, data, 0600); err != nil {
						t.Fatal(err)
					}
					export <- path
				case "/dolly/Import":
					if playing || listening {
						t.Fatal("replaced playing path or while awaiting export")
					}
					imports++
					name := strings.TrimRight(string(e.Payload), "\x00")
					b, err := os.ReadFile(name)
					var p []dollyPoint
					if err != nil || json.Unmarshal(b, &p) != nil || len(p) != 2 || p[0].Position != p[1].Position {
						t.Fatal("expected a stationary path", err)
					}
					route = CameraPoseConfig{Position: CameraVector3Config(p[0].Position), Rotation: CameraVector3Config(p[0].Rotation)}
					// VRChat sometimes reports a stationary point only on
					// import. That is valid for parking but not a photo.
					if importOnly() {
						pose, at, seq = route, time.Now(), seq+1
					}
				case "/dolly/Play":
					playing = e.TypeTags == ",T"
					if playing {
						if importOnly() {
							return
						}
						pose, at, seq = route, time.Now(), seq+1
						if stage == "still displaced" && imports <= 2 {
							pose.Position.X++
						}
						if stage == "cancel" && imports == 2 {
							cancel()
						}
					} else {
						stop = time.Now()
					}
				}
			}))
			autoCaptureListSpoutSenders = func(context.Context, AutoCaptureStreamConfig, string) (SpoutListResult, error) {
				return SpoutListResult{OK: true, Senders: []SpoutSenderInfo{{Name: "VRCSender1"}}}, nil
			}
			autoCaptureStartSpoutSession = func(_ context.Context, _ AutoCaptureStreamConfig, dir, _ string) (autoCaptureSpoutSession, error) {
				sessions++
				captures := 0
				return &retentionSession{&batchTestSession{
					capture: func() (spoutCaptureSessionResponse, error) {
						if sessions == 2 && (!playing || pose.Position.X != float64(captures)) {
							t.Fatalf("wrong view at capture %d", captures)
						}
						captures++
						shots++
						same := captures > 1 && (sessions == 1 || stage == "still frozen")
						if stage == "scene changed" && captures == 2 || stage == "helper without comparison" {
							same = false
						}
						stable := false
						switch stage {
						case "animated", "still animated", "unrelated pose", "matched pose", "nearby animation", "different layout":
							stable = stage == "still animated" || sessions == 1 && (stage != "different layout" || captures != 4)
							same = false
						}
						if partial {
							stable = sessions == 1 && captures < 5 && (stage != "two changed after park" || captures < 4)
							same = false
						}
						sender := "VRCSender1"
						if stage == "wrong sender" {
							sender = "other"
						}
						return spoutCaptureSessionResponse{SpoutCaptureResult: SpoutCaptureResult{OK: true, SenderName: sender, Frame: int64(300 + shots)}, Index: captures, SameAsFirst: same, StableLayout: stable}, nil
					},
					abort: func() { aborts++ },
					finish: func() (map[int]SpoutCaptureResult, error) {
						finishes++
						if !released || playing || flying != ",F" {
							t.Fatal("output before camera release")
						}
						out := map[int]SpoutCaptureResult{}
						for i := 1; i <= captures; i++ {
							file := filepath.Join(dir, fmt.Sprintf("frame-%04d.png", i))
							f, err := os.Create(file)
							if err != nil {
								t.Fatal(err)
							}
							err = png.Encode(f, streamComparisonImage(i*9, 0))
							if e := f.Close(); err != nil || e != nil {
								t.Fatal(err, e)
							}
							out[i] = SpoutCaptureResult{OK: true, OutputPath: file, Width: 128, Height: 72}
						}
						return out, nil
					},
				}}, nil
			}
			res, err := r.RunOnce(ctx)
			if playing || listening || flying != ",F" {
				t.Fatal("left playback, listener or flying active")
			}
			switch stage {
			case "recover", "park on import", "arrival retry", "animated", "unrelated pose", "off target", "partial after park":
				wantShots, wantImports := 10, 6
				if stage == "arrival retry" {
					wantImports++
				}
				if stage == "off target" {
					wantShots = 9
				}
				if err != nil || len(res) != 5 || shots != wantShots || aborts != 1 || finishes != 1 || exports != 1 || imports != wantImports || route.Position.Y != -99 {
					t.Fatalf("retry failed: %v, shots=%d aborts=%d finishes=%d exports=%d imports=%d pose=%+v", err, shots, aborts, finishes, exports, imports, route)
				}
				for _, x := range res {
					if x.Error != "" || x.SourcePath == "" {
						t.Fatalf("missing image: %+v", x)
					}
				}
			case "cancel", "still frozen", "still animated", "still displaced":
				if stage == "still displaced" && (!errors.Is(err, errStreamArrivalTimeout) || shots != 5 || imports != 3) {
					t.Fatalf("unexpected recovery after timeout: err=%v shots=%d imports=%d", err, shots, imports)
				}
				if err == nil || len(res) != 0 || finishes != 0 || aborts != 2 || route.Position.Y != -99 {
					t.Fatalf("partial output or park missing after %v, imports %d", err, imports)
				}
				if stage == "cancel" && !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			case "user path", "already playing":
				if stage == "user path" && (err == nil || !strings.Contains(err.Error(), "現在の経路を維持")) {
					t.Fatalf("missing explanation for preserved user path: %v", err)
				}
				if !errors.Is(err, errStreamStuck) || imports != 0 || len(res) != 0 || finishes != 0 || stage == "already playing" && exports != 0 {
					t.Fatalf("unsafe retry: %v", err)
				}
			default:
				if err != nil || len(res) != 5 || sessions != 1 || exports+imports != 0 || shots != 5 || finishes != 1 {
					t.Fatalf("normal session changed: %v", err)
				}
			}
		})
	}
}

func TestTrackingRetryRequiresParkingAndValidOtherInputs(t *testing.T) {
	r := AutoCaptureRunner{Config: DefaultConfig(), StreamRecovery: &StreamRecovery{}}
	r.Config.AutoCapture.Capture.Mode = "stream"
	slots := []pendingSpoutSessionShot{
		{primarySender: true, sessionIndex: 1},
		{captureErr: trackingPositionError(2), outputPath: "frame"},
		{primarySender: true, sessionIndex: 2},
	}
	check := func(want string) {
		t.Helper()
		if got := r.streamRetryReason(slots, true, false); got != want {
			t.Fatalf("retry reason %q, want %q", got, want)
		}
	}
	check("")
	r.CollageParkingPose = func() *CameraPoseConfig { return nil }
	check("position")
	slots[2].primarySender = false
	check("")
	slots[2].primarySender = true
	slots[1].captureErr = errors.New("read failure")
	check("")
	slots[1].captureErr = trackingPositionError(2)
	slots[1].outputPath = ""
	check("")
}

func TestPartialRepeatNeedsWideMatchingViewsOnScheduledPark(t *testing.T) {
	r := AutoCaptureRunner{Config: DefaultConfig(), StreamRecovery: &StreamRecovery{}}
	r.Config.AutoCapture.Capture.Mode = "stream"
	r.Config.AutoCapture.Schedule.Enabled = true
	r.CollageParkingPose = func() *CameraPoseConfig { return nil }
	slots := []pendingSpoutSessionShot{
		{primarySender: true, sessionIndex: 1},
		{primarySender: true, sessionIndex: 2, stableLayout: true},
		{primarySender: true, sessionIndex: 3, sameAsFirst: true},
		{primarySender: true, sessionIndex: 4, wideFromFirst: true},
	}
	if got := r.streamRetryReason(slots, false, true); got != "" {
		t.Fatal("only the different shot was far away", got)
	}
	slots[1].wideFromFirst = true
	if got := r.streamRetryReason(slots, false, true); got != "partial_repeat" {
		t.Fatal("missing partial repeat", got)
	}
	if got := r.streamRetryReason(slots, true, false); got != "" {
		t.Fatal("confirmed or ambiguous arrival", got)
	}
	if got := r.streamRetryReason(append(slots[:2:2], pendingSpoutSessionShot{primarySender: true, sessionIndex: 3}), false, true); got != "" {
		t.Fatal("a single matching pair is not enough", got)
	}
	r.Config.AutoCapture.Schedule.Enabled = false
	if got := r.streamRetryReason(slots, false, true); got != "" {
		t.Fatal("manual capture", got)
	}
	r.Config.AutoCapture.Schedule.Enabled = true
	r.CollageParkingPose = nil
	if got := r.streamRetryReason(slots, false, true); got != "" {
		t.Fatal("ordinary capture without parking", got)
	}
}
