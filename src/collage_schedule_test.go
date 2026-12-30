package main

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
	"github.com/hatolife/ClipForVRChat/internal/collage"
)

func TestCollageWaitsOnlyForScheduledCamera(t *testing.T) {
	a := &App{configPath: filepath.Join(t.TempDir(), "config.json")}
	release, done, err := a.reserveCameraJob(nil, cameraScheduledStream)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	defer release()
	result := make(chan error, 1)
	go func() {
		releaseNext, doneNext, err := a.reserveCollageJob()
		if err == nil {
			releaseNext()
			doneNext()
		}
		result <- err
	}()
	select {
	case err := <-result:
		t.Fatalf("camera not yet restored: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	release()
	release() // postprocessing is still active
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("collage waited for postprocessing")
	}
	if a.cameraReleased != nil || a.autoCapturePending != 1 {
		t.Fatal("camera reservation or pending count leaked")
	}
	releaseManual, doneManual, err := a.reserveAutoCaptureJob()
	if err != nil {
		t.Fatal(err)
	}
	defer doneManual()
	defer releaseManual()
	if _, _, err := a.reserveCollageJob(); err == nil {
		t.Fatal("concurrent manual capture allowed")
	}
}

func TestCollageCameraWaitHonorsShutdown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := &App{ctx: ctx, configPath: filepath.Join(t.TempDir(), "config.json")}
	release, done, err := a.reserveCameraJob(nil, cameraScheduled)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	defer release()
	cancel()
	if _, _, err := a.reserveCollageJob(); !errors.Is(err, context.Canceled) {
		t.Fatalf("shutdown while waiting: %v", err)
	}
}

