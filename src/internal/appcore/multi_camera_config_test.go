package appcore

import (
	"bytes"
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/hatolife/ClipForVRChat/internal/collage"
)

func TestLegacyScheduleIsAssignedToOnlyItsOriginalCamera(t *testing.T) {
	for _, kind := range []string{"regular", "sequential", "dolly", "senders"} {
		for _, enabled := range []bool{true, false} {
			t.Run(kind+map[bool]string{true: "/on", false: "/off"}[enabled], func(t *testing.T) {
				cfg := DefaultConfig()
				cfg.AutoCapture.Schedule.Enabled = enabled
				cfg.AutoCapture.Schedule.InitialDelaySec = 42
				cfg.AutoCapture.Schedule.CaptureIntervalSec = 713
				cfg.AutoCapture.Schedule.CaptureOnStart = false
				cfg.AutoCapture.Discord.Enabled = true
				cfg.Automation.AutoCapture = &AutoCaptureActionsConfig{Resize: true, CopyURL: true}
				multi := kind != "regular"
				if multi {
					cfg.ScheduledCollage = &collage.Layout{Width: 1024}
					if kind != "sequential" {
						cfg.ScheduledSpout = &ScheduledSpoutConfig{Mode: kind}
					}
				}
				file := filepath.Join(t.TempDir(), "config.json")
				b, err := json.Marshal(cfg)
				if err != nil || bytes.Contains(b, []byte(`"multiCamera"`)) {
					t.Fatalf("expected old config: %v", err)
				}
				if err := os.WriteFile(file, b, 0600); err != nil {
					t.Fatal(err)
				}
				got, err := LoadConfig(file)
				if err != nil {
					t.Fatal(err)
				}
				if after, err := os.ReadFile(file); err != nil || !bytes.Equal(after, b) {
					t.Fatal("load must not write configuration")
				}
				for i := 0; i < 2; i++ {
					got.Normalize()
					if got.AutoCapture.Schedule.Enabled != (enabled && !multi) || got.MultiCamera.Schedule.Enabled != (enabled && multi) {
						t.Fatal("wrong timers enabled")
					}
					effective := got.ForCameraSchedule(multi)
					if effective.AutoCapture.Schedule != cfg.AutoCapture.Schedule || !effective.AutoCapture.Discord.Enabled ||
						*effective.Automation.AutoCapture != *cfg.Automation.AutoCapture || (effective.ScheduledCollage != nil) != multi {
						t.Fatal("lost existing schedule or outputs")
					}
					if (effective.ScheduledSpout == nil) != (cfg.ScheduledSpout == nil) || (effective.ScheduledSpout != nil && effective.ScheduledSpout.Mode != kind) {
						t.Fatal("lost sender mode")
					}
					if err := SaveConfig(file, got); err != nil {
						t.Fatal(err)
					}
					got, err = LoadConfig(file)
					if err != nil {
						t.Fatal(err)
					}
				}
			})
		}
	}
}

