package main

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
)

func newWorkspaceTestApp(t *testing.T) *App {
	t.Helper()
	cfg := appcore.DefaultConfig()
	cfg.AutoPhoto.PhotoDirectory = t.TempDir()
	cfg.AutoCapture.Output.Directory = t.TempDir()
	cfg.AutoCapture.Schedule.CaptureOnStart = false
	cfg.Normalize()
	app := NewApp(filepath.Join(tempDirForBackgroundTasks(t), "config.json"), UIState{Config: cfg})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	app.ctx = ctx
	return app
}

// tempDirForBackgroundTasks は監視などが停止時の記録を書き終えるまで、削除をやり直す一時フォルダーを返す。
func tempDirForBackgroundTasks(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "clipforvrchat-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		deadline := time.Now().Add(5 * time.Second)
		for {
			time.Sleep(20 * time.Millisecond)
			err := os.RemoveAll(dir)
			if err == nil {
				return
			}
			if time.Now().After(deadline) {
				t.Errorf("一時フォルダーを削除できません: %v", err)
				return
			}
		}
	})
	return dir
}

func waitForAutoCapturePhase(t *testing.T, app *App, phase string) AutoCaptureStatus {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if status := app.GetAutoCaptureStatus().Camera; status.Phase == phase {
			return status
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("phase = %q, want %q", app.GetAutoCaptureStatus().Camera.Phase, phase)
	return AutoCaptureStatus{}
}

func TestApplyConfigKeepsNextCaptureTimeWhenOnlyViewsChange(t *testing.T) {
	app := newWorkspaceTestApp(t)
	cfg := app.state.Config
	cfg.AutoCapture.Schedule.Enabled = true
	if _, err := app.ApplyConfig(cfg); err != nil {
		t.Fatal(err)
	}
	before := waitForAutoCapturePhase(t, app, appcore.AutoCapturePhaseWaiting)
	if before.NextAt == "" || before.ViewCount != 3 {
		t.Fatalf("status = %+v", before)
	}
	cfg.AutoCapture.Views = append([]appcore.CameraViewConfig(nil), cfg.AutoCapture.Views...)
	cfg.AutoCapture.Views[0].Enabled = false
	if _, err := app.ApplyConfig(cfg); err != nil {
		t.Fatal(err)
	}
	after := app.GetAutoCaptureStatus().Camera
	if after.NextAt != before.NextAt || after.ViewCount != 2 {
		t.Fatalf("after = %+v, before = %+v", after, before)
	}
	app.mu.Lock()
	live := app.autoCaptureLiveConfig
	app.mu.Unlock()
	if live == nil || live.AutoCapture.Views[0].Enabled {
		t.Fatal("the running schedule must use the edited views")
	}
	cfg.AutoCapture.Schedule.CaptureIntervalSec = 600
	if _, err := app.ApplyConfig(cfg); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	if changed := waitForAutoCapturePhase(t, app, appcore.AutoCapturePhaseWaiting); changed.NextAt == before.NextAt {
		t.Fatal("changing the interval must reschedule")
	}
	cfg.AutoCapture.Schedule.Enabled = false
	if _, err := app.ApplyConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if status := app.GetAutoCaptureStatus().Camera; status.Phase != appcore.AutoCapturePhaseStopped || status.NextAt != "" {
		t.Fatalf("stopped status = %+v", status)
	}
}

func TestApplyConfigRefusesWhileSettingsDraftIsDirty(t *testing.T) {
	app := newWorkspaceTestApp(t)
	app.settingsDraftDirty = true
	if _, err := app.ApplyConfig(app.state.Config); err == nil {
		t.Fatal("expected an error")
	}
	if appcore.ConfigExists(app.configPath) {
		t.Fatal("config must not be written")
	}
}

func TestPhotoHandlerServesOnlyHistoryImages(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	imagePath := filepath.Join(filepath.Dir(configPath), "photo.png")
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 1200, 600))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(imagePath, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := appcore.SaveHistory(appcore.HistoryPath(configPath), []appcore.HistoryEntry{{ID: "one", OutputPath: imagePath}, {ID: "gone", OutputPath: imagePath + ".missing"}}); err != nil {
		t.Fatal(err)
	}
	handler := newPhotoHandler(configPath)
	get := func(url string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, url, nil))
		return recorder
	}
	for range 2 {
		response := get("/clip-photo/one?w=300")
		if response.Code != http.StatusOK {
			t.Fatalf("code = %d", response.Code)
		}
		img, _, err := image.DecodeConfig(response.Body)
		if err != nil || img.Width != 300 || img.Height != 150 {
			t.Fatalf("image = %+v err = %v", img, err)
		}
	}
	for _, url := range []string{"/clip-photo/gone", "/clip-photo/other", "/clip-photo/../config.json", "/clip-photo/", "/index.html"} {
		if response := get(url); response.Code != http.StatusNotFound {
			t.Fatalf("%s: code = %d", url, response.Code)
		}
	}
}

