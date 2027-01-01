package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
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
	a.runAutoCaptureBatch(scheduledCapture{multiTimer, ctx, nil}, cfg, nil)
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
	if got := a.GetAutoCaptureStatus(); got.Camera != before || got.MultiCamera.ViewCount != 1 || got.MultiCamera.Enabled {
		t.Fatalf("status after enabling collage = %+v, before = %+v", got, before)
	}
	if photoWatcherKey(cfg) != photoKey {
		t.Fatal("changing the layout restarted unrelated photo watchers")
	}
	stored, err := appcore.LoadConfig(a.configPath)
	if err != nil || stored.ScheduledCollage == nil || len(stored.ScheduledCollage.Panels) != 2 {
		t.Fatalf("layout not persisted: %v", err)
	}
	cfg.ScheduledSpout = &appcore.ScheduledSpoutConfig{Mode: appcore.ScheduledSpoutSenders}
	cfg.ScheduledCollage.Panels = []collage.Panel{{Path: "0", Sender: "Left", Zoom: 1}, {Path: "1", Sender: "Right", Zoom: 1}}
	if _, err := a.ApplyConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if got := a.GetAutoCaptureStatus(); got.Camera != before || got.MultiCamera.ViewCount != 2 || photoWatcherKey(cfg) != photoKey {
		t.Fatalf("switching to Spout changed timer or watchers: %+v", got)
	}
	stored, err = appcore.LoadConfig(a.configPath)
	if err != nil || stored.ScheduledSpout == nil || stored.ScheduledSpout.Mode != appcore.ScheduledSpoutSenders || stored.ScheduledCollage.Panels[1].Sender != "Right" {
		t.Fatalf("sender settings were lost: %v", err)
	}
	cfg.ScheduledCollage = nil
	if _, err := a.ApplyConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if got := a.GetAutoCaptureStatus(); got.Camera != before || got.MultiCamera.ViewCount != 0 || a.currentConfig().ScheduledSpout != nil {
		t.Fatalf("status after restoring regular capture = %+v", got)
	}
	cfg.AutoCapture.Schedule.Enabled = false
	if _, err := a.ApplyConfig(cfg); err != nil {
		t.Fatal(err)
	}
}

// Missing sources and invalid modes must never switch to a regular camera or an unrelated sender.
func TestScheduledSpoutNoFallback(t *testing.T) {
	a := newWorkspaceTestApp(t)
	cfg := a.currentConfig()
	cfg.AutoCapture.Presence.WatchOutputLog = true
	cfg.ScheduledCollage = &collage.Layout{
		Width: 128, Height: 64, Panels: []collage.Panel{{Path: "0", Zoom: 1}, {Path: "1", Zoom: 1}},
		Cuts: []collage.Cut{{Position: .5, Color: "#ffffff"}},
	}
	cfg.ScheduledSpout = &appcore.ScheduledSpoutConfig{Mode: appcore.ScheduledSpoutSenders}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if err := a.link.WaitForCaptureReady(ctx, cfg.ForCameraSchedule(true), time.Second); err != nil {
		t.Fatalf("named senders must not wait on AvatarBeacon or world information: %v", err)
	}
	for mode, reason := range map[string]string{appcore.ScheduledSpoutSenders: "入力", "invalid": "撮影方式"} {
		cfg.ScheduledSpout.Mode = mode
		a.runAutoCaptureBatch(scheduledCapture{multiTimer, t.Context(), nil}, cfg, nil)
		if got := a.GetAutoCaptureStatus().MultiCamera.LastError; !strings.Contains(got, reason) || len(a.state.Results) != 0 || a.autoCapturePending != 0 || a.cameraReleased != nil {
			t.Fatalf("unexpected fallback or leaked camera for %s: %q", mode, got)
		}
	}
}

