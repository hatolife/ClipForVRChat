package appcore

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func similarityConfig(t *testing.T) Config {
	t.Helper()
	cfg := DefaultConfig()
	cfg.AutoPhoto.PhotoDirectory = t.TempDir()
	cfg.AutoCapture.Output.Directory = filepath.Join(cfg.AutoPhoto.PhotoDirectory, "VRC-AutoCapture")
	cfg.AutoCapture.Capture.Mode = "photo"
	cfg.AutoCapture.Schedule.Enabled = true
	cfg.AutoCapture.Presence.WatchOutputLog = false
	cfg.AutoCapture.Output.WriteEXIF = false
	cfg.Normalize()
	return cfg
}

func TestSimilarityConfigDefaultsAndOverrides(t *testing.T) {
	want := SimilarityConfig{Mode: SimilarityAll, ThresholdPercent: 2, RecyclePhotoOriginals: true}
	cfg := DefaultConfig()
	cfg.Normalize()
	if got := cfg.AutoCapture.Similarity; got != want || got.recyclesPhoto("stream") ||
		cfg.AutoCapture.Schedule.Enabled || cfg.AutoCapture.Discord.Enabled {
		t.Fatalf("new config: %+v", got)
	}
	var draft AutoCaptureConfig
	draft.Normalize()
	if draft.Similarity != want {
		t.Fatal("legacy draft default", draft.Similarity)
	}
	p := filepath.Join(t.TempDir(), "config.json")
	for _, tc := range []struct {
		input string
		want  SimilarityConfig
	}{
		{`{"autoCapture":{"capture":{"mode":"photo"},"schedule":{"enabled":true}}}`, want},
		{`{"autoCapture":{"similarity":{}}}`, want},
		{`{"autoCapture":{"similarity":{"thresholdPercent":0}}}`, SimilarityConfig{SimilarityAll, 0, true}},
		{`{"autoCapture":{"similarity":{"recyclePhotoOriginals":false}}}`, SimilarityConfig{SimilarityAll, 2, false}},
		{`{"autoCapture":{"similarity":{"mode":"off","thresholdPercent":2,"recyclePhotoOriginals":false}}}`, SimilarityConfig{SimilarityOff, 2, false}},
		{`{"autoCapture":{"similarity":{"mode":"discord","thresholdPercent":0.5,"recyclePhotoOriginals":false}}}`, SimilarityConfig{SimilarityDiscord, .5, false}},
	} {
		if err := os.WriteFile(p, []byte(tc.input), 0600); err != nil {
			t.Fatal(err)
		}
		cfg, err := LoadConfig(p)
		if err != nil || cfg.AutoCapture.Similarity != tc.want {
			t.Fatalf("load %s: %+v, %v", tc.input, cfg.AutoCapture.Similarity, err)
		}
		for _, mode := range []string{"stream", "photo"} {
			cfg.AutoCapture.Capture.Mode = mode
			if err := SaveConfig(p, cfg); err != nil {
				t.Fatal(err)
			}
			cfg, err = LoadConfig(p)
			if err != nil || cfg.AutoCapture.Similarity != tc.want {
				t.Fatalf("%s roundtrip %s: %+v, %v", mode, tc.input, cfg.AutoCapture.Similarity, err)
			}
			active := mode == "photo" && tc.want.Mode == SimilarityAll && tc.want.RecyclePhotoOriginals
			if cfg.AutoCapture.Similarity.recyclesPhoto(mode) != active {
				t.Fatalf("%s incorrectly applied recycling for %s", mode, tc.input)
			}
		}
	}
	for _, s := range []SimilarityConfig{{"bad", 2, true}, {SimilarityOff, 2, true}, {SimilarityDiscord, 2, true}, {SimilarityAll, 120, true}} {
		s.normalize()
		if s.recyclesPhoto("photo") {
			t.Fatal(s)
		}
	}
}