func TestDiagnosticHistoryOmitsUserNames(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "history.json")
	if err := appcore.SaveHistory(path, []appcore.HistoryEntry{{ID: "one", WorldName: "Test World", Users: []string{"SecretFriend", "Other"}}}); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	if err := addHistoryWithoutUsersToDirectory(out, "history.json", path, newDiagnosticPathRedactor(filepath.Join(dir, "config.json"))); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(out, "history.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "SecretFriend") || !strings.Contains(string(data), `"userCount": 2`) {
		t.Fatalf("history = %s", data)
	}
}

func TestMiniWindowOffsetUsesPhysicalPixels(t *testing.T) {
	if got := miniWindowOffset(2880, 1920, 0, 400); got != 2280 {
		t.Fatalf("offset = %d", got)
	}
	if got := miniWindowOffset(0, 300, 0, 400); got != 0 {
		t.Fatalf("offset = %d", got)
	}
}

func TestMiniWindowFitsWorkArea(t *testing.T) {
	if got := miniWindowOffset(3840, 3840, 3778, 344+24); got != 3410 {
		t.Fatalf("side taskbar: x=%d", got)
	}
	if got := miniWindowOffset(2880, 1920, 2790, 400); got != 2190 {
		t.Fatalf("150%% scale: x=%d", got)
	}
	if got := miniWindowOffset(600, 600, 380, 430); got != 0 {
		t.Fatalf("small work area: y=%d", got)
	}
}

func TestUnchangedViewsOnlyWarnForCompletedStreamSchedule(t *testing.T) {
	a := newWorkspaceTestApp(t)
	cfg := &a.state.Config
	ac := &cfg.AutoCapture
	ac.Schedule.Enabled = true
	ac.Capture.Mode = "stream"
	ac.Capture.PreplacedLocalAnchor = nil
	ac.Views = []appcore.CameraViewConfig{{Enabled: true, ID: "first"}, {Enabled: true, ID: "second"}}
	a.timers[cameraTimer].unchangedViews = true
	status := a.GetAutoCaptureStatus().Camera
	if !status.UnchangedViews || status.LastError != "" || status.ViewCount != 2 {
		t.Fatalf("missing warning %+v", status)
	}
	for _, stage := range []string{"error", "stopped", "one view", "photo", "fixed camera", "new batch", "timer off"} {
		t.Run(stage, func(t *testing.T) {
			ac.Schedule.Enabled = stage != "timer off"
			ac.Views[1].Enabled = stage != "one view"
			ac.Capture.Mode = "stream"
			if stage == "photo" {
				ac.Capture.Mode = "photo"
			}
			fixed := stage == "fixed camera"
			ac.Capture.PreplacedLocalAnchor = &fixed
			a.timers[cameraTimer].unchangedViews = true
			a.timers[cameraTimer].lastError = ""
			switch stage {
			case "error":
				a.timers[cameraTimer].lastError = "test"
			case "new batch":
				a.setAutoCaptureProgressLocked(cameraTimer, appcore.AutoCaptureProgress{Phase: appcore.AutoCapturePhaseCapturing})
			case "stopped":
				a.setAutoCaptureProgressLocked(cameraTimer, appcore.AutoCaptureProgress{Phase: appcore.AutoCapturePhaseStopped})
			}
			if a.GetAutoCaptureStatus().Camera.UnchangedViews {
				t.Fatal("stale warning")
			}
		})
	}
}
