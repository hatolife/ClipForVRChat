package appcore

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"testing"
)

func retentionConfig(t *testing.T) Config {
	t.Helper()
	conn, port := listenOSCUserCameraPackets(t)
	t.Cleanup(func() { conn.Close() })
	cfg := batchTestConfig(t, port)
	cfg.AutoPhoto.PhotoDirectory = t.TempDir()
	ac := &cfg.AutoCapture
	ac.Presence.OutputLogDirectory = t.TempDir()
	ac.Discord.Enabled = false
	ac.Discord.WebhookURL = ""
	ac.Views = ac.Views[:1]
	ac.Schedule.Enabled = true
	ac.Restore.Enabled = true
	ac.Restore.PreferSnapshot = true
	ac.Restore.Snapshot = AutoCaptureUserCameraState{
		Mode: intStatePtr(0), Streaming: boolPtr(false), Lock: boolPtr(true), Flying: boolPtr(true),
	}
	return cfg
}

// Both the OSC boolean and the compatibility integer must stay on throughout
// the operation. Checking only the final state misses OFF -> ON recovery.
type retentionTrace struct {
	on, onInt, off int
	poses          []float32
	locked, flying string
}

func monitorRetention(t *testing.T) *retentionTrace {
	t.Helper()
	trace := &retentionTrace{}
	t.Cleanup(SetOSCTraceHandler(func(e OSCTraceEvent) {
		if e.Direction != "send" || e.Status != "ok" {
			return
		}
		switch e.Address {
		case "/usercamera/Streaming":
			switch {
			case e.TypeTags == ",T":
				trace.on++
			case e.TypeTags == ",i" && binary.BigEndian.Uint32(e.Payload) == 1:
				trace.onInt++
			default:
				trace.off++
			}
		case "/usercamera/Mode":
			if binary.BigEndian.Uint32(e.Payload) != 2 {
				t.Error("shared camera changed out of Stream mode")
			}
		case "/usercamera/Close":
			t.Error("shared camera closed")
		case "/usercamera/Lock":
			trace.locked = e.TypeTags
		case "/usercamera/Flying":
			trace.flying = e.TypeTags
		case "/usercamera/Pose":
			trace.poses = append(trace.poses, math.Float32frombits(binary.BigEndian.Uint32(e.Payload[4:8])))
		}
	}))
	return trace
}

func (tr *retentionTrace) assertReleased(t *testing.T) {
	t.Helper()
	if tr.off != 0 || tr.locked != ",F" || tr.flying != ",F" {
		t.Fatalf("expected uninterrupted stream and released camera: %+v", tr)
	}
}

func TestSpoutRetentionParkingPriority(t *testing.T) {
	for _, tc := range []struct {
		name string
		want float32
	}{
		{"previous park", -99.5}, {"missing basis", -100}, {"idle", -80},
		{"snapshot", 12}, {"explicit fallback", 15}, {"preplaced", 0}, {"ordinary timer", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := retentionConfig(t)
			ac := &cfg.AutoCapture
			r := AutoCaptureRunner{CollageParkingPose: func() *CameraPoseConfig {
				if tc.name == "missing basis" {
					return nil
				}
				return &CameraPoseConfig{Position: CameraVector3Config{Y: -99.5}}
			}}
			switch tc.name {
			case "idle":
				ac.Idle.Enabled = true
				ac.Idle.View.CoordinateSpace = "world"
				ac.Idle.View.Pose.Position.Y = -80
				ac.Restore.Snapshot.Pose = &CameraPoseConfig{Position: CameraVector3Config{Y: 12}}
			case "snapshot":
				ac.Restore.Snapshot.Pose = &CameraPoseConfig{Position: CameraVector3Config{Y: 12}}
			case "explicit fallback":
				ac.Restore.Fallback.RestorePose = true
				ac.Restore.Fallback.Pose.Position.Y = 15
			case "preplaced":
				ac.Capture.PreplacedLocalAnchor = boolPtr(true)
			case "ordinary timer":
				r.CollageParkingPose = nil
			}
			r.Config = cfg
			trace := monitorRetention(t)
			c := oscClient{host: ac.OSC.Host, port: ac.OSC.SendPort}
			if err := c.open(); err != nil {
				t.Fatal(err)
			}
			defer c.close()
			r.finishUserCameraState(c, "retention-test")
			trace.assertReleased(t)
			n := len(trace.poses)
			if (tc.want == 0 && n != 0) || (tc.want != 0 && (n == 0 || trace.poses[n-1] != tc.want)) {
				t.Fatalf("parking heights: %v, want final %v", trace.poses, tc.want)
			}
		})
	}
}

func TestSpoutRetentionScope(t *testing.T) {
	cfg := retentionConfig(t)
	r := AutoCaptureRunner{Config: cfg}
	ac := &r.Config.AutoCapture
	if !r.preserveSpout() {
		t.Fatal("timer must retain Spout")
	}
	ac.Schedule.Enabled = false
	if r.preserveSpout() {
		t.Fatal("ordinary standalone capture should still release a new stream")
	}
	ac.Restore.Snapshot.Streaming = boolPtr(true)
	if !r.preserveSpout() {
		t.Fatal("existing stream should not be toggled")
	}
	ac.Capture.Mode = "photo"
	ac.Schedule.Enabled = true
	if r.preserveSpout() {
		t.Fatal("photo mode must retain its original behavior")
	}
}

// The embedded build also asks for a warm-up frame after changing the pose.
type retentionSession struct{ *batchTestSession }

func (s *retentionSession) Warmup() (spoutCaptureSessionResponse, error) {
	return spoutCaptureSessionResponse{SpoutCaptureResult: SpoutCaptureResult{OK: true, Frame: 1}}, nil
}

