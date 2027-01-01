package appcore

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func photoReviewConfig(t *testing.T) Config {
	t.Helper()
	cfg := DefaultConfig()
	cfg.AutoPhoto.Enabled = true
	cfg.AutoPhoto.PhotoDirectory = t.TempDir()
	cfg.Image.OutputDirectory = t.TempDir()
	cfg.AutoCapture.Output.Directory = filepath.Join(cfg.AutoPhoto.PhotoDirectory, "scheduled")
	cfg.Automation.Photo = &ImageActionsConfig{Resize: true, SaveLocal: true}
	return cfg
}

func reviewOriginal(t *testing.T, dir string, ts time.Time) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, ts.Format("VRChat_2006-01-02_15-04-05.000_")+"128x72.png")
	writeTestPNG(t, path, 128, 72)
	if err := os.Chtimes(path, ts, ts); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPhotoReviewWatchStartBoundary(t *testing.T) {
	cfg := photoReviewConfig(t)
	root := cfg.AutoPhoto.PhotoDirectory
	start := time.Now().Add(-time.Minute).Truncate(time.Second)
	old := reviewOriginal(t, root, start.Add(-time.Second))
	during := reviewOriginal(t, root, start)
	future := reviewOriginal(t, root, start.Add(time.Hour))
	reviewOriginal(t, cfg.AutoCapture.Output.Directory, start.Add(time.Second))
	var processed []string
	w := AutoPhotoWatcher{Config: cfg, StartedAt: start, ExcludeDirectories: []string{cfg.AutoCapture.Output.Directory},
		Process: func(path string) Result { processed = append(processed, path); return Result{} }}
	files, status := scanPhotoFilesAllWithExcludesStatus(root, w.ExcludeDirectories)
	w.seen = make(map[string]time.Time)
	w.updateBaseline(files, status, start.Add(2*time.Second))
	if len(w.seen) != 2 || w.seen[old].IsZero() || w.seen[future].IsZero() {
		t.Fatalf("unexpected baseline: %v", w.seen)
	}
	b := recentPhotoBaseline(root, start, w.seen, status)
	if len(b.paths) != 1 || b.paths[0] != old {
		t.Fatalf("unexpected candidates: %v", b.paths)
	}
	w.tick()
	w.tick()
	if len(processed) != 1 || processed[0] != during {
		t.Fatalf("processed %v", processed)
	}
}

