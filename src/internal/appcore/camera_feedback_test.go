package appcore

import (
	"context"
	"math"
	"testing"
	"time"
)

func TestCameraFeedbackParkingCorrection(t *testing.T) {
	t0 := time.Now().Add(-time.Second)
	head := CameraPoseConfig{Position: CameraVector3Config{X: 10, Y: 4, Z: 20}, Rotation: CameraVector3Config{Y: 90}}
	move := cameraMove{pose: head, sent: t0}
	move.pose.Position.Y -= 100
	got, at, headOK := move.pose, t0.Add(30*time.Millisecond), true
	f := CameraFeedback{
		Pose: func() (CameraPoseConfig, time.Time, uint64) { return got, at, 0 },
		Head: func() (CameraPoseConfig, bool) { return head, headOK },
	}
	check := func(wantRetry, wantAlternate bool) {
		t.Helper()
		next, gap, alt, retry := f.parkingCorrection(move)
		if retry != wantRetry || alt != wantAlternate {
			t.Fatalf("gap %.3f, retry=%t alt=%t", gap, retry, alt)
		}
		if alt {
			want := CameraVector3Config{X: 4, Y: -2, Z: 20}
			if cameraDistance(next.Position, want) > 1e-5 || next.Rotation != move.pose.Rotation {
				t.Fatalf("alternate %v must be below and behind live head with original rotation", next)
			}
		} else if retry && next != move.pose {
			t.Fatalf("retry changed destination to %v", next)
		}
	}
	check(false, false)
	got.Position.Y += 0.30
	check(false, false)
	got.Position.Y += 0.75
	check(true, false)
	got.Position.Y = head.Position.Y - 15
	check(true, true)
	headOK = false
	check(true, false)
	headOK = true
	at = t0
	check(false, false)
	at = time.Now().Add(time.Minute)
	check(false, false)
	at = t0.Add(time.Millisecond)
	got.Position.Y = math.NaN()
	check(false, false)
	got.Position.Y = head.Position.Y
	move.pose.Position.Y = head.Position.Y - 5
	check(true, false)
}

func TestCameraFeedbackVerticalParkWithoutHead(t *testing.T) {
	goal := CameraPoseConfig{Position: CameraVector3Config{X: 1.62, Y: -199.351, Z: -3.68}, Rotation: CameraVector3Config{Y: 96}}
	idle := AutoCaptureIdleConfig{Enabled: true, View: CameraViewConfig{CoordinateSpace: "player_local"}}
	idle.View.Pose.Position.Y = -200
	got := goal
	got.Position.X -= .012
	got.Position.Y += 49.507
	when := time.Now().Add(-time.Second)
	f := CameraFeedback{
		Pose: func() (CameraPoseConfig, time.Time, uint64) { return got, when, 0 },
		Head: func() (CameraPoseConfig, bool) { return CameraPoseConfig{}, false },
	}
	move := cameraMove{pose: goal, sent: when.Add(-time.Second)}
	check := func(wantRetry, wantAlternate bool) {
		t.Helper()
		move.verticalDrop = verticalParkingDrop(idle)
		next, gap, alternate, retry := f.parkingCorrection(move)
		if retry != wantRetry || alternate != wantAlternate {
			t.Fatalf("gap=%v alternate=%t retry=%t idle=%+v got=%+v", gap, alternate, retry, idle, got)
		}
		want := goal
		if alternate {
			want.Position.Y = -99.351
		}
		if retry && (cameraDistance(next.Position, want.Position) > 1e-6 || next.Rotation != want.Rotation) {
			t.Fatalf("next=%+v want=%+v", next, want)
		}
	}
	check(true, true)
	f.Head = nil
	check(true, true)
	idle.Enabled = false
	check(true, false)
	idle.Enabled = true
	idle.View.CoordinateSpace = "world"
	check(true, false)
	idle.View.CoordinateSpace = "player_local"
	idle.View.Pose.Position.X = 1
	check(true, false)
	idle.View.Pose.Position.X = 0
	idle.View.Pose.Position.Y = -100
	check(true, false)
	idle.View.Pose.Position.Y = -200
	got.Position.Z -= 1
	check(true, false)
	got = goal
	got.Position.Y += 99
	check(true, false)
	got.Position.Y = goal.Position.Y - 4
	check(true, false)
	got.Position.Y = goal.Position.Y + 1
	check(true, false)
	got = goal
	check(false, false)
	got.Position.Y += 49.507
	when = move.sent
	check(false, false)
}

