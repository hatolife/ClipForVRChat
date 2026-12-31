package appcore

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTrackedStreamMeasurement(t *testing.T) {
	sent := time.Now().Add(-time.Second)
	want := CameraPoseConfig{Position: CameraVector3Config{X: 62.41526, Y: 4.5949, Z: -38.673687}}
	got := CameraPoseConfig{Position: CameraVector3Config{X: 64.8316, Y: 4.2835, Z: -41.2028}}
	r := AutoCaptureRunner{
		lastMove: cameraMove{pose: want, sent: sent},
		Feedback: CameraFeedback{Pose: func() (CameraPoseConfig, time.Time, uint64) { return got, sent.Add(132 * time.Millisecond), 0 }},
	}
	view := CameraViewConfig{CoordinateSpace: "world", Pose: want}
	if d, ok := r.trackedPositionError(view); !ok || math.Abs(d-3.512) > .005 {
		t.Fatalf("distance %v, %t", d, ok)
	}
	got.Position, got.Rotation.Y = want.Position, 250
	if d, ok := r.trackedPositionError(view); !ok || d != 0 {
		t.Fatalf("tracking angle counted as motion %v", d)
	}
	got.Position.X += 4
	view.CoordinateSpace = "player_local"
	view.Pose = CameraPoseConfig{}
	r.Config.AutoCapture.PlayerLocal.BasisSource = PlayerLocalBasisSourceAvatarOSC
	r.Feedback.Head = func() (CameraPoseConfig, bool) { return got, true }
	if d, ok := r.trackedPositionError(view); !ok || d != 0 {
		t.Fatalf("normal user motion %.3f", d)
	}
}

type trackedSession struct {
	*batchTestSession
	stats *SpoutFrameStats
	frame int64
	read  func() *SpoutFrameStats
}

func (s *trackedSession) Warmup() (spoutCaptureSessionResponse, error) {
	stats := s.stats
	if s.read != nil {
		stats = s.read()
	}
	return spoutCaptureSessionResponse{SpoutCaptureResult: SpoutCaptureResult{OK: true, Frame: s.frame, FrameStats: stats}}, nil
}

func TestTrackedStreamUnnumberedPreview(t *testing.T) {
	old := SpoutFrameStats{Samples: 16384, Mean: 137.375, Stddev: 46}
	dark := SpoutFrameStats{Samples: 16384, Mean: 2.07, Stddev: 11, NearBlackRatio: .961}
	for _, stage := range []string{"late", "numbered", "same scene", "cancel", "no stats", "different contrast"} {
		t.Run(stage, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			r := AutoCaptureRunner{lastMove: cameraMove{sent: time.Now()}}
			reads := 0
			s := &trackedSession{read: func() *SpoutFrameStats {
				reads++
				v := old
				switch stage {
				case "cancel":
					cancel()
				case "no stats":
					return nil
				case "different contrast":
					v.Stddev++
				case "late":
					if reads == 3 {
						return &dark
					}
				}
				return &v
			}}
			if stage == "numbered" {
				s.frame = 57
			}
			if stage == "same scene" {
				r.lastMove.sent = time.Now().Add(-streamRepeatWindow)
			}
			got := r.streamPreview(ctx, s, "preview", &old)
			switch stage {
			case "late":
				if reads != 3 || !trackedPreviewDark(got) {
					t.Fatalf("old frame hid a dark view: reads=%d got=%v", reads, got)
				}
			case "cancel", "no stats":
				if reads != 1 || got != nil {
					t.Fatalf("invalid sample: reads=%d got=%v", reads, got)
				}
			default:
				if reads != 1 || got == nil || got.Mean != old.Mean {
					t.Fatalf("unnecessary retry: reads=%d got=%v", reads, got)
				}
			}
		})
	}
}

func TestTrackedStreamSwitchOffChecksOnlyShortUnnumberedTransitions(t *testing.T) {
	for _, stage := range []string{"switch off", "preplaced", "long delay", "numbered", "cancel"} {
		t.Run(stage, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			r := AutoCaptureRunner{lastMove: cameraMove{sent: time.Now()}}
			r.Config.AutoCapture.Capture.PreplacedLocalAnchor = boolPtr(stage == "preplaced")
			if stage == "long delay" {
				r.lastMove.sent = time.Now().Add(-time.Second)
			}
			frame := spoutCaptureSessionResponse{SpoutCaptureResult: SpoutCaptureResult{
				OK: true, FrameStats: &SpoutFrameStats{Samples: 16384, Mean: 64},
			}}
			if stage == "numbered" {
				frame.Frame = 73
			}
			reads := 0
			s := &trackedSession{read: func() *SpoutFrameStats {
				reads++
				if stage == "cancel" {
					cancel()
				}
				if reads == 1 {
					return frame.FrameStats
				}
				return &SpoutFrameStats{Samples: 16384, Mean: 2, NearBlackRatio: .96}
			}}
			v := CameraViewConfig{ID: "untracked"}
			err := r.settleStreamView(ctx, oscClient{}, s, &v, 45*time.Millisecond, false, unnumberedStreamStats(frame))
			if stage == "cancel" {
				if !errors.Is(err, context.Canceled) || reads != 1 {
					t.Fatalf("cancelled preview: reads=%d err=%v", reads, err)
				}
				return
			}
			want := 0
			if stage == "switch off" {
				want = 2
			}
			if err != nil || reads != want {
				t.Fatalf("reads=%d want=%d err=%v", reads, want, err)
			}
		})
	}
}