func TestCollageTemporaryHandsCameraToTimerBeforeSaving(t *testing.T) {
	a := &App{configPath: filepath.Join(t.TempDir(), "config.json")}
	release, done, err := a.reserveCameraJob(nil, cameraTemporaryDolly)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	defer release()
	result := make(chan error, 1)
	go func() {
		releaseTimer, doneTimer, err := a.reserveCameraJob(context.Background(), cameraScheduledStream)
		if err == nil {
			releaseTimer()
			doneTimer()
		}
		result <- err
	}()
	select {
	case err := <-result:
		t.Fatalf("timer did not wait for temporary Dolly: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	release()
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("timer waited for image delivery")
	}
	if a.cameraReleased != nil || a.autoCapturePending != 1 {
		t.Fatal("camera reservation or pending count leaked")
	}
}

func TestCollageTimerWaitCancellationAndExclusions(t *testing.T) {
	a := &App{configPath: filepath.Join(t.TempDir(), "config.json")}
	release, done, err := a.reserveCameraJob(nil, cameraTemporaryDolly)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	defer release()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, _, err := a.reserveCameraJob(ctx, cameraScheduledStream)
		result <- err
	}()
	select {
	case err := <-result:
		t.Fatalf("timer did not wait: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("timer stop: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("timer stop blocked while waiting")
	}
	if a.autoCapturePending != 1 || a.cameraOwner != cameraTemporaryDolly {
		t.Fatal("stopping timer disturbed manual capture")
	}
	for _, kind := range []cameraJobKind{cameraManual, cameraScheduled, cameraCollage, cameraTemporaryDolly} {
		if kind.waitsFor(cameraTemporaryDolly) {
			t.Fatalf("unexpected wait for unrelated operation: %v", kind)
		}
	}
	for _, owner := range []cameraJobKind{cameraManual, cameraScheduled, cameraScheduledStream, cameraCollage} {
		if cameraScheduledStream.waitsFor(owner) {
			t.Fatalf("timer would follow a non-temporary operation: %v", owner)
		}
	}
}

func TestCollageParkingAndTestCaptureRetainScheduledStream(t *testing.T) {
	cfg := appcore.DefaultConfig()
	cfg.AutoCapture.Capture.Mode = "stream"
	cfg.AutoCapture.PlayerLocal.BasisSource = appcore.PlayerLocalBasisSourceManual
	cfg.AutoCapture.PlayerLocal.Calibrated = true
	cfg.AutoCapture.PlayerLocal.BasisPose.Position.Y = 1.25
	cfg.AutoCapture.Idle.Enabled = false
	cfg.AutoCapture.Schedule.Enabled = true
	cfg.AutoCapture.Views = []appcore.CameraViewConfig{{ID: "one", Enabled: true, CoordinateSpace: "world"}}
	a := NewApp(filepath.Join(t.TempDir(), "config.json"), UIState{Config: cfg})
	if a.collageParkingForBatch(cfg) != nil {
		t.Fatal("ordinary capture must not acquire a Dolly parking position")
	}
	a.collageParked.Store(true)
	r := a.captureRunner(cfg, func() {})
	r.Config.AutoCapture.Schedule.Enabled = false
	if !r.KeepStreaming || r.CollageParkingPose == nil {
		t.Fatal("one-shot lost the pending schedule or the previous park")
	}
	if p := r.CollageParkingPose(); p == nil || p.Position.Y != -98.75 {
		t.Fatalf("unexpected player-local parking pose: %+v", p)
	}
	cfg.AutoCapture.Capture.Mode = "photo"
	if a.collageParkingForBatch(cfg) != nil {
		t.Fatal("photo mode acquired a stream parking position")
	}
}

func TestCollageScheduleStopDoesNotReportFailedPhoto(t *testing.T) {
	cfg := appcore.DefaultConfig()
	cfg.AutoCapture.Schedule.Enabled = true
	cfg.AutoCapture.Capture.Mode = "stream"
	a := NewApp(filepath.Join(t.TempDir(), "config.json"), UIState{Config: cfg, Message: "停止済み"})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	a.runAutoCaptureBatch(ctx, cfg)
	if a.state.Message != "停止済み" || len(a.state.Results) != 0 || a.autoCapturePending != 0 {
		t.Fatal("cancelled timer ran a capture")
	}
}

func TestCollageScheduleUsesDistinctViewsWithoutMovingNextCapture(t *testing.T) {
	a := newWorkspaceTestApp(t)
	cfg := a.currentConfig()
	cfg.AutoCapture.Schedule.Enabled = true
	cfg.AutoCapture.OSC.Host = "127.0.0.1"
	conn, port := listenAppOSCPackets(t)
	conn.Close()
	cfg.AutoCapture.OSC.ReceivePort = port
	defer a.link.Stop()
	if _, err := a.ApplyConfig(cfg); err != nil {
		t.Fatal(err)
	}
	before := waitForAutoCapturePhase(t, a, appcore.AutoCapturePhaseWaiting)
	photoKey := photoWatcherKey(cfg)
	cfg.ScheduledCollage = &collage.Layout{
		Width: 128, Height: 64, OnlyComposite: true,
		Panels: []collage.Panel{{Path: "0", View: "front", Zoom: 1}, {Path: "1", View: "front", Zoom: 1}},
		Cuts:   []collage.Cut{{Position: 0.5, Color: "#ffffff"}},
	}
	if _, err := a.ApplyConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if got := a.GetAutoCaptureStatus(); got.NextAt != before.NextAt || got.ViewCount != 1 || got.Phase != before.Phase {
		t.Fatalf("status after enabling collage = %+v, before = %+v", got, before)
	}
	if photoWatcherKey(cfg) != photoKey {
		t.Fatal("changing the layout restarted unrelated photo watchers")
	}
	stored, err := appcore.LoadConfig(a.configPath)
	if err != nil || stored.ScheduledCollage == nil || len(stored.ScheduledCollage.Panels) != 2 {
		t.Fatalf("layout not persisted: %v", err)
	}
	cfg.ScheduledCollage = nil
	if _, err := a.ApplyConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if got := a.GetAutoCaptureStatus(); got.NextAt != before.NextAt || got.ViewCount != before.ViewCount {
		t.Fatalf("status after restoring regular capture = %+v", got)
	}
	cfg.AutoCapture.Schedule.Enabled = false
	if _, err := a.ApplyConfig(cfg); err != nil {
		t.Fatal(err)
	}
}
