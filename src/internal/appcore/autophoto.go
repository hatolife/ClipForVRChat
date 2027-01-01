package appcore

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	MaxAutoPhotoScanFiles      = 5000
	MaxAutoPhotoProcessPerTick = 5
)

type AutoPhotoEvent struct {
	Path   string `json:"path"`
	Result Result `json:"result"`
	Error  string `json:"error"`
}

type autoPhotoScanStatus struct {
	Error        string
	LimitReached bool
}

type AutoPhotoWatcher struct {
	Config             Config
	Directory          string
	ExcludeDirectories []string
	WebhookURL         string
	Interval           time.Duration
	StartedAt          time.Time
	OnBaseline         func(*PhotoBaseline)
	Handler            func(AutoPhotoEvent)
	Process            func(string) Result
	ShouldSkip         func(string) bool
	seen               map[string]time.Time
	lastScanStatus     string
	baselineIncomplete bool
}

func (w *AutoPhotoWatcher) Run(ctx context.Context) {
	if w.Interval <= 0 {
		w.Interval = 2 * time.Second
	}
	files, status := scanPhotoFilesAllWithExcludesStatus(w.directory(), w.ExcludeDirectories)
	w.seen = make(map[string]time.Time, len(files))
	w.updateBaseline(files, status, time.Now())
	w.emitScanStatus(status)
	ticker := time.NewTicker(w.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.tick()
		}
	}
}

// Only files predating the watcher belong to the baseline. A new photo
// can finish writing during the initial walk, including while a missing
// subfolder is being retried. Never forget an already processed photo.
func (w *AutoPhotoWatcher) updateBaseline(files map[string]time.Time, status autoPhotoScanStatus, end time.Time) {
	for path, modified := range files {
		if w.StartedAt.IsZero() || modified.Before(w.StartedAt) || modified.After(end) {
			w.seen[path] = modified
		}
	}
	wasIncomplete := w.baselineIncomplete
	w.baselineIncomplete = status.Error != "" && !w.StartedAt.IsZero()
	if w.OnBaseline != nil && (!wasIncomplete || !w.baselineIncomplete) {
		w.OnBaseline(recentPhotoBaseline(w.directory(), w.StartedAt, files, status))
	}
}

func (w *AutoPhotoWatcher) tick() {
	current, status := scanPhotoFilesAllWithExcludesStatus(w.directory(), w.ExcludeDirectories)
	w.emitScanStatus(status)
	if w.baselineIncomplete {
		w.updateBaseline(current, status, time.Now())
	}
	processed := 0
	for _, path := range sortedPhotoPaths(current) {
		if _, ok := w.seen[path]; ok {
			continue
		}
		if processed >= MaxAutoPhotoProcessPerTick {
			break
		}
		if !fileLooksStable(path) {
			continue
		}
		modTime := current[path]
		processed++
		if w.ShouldSkip != nil && w.ShouldSkip(path) {
			w.seen[path] = modTime
			continue
		}
		w.seen[path] = modTime
		result := w.process(path)
		event := AutoPhotoEvent{Path: path, Result: result}
		if result.Error != "" {
			event.Error = result.Error
		}
		if w.Handler != nil {
			w.Handler(event)
		}
	}
	// A disconnected folder should not cause a replay on reconnect.
	if status.Error != "" {
		return
	}
	for path := range w.seen {
		if _, ok := current[path]; !ok {
			delete(w.seen, path)
		}
	}
}

func (w *AutoPhotoWatcher) emitScanStatus(status autoPhotoScanStatus) {
	if w.Handler == nil {
		return
	}
	message := strings.TrimSpace(status.Error)
	if message == "" && status.LimitReached {
		message = fmt.Sprintf("自動投稿の監視対象が%d件を超えたため、一部のファイルはこのスキャンで確認されませんでした。", MaxAutoPhotoScanFiles)
	}
	if message == "" {
		w.lastScanStatus = ""
		return
	}
	if message == w.lastScanStatus {
		return
	}
	w.lastScanStatus = message
	name := "自動投稿"
	if dir := w.directory(); strings.TrimSpace(dir) != "" {
		name = filepath.Base(dir)
	}
	w.Handler(AutoPhotoEvent{
		Path: w.directory(),
		Result: Result{
			SourcePath: w.directory(),
			Name:       name,
			Error:      message,
		},
		Error: message,
	})
}

func (w *AutoPhotoWatcher) process(path string) Result {
	if w.Process != nil {
		return w.Process(path)
	}
	cfg := w.Config
	if cfg.Output.UploadDiscord && strings.TrimSpace(w.webhookURL()) != "" {
		cfg.Discord.WebhookURL = w.webhookURL()
	}
	results, err := Processor{Config: cfg}.ProcessPaths([]string{path})
	if err != nil {
		return Result{SourcePath: path, Name: filepath.Base(path), Error: err.Error()}
	}
	if len(results) == 0 {
		return Result{SourcePath: path, Name: filepath.Base(path), Error: "画像を処理できませんでした。"}
	}
	return results[0]
}

func (w *AutoPhotoWatcher) directory() string {
	if strings.TrimSpace(w.Directory) != "" {
		return w.Directory
	}
	return w.Config.AutoPhoto.PhotoDirectory
}

func (w *AutoPhotoWatcher) webhookURL() string {
	return strings.TrimSpace(w.WebhookURL)
}

func scanPhotoFiles(dir string) map[string]time.Time {
	files, _ := scanPhotoFilesLimitedWithStatus(dir, MaxAutoPhotoScanFiles)
	return files
}