func TestTrackedStreamCloserViewBounds(t *testing.T) {
	r := AutoCaptureRunner{}
	r.Config.AutoCapture.PlayerLocal.Calibrated = true
	v := CameraViewConfig{CoordinateSpace: "player_local", Pose: CameraPoseConfig{Position: CameraVector3Config{Y: -.35, Z: .8}}}
	trial, step, ok := r.closerTrackedView(v)
	if !ok || math.Abs(step-.2183) > .001 || math.Abs(trial.Pose.Position.Y+.2625) > .001 || math.Abs(trial.Pose.Position.Z-.6) > .001 {
		t.Fatalf("unexpected trial: %v %f", trial, step)
	}
	for _, distance := range []float64{0, .79, 6, math.NaN(), math.Inf(1)} {
		v.Pose.Position = CameraVector3Config{X: distance}
		if _, _, ok := r.closerTrackedView(v); ok {
			t.Fatalf("invalid reach: %v", distance)
		}
	}
	v.CoordinateSpace = "world"
	v.Pose.Position = CameraVector3Config{X: 22}
	if _, _, ok := r.closerTrackedView(v); ok {
		t.Fatal("guessed position for a world view without head data")
	}
	r.Feedback.Head = func() (CameraPoseConfig, bool) {
		return CameraPoseConfig{Position: CameraVector3Config{X: 20}}, true
	}
	if trial, step, ok := r.closerTrackedView(v); !ok || step != .4 || trial.Pose.Position.X != 21.6 {
		t.Fatalf("bad world target: %+v %.4f", trial, step)
	}
	v.CoordinateSpace = "player_local"
	v.Pose.Position = CameraVector3Config{Y: 1, Z: 2}
	r.Config.AutoCapture.PlayerLocal.BasisSource = "manual"
	r.Config.AutoCapture.PlayerLocal.BasisPose = CameraPoseConfig{
		Position: CameraVector3Config{X: 20, Y: -1}, Rotation: CameraVector3Config{Y: 90},
	}
	if trial, _, ok := r.closerTrackedView(v); !ok || trial.Pose.Position.Y != 1 || trial.Pose.Position.Z != 1.6 {
		t.Fatalf("trial did not follow head relative to a saved floor origin: %+v", trial)
	}
}

