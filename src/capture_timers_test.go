package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
	"github.com/hatolife/ClipForVRChat/internal/collage"
)

// A real scheduler and local OSC sink. The named Spout inputs use the two
// test colors in TestMain, and never access a running VRChat or Discord.
func twoTimerApp(t *testing.T) (*App, appcore.Config) {
	t.Helper()
	t.Setenv("CLIP_TEST_SPOUT_INPUT", "1")
	a := newWorkspaceTestApp(t)
	cfg := a.currentConfig()
	cfg.Normalize()
	cfg.AutoCapture.Presence.WatchOutputLog = false
	cfg.AutoCapture.PlayerLocal.BasisSource = "manual"
	cfg.AutoCapture.Discord.Enabled = false
	cfg.AutoCapture.Capture.Mode = "photo"
	cfg.AutoCapture.Capture.ButtonReleaseDelayMS = 1
	cfg.AutoCapture.Restore.Enabled = false
	cfg.AutoCapture.Output.WriteEXIF = false
	cfg.AutoCapture.Views = []appcore.CameraViewConfig{{ID: "sample", Name: "sample", Enabled: true, CoordinateSpace: "world", Calibrated: true, SettleDelayMS: 1}}
	cfg.AutoCapture.Schedule.CaptureIntervalSec = 110
	cfg.MultiCamera.UploadDiscord = false
	cfg.ScheduledCollage = &collage.Layout{Width: 128, Height: 64, OnlyComposite: true,
		Panels: []collage.Panel{{Path: "0", Sender: "Left", Zoom: 1}, {Path: "1", Sender: "Right", Zoom: 1}},
		Cuts:   []collage.Cut{{Position: .5, Color: "#ffffff"}}}
	cfg.ScheduledSpout = &appcore.ScheduledSpoutConfig{Mode: appcore.ScheduledSpoutSenders}
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cfg.AutoCapture.Stream.SpoutHelperPath = path
	sink, port := listenAppOSCPackets(t)
	listener, receivePort := listenAppOSCPackets(t)
	listener.Close()
	cfg.AutoCapture.OSC.Host = "127.0.0.1"
	cfg.AutoCapture.OSC.SendPort = port
	cfg.AutoCapture.OSC.ReceivePort = receivePort
	t.Cleanup(func() { a.stopScheduledCamera(); a.link.Stop(); sink.Close() })
	return a, cfg
}

func awaitTimers(t *testing.T, a *App, ok func(CaptureSchedulesStatus) bool) CaptureSchedulesStatus {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		status := a.GetAutoCaptureStatus()
		if ok(status) {
			return status
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("unexpected timer state: %+v", a.GetAutoCaptureStatus())
	return CaptureSchedulesStatus{}
}

func TestTimerStateOnStartup(t *testing.T) {
	for _, tc := range []struct {
		name          string
		camera, multi bool
	}{
		{"off", false, false},
		{"camera", true, false},
		{"multi", false, true},
		{"both", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			previous, cfg := twoTimerApp(t)
			cfg.AutoCapture.Schedule.Enabled = tc.camera
			cfg.MultiCamera.Schedule.Enabled = tc.multi
			if err := appcore.SaveConfig(previous.configPath, cfg); err != nil {
				t.Fatal(err)
			}
			loaded, err := appcore.LoadConfig(previous.configPath)
			if err != nil {
				t.Fatal(err)
			}
			a := NewApp(previous.configPath, UIState{Mode: ModeResults, Config: loaded})
			a.startup(t.Context())
			defer a.link.StopTrace()
			defer a.link.Stop()
			defer a.stopScheduledCamera()
			s := awaitTimers(t, a, func(s CaptureSchedulesStatus) bool {
				return (s.Camera.NextAt != "") == tc.camera && (s.MultiCamera.NextAt != "") == tc.multi
			})
			if s.Camera.Enabled != tc.camera || s.MultiCamera.Enabled != tc.multi ||
				s.Camera.IntervalSec != 110 || s.MultiCamera.IntervalSec != 110 || (tc.multi && tc.camera && s.Camera.NextAt != s.MultiCamera.NextAt) ||
				s.Camera.ViewCount != 1 || s.MultiCamera.ViewCount != 2 {
				t.Fatalf("unexpected startup schedules: %+v", s)
			}
		})
	}
}