func TestSimilarityReferenceScope(t *testing.T) {
	cfg := similarityConfig(t)
	f := (&CaptureComparison{}).ForBatch(cfg)
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	compare := func(id string) captureDecision { return f.compare(cfg, id, img, nil, "") }
	p := filepath.Join(t.TempDir(), "last.png")
	writeTestPNG(t, p, 100, 100)
	first := compare("front")
	if first.skipSave || first.skipPost {
		t.Fatal("first capture skipped")
	}
	first.finish(Result{OutputPath: p})
	if !compare("front").skipSave || compare("side").skipSave {
		t.Fatal("view references mixed up")
	}
	cfg.AutoCapture.Schedule.CaptureIntervalSec++
	cfg.AutoCapture.PlayerLocal.BasisPose.Position.Y++
	f.ForBatch(cfg)
	if !compare("front").skipSave {
		t.Fatal("interval or tracking reset reference")
	}
	cfg.AutoCapture.Views[0].Pose.Position.X++
	f.ForBatch(cfg)
	if compare("front").skipSave {
		t.Fatal("edited view inherited reference")
	}
	compare("front").finish(Result{OutputPath: p})
	f.ObserveWorld(AutoCaptureVRChatMetadata{WorldID: "second"})
	if compare("front").skipSave {
		t.Fatal("new world inherited reference")
	}
	compare("front").finish(Result{OutputPath: p})
	f.observeSender("cameraB")
	if compare("front").skipSave {
		t.Fatal("auto-selected sender inherited previous image")
	}
	compare("front").finish(Result{OutputPath: p})
	cfg.Image.MaxWidth++
	f.ForBatch(cfg)
	if compare("front").skipSave {
		t.Fatal("resize settings did not reset reference")
	}
	compare("front").finish(Result{OutputPath: p})
	if err := os.Rename(p, p+".old"); err != nil {
		t.Fatal(err)
	}
	if compare("front").skipSave {
		t.Fatal("only remaining copy would be lost")
	}
	cfg.AutoCapture.Schedule.Enabled = false
	if f.ForBatch(cfg) != nil {
		t.Fatal("manual run inherited timer filter")
	}
	cfg.AutoCapture.Schedule.Enabled = true
	cfg.AutoCapture.Views = append(cfg.AutoCapture.Views, cfg.AutoCapture.Views[0])
	if f.ForBatch(cfg) != nil {
		t.Fatal("duplicate view IDs shared a reference")
	}
}

func TestSimilaritySlowChangesAndCaptions(t *testing.T) {
	cfg := similarityConfig(t)
	cfg.AutoCapture.Discord.Enabled = true
	f := (&CaptureComparison{}).ForBatch(cfg)
	img := image.NewRGBA(image.Rect(0, 0, 400, 200))
	p := filepath.Join(t.TempDir(), "first.png")
	writeTestPNG(t, p, 400, 200)
	compare := func(caption string) captureDecision { return f.compare(cfg, "view:a", img, nil, caption) }
	compare("a").finish(Result{OutputPath: p, URL: "mock"})
	if d := compare("b"); d.skipPost || d.skipSave {
		t.Fatal("changed caption was suppressed")
	}
	for n := 1; n <= 4; n++ {
		draw.Draw(img, image.Rect(0, 0, 20*n, 20), image.White, image.Point{}, draw.Src)
		d := compare("a")
		if d.skipPost != (n < 4) || d.skipSave != (n < 4) {
			t.Fatalf("step %d should be compared with the first successful output", n)
		}
	}
	cfg.AutoCapture.Discord.IncludeImages = false
	if d := compare("a"); d.skipPost || d.skipSave || f.last["view:a"] != nil {
		t.Fatal("text-only notification participated in image suppression")
	}
}

func TestSimilarityScheduledSpoutKeepsSmallPanelChanges(t *testing.T) {
	cfg := similarityConfig(t)
	var posts int
	mockSimilarityDiscord(t, &cfg, &posts, false)
	l := testLayout()
	l.Width, l.Height, l.Cuts[0].Position = 960, 540, .9
	for i := range l.Panels {
		l.Panels[i].Sender, l.Panels[i].View = l.Panels[i].View, ""
	}
	cfg.ScheduledCollage = &l
	cfg.ScheduledSpout = &ScheduledSpoutConfig{Mode: ScheduledSpoutSenders}
	img := image.NewRGBA(image.Rect(0, 0, l.Width, l.Height))
	draw.Draw(img, img.Bounds(), image.Black, image.Point{}, draw.Src)
	session := &CaptureComparison{}
	run := func(shouldSkip bool) {
		t.Helper()
		wantPosts := posts
		if !shouldSkip {
			wantPosts++
		}
		r := session.ForBatch(cfg).ProcessCollage(cfg, img)
		if r.Error != "" || r.SkippedSave != shouldSkip || (r.OutputPath != "") == shouldSkip || r.PhotoRetained {
			t.Fatalf("unexpected composite output: skipped=%t err=%s", r.SkippedSave, r.Error)
		}
		if r.SkippedPost != shouldSkip || (r.URL == "") != shouldSkip || posts != wantPosts {
			t.Fatalf("unexpected composite upload: skipped=%t posts=%d want=%d", r.SkippedPost, posts, wantPosts)
		}
	}
	run(false)
	run(true)
	draw.Draw(img, image.Rect(910, 200, 950, 280), image.White, image.Point{}, draw.Src)
	run(false)
	run(true)
	l.Panels[0].Sender = "replacement"
	run(false)
}

