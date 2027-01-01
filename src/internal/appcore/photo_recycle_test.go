package appcore

import (
	"context"
	"errors"
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPhotoRecycleDefaultsToScheduledPhotoOnly(t *testing.T) {
	cfg := similarityConfig(t)
	r := AutoCaptureRunner{Config: cfg, Comparison: &CaptureComparison{}, AllowPhotoRecycle: func() bool { return true }}
	if r.newPhotoRecycleBatch() == nil {
		t.Fatal("scheduled Photo should recycle eligible duplicates by default")
	}
	for name, change := range map[string]func(*AutoCaptureRunner){
		"keep originals":    func(r *AutoCaptureRunner) { r.Config.AutoCapture.Similarity.RecyclePhotoOriginals = false },
		"invalid threshold": func(r *AutoCaptureRunner) { r.Config.AutoCapture.Similarity.ThresholdPercent = 11 },
		"named senders": func(r *AutoCaptureRunner) {
			r.Config.ScheduledSpout = &ScheduledSpoutConfig{Mode: ScheduledSpoutSenders}
		},
		"no timer":            func(r *AutoCaptureRunner) { r.Config.AutoCapture.Schedule.Enabled = false },
		"manual":              func(r *AutoCaptureRunner) { r.Comparison = nil },
		"no permission check": func(r *AutoCaptureRunner) { r.AllowPhotoRecycle = nil },
		"off":                 func(r *AutoCaptureRunner) { r.Config.AutoCapture.Similarity.Mode = SimilarityOff },
		"discord":             func(r *AutoCaptureRunner) { r.Config.AutoCapture.Similarity.Mode = SimilarityDiscord },
		"stream":              func(r *AutoCaptureRunner) { r.Config.AutoCapture.Capture.Mode = "stream" },
	} {
		other := r
		change(&other)
		if other.newPhotoRecycleBatch() != nil {
			t.Errorf("unexpected recycling for %s", name)
		}
	}
}

func syntheticPhotoName(at time.Time) string {
	return "VRChat_" + at.Format("2006-01-02_15-04-05.000") + "_128x64.png"
}

func writeSyntheticShutterPhoto(t *testing.T, path string, img image.Image) {
	t.Helper()
	writeImagePNG(t, path, img)
	// Coarse filesystem timestamps can predate a simulated shutter by a
	// tick. Use the write completion time for this freshly captured fixture.
	now := time.Now()
	if err := os.Chtimes(path, now, now); err != nil {
		t.Fatal(err)
	}
}

func TestPhotoRecycleRejectsLinks(t *testing.T) {
	root := t.TempDir()
	b := photoRecycleBatch{root: root, output: filepath.Join(root, "output")}
	dir := filepath.Join(root, "2027-01")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	photo := filepath.Join(dir, "original.png")
	writeTestPNG(t, photo, 128, 64)
	for _, target := range []string{dir, photo} {
		link := filepath.Join(root, "link-"+filepath.Base(target))
		if err := os.Symlink(target, link); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		if target == dir {
			link = filepath.Join(link, filepath.Base(photo))
		}
		if b.contains(link) {
			t.Fatal("link to an otherwise valid photo must not be accepted")
		}
	}
}

func TestPhotoRecycleGuards(t *testing.T) {
	for _, name := range []string{"unique", "already existed", "other name", "wrong dimensions",
		"wrong format", "old", "old mtime", "outside", "output", "multiple", "late", "cancelled", "disabled",
		"batch failure", "collage failure", "missing reference", "edited reference", "modified", "replaced", "unavailable"} {
		t.Run(name, func(t *testing.T) {
			cfg := similarityConfig(t)
			allowed := true
			r := AutoCaptureRunner{Config: cfg, Comparison: (&CaptureComparison{}).ForBatch(cfg),
				AllowPhotoRecycle: func() bool { return allowed }}
			save := func(path string) Result {
				return r.finalizeAutoCaptureImage(path, "batch", "shot", cfg.AutoCapture.Views[0], nil, nil, "", AutoCaptureVRChatMetadata{}, SpoutCaptureResult{})
			}
			b := r.newPhotoRecycleBatch()
			first := filepath.Join(b.root, "prior.png")
			writeTestPNG(t, first, 128, 64)
			prior := save(first)
			if prior.Error != "" || prior.OutputPath == "" {
				t.Fatal("missing reference", prior.Error)
			}
			dir := filepath.Join(b.root, "2026-12")
			if name == "output" {
				dir = b.output
			}
			if name == "outside" {
				dir = t.TempDir()
			}
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			now := time.Now()
			path := filepath.Join(dir, syntheticPhotoName(now))
			switch name {
			case "already existed":
				writeTestPNG(t, path, 128, 64)
			case "other name":
				path = filepath.Join(dir, "manual.png")
			case "old":
				path = filepath.Join(dir, syntheticPhotoName(now.Add(-time.Minute)))
			case "wrong dimensions":
				path = path[:len(path)-len("128x64.png")] + "512x512.png"
			case "wrong format":
				path = path[:len(path)-3] + "jpg"
			}
			b.beforeShutter()
			writeSyntheticShutterPhoto(t, path, solidImage(128, 64))
			if name == "old mtime" {
				if err := os.Chtimes(path, now, now.Add(-time.Minute)); err != nil {
					t.Fatal(err)
				}
			}
			if name == "multiple" {
				writeTestPNG(t, filepath.Join(dir, "second.png"), 128, 64)
			}
			b.afterShutter(path, now.Add(-100*time.Millisecond))
			results := []Result{save(path)}
			if !results[0].SkippedSave {
				t.Fatal("duplicate not recognized")
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var batchErr error
			switch name {
			case "disabled":
				allowed = false
			case "late":
				writeTestPNG(t, filepath.Join(dir, "second.png"), 128, 64)
			case "cancelled":
				cancel()
			case "batch failure":
				batchErr = errors.New("failed")
			case "collage failure":
				results = append(results, Result{Error: "failed"})
			case "missing reference":
				if err := os.Rename(prior.OutputPath, prior.OutputPath+".moved"); err != nil {
					t.Fatal(err)
				}
			case "modified", "replaced", "edited reference":
				target := path
				if name == "edited reference" {
					target = prior.OutputPath
				}
				info, err := os.Stat(target)
				if err != nil {
					t.Fatal(err)
				}
				data, err := os.ReadFile(target)
				if err != nil {
					t.Fatal(err)
				}
				if name != "replaced" {
					data[len(data)-1] ^= 1
				} else if err := os.Rename(target, target+".moved"); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(target, data, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(target, info.ModTime(), info.ModTime()); err != nil {
					t.Fatal(err)
				}
			}
			moved := false
			b.recycle = func(p string, verify func() bool) error {
				if !verify() || name == "unavailable" {
					return errors.New("not moved")
				}
				if p != path {
					t.Fatal("wrong path")
				}
				moved = true
				return nil
			}
			b.finish(ctx, r, results, batchErr)
			if moved != (name == "unique") || moved != results[0].PhotoRecycled || moved == results[0].PhotoRetained {
				t.Fatalf("unexpected recycling decision, moved=%t retained=%t", moved, results[0].PhotoRetained)
			}
			if _, err := os.Stat(path); err != nil {
				t.Fatal("file removed outside mock", err)
			}
		})
	}
}

func TestPhotoRecycleAfterSequentialComposition(t *testing.T) {
	cfg := retentionConfig(t)
	var posts int
	mockSimilarityDiscord(t, &cfg, &posts, false)
	cfg.AutoCapture.Capture.Mode = "photo"
	cfg.AutoCapture.Capture.ButtonReleaseDelayMS = 1
	cfg.AutoCapture.Output.WriteEXIF = false
	cfg.AutoCapture.Views = []CameraViewConfig{
		{ID: "a", Name: "a", CoordinateSpace: "world", Calibrated: true, SettleDelayMS: 1},
		{ID: "b", Name: "b", CoordinateSpace: "world", Calibrated: true, SettleDelayMS: 1},
	}
	layout := testLayout()
	cfg.ScheduledCollage = &layout
	r := AutoCaptureRunner{Config: cfg, Comparison: &CaptureComparison{}, AllowPhotoRecycle: func() bool { return true }}
	var paths []string
	t.Cleanup(SetOSCTraceHandler(func(e OSCTraceEvent) {
		if e.Direction == "send" && e.Address == "/usercamera/Capture" && e.Status == "ok" && e.TypeTags == ",T" {
			path := filepath.Join(cfg.AutoPhoto.PhotoDirectory, syntheticPhotoName(time.Now()))
			writeSyntheticShutterPhoto(t, path, solidImage(128, 64))
			paths = append(paths, path)
		}
	}))
	var recycled []string
	mock := func(r AutoCaptureRunner, ctx context.Context) ([]Result, error) {
		r.photoRecycle.recycle = func(p string, verify func() bool) error {
			if len(paths) != 4 || !verify() || p != paths[2+len(recycled)] {
				t.Fatal("unexpected recycle before the second pair finished")
			}
			recycled = append(recycled, p)
			return os.Rename(p, p+".recycled")
		}
		return r.RunOnce(ctx)
	}
	for i := 0; i < 2; i++ {
		results, err := RunCollageBatch(t.Context(), r, mock)
		if err != nil || len(results) != 3 || len(recycled) != 2*i {
			t.Fatalf("batch %d: %v, results=%d recycled=%d", i, err, len(results), len(recycled))
		}
		// OnlyComposite applies to both batches. Only the first composite
		// should reach Discord, even though both pairs are used to render.
		if posts != 1 || (results[2].URL != "") != (i == 0) || results[2].SkippedPost != (i == 1) {
			t.Fatalf("batch %d: posts=%d, skipped post=%v, error=%s", i, posts, results[2].SkippedPost, results[2].Error)
		}
		for j, result := range results {
			if result.Error != "" || result.SkippedSave != (i == 1) || result.PhotoRecycled != (i == 1 && j < 2) {
				t.Fatalf("batch %d image %d: %v, skipped=%v recycled=%v", i, j, result.Error, result.SkippedSave, result.PhotoRecycled)
			}
		}
	}
	for _, path := range paths[:2] {
		if _, err := os.Stat(path); err != nil {
			t.Fatal(err)
		}
	}
}