func TestCameraFeedbackVerticalParkOnlyForResolvedIdle(t *testing.T) {
	for _, mode := range []string{"dolly", "timer", "missing"} {
		t.Run(mode, func(t *testing.T) {
			cfg := retentionConfig(t)
			ac := &cfg.AutoCapture
			ac.Idle.Enabled = true
			ac.Idle.View.CoordinateSpace = "player_local"
			ac.Idle.View.Pose.Position = CameraVector3Config{Y: -200}
			ac.PlayerLocal.Calibrated = true
			ac.PlayerLocal.BasisPose = CameraPoseConfig{Position: CameraVector3Config{Y: 1}}
			trace := monitorRetention(t)
			f := CameraFeedback{Pose: func() (CameraPoseConfig, time.Time, uint64) {
				y := -149.
				if mode == "missing" {
					y = -49 // Relative shortening would wrongly send world Y=0.
				} else if len(trace.poses) > 1 {
					y = -99
				}
				return CameraPoseConfig{Position: CameraVector3Config{Y: y}}, time.Now(), 0
			}}
			want := []float32{-199, -99}
			if mode == "timer" {
				c := oscClient{host: ac.OSC.Host, port: ac.OSC.SendPort}
				if err := c.open(); err != nil {
					t.Fatal(err)
				}
				defer c.close()
				r := AutoCaptureRunner{Config: cfg, Feedback: f, KeepStreaming: true}
				r.finishUserCameraState(c, "test")
			} else {
				setup, err := WriteParkingDolly(t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				setup.SetParkingTarget(func() *CameraPoseConfig {
					if mode == "missing" {
						return nil
					}
					return &CameraPoseConfig{Position: CameraVector3Config{Y: -199}}
				}, ac.Idle, f, "")
				if err := ParkCollageDolly(context.Background(), ac.OSC, &setup, nil); err != nil {
					t.Fatal(err)
				}
				if setup.DefaultPark != (mode == "missing") || setup.AlternatePark != (mode == "dolly") {
					t.Fatalf("parking result %+v", setup)
				}
				if mode == "missing" {
					want = []float32{-100, -100}
				}
			}
			trace.assertReleased(t)
			if len(trace.poses) != 2 || trace.poses[0] != want[0] || trace.poses[1] != want[1] {
				t.Fatalf("got %v want %v", trace.poses, want)
			}
		})
	}
}

func TestCameraFeedbackSameTickReply(t *testing.T) {
	seq := uint64(11)
	var at time.Time
	f := CameraFeedback{
		Sequence: func() uint64 { return seq },
		Pose:     func() (CameraPoseConfig, time.Time, uint64) { return CameraPoseConfig{}, at, seq },
	}
	move := f.beginMove(CameraPoseConfig{})
	at = move.sent
	if _, ok := f.positionAfter(move); ok {
		t.Fatal("accepted cached sample in same clock tick")
	}
	seq++
	if _, ok := f.positionAfter(move); !ok {
		t.Fatal("ignored new OSC packet during same clock tick")
	}
	at = at.Add(-time.Millisecond)
	if _, ok := f.positionAfter(move); ok {
		t.Fatal("accepted packet received before command")
	}
}

func TestCameraFeedbackEarlyReleaseStillChecksFinalPosition(t *testing.T) {
	cfg := retentionConfig(t)
	osc := cfg.AutoCapture.OSC
	c := oscClient{host: osc.Host, port: osc.SendPort}
	if err := c.open(); err != nil {
		t.Fatal(err)
	}
	defer c.close()
	trace := monitorRetention(t)
	target := CameraPoseConfig{Position: CameraVector3Config{Y: -99.429}}
	f := CameraFeedback{
		Pose: func() (CameraPoseConfig, time.Time, uint64) {
			got := target
			if len(trace.poses) == 0 {
				// Reproduce the 0.31 m result followed by a 0.67 m reply.
				got.Position.Y -= .306
				if trace.flying == ",F" {
					got.Position.Y -= .364
				}
			}
			return got, time.Now(), 0
		},
	}
	final, miss, alternate, err := f.correctParking(c, f.beginMove(target), "")
	if err != nil || alternate || final.pose != target || math.Abs(miss-.67) > 1e-5 || len(trace.poses) != 1 || trace.flying != ",F" {
		t.Fatalf("expected one correction after release, got miss=%.3f alt=%t trace=%+v err=%v", miss, alternate, trace, err)
	}
}

func TestCameraFeedbackParkingAfterImportAndIdle(t *testing.T) {
	for _, mode := range []string{"manual", "idle", "timer", "preplaced"} {
		t.Run(mode, func(t *testing.T) {
			cfg := retentionConfig(t)
			ac := &cfg.AutoCapture
			trace := monitorRetention(t)
			goal := CameraPoseConfig{Position: CameraVector3Config{Y: -185}}
			head := CameraPoseConfig{Position: CameraVector3Config{Y: 15}}
			replies := CameraFeedback{
				Pose: func() (CameraPoseConfig, time.Time, uint64) {
					p := head
					p.Position.Y -= 15
					if len(trace.poses) > 1 {
						p.Position.Y, p.Position.Z = 9, -6
					}
					return p, time.Now(), 0
				},
				Head: func() (CameraPoseConfig, bool) { return head, true },
			}
			if mode == "manual" {
				setup, err := WriteParkingDolly(t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				start := time.Now()
				setup.SetParkingTarget(func() *CameraPoseConfig {
					if time.Since(start) < 600*time.Millisecond {
						t.Fatal("resolved before import")
					}
					return &goal
				}, ac.Idle, replies, "")
				if err := ParkCollageDolly(context.Background(), ac.OSC, &setup, nil); err != nil {
					t.Fatal(err)
				}
				if !setup.AlternatePark || setup.ParkingMiss != 185 || setup.ParkingPose.Position.Z != -6 || !setup.FlyingOffSentAt.After(setup.ParkingSentAt) {
					t.Fatalf("parking result %+v", setup)
				}
			} else {
				ac.Idle.Enabled = mode != "timer"
				ac.Idle.View.CoordinateSpace = "world"
				ac.Idle.View.Pose = goal
				if mode == "idle" {
					ac.Restore.Snapshot.Pose = &CameraPoseConfig{Position: CameraVector3Config{Y: 27}}
				}
				ac.Capture.PreplacedLocalAnchor = boolPtr(mode == "preplaced")
				c := oscClient{host: ac.OSC.Host, port: ac.OSC.SendPort}
				if err := c.open(); err != nil {
					t.Fatal(err)
				}
				defer c.close()
				r := AutoCaptureRunner{Config: cfg, Feedback: replies, CollageParkingPose: func() *CameraPoseConfig { return &goal }}
				r.finishUserCameraState(c, "test")
			}
			trace.assertReleased(t)
			if mode == "preplaced" {
				if len(trace.poses) != 0 {
					t.Fatal(trace.poses)
				}
			} else if len(trace.poses) != 2 || trace.poses[0] != -185 || trace.poses[1] != 9 {
				t.Fatalf("expected a single correction, got %v", trace.poses)
			}
		})
	}
}
