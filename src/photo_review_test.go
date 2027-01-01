package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
)

func TestReviewVRChatPhotosAndLiveWatcher(t *testing.T) {
	cfg := appcore.DefaultConfig()
	cfg.AutoPhoto.Enabled = true
	cfg.AutoPhoto.ScanIntervalSeconds = 1
	cfg.AutoPhoto.PhotoDirectory = t.TempDir()
	cfg.AutoCapture.Output.Directory = t.TempDir()
	cfg.AutoCapture.Presence.WatchOutputLog = false
	cfg.Image.OutputDirectory = t.TempDir()
	cfg.Automation.Photo = &appcore.ImageActionsConfig{SaveLocal: true, Resize: true}
	name := func(ts time.Time) string {
		return filepath.Join(cfg.AutoPhoto.PhotoDirectory, ts.Format("VRChat_2006-01-02_15-04-05.000_")+"64x48.png")
	}
	ts := time.Now().Add(-time.Hour)
	original := name(ts)
	writeTestPNG(t, original, 64, 48)
	if err := os.Chtimes(original, ts, ts); err != nil {
		t.Fatal(err)
	}
	a := NewApp(filepath.Join(t.TempDir(), "config.json"), UIState{Mode: ModeResults, Config: cfg})
	a.ctx = t.Context()
	defer a.stopScheduledCamera()
	if _, err := a.ReviewVRChatPhotos(0); err == nil {
		t.Fatal("allowed without monitoring")
	}
	restart := func() {
		a.mu.Lock()
		a.restartAutoPhotoWatcher(cfg)
		a.mu.Unlock()
		for end := time.Now().Add(5 * time.Second); ; {
			if _, _, err := a.reviewConfig(); err == nil {
				return
			}
			if time.Now().After(end) {
				t.Fatal("missing baseline")
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	review := func() string {
		r, err := a.ReviewVRChatPhotos(0)
		if err != nil || len(r.Photos) != 1 || r.Upload || !r.Save || r.Photos[0].Name != filepath.Base(original) || r.Photos[0].ID == "" {
			t.Fatalf("wrong review: %d, %v", len(r.Photos), err)
		}
		return r.Photos[0].ID
	}
	restart()
	id := review()
	if err := a.ProcessReviewedPhoto(original); err == nil {
		t.Fatal("accepted a path")
	}
	cfg.AutoPhoto.WebhookURL = "https://discord.com/api/webhooks/" + "changed/unused"
	restart()
	if err := a.ProcessReviewedPhoto(id); err == nil {
		t.Fatal("accepted a stale watcher")
	}
	old, id := review(), review()
	if err := a.ProcessReviewedPhoto(old); err == nil {
		t.Fatal("accepted a stale selection")
	}
	live := name(time.Now())
	writeTestPNG(t, live, 64, 48)
	for end := time.Now().Add(10 * time.Second); ; {
		h, err := a.GetHistory()
		if err != nil {
			t.Fatal(err)
		}
		if len(h) > 0 {
			if len(h) != 1 || h[0].SourcePath != live {
				t.Fatal("processed the preexisting photo automatically")
			}
			break
		}
		if time.Now().After(end) {
			t.Fatal("no live image in history")
		}
		time.Sleep(40 * time.Millisecond)
	}
	if err := a.ProcessReviewedPhoto(id); err != nil {
		t.Fatal(err)
	}
	if err := a.ProcessReviewedPhoto(id); err == nil {
		t.Fatal("accepted the same ID twice")
	}
	r, err := a.ReviewVRChatPhotos(0)
	if err != nil || len(r.Photos) > 0 {
		t.Fatal("still offering a processed photo", err)
	}
	h, err := a.GetHistory()
	if err != nil || len(h) != 2 {
		t.Fatal("missing saved photo", err)
	}
	for _, entry := range h {
		if _, err := os.Stat(entry.OutputPath); err != nil || entry.Kind != appcore.SourcePhoto || entry.URL != "" {
			t.Fatal("unexpected history entry", err)
		}
	}
}