// Intercept every request in the test. No network or live credentials.
func mockSimilarityDiscord(t *testing.T, cfg *Config, calls *int, failFirst bool) {
	t.Helper()
	cfg.AutoCapture.Discord.Enabled = true
	cfg.AutoCapture.Discord.WebhookURL = "https://discord.com/api/webhooks/" + "test/unused"
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	http.DefaultTransport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		(*calls)++
		status := 200
		if failFirst && *calls == 1 {
			status = 500
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(`{"id":"test","attachments":[{"url":"https://cdn.discordapp.com/attachments/1/2/test.png"}]}`))}, nil
	})
}

func TestSimilarityDefaultPhotoSuppressesPostAndRecyclesOnlyDuplicates(t *testing.T) {
	cfg := retentionConfig(t)
	cfg.AutoCapture.Capture.Mode = "photo"
	cfg.AutoCapture.Capture.ButtonReleaseDelayMS = 1
	var calls int
	mockSimilarityDiscord(t, &cfg, &calls, false)
	cfg.Normalize()
	// 200 cells. The last shot has a subtle change across 12% of the
	// screen. It should skip posting without recycling the Photo original.
	steps := []struct {
		white                  int
		display, skip, recycle bool
		posts                  int
	}{
		{0, false, false, false, 1},
		{1, false, true, true, 1},
		{4, false, false, false, 2},
		{4, false, true, true, 2},
		{4, true, true, false, 2},
	}
	var paths []string
	t.Cleanup(SetOSCTraceHandler(func(e OSCTraceEvent) {
		if e.Direction != "send" || e.Address != "/usercamera/Capture" || e.Status != "ok" || e.TypeTags != ",T" {
			return
		}
		path := filepath.Join(cfg.AutoPhoto.PhotoDirectory, "VRChat_"+time.Now().Format("2006-01-02_15-04-05.000")+"_400x200.png")
		img := image.NewRGBA(image.Rect(0, 0, 400, 200))
		draw.Draw(img, img.Bounds(), image.Black, image.Point{}, draw.Src)
		step := steps[len(paths)]
		draw.Draw(img, image.Rect(0, 0, 20*step.white, 20), image.White, image.Point{}, draw.Src)
		if step.display {
			draw.Draw(img, image.Rect(0, 20, 120, 100), image.NewUniform(color.Gray{Y: 40}), image.Point{}, draw.Src)
		}
		writeSyntheticShutterPhoto(t, path, img)
		paths = append(paths, path)
	}))
	r := AutoCaptureRunner{Config: cfg, Comparison: &CaptureComparison{}, AllowPhotoRecycle: func() bool { return true }}
	run := func(r AutoCaptureRunner, ctx context.Context) ([]Result, error) {
		if r.photoRecycle == nil {
			t.Fatal("missing default Photo recycling")
		}
		r.photoRecycle.recycle = func(path string, verify func() bool) error {
			if path != paths[len(paths)-1] || !verify() {
				t.Fatal("wrong original")
			}
			return os.Rename(path, path+".recycled")
		}
		return r.RunOnce(ctx)
	}
	for i, step := range steps {
		results, err := RunCollageBatch(t.Context(), r, run)
		if err != nil || len(results) != 1 || len(paths) != i+1 {
			t.Fatalf("batch %d: %v, %d results, %d photos", i, err, len(results), len(paths))
		}
		got := results[0]
		if got.Error != "" || got.SkippedPost != step.skip || got.SkippedSave != step.skip || got.PhotoRecycled != step.recycle ||
			got.PhotoRetained != (step.skip && !step.recycle) || ResultHasUserVisibleWork(got) == step.skip || calls != step.posts {
			t.Fatalf("batch %d: %q, skipped post=%t save=%t recycled=%t requests=%d", i, got.Error, got.SkippedPost, got.SkippedSave, got.PhotoRecycled, calls)
		}
	}
	for i, path := range paths {
		_, err := os.Stat(path)
		if !steps[i].recycle && err != nil || steps[i].recycle && !os.IsNotExist(err) {
			t.Fatalf("unexpected state of original %d: %v", i, err)
		}
	}
}