func TestReadTwoSchedulesWithoutStartingOrPostingMore(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		camera, multi, immediate bool
		interval, delay, limit   int
	}{
		{"off", false, false, true, 61, 25, 3},
		{"camera", true, false, true, 61, 25, 3},
		{"multi", false, true, false, 90, 10, 0},
		{"both", true, true, false, 90, 25, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := DefaultConfig()
			cfg.AutoCapture.Schedule = AutoCaptureScheduleConfig{Enabled: tc.camera, CaptureIntervalSec: 61, InitialDelaySec: 25, CaptureOnStart: true, MaxBatches: 3}
			cfg.ScheduledCollage = &collage.Layout{Width: 1536}
			cfg.MultiCamera = &MultiCameraConfig{Schedule: AutoCaptureScheduleConfig{Enabled: tc.multi, CaptureIntervalSec: 90, InitialDelaySec: 10, SkipIfPreviousBatchRunning: true}, UploadDiscord: true}
			data, err := json.Marshal(cfg)
			if err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(file, data, 0600); err != nil {
				t.Fatal(err)
			}
			for n := range 2 {
				got, err := LoadConfig(file)
				if err != nil {
					t.Fatal(err)
				}
				if actual, err := os.ReadFile(file); n == 0 && (err != nil || !bytes.Equal(actual, data)) {
					t.Fatal("load modified the file")
				}
				clock := got.SharedSchedule()
				if clock.Enabled != (tc.camera || tc.multi) || clock.CaptureIntervalSec != tc.interval || clock.InitialDelaySec != tc.delay || clock.CaptureOnStart != tc.immediate || clock.MaxBatches != tc.limit || clock.SkipIfPreviousBatchRunning != tc.multi {
					t.Fatalf("unexpected common schedule: %+v", clock)
				}
				clock.Enabled = tc.camera
				if got.AutoCapture.Schedule != clock {
					t.Fatal("camera changed")
				}
				clock.Enabled = tc.multi
				if got.MultiCamera.Schedule != clock || !got.MultiCamera.UploadDiscord || got.AutoCapture.Discord.Enabled {
					t.Fatal("multi-camera or posting changed")
				}
				if err := SaveConfig(file, got); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestSharedTimingAndIndependentOutputsRoundTrip(t *testing.T) {
	file := filepath.Join(t.TempDir(), "config.json")
	cfg, err := LoadConfig(file)
	if err != nil {
		t.Fatal(err)
	}
	cfg.AutoCapture.Schedule.CaptureIntervalSec = 61
	cfg.AutoCapture.Discord.Enabled = true
	cfg.AutoCapture.Discord.WebhookURL = "https://example.invalid/destination"
	cfg.Automation.AutoCapture.CopyURL = true
	cfg.ScheduledCollage = &collage.Layout{Width: 1536}
	cfg.ScheduledSpout = &ScheduledSpoutConfig{Mode: ScheduledSpoutDolly, Fast: true}
	cfg.AutoCapture.Schedule.CaptureOnStart = false
	cfg.AutoCapture.Schedule.InitialDelaySec = 21
	cfg.MultiCamera.Actions.DetectQR = true
	for _, flags := range []int{0, 1, 3, 2, 0} {
		cfg.AutoCapture.Schedule.Enabled = flags&1 != 0
		cfg.MultiCamera.Schedule.Enabled = flags&2 != 0
		if err := SaveConfig(file, cfg); err != nil {
			t.Fatal(err)
		}
		got, err := LoadConfig(file)
		if err != nil {
			t.Fatal(err)
		}
		c, m := got.ForCameraSchedule(false), got.ForCameraSchedule(true)
		wantMulti := cfg.AutoCapture.Schedule
		wantMulti.Enabled = cfg.MultiCamera.Schedule.Enabled
		if c.AutoCapture.Schedule != cfg.AutoCapture.Schedule || m.AutoCapture.Schedule != wantMulti || got.MultiCamera.Schedule != wantMulti || c.ScheduledCollage != nil || c.ScheduledSpout != nil ||
			m.ScheduledCollage == nil || m.ScheduledCollage.Width != 1536 || m.ScheduledSpout == nil || !m.ScheduledSpout.Fast {
			t.Fatalf("lost independence: flags=%d", flags)
		}
		if !c.AutoCapture.Discord.Enabled || m.AutoCapture.Discord.Enabled || c.AutoCapture.Discord.WebhookURL != m.AutoCapture.Discord.WebhookURL ||
			!c.ForSource(SourceAutoCapture).Output.CopySingleURLToClipboard || c.ForSource(SourceAutoCapture).Output.DetectQRCodeURLs ||
			m.ForSource(SourceAutoCapture).Output.CopySingleURLToClipboard || !m.ForSource(SourceAutoCapture).Output.DetectQRCodeURLs {
			t.Fatal("shared action switches")
		}
	}
	cfg.MultiCamera.Schedule.Enabled = true
	cfg.AutoCapture.Schedule.CaptureIntervalSec = 2
	cfg.AutoCapture.Schedule.InitialDelaySec = -3
	cfg.AutoCapture.Schedule.MaxBatches = -2
	cfg.ScheduledCollage = nil
	cfg.Normalize()
	s := cfg.MultiCamera.Schedule
	if s.Enabled || s.CaptureIntervalSec != 10 || s.InitialDelaySec != 0 || s.MaxBatches != 0 || cfg.ScheduledSpout != nil {
		t.Fatalf("invalid layout must not start regular capture: %+v", s)
	}
}

func TestCameraAndMultiCameraPostIndependently(t *testing.T) {
	cfg := similarityConfig(t)
	calls := 0
	mockSimilarityDiscord(t, &cfg, &calls, false)
	cfg.ScheduledCollage = &collage.Layout{Width: 128, Height: 64}
	cfg.MultiCamera.Schedule.Enabled = true
	cfg.AutoCapture.Discord.IncludeImages = true
	for _, flags := range []int{0, 1, 2, 3} {
		camera, multi := flags&1 != 0, flags&2 != 0
		cfg.AutoCapture.Discord.Enabled = camera
		cfg.MultiCamera.UploadDiscord = multi
		calls = 0
		file := filepath.Join(t.TempDir(), "ordinary.png")
		writeTestPNG(t, file, 96, 48)
		r := AutoCaptureRunner{Config: cfg.ForCameraSchedule(false)}
		photo := r.finalizeAutoCaptureImage(file, "batch", "shot", cfg.AutoCapture.Views[0], nil, nil, "", AutoCaptureVRChatMetadata{}, SpoutCaptureResult{})
		composite := ProcessScheduledCollage(cfg.ForCameraSchedule(true), image.NewRGBA(image.Rect(0, 0, 128, 64)))
		if photo.Error != "" || composite.Error != "" || photo.OutputPath == "" || composite.OutputPath == "" ||
			(photo.URL != "") != camera || (composite.URL != "") != multi || calls != (flags&1)+(flags>>1) {
			t.Fatalf("unexpected output routing for flags %d: uploads=%d errors=%q / %q", flags, calls, photo.Error, composite.Error)
		}
	}
}

func TestOverlappingPhotoSuppression(t *testing.T) {
	cfg := DefaultConfig()
	cfg.AutoPhoto.Enabled = true
	cfg.AutoPhoto.PhotoDirectory = t.TempDir()
	cfg.AutoCapture.Capture.Mode = "photo"
	var s PhotoSuppression
	if !s.Begin(cfg) || !s.Begin(cfg) {
		t.Fatal("two scheduled runs")
	}
	s.End()
	if !s.ShouldSkip("automatic.png") {
		t.Fatal("second capture still owns suppression")
	}
	s.End()
	if s.ShouldSkip("user.png") {
		t.Fatal("suppression leaked")
	}
}
