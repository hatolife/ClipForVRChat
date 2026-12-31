package main

import (
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
	"github.com/hatolife/ClipForVRChat/internal/vrclink"
)

func TestConnectionUsesOnlyRecentSpoutFrames(t *testing.T) {
	cfg := appcore.DefaultConfig()
	cfg.AutoCapture.Presence.WatchOutputLog = false
	a := NewApp(filepath.Join(t.TempDir(), "config.json"), UIState{Config: cfg})
	if got := a.GetConnectionStatus(); got.CameraMode != nil || got.CameraStreaming != nil || got.SpoutFrameAgeMS != nil {
		t.Fatal("no initial camera evidence expected")
	}
	img := image.NewRGBA(image.Rect(0, 0, 64, 32))
	if _, err := a.finishDollyImage(cfg, img, 3, true); err != nil {
		t.Fatal(err)
	}
	if got := a.GetConnectionStatus(); got.SpoutFrameAgeMS == nil || *got.SpoutFrameAgeMS < 0 || got.CameraMode != nil || got.CameraStreaming != nil {
		t.Fatal("a preview confirms frames, not the VRChat camera mode")
	}
	a.lastSpoutFrameMS.Store(time.Now().Add(-vrclink.ConnectionFreshness).UnixMilli())
	if _, err := collagePreview(img); err != nil {
		t.Fatal(err)
	}
	if got := a.GetConnectionStatus(); got.SpoutFrameAgeMS != nil {
		t.Fatal("redrawing a cached image must not refresh frame age")
	}
}