func TestSimilarityDiscordOnlyComparesWithLastPost(t *testing.T) {
	cfg := similarityConfig(t)
	cfg.AutoCapture.Similarity.Mode = SimilarityDiscord
	cfg.DiagnosticLogPath = filepath.Join(t.TempDir(), "test.log")
	calls := 0
	mockSimilarityDiscord(t, &cfg, &calls, false)
	session := &CaptureComparison{}
	for i, level := range []uint8{0, 40, 70, 70} {
		// A 12% block changes gradually. The middle picture is saved
		// locally, but must not replace the comparison for Discord.
		path := filepath.Join(cfg.AutoPhoto.PhotoDirectory, fmt.Sprintf("input-%d.png", i))
		img := image.NewRGBA(image.Rect(0, 0, 400, 200))
		draw.Draw(img, img.Bounds(), image.Black, image.Point{}, draw.Src)
		draw.Draw(img, image.Rect(0, 0, 120, 80), image.NewUniform(color.Gray{Y: level}), image.Point{}, draw.Src)
		writeImagePNG(t, path, img)
		r := AutoCaptureRunner{Config: cfg, Comparison: session.ForBatch(cfg)}
		got := r.finalizeAutoCaptureImage(path, "batch", fmt.Sprint(i), cfg.AutoCapture.Views[0], nil, nil, "", AutoCaptureVRChatMetadata{}, SpoutCaptureResult{})
		wantPost := i == 0 || i == 2
		if got.Error != "" || got.SkippedSave || got.OutputPath == "" || got.SkippedPost == wantPost || (got.URL != "") != wantPost || calls != 1+i/2 {
			t.Fatalf("step %d: post=%t skip=%t calls=%d err=%s", i, got.URL != "", got.SkippedPost, calls, got.Error)
		}
	}
	log, err := os.ReadFile(cfg.DiagnosticLogPath)
	if err != nil || !strings.Contains(string(log), "target=post panel=1 score_pct=1.500 max_area_pct=12.000 threshold_pct=2.00 skip_save=false skip_post=true") {
		t.Fatal("no diagnostic for suppressed background change")
	}
}

func TestSimilarityDiscordRetryAndSuppression(t *testing.T) {
	calls := 0
	cfg := similarityConfig(t)
	mockSimilarityDiscord(t, &cfg, &calls, true)
	cfg.AutoCapture.Similarity.Mode = SimilarityDiscord
	session := &CaptureComparison{}
	run := func(id string) Result {
		path := filepath.Join(cfg.AutoPhoto.PhotoDirectory, id+".png")
		writeTestPNG(t, path, 128, 64)
		r := AutoCaptureRunner{Config: cfg, Comparison: session.ForBatch(cfg)}
		return r.finalizeAutoCaptureImage(path, "batch", id, cfg.AutoCapture.Views[0], nil, nil, "", AutoCaptureVRChatMetadata{}, SpoutCaptureResult{})
	}
	if got := run("first"); got.Error == "" || calls != 1 {
		t.Fatal("expected simulated failure")
	}
	if got := run("retry"); got.Error != "" || calls != 2 || got.URL == "" {
		t.Fatalf("retry failed: %v", got.Error)
	}
	if got := run("same"); got.Error != "" || calls != 2 || got.URL != "" || got.OutputPath == "" || !got.SkippedPost || !ResultHasUserVisibleWork(got) {
		t.Fatal("local-only result missing")
	}
	cfg.AutoCapture.Similarity.Mode = SimilarityAll
	if got := run("reset"); got.URL == "" || calls != 3 {
		t.Fatal("first after settings change skipped")
	}
	if got := run("skip"); !got.SkippedSave || !got.SkippedPost || calls != 3 || ResultHasUserVisibleWork(got) {
		t.Fatal("duplicate not skipped")
	}
	if _, err := os.Stat(filepath.Join(cfg.AutoPhoto.PhotoDirectory, "skip.png.json")); !os.IsNotExist(err) {
		t.Fatal("unexpected sidecar")
	}
	cfg.AutoCapture.Discord.WebhookURL += "2"
	if got := run("other"); got.URL == "" || calls != 4 {
		t.Fatal("new destination inherited prior posting")
	}
}