func TestSpoutRetentionThroughBatch(t *testing.T) {
	for _, stage := range []string{"ready", "recovery", "missing", "start failure", "capture cancel", "one shot"} {
		t.Run(stage, func(t *testing.T) {
			preserveBatchTestHooks(t)
			cfg := retentionConfig(t)
			trace := monitorRetention(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			r := AutoCaptureRunner{Config: cfg, RequireSession: true}
			if stage == "one shot" {
				r.Config.AutoCapture.Schedule.Enabled = false
				r.KeepStreaming = true
			}
			checks, captures, frames := 0, 0, 0
			r.OnSpoutFrame = func() { frames++ }
			autoCaptureListSpoutSenders = func(context.Context, AutoCaptureStreamConfig, string) (SpoutListResult, error) {
				checks++
				if stage == "missing" || stage == "recovery" && checks < 3 {
					return SpoutListResult{OK: true}, nil
				}
				return SpoutListResult{OK: true, Senders: []SpoutSenderInfo{{Name: "VRCSender1"}}}, nil
			}
			startErr := errors.New("start failed")
			autoCaptureStartSpoutSession = func(_ context.Context, _ AutoCaptureStreamConfig, dir, _ string) (autoCaptureSpoutSession, error) {
				if stage == "start failure" {
					return nil, startErr
				}
				return &retentionSession{&batchTestSession{
					capture: func() (spoutCaptureSessionResponse, error) {
						captures++
						if stage == "capture cancel" {
							cancel()
						}
						return spoutCaptureSessionResponse{Index: 1, SpoutCaptureResult: SpoutCaptureResult{OK: true}}, nil
					},
					finish: func() (map[int]SpoutCaptureResult, error) {
						trace.assertReleased(t)
						path := filepath.Join(dir, "frame-0001.png")
						writeVariedPNG(t, path)
						return map[int]SpoutCaptureResult{1: {OK: true, OutputPath: path, Width: 32, Height: 32}}, nil
					},
					abort: func() {},
				}}, nil
			}
			results, err := r.RunOnce(ctx)
			trace.assertReleased(t)
			if frames != captures {
				t.Errorf("expected one notification per received frame, got %d for %d", frames, captures)
			}
			switch stage {
			case "missing":
				if err == nil || captures != 0 || checks != 3 {
					t.Fatalf("missing sender: err=%v captures=%d checks=%d", err, captures, checks)
				}
			case "start failure":
				if !errors.Is(err, startErr) {
					t.Fatal(err)
				}
			case "capture cancel":
				if !errors.Is(err, context.Canceled) || captures != 1 {
					t.Fatalf("cancellation: err=%v captures=%d", err, captures)
				}
			default:
				if err != nil || len(results) != 1 || results[0].Error != "" || results[0].SourcePath == "" || captures != 1 {
					t.Fatalf("batch: err=%v results=%+v captures=%d", err, results, captures)
				}
			}
			if stage == "recovery" || stage == "missing" {
				if trace.on != 2 || trace.onInt != 2 {
					t.Fatalf("expected two ON-only attempts: %+v", trace)
				}
			} else if trace.on+trace.onInt != 0 {
				t.Fatal("already available sender should not be restarted")
			}
		})
	}
}

type batchTestSession struct {
	capture func() (spoutCaptureSessionResponse, error)
	finish  func() (map[int]SpoutCaptureResult, error)
	abort   func()
}

func (s *batchTestSession) Capture() (spoutCaptureSessionResponse, error) { return s.capture() }
func (s *batchTestSession) Finish() (map[int]SpoutCaptureResult, error) {
	return s.finish()
}
func (s *batchTestSession) Abort() { s.abort() }

func batchTestConfig(t *testing.T, port int) Config {
	t.Helper()
	cfg := DefaultConfig()
	cfg.DiagnosticLogPath = filepath.Join(t.TempDir(), "capture.log")
	cfg.AutoCapture.OSC.Host = "127.0.0.1"
	cfg.AutoCapture.OSC.SendPort = port
	cfg.AutoCapture.Capture.Mode = "stream"
	cfg.AutoCapture.Capture.PreplacedLocalAnchor = boolPtr(false)
	cfg.AutoCapture.Capture.OpenCameraBeforeBatch = false
	cfg.AutoCapture.Capture.SettleDelayMS = 1
	cfg.AutoCapture.Stream.RecoveryOnDelayMS = 0
	cfg.AutoCapture.Stream.RecoveryOffDelayMS = 0
	cfg.AutoCapture.Stream.RecoveryRestartDelayMS = 0
	cfg.AutoCapture.Output.Directory = t.TempDir()
	cfg.AutoCapture.Presence.WatchOutputLog = false
	cfg.AutoCapture.Restore.Enabled = false
	cfg.AutoCapture.Idle.Enabled = false
	cfg.AutoCapture.Views = nil
	for i := 0; i < 5; i++ {
		cfg.AutoCapture.Views = append(cfg.AutoCapture.Views, CameraViewConfig{
			ID: fmt.Sprintf("view-%d", i), Name: "view", Enabled: true,
			CoordinateSpace: "world", Calibrated: true, SettleDelayMS: 1,
		})
	}
	return cfg
}

func preserveBatchTestHooks(t *testing.T) {
	t.Helper()
	list, start, frame := autoCaptureListSpoutSenders, autoCaptureStartSpoutSession, autoCaptureSpoutFrame
	t.Cleanup(func() {
		autoCaptureListSpoutSenders, autoCaptureStartSpoutSession, autoCaptureSpoutFrame = list, start, frame
	})
}