func TestCameraTargetsJoinAndLeaveOneCountdown(t *testing.T) {
	a, cfg := twoTimerApp(t)
	apply := func() {
		t.Helper()
		if _, err := a.ApplyConfig(cfg); err != nil {
			t.Fatal(err)
		}
	}
	cfg.AutoCapture.Schedule.Enabled = true
	apply()
	before := waitForAutoCapturePhase(t, a, appcore.AutoCapturePhaseWaiting)
	cfg.MultiCamera.Schedule.Enabled = true
	apply()
	both := awaitTimers(t, a, func(s CaptureSchedulesStatus) bool { return s.MultiCamera.NextAt != "" })
	if both.Camera != before || both.MultiCamera.ViewCount != 2 || both.MultiCamera.IntervalSec != 110 || both.MultiCamera.NextAt != before.NextAt || !both.MultiCamera.Enabled {
		t.Fatalf("start changed camera: %+v", both)
	}
	cfg.AutoCapture.Schedule.CaptureIntervalSec = 280
	apply()
	edited := awaitTimers(t, a, func(s CaptureSchedulesStatus) bool { return s.MultiCamera.NextAt != both.MultiCamera.NextAt })
	if edited.Camera.IntervalSec != 280 || edited.Camera.NextAt != edited.MultiCamera.NextAt || edited.MultiCamera.IntervalSec != 280 || edited.MultiCamera.NextAt == "" {
		t.Fatalf("edit did not reschedule both targets: %+v", edited)
	}
	cfg.AutoCapture.Schedule.Enabled = false
	apply()
	if stopped := a.GetAutoCaptureStatus(); stopped.Camera.Enabled || stopped.Camera.NextAt != "" || stopped.MultiCamera != edited.MultiCamera {
		t.Fatalf("stop changed multi: %+v", stopped)
	}
	cfg.AutoCapture.Schedule.Enabled = true
	apply()
	restarted := waitForAutoCapturePhase(t, a, appcore.AutoCapturePhaseWaiting)
	if a.GetAutoCaptureStatus().MultiCamera != edited.MultiCamera || restarted.NextAt != edited.MultiCamera.NextAt {
		t.Fatal("starting camera reset multi")
	}
	cfg.MultiCamera.Schedule.Enabled = false
	apply()
	if stopped := a.GetAutoCaptureStatus(); stopped.Camera != restarted || stopped.MultiCamera.Enabled || stopped.MultiCamera.NextAt != "" {
		t.Fatalf("stop changed camera: %+v", stopped)
	}
	cfg.AutoCapture.Schedule.Enabled = false
	apply()
	if stopped := a.GetAutoCaptureStatus(); stopped.Camera.Enabled || stopped.MultiCamera.Enabled || stopped.Camera.NextAt != "" || stopped.MultiCamera.NextAt != "" {
		t.Fatalf("not stopped: %+v", stopped)
	}
}

func TestStreamViewTestPreservesSpoutForMultiCameraTimer(t *testing.T) {
	a, cfg := twoTimerApp(t)
	cfg.AutoCapture.Capture.Mode = "stream"
	cfg.AutoCapture.Schedule.Enabled = false
	cfg.MultiCamera.Schedule.Enabled = true
	if _, err := a.ApplyConfig(cfg); err != nil {
		t.Fatal(err)
	}
	awaitTimers(t, a, func(s CaptureSchedulesStatus) bool { return s.MultiCamera.NextAt != "" })
	view := a.currentConfig()
	view.ScheduledCollage = nil // TestAutoCaptureView narrows its copy to one view.
	view.Normalize()
	if view.MultiCamera.Schedule.Enabled || !a.captureRunner(view, nil).KeepStreaming {
		t.Fatal("testing one view must leave Spout available to the active multi-camera timer")
	}
	cfg.MultiCamera.Schedule.Enabled = false
	if _, err := a.ApplyConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if a.captureRunner(view, nil).KeepStreaming {
		t.Fatal("view test retained an inactive timer")
	}
}