func scanPhotoFilesLimited(dir string, maxFiles int) map[string]time.Time {
	files, _ := scanPhotoFilesLimitedWithStatus(dir, maxFiles)
	return files
}

func scanPhotoFilesWithStatus(dir string) (map[string]time.Time, autoPhotoScanStatus) {
	return scanPhotoFilesLimitedWithStatus(dir, MaxAutoPhotoScanFiles)
}

func scanPhotoFilesLimitedWithStatus(dir string, maxFiles int) (map[string]time.Time, autoPhotoScanStatus) {
	return scanPhotoFilesLimitedWithExcludesStatus(dir, maxFiles, nil)
}

func scanPhotoFilesWithExcludesStatus(dir string, excludes []string) (map[string]time.Time, autoPhotoScanStatus) {
	return scanPhotoFilesLimitedWithExcludesStatus(dir, MaxAutoPhotoScanFiles, excludes)
}

func scanPhotoFilesAllWithExcludesStatus(dir string, excludes []string) (map[string]time.Time, autoPhotoScanStatus) {
	files := make(map[string]time.Time)
	if strings.TrimSpace(dir) == "" {
		return files, autoPhotoScanStatus{Error: "自動投稿の監視フォルダが未設定です。"}
	}
	info, err := os.Stat(dir)
	if err != nil {
		return files, autoPhotoScanStatus{Error: fmt.Sprintf("自動投稿の監視フォルダを確認できません: %v", err)}
	}
	if !info.IsDir() {
		return files, autoPhotoScanStatus{Error: "自動投稿の監視フォルダにファイルが指定されています。"}
	}
	status := autoPhotoScanStatus{}
	root := cleanAbsPath(dir)
	excludeDirs := cleanAbsPaths(excludes)
	_ = filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			if status.Error == "" {
				status.Error = fmt.Sprintf("自動投稿の監視フォルダを走査できません: %v", err)
			}
			return nil
		}
		if entry.IsDir() {
			if shouldSkipAutoPhotoScanDir(root, path, excludeDirs) {
				return filepath.SkipDir
			}
			return nil
		}
		if !isSupportedPhotoPath(path) {
			return nil
		}
		info, err := os.Stat(path)
		if err != nil {
			return nil
		}
		files[path] = info.ModTime()
		return nil
	})
	return files, status
}

func scanPhotoFilesLimitedWithExcludesStatus(dir string, maxFiles int, excludes []string) (map[string]time.Time, autoPhotoScanStatus) {
	files := make(map[string]time.Time)
	if strings.TrimSpace(dir) == "" {
		return files, autoPhotoScanStatus{Error: "自動投稿の監視フォルダが未設定です。"}
	}
	if maxFiles <= 0 {
		return files, autoPhotoScanStatus{Error: "自動投稿のスキャン上限が0以下です。"}
	}
	info, err := os.Stat(dir)
	if err != nil {
		return files, autoPhotoScanStatus{Error: fmt.Sprintf("自動投稿の監視フォルダを確認できません: %v", err)}
	}
	if !info.IsDir() {
		return files, autoPhotoScanStatus{Error: "自動投稿の監視フォルダにファイルが指定されています。"}
	}
	status := autoPhotoScanStatus{}
	root := cleanAbsPath(dir)
	excludeDirs := cleanAbsPaths(excludes)
	paths := make([]string, 0, maxFiles)
	_ = filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			if status.Error == "" {
				status.Error = fmt.Sprintf("自動投稿の監視フォルダを走査できません: %v", err)
			}
			return nil
		}
		if entry.IsDir() {
			if shouldSkipAutoPhotoScanDir(root, path, excludeDirs) {
				return filepath.SkipDir
			}
			return nil
		}
		if !isSupportedPhotoPath(path) {
			return nil
		}
		if len(paths) >= maxFiles {
			status.LimitReached = true
			return filepath.SkipAll
		}
		paths = append(paths, path)
		return nil
	})
	sort.Strings(paths)
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		files[path] = info.ModTime()
	}
	return files, status
}

func cleanAbsPaths(paths []string) []string {
	cleaned := make([]string, 0, len(paths))
	for _, path := range paths {
		path = strings.TrimSpace(path)
		if path == "" {
			continue
		}
		cleaned = append(cleaned, cleanAbsPath(path))
	}
	return cleaned
}

func cleanAbsPath(path string) string {
	cleaned := filepath.Clean(path)
	if abs, err := filepath.Abs(cleaned); err == nil {
		cleaned = abs
	}
	return filepath.Clean(cleaned)
}

func shouldSkipAutoPhotoScanDir(root string, path string, excludeDirs []string) bool {
	if len(excludeDirs) == 0 {
		return false
	}
	current := cleanAbsPath(path)
	for _, exclude := range excludeDirs {
		if !samePath(current, exclude) {
			continue
		}
		if samePath(current, root) {
			return false
		}
		return true
	}
	return false
}

func samePath(a string, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

func isSupportedPhotoPath(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".webp":
		return true
	default:
		return false
	}
}

func sortedPhotoPaths(files map[string]time.Time) []string {
	paths := make([]string, 0, len(files))
	for path := range files {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths
}

func fileLooksStable(path string) bool {
	first, err := os.Stat(path)
	if err != nil || first.Size() == 0 {
		return false
	}
	time.Sleep(700 * time.Millisecond)
	second, err := os.Stat(path)
	if err != nil {
		return false
	}
	return first.Size() == second.Size() && first.ModTime().Equal(second.ModTime())
}