// Use the test binary as an isolated Spout input on Windows as well as Linux.
// Only the child process started by the named-input test takes this path.
func TestMain(m *testing.M) {
	if os.Getenv("CLIP_TEST_SPOUT_INPUT") == "1" && len(os.Args) == 2 && os.Args[1] == "--collage-in" {
		in := bufio.NewReader(os.Stdin)
		name, err := in.ReadString('\n')
		if err != nil {
			os.Exit(1)
		}
		pixel := map[string][4]byte{"Left\n": {255, 0, 0, 255}, "Right\n": {0, 255, 0, 255}}
		rgba, ok := pixel[name]
		if frame, err := in.ReadByte(); err != nil || frame != 'F' || !ok {
			os.Exit(2)
		}
		if binary.Write(os.Stdout, binary.LittleEndian, [4]uint32{1, 1, 1, 0}) != nil {
			os.Exit(3)
		}
		if _, err := os.Stdout.Write(rgba[:]); err != nil {
			os.Exit(4)
		}
		_, _ = io.Copy(io.Discard, in)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestScheduledSpoutNamedInputs(t *testing.T) {
	t.Setenv("CLIP_TEST_SPOUT_INPUT", "1")
	a := newWorkspaceTestApp(t)
	cfg := a.currentConfig()
	cfg.AutoCapture.Output.ImageFormat = "png"
	cfg.AutoCapture.Discord.Enabled = false
	cfg.AutoCapture.Presence.WatchOutputLog = false
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cfg.AutoCapture.Stream.SpoutHelperPath = executable
	cfg.ScheduledCollage = &collage.Layout{Width: 128, Height: 64,
		Panels: []collage.Panel{{Path: "0", Sender: "Left", Zoom: 1}, {Path: "1", Sender: "Missing", Zoom: 1}},
		Cuts:   []collage.Cut{{Position: .5, Color: "#ffffff"}}}
	cfg.ScheduledSpout = &appcore.ScheduledSpoutConfig{Mode: appcore.ScheduledSpoutSenders}
	a.runAutoCaptureBatch(scheduledCapture{multiTimer, t.Context(), nil}, cfg, nil)
	if len(a.state.Results) != 0 || !strings.Contains(a.GetAutoCaptureStatus().MultiCamera.LastError, "Missing") {
		t.Fatal("incomplete composite was saved or failure not reported")
	}
	cfg.ScheduledCollage.Panels[1].Sender = "Right"
	for i := 1; i <= 2; i++ {
		a.runAutoCaptureBatch(scheduledCapture{multiTimer, t.Context(), nil}, cfg, nil)
		if got := a.GetAutoCaptureStatus().MultiCamera; got.LastError != "" || len(a.state.Results) != i || len(a.state.History) != i {
			t.Fatalf("scheduled batch %d: %+v results=%d history=%d", i, got, len(a.state.Results), len(a.state.History))
		}
		result := a.state.Results[0]
		if result.Kind != appcore.SourceAutoCapture || filepath.Dir(result.OutputPath) != cfg.AutoCapture.Output.Directory || result.Width != 128 || result.Height != 64 {
			t.Fatalf("wrong scheduled output: %+v", result)
		}
		img, _, err := appcore.DecodeImageFile(result.OutputPath)
		if err != nil {
			t.Fatal(err)
		}
		r, g, _, _ := img.At(32, 32).RGBA()
		r2, g2, _, _ := img.At(96, 32).RGBA()
		if r <= g || r2 >= g2 {
			t.Fatal("wrong input order")
		}
	}
	if len(a.collageInputs.frames) != 0 || a.collageParked.Load() {
		t.Fatal("named inputs changed editor or Dolly state")
	}
	cfg.MultiCamera.Schedule.Enabled = true
	comparison := &appcore.CaptureComparison{}
	for range 2 {
		a.runAutoCaptureBatch(scheduledCapture{multiTimer, t.Context(), comparison}, cfg, nil)
	}
	if got := a.GetAutoCaptureStatus().MultiCamera; got.LastError != "" || got.LastNotice == "" || len(a.state.Results) != 3 || len(a.state.History) != 3 {
		t.Fatalf("duplicate changed history: %+v results=%d history=%d", got, len(a.state.Results), len(a.state.History))
	}
}

func TestSimilarCaptureNoticeAndVisibility(t *testing.T) {
	results := []appcore.Result{
		{SkippedSave: true, SkippedPost: true, PhotoRecycled: true},
		{SkippedSave: true, PhotoRetained: true},
		{OutputPath: "saved.png", SkippedPost: true},
		{Error: "failed"},
	}
	got := similarCaptureNotice(results)
	for _, part := range []string{"保存2件", "投稿2件", "原本1枚をごみ箱", "原本1枚を残し"} {
		if !strings.Contains(got, part) {
			t.Fatal(got)
		}
	}
	if visible := autoCaptureVisibleResults(results); len(visible) != 2 || visible[0].OutputPath == "" || visible[1].Error == "" {
		t.Fatal("missing local result or error, or skipped result became visible")
	}
	if len(autoCaptureVisibleResults(results[:2])) != 0 || similarCaptureNotice(results[3:]) != "" {
		t.Fatal("empty batch produced a result or stale notice")
	}
}

func TestScheduledPhotoKeepsOriginalWhenRecyclingDisabled(t *testing.T) {
	a := newWorkspaceTestApp(t)
	cfg := a.currentConfig()
	sink, port := listenAppOSCPackets(t)
	defer sink.Close()
	ac := &cfg.AutoCapture
	ac.OSC.Host, ac.OSC.SendPort = "127.0.0.1", port
	ac.PlayerLocal.BasisSource = "manual"
	ac.Presence.WatchOutputLog = false
	ac.Presence.OutputLogDirectory = t.TempDir()
	ac.Schedule.Enabled = true
	ac.Capture.Mode = "photo"
	ac.Capture.ButtonReleaseDelayMS = 1
	ac.Restore.Enabled = false
	ac.Output.WriteEXIF = false
	ac.Views = []appcore.CameraViewConfig{{ID: "a", Name: "a", Enabled: true, CoordinateSpace: "world", Calibrated: true, SettleDelayMS: 1}}
	ac.Similarity.RecyclePhotoOriginals = false
	cfg.AutoPhoto.Enabled = true
	a.state.Config = cfg
	var photos []string
	t.Cleanup(appcore.SetOSCTraceHandler(func(e appcore.OSCTraceEvent) {
		if e.Direction == "send" && e.Status == "ok" && e.Address == "/usercamera/Capture" && e.TypeTags == ",T" {
			p := filepath.Join(cfg.AutoPhoto.PhotoDirectory, "VRChat_"+time.Now().Format("2006-01-02_15-04-05.000")+"_128x64.png")
			writeTestPNG(t, p, 128, 64)
			photos = append(photos, p)
		}
	}))
	comparison := &appcore.CaptureComparison{}
	for range 2 {
		a.runAutoCaptureBatch(scheduledCapture{cameraTimer, t.Context(), comparison}, cfg, nil)
	}
	status := a.GetAutoCaptureStatus().Camera
	if len(photos) != 2 || status.LastError != "" || !strings.Contains(status.LastNotice, "原本1枚を残しました") ||
		len(a.state.Results) != 1 || len(a.state.History) != 1 {
		t.Fatalf("photos=%d results=%d history=%d status=%+v", len(photos), len(a.state.Results), len(a.state.History), status)
	}
	for _, p := range photos {
		if _, err := os.Stat(p); err != nil || !a.photoSuppression.ShouldSkip(p) {
			t.Fatalf("missing original or unguarded duplicate post: %v", err)
		}
	}
	// Starting a new timer must capture a fresh first image.
	a.runAutoCaptureBatch(scheduledCapture{cameraTimer, t.Context(), &appcore.CaptureComparison{}}, cfg, nil)
	if len(a.state.History) != 2 || a.GetAutoCaptureStatus().Camera.LastNotice != "" {
		t.Fatal("restart retained comparison or notice")
	}
}

func TestShutdownWaitsForScheduledCameraRelease(t *testing.T) {
	a := newWorkspaceTestApp(t)
	ctx, cancel := context.WithCancel(a.ctx)
	defer cancel()
	a.autoCancel = cancel
	release, done, err := a.reserveCameraJob(ctx, cameraScheduledStream)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	defer release()
	stopped := make(chan struct{})
	go func() {
		a.stopScheduledCamera()
		close(stopped)
	}()
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("running timer was not cancelled")
	}
	select {
	case <-stopped:
		t.Fatal("shutdown returned before parking completed")
	case <-time.After(25 * time.Millisecond):
	}
	release()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("shutdown waited for saving after camera release")
	}
}