func startBothTimers(t *testing.T, a *App, cfg appcore.Config) CaptureSchedulesStatus {
	t.Helper()
	cfg.AutoCapture.Schedule.Enabled = true
	cfg.AutoCapture.Schedule.CaptureOnStart = true
	cfg.MultiCamera.Schedule.Enabled = true
	// Supply exactly one photo only when the normal camera releases its shutter.
	original := filepath.Join(cfg.AutoPhoto.PhotoDirectory, "VRChat_"+time.Now().Format("2006-01-02_15-04-05.000")+"_96x48.png")
	t.Cleanup(appcore.SetOSCTraceHandler(func(e appcore.OSCTraceEvent) {
		if e.Direction == "send" && e.Status == "ok" && e.Address == "/usercamera/Capture" && e.TypeTags == ",T" {
			writeTestPNG(t, original, 96, 48)
		}
	}))
	release, done, err := a.reserveCameraJob(t.Context(), cameraScheduledStream)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := a.ApplyConfig(cfg); err != nil {
		t.Fatal(err)
	}
	awaitTimers(t, a, func(s CaptureSchedulesStatus) bool {
		return s.Camera.Phase == appcore.AutoCapturePhaseQueued && s.MultiCamera.Phase == appcore.AutoCapturePhaseQueued
	})
	done()
	release()
	return awaitTimers(t, a, func(s CaptureSchedulesStatus) bool {
		return s.Camera.Phase == appcore.AutoCapturePhaseWaiting && s.MultiCamera.Phase == appcore.AutoCapturePhaseWaiting
	})
}

func TestMultiCameraInputFailureLeavesRegularPhotoAndCountdown(t *testing.T) {
	a, cfg := twoTimerApp(t)
	cfg.ScheduledCollage.Panels[1].Sender = "Missing"
	timers := startBothTimers(t, a, cfg)
	if timers.Camera.LastError != "" || !strings.Contains(timers.MultiCamera.LastError, "Missing") || timers.Camera.NextAt == "" || timers.MultiCamera.NextAt == "" {
		t.Fatalf("expected one failed timer with both next shots scheduled: %+v", timers)
	}
	saved, err := a.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	saved.MultiCamera.Schedule.Enabled = false
	if _, err = a.ApplyConfig(saved); err != nil {
		t.Fatal(err)
	}
	if got := a.GetAutoCaptureStatus(); got.Camera != timers.Camera || got.MultiCamera.LastError != "" || got.MultiCamera.NextAt != "" {
		t.Fatalf("stopping a failed timer changed the active timer: %+v", got)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.state.History) != 1 || len(a.state.Results) != 1 || a.state.Results[0].Width != 96 || a.state.Results[0].OutputPath == "" || a.cameraReleased != nil {
		t.Fatal("missing ordinary photo or saved incomplete multi-camera image")
	}
}

func TestTwoTimersShareCameraAndSaveSeparateImages(t *testing.T) {
	a, cfg := twoTimerApp(t)
	result := startBothTimers(t, a, cfg)
	if result.Camera.LastError != "" || result.MultiCamera.LastError != "" || result.Camera.NextAt == "" || result.Camera.NextAt != result.MultiCamera.NextAt {
		t.Fatalf("failed startup: %+v", result)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.state.History) != 2 || len(a.state.Results) != 2 || a.cameraReleased != nil {
		t.Fatalf("wanted one composite and one ordinary image: history=%d results=%d", len(a.state.History), len(a.state.Results))
	}
	logData, err := os.ReadFile(appcore.DiagnosticLogPath(a.configPath))
	multi := strings.Index(string(logData), "auto-capture batch begin: timer=マルチカメラ")
	ordinary := strings.Index(string(logData), "auto-capture batch begin: timer=カメラ")
	if err != nil || multi < 0 || ordinary <= multi {
		t.Fatalf("unexpected camera order: multi=%d ordinary=%d read=%v", multi, ordinary, err)
	}
	widths := map[int]bool{}
	for _, r := range a.state.Results {
		if r.Error != "" || r.OutputPath == "" {
			t.Fatal("missing saved output", r.Error)
		}
		widths[r.Width] = true
	}
	if !widths[96] || !widths[128] {
		t.Fatalf("outputs not independent: %v", widths)
	}
}

func TestTimerStopCancelsOnlyItsQueuedCapture(t *testing.T) {
	a, cfg := twoTimerApp(t)
	cfg.AutoCapture.Schedule.Enabled = true
	cfg.MultiCamera.Schedule.Enabled = true
	cfg.AutoCapture.Schedule.CaptureOnStart = true
	release, done, err := a.reserveCameraJob(t.Context(), cameraScheduledStream)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	defer release()
	if _, err := a.ApplyConfig(cfg); err != nil {
		t.Fatal(err)
	}
	before := awaitTimers(t, a, func(s CaptureSchedulesStatus) bool {
		return s.Camera.Phase == appcore.AutoCapturePhaseQueued && s.MultiCamera.Phase == appcore.AutoCapturePhaseQueued
	})
	a.mu.Lock()
	pending := a.timers[multiTimer].ctx
	current := a.timers[cameraTimer].ctx
	a.mu.Unlock()
	cfg.MultiCamera.Schedule.Enabled = false
	if _, err := a.ApplyConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if pending.Err() == nil || current.Err() != nil {
		t.Fatal("only the departing target should be cancelled")
	}
	after := a.GetAutoCaptureStatus()
	if after.Camera != before.Camera || after.MultiCamera.Phase != "stopped" || after.MultiCamera.LastError != "" {
		t.Fatalf("cancel leaked: %+v", after)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.state.History) != 0 || a.cameraReleased == nil || a.autoCapturePending != 1 {
		t.Fatal("cancelled capture obtained the camera")
	}
}