func TestTrackedStreamCloserViewOnlyWithMeasuredImprovement(t *testing.T) {
	for _, stage := range []string{"occlusion", "dark after correction", "night", "transient", "flash", "no reply", "miss", "preplaced", "cancel"} {
		t.Run(stage, func(t *testing.T) {
			cfg := retentionConfig(t)
			ac := &cfg.AutoCapture
			ac.PlayerLocal.BasisSource, ac.PlayerLocal.Calibrated = "manual", true
			ac.PlayerLocal.BasisPose = CameraPoseConfig{}
			ac.Capture.PreplacedLocalAnchor = boolPtr(stage == "preplaced")
			ac.Views[0] = CameraViewConfig{ID: "test", CoordinateSpace: "player_local", Calibrated: true, LookAtMe: boolPtr(true),
				Pose: CameraPoseConfig{Position: CameraVector3Config{Y: -.35, Z: .8}}}
			v := ac.Views[0]
			trace := monitorRetention(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			c := oscClient{host: ac.OSC.Host, port: ac.OSC.SendPort}
			if err := c.open(); err != nil {
				t.Fatal(err)
			}
			defer c.close()
			r := AutoCaptureRunner{Config: cfg, lastMove: cameraMove{pose: v.Pose, sent: time.Now().Add(-time.Second)}}
			r.Feedback.Pose = func() (CameraPoseConfig, time.Time, uint64) {
				p := r.lastMove.pose
				if len(trace.poses) == 0 && stage == "dark after correction" {
					p.Position.X += 3.51
				}
				if len(trace.poses) == 1 {
					switch stage {
					case "no reply":
						return p, time.Time{}, 0
					case "miss":
						p.Position.X += .5
					}
				}
				return p, time.Now(), 0
			}
			dark := &SpoutFrameStats{Samples: 16384, Mean: 1.86, Stddev: 12.24, NearBlackRatio: .964}
			clear := &SpoutFrameStats{Samples: 16384, Mean: 137.45, Stddev: 52.5, NearBlackRatio: .059}
			reads := 0
			s := &trackedSession{read: func() *SpoutFrameStats {
				reads++
				if stage == "dark after correction" {
					if len(trace.poses) == 1 {
						return dark
					}
					return clear
				}
				if reads == 2 && stage == "transient" {
					return clear
				}
				if reads <= 2 || stage == "night" || (reads == 4 && stage == "flash") {
					return dark
				}
				if stage == "cancel" {
					cancel()
				}
				return clear
			}}
			err := r.settleStreamView(ctx, c, s, &v, time.Millisecond, true, nil)
			if stage == "cancel" {
				if !errors.Is(err, context.Canceled) || len(trace.poses) != 1 {
					t.Fatalf("late motion after cancellation, err=%v trace=%+v", err, trace)
				}
				return
			}
			wantMoves, wantZ := 2, .8
			switch stage {
			case "occlusion":
				wantMoves, wantZ = 1, .6
			case "dark after correction":
				wantMoves, wantZ = 2, .6
			case "transient", "preplaced":
				wantMoves = 0
			}
			if err != nil || len(trace.poses) != wantMoves || math.Abs(v.Pose.Position.Z-wantZ) > .001 {
				t.Fatalf("err=%v poses=%v view=%+v", err, trace.poses, v)
			}
			if ac.Views[0].Pose.Position.Z != .8 || !*v.LookAtMe || v.Exposure != nil || v.Zoom != nil {
				t.Fatal("changed saved composition or camera options")
			}
		})
	}
}

func TestTrackedStreamRechecksOnceWithoutExtraOutput(t *testing.T) {
	for _, stage := range []string{"displaced", "dark", "night", "absent", "tracking off", "stale", "blocked", "cancel"} {
		t.Run(stage, func(t *testing.T) {
			preserveBatchTestHooks(t)
			cfg := retentionConfig(t)
			cfg.AutoCapture.Restore.Enabled = false
			cfg.AutoCapture.Views[0].Pose.Position.Y = 4.5949
			cfg.AutoCapture.Views[0].LookAtMe = boolPtr(stage != "tracking off")
			trace := monitorRetention(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			shots := 0
			r := AutoCaptureRunner{Config: cfg}
			r.Feedback.Pose = func() (CameraPoseConfig, time.Time, uint64) {
				pose := cfg.AutoCapture.Views[0].Pose
				if stage == "absent" {
					return CameraPoseConfig{}, time.Time{}, 0
				}
				if stage == "cancel" {
					cancel()
				}
				if (stage != "dark" && stage != "night" && len(trace.poses) < 2) || stage == "blocked" {
					pose.Position.X += 3.51
				}
				if stage == "stale" {
					return pose, time.Now().Add(-time.Hour), 0
				}
				return pose, time.Now(), 0
			}
			autoCaptureListSpoutSenders = func(context.Context, AutoCaptureStreamConfig, string) (SpoutListResult, error) {
				return SpoutListResult{OK: true, Senders: []SpoutSenderInfo{{Name: "VRCSender1"}}}, nil
			}
			autoCaptureStartSpoutSession = func(_ context.Context, _ AutoCaptureStreamConfig, dir, _ string) (autoCaptureSpoutSession, error) {
				stats := &SpoutFrameStats{Samples: 16000, Mean: .964, Stddev: 4.14, NearBlackRatio: .964}
				if stage == "night" {
					stats.Mean = 9
				}
				return &trackedSession{stats: stats, batchTestSession: &batchTestSession{
					capture: func() (spoutCaptureSessionResponse, error) {
						shots++
						return spoutCaptureSessionResponse{Index: 1, SpoutCaptureResult: SpoutCaptureResult{OK: true, FrameStats: stats}}, nil
					},
					finish: func() (map[int]SpoutCaptureResult, error) {
						if shots == 0 {
							return nil, nil
						}
						path := filepath.Join(dir, "frame-0001.png")
						writeVariedPNG(t, path)
						return map[int]SpoutCaptureResult{1: {OK: true, OutputPath: path, Width: 32, Height: 32}}, nil
					},
					abort: func() {},
				}}, nil
			}
			results, err := r.RunOnce(ctx)
			trace.assertReleased(t)
			if stage == "cancel" {
				if !errors.Is(err, context.Canceled) || shots != 0 || len(trace.poses) != 1 {
					t.Fatalf("cancelled %v shots=%d poses=%v", err, shots, trace.poses)
				}
				return
			}
			poses := 1
			if stage == "displaced" || stage == "blocked" {
				poses = 2
			}
			if len(trace.poses) != poses {
				t.Fatalf("pose count %v want %d", trace.poses, poses)
			}
			if stage == "blocked" {
				if shots != 0 || len(results) != 1 || !strings.Contains(results[0].Error, "指定位置") {
					t.Fatalf("blocked shots %d results=%+v err=%v", shots, results, err)
				}
				return
			}
			if err != nil || shots != 1 || len(results) != 1 || results[0].Error != "" {
				t.Fatalf("shots %d results=%+v err=%v", shots, results, err)
			}
			log, _ := os.ReadFile(cfg.DiagnosticLogPath)
			if strings.Contains(string(log), "tracking dark preview:") != (stage != "night" && stage != "tracking off") {
				t.Fatal("unexpected dark preview behavior")
			}
		})
	}
}