func TestPhotoReviewOnlyRecentOriginalsWithoutHistory(t *testing.T) {
	cfg := photoReviewConfig(t)
	root := cfg.AutoPhoto.PhotoDirectory
	start := time.Date(2027, 1, 1, 1, 30, 0, 0, time.Local)
	ts := start.Add(-3 * time.Hour)
	wanted := reviewOriginal(t, filepath.Join(root, ts.Format("2006-01")), ts)
	reviewOriginal(t, root, ts) // A copy with the same name.
	saved := reviewOriginal(t, root, ts.Add(time.Second))
	known := reviewOriginal(t, root, ts.Add(2*time.Second))
	reviewOriginal(t, root, start.Add(-25*time.Hour))
	reviewOriginal(t, root, start.Add(time.Second))
	reviewOriginal(t, filepath.Join(root, "copied"), ts.Add(4*time.Second))
	reviewOriginal(t, cfg.AutoCapture.Output.Directory, ts.Add(5*time.Second))
	broken := reviewOriginal(t, root, ts.Add(6*time.Second))
	if err := os.WriteFile(broken, []byte("not a photo"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(broken, ts, ts); err != nil {
		t.Fatal(err)
	}
	files, status := scanPhotoFilesAllWithExcludesStatus(root, []string{cfg.AutoCapture.Output.Directory})
	files[filepath.Join(root, "screenshot.png")] = ts
	b := recentPhotoBaseline(root, start, files, status)
	h := []HistoryEntry{{Name: strings.ToUpper(filepath.Base(known))}, {SourcePath: saved}}
	r, err := b.Review(cfg, h, 0)
	if err != nil || len(r.Photos) != 1 || r.Photos[0].Name != filepath.Base(wanted) || r.Unreadable != 1 || r.Photos[0].Thumbnail == "" {
		t.Fatalf("candidates=%d unreadable=%d err=%v", len(r.Photos), r.Unreadable, err)
	}
	wire, err := json.Marshal(r)
	if err != nil || strings.Contains(string(wire), "path") || strings.Contains(string(wire), "sum") {
		t.Fatal("private fields in review")
	}
	p := r.Photos[0]
	if _, err := p.Process(cfg, []HistoryEntry{{SourcePath: wanted}}); err == nil {
		t.Fatal("processed a photo added to history during review")
	}
	writeTestPNG(t, p.path, 64, 64)
	if _, err := p.Process(cfg, nil); err == nil {
		t.Fatal("processed a different image than the one previewed")
	}
}

func TestPhotoReviewPagesAndWebhook(t *testing.T) {
	cfg := photoReviewConfig(t)
	root := cfg.AutoPhoto.PhotoDirectory
	start := time.Now().Truncate(time.Minute)
	for i := 1; i <= reviewPageSize+1; i++ {
		reviewOriginal(t, root, start.Add(-time.Duration(i)*time.Minute))
	}
	files, status := scanPhotoFilesAllWithExcludesStatus(root, nil)
	b := recentPhotoBaseline(root, start, files, status)
	first, err := b.Review(cfg, nil, 0)
	if err != nil || !first.More || len(first.Photos) != reviewPageSize {
		t.Fatal("invalid first page", err)
	}
	if _, err := b.Review(cfg, nil, -1); err == nil {
		t.Fatal("negative page accepted")
	}
	if last, err := b.Review(cfg, nil, int(^uint(0)>>1)); err != nil || len(last.Photos) > 0 {
		t.Fatal("invalid last page", err)
	}
	cfg.Automation.Photo = &ImageActionsConfig{}
	if _, err := b.Review(cfg, nil, 0); err == nil {
		t.Fatal("no action configured")
	}
	cfg.Automation.Photo = &ImageActionsConfig{UploadDiscord: true, SaveLocal: true}
	if _, err := b.Review(cfg, nil, 0); err == nil {
		t.Fatal("missing destination accepted")
	}
	cfg.Discord.WebhookURL = "https://discord.com/api/webhooks/" + "default/unused"
	cfg.Automation.Photo = &ImageActionsConfig{UploadDiscord: true}
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	var posts []string
	http.DefaultTransport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		posts = append(posts, req.URL.Path)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"reviewed","attachments":[{"url":"https://cdn.discordapp.com/attachments/1/2/test.png"}]}`))}, nil
	})
	for i, name := range []string{"default", "photo"} {
		if i == 1 {
			cfg.AutoPhoto.WebhookURL = "https://discord.com/api/webhooks/" + "photo/unused"
		}
		page, err := b.Review(cfg, nil, 1)
		if err != nil || !page.Upload || page.Save || page.Dedicated != (i == 1) || page.More || len(page.Photos) != 1 || page.Photos[0].Name >= first.Photos[reviewPageSize-1].Name || len(posts) != i {
			t.Fatal("review did not respect photo settings", err)
		}
		result, err := page.Photos[0].Process(cfg, nil)
		if err != nil || result.Error != "" || result.Kind != SourcePhoto || result.OutputPath != "" || result.DiscordMessageID != "reviewed" || len(posts) != i+1 || posts[i] != "/api/webhooks/"+name+"/unused" {
			t.Fatalf("incorrect destination %v, result error=%q, err=%v", posts, result.Error, err)
		}
	}
}

func TestPhotoReviewWatchDirectoryReturns(t *testing.T) {
	cfg := photoReviewConfig(t)
	root := cfg.AutoPhoto.PhotoDirectory
	folder := filepath.Join(root, "offline")
	start := time.Now().Add(-time.Minute).Truncate(time.Second)
	var processed []string
	var b *PhotoBaseline
	w := AutoPhotoWatcher{Config: cfg, StartedAt: start, Directory: folder, OnBaseline: func(got *PhotoBaseline) { b = got }, Process: func(path string) Result { processed = append(processed, path); return Result{} }}
	files, status := scanPhotoFilesAllWithExcludesStatus(w.directory(), nil)
	w.seen = make(map[string]time.Time)
	w.updateBaseline(files, status, time.Now())
	if b == nil || b.scanError == "" {
		t.Fatal("missing folder was not reported")
	}
	old := reviewOriginal(t, folder, start.Add(-time.Minute))
	live := reviewOriginal(t, folder, start.Add(time.Second))
	w.tick()
	w.tick()
	if b.scanError != "" || len(b.paths) != 1 || b.paths[0] != old || len(processed) != 1 || processed[0] != live {
		t.Fatal("the initial offline folder was not recovered safely")
	}
	w.Directory = filepath.Join(root, "missing")
	w.tick()
	w.Directory = folder
	w.tick()
	if len(processed) != 1 {
		t.Fatal("replayed the photos after a failed scan")
	}
}