func TestJoinedTargetWaitsForNextTick(t *testing.T) {
	a, cfg := twoTimerApp(t)
	cfg.AutoCapture.Schedule.Enabled = true
	cfg.AutoCapture.Schedule.CaptureOnStart = true
	release, done, err := a.reserveCameraJob(t.Context(), cameraScheduledStream)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	defer release()
	apply := func() {
		t.Helper()
		if _, err := a.ApplyConfig(cfg); err != nil {
			t.Fatal(err)
		}
	}
	apply()
	awaitTimers(t, a, func(s CaptureSchedulesStatus) bool { return s.Camera.Phase == appcore.AutoCapturePhaseQueued })
	// Simulate switching the selected target during the first shot.
	cfg.MultiCamera.Schedule.Enabled = true
	apply()
	cfg.AutoCapture.Schedule.Enabled = false
	apply()
	release()
	s := awaitTimers(t, a, func(s CaptureSchedulesStatus) bool { return s.MultiCamera.Phase == appcore.AutoCapturePhaseWaiting })
	a.mu.Lock()
	defer a.mu.Unlock()
	if s.Camera.Enabled || s.MultiCamera.NextAt == "" || len(a.state.History) != 0 || s.MultiCamera.LastError != "" {
		t.Fatalf("a late join replayed startup: %+v", s)
	}
}

func TestSharedClockKeepsDeadlineAndComparisonOnJoin(t *testing.T) {
	a, cfg := twoTimerApp(t)
	cfg.AutoCapture.Schedule.CaptureOnStart = true
	cfg.MultiCamera.Schedule.Enabled = true
	apply := func() {
		t.Helper()
		if _, err := a.ApplyConfig(cfg); err != nil {
			t.Fatal(err)
		}
	}
	apply()
	first := awaitTimers(t, a, func(s CaptureSchedulesStatus) bool { return s.MultiCamera.NextAt != "" })
	a.mu.Lock()
	original := a.timers[multiTimer].comparison
	a.mu.Unlock()
	cfg.AutoCapture.Schedule.Enabled = true
	apply()
	both := a.GetAutoCaptureStatus()
	if both.Camera.NextAt != first.MultiCamera.NextAt || both.MultiCamera != first.MultiCamera || !both.Camera.Enabled {
		t.Fatalf("join changed deadline: %+v", both)
	}
	a.mu.Lock()
	if original == nil || original == a.timers[cameraTimer].comparison || a.timers[multiTimer].comparison != original || len(a.state.History) != 1 {
		t.Error("joining reset the active target or shared a comparison")
	}
	a.mu.Unlock()
	cfg.MultiCamera.Schedule.Enabled = false
	apply()
	cfg.MultiCamera.Schedule.Enabled = true
	apply()
	again := a.GetAutoCaptureStatus()
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.timers[multiTimer].comparison == original || again.MultiCamera.NextAt != both.Camera.NextAt || again.Camera != both.Camera || len(a.state.History) != 1 {
		t.Fatal("rejoining reused prior comparison or changed the clock")
	}
}

func TestQueuedTimerWaitsForReleaseNotPosting(t *testing.T) {
	a := newWorkspaceTestApp(t)
	release, done, err := a.reserveCameraJob(nil, cameraScheduled)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	defer done()
	queued := make(chan struct{})
	result := make(chan error, 1)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		unlock, finish, err := a.reserveCamera(ctx, cameraScheduledStream, func() { close(queued) })
		if err == nil {
			unlock()
			finish()
		}
		result <- err
	}()
	select {
	case <-queued:
	case <-time.After(time.Second):
		t.Fatal("missing queued status")
	}
	release()
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("waited for postprocessing")
	}
}