func TestSimilarityStreamStageAndSequentialComposition(t *testing.T) {
	for _, format := range []string{"png", "jpg"} {
		t.Run(format, func(t *testing.T) {
			preserveBatchTestHooks(t)
			cfg := retentionConfig(t)
			cfg.AutoCapture.Output.ImageFormat = format
			cfg.AutoCapture.Views = []CameraViewConfig{
				{ID: "a", Name: "a", CoordinateSpace: "world", Calibrated: true, SettleDelayMS: 1},
				{ID: "b", Name: "b", CoordinateSpace: "world", Calibrated: true, SettleDelayMS: 1},
			}
			cfg.AutoCapture.Views[1].Pose.Position.Y = 2
			layout := testLayout()
			cfg.ScheduledCollage = &layout
			s := &CaptureComparison{}
			autoCaptureListSpoutSenders = func(context.Context, AutoCaptureStreamConfig, string) (SpoutListResult, error) {
				return SpoutListResult{OK: true, Senders: []SpoutSenderInfo{{Name: "mock"}}}, nil
			}
			var changed bool
			autoCaptureStartSpoutSession = func(_ context.Context, _ AutoCaptureStreamConfig, dir, _ string) (autoCaptureSpoutSession, error) {
				index := 0
				return &retentionSession{&batchTestSession{
					abort: func() {},
					capture: func() (spoutCaptureSessionResponse, error) {
						index++
						return spoutCaptureSessionResponse{Index: index, SpoutCaptureResult: SpoutCaptureResult{OK: true}}, nil
					},
					finish: func() (map[int]SpoutCaptureResult, error) {
						m := map[int]SpoutCaptureResult{}
						for i := 1; i <= index; i++ {
							path := filepath.Join(dir, fmt.Sprintf("frame-%04d.png", i))
							shift := 0
							if changed && i == 2 {
								shift = 64
							}
							writeImagePNG(t, path, streamComparisonImage(shift, 0))
							m[i] = SpoutCaptureResult{OK: true, OutputPath: path}
						}
						return m, nil
					},
				}}, nil
			}
			run := func(n int) []Result {
				cfg.AutoCapture.Output.FilenameTemplate = fmt.Sprintf("%d_{view_id}.{ext}", n)
				// A camera that does not move should still trigger a warning
				// when all images are skipped as repeats of the previous batch.
				var warned bool
				r := AutoCaptureRunner{Config: cfg, Comparison: s, OnUnchangedViews: func() { warned = true }}
				r.Feedback.Pose = func() (CameraPoseConfig, time.Time, uint64) {
					return CameraPoseConfig{}, time.Time{}, 0
				}
				res, err := RunCollageBatch(t.Context(), r, AutoCaptureRunner.RunOnce)
				if err != nil || len(res) != 3 {
					t.Fatalf("batch %d: %v, %d results", n, err, len(res))
				}
				if warned != !changed {
					t.Fatalf("batch %d: unexpected camera warning %v", n, warned)
				}
				for _, x := range res {
					if x.Error != "" {
						t.Fatal(x.Error)
					}
				}
				return res
			}
			for i, v := range run(1) {
				if v.OutputPath == "" || v.SkippedSave {
					t.Fatal("missing output", i)
				}
			}
			files, _ := os.ReadDir(cfg.AutoCapture.Output.Directory)
			for i, v := range run(2) {
				if !v.SkippedSave || v.SourcePath != "" || ResultHasUserVisibleWork(v) {
					t.Fatal("repeat appeared", i)
				}
			}
			after, _ := os.ReadDir(cfg.AutoCapture.Output.Directory)
			if len(files) != len(after) {
				t.Fatalf("repeat left files: %d -> %d", len(files), len(after))
			}
			changed = true
			mixed := run(3)
			if !mixed[0].SkippedSave || mixed[1].SkippedSave || mixed[2].OutputPath == "" {
				t.Fatal("partial change lost the current composite")
			}
		})
	}
}
