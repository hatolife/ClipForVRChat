package appcore

import (
	"path/filepath"
	"testing"
)

func TestPhotoSuppressionSkipsActiveAndReservedPaths(t *testing.T) {
	dir := t.TempDir()
	cfg := DefaultConfig()
	cfg.AutoPhoto.Enabled = true
	cfg.AutoPhoto.PhotoDirectory = dir
	cfg.AutoCapture.Capture.Mode = "photo"
	suppression := &PhotoSuppression{LogPath: filepath.Join(t.TempDir(), "app.log")}
	reservedPath := filepath.Join(dir, "reserved.png")

	if !suppression.Begin(cfg) {
		t.Fatal("suppression was not started")
	}
	if !suppression.ShouldSkip(filepath.Join(dir, "active.png")) {
		t.Fatal("active auto capture photo should be skipped")
	}
	suppression.Reserve(reservedPath)
	suppression.End()
	if !suppression.ShouldSkip(reservedPath) {
		t.Fatal("reserved auto capture photo should be skipped")
	}
	if suppression.ShouldSkip(reservedPath) {
		t.Fatal("reserved path should be consumed after one skip")
	}
}
