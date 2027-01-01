package appcore

import (
	"context"
	"crypto/sha256"
	"image"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// A VRChat photo is already on disk by the time we can compare it. Never
// infer permission to recycle a file from a Result path or history entry.
// Only the live Photo shutter can register candidates for the current batch.
type photoRecycleBatch struct {
	root, output string
	known        map[string]time.Time
	candidates   map[string]photoOriginal
	ambiguous    bool
	allowed      func() bool
	recycle      func(string, func() bool) error
}

type photoOriginal struct {
	file os.FileInfo
	sum  [32]byte
}

func (r AutoCaptureRunner) newPhotoRecycleBatch() *photoRecycleBatch {
	ac := r.Config.AutoCapture
	ac.Similarity.normalize()
	if r.Comparison == nil || !ac.Schedule.Enabled || !ac.Similarity.recyclesPhoto(ac.Capture.Mode) ||
		r.Config.ScheduledSpout != nil || r.AllowPhotoRecycle == nil {
		return nil
	}
	root := autoCapturePhotoDirectory(r.Config)
	if !filepath.IsAbs(root) || filepath.Dir(filepath.Clean(root)) == filepath.Clean(root) {
		return nil
	}
	return &photoRecycleBatch{root: filepath.Clean(root), output: cleanAbsPath(ac.Output.Directory),
		candidates: map[string]photoOriginal{}, allowed: r.AllowPhotoRecycle, recycle: moveToRecycleBin}
}

func (b *photoRecycleBatch) scan() map[string]time.Time {
	files, status := scanPhotoFilesWithExcludesStatus(b.root, []string{b.output})
	if status.Error != "" || status.LimitReached {
		b.ambiguous = true
	}
	return files
}

func (b *photoRecycleBatch) beforeShutter() {
	if b != nil && b.known == nil {
		b.known = b.scan()
	}
}

// Reject paths that have been renamed, passed through symlinks or taken
// outside the configured photo directory. The output folder is not a source.
func (b *photoRecycleBatch) contains(path string) bool {
	return inPhotoSource(b.root, b.output, path)
}

func inPhotoSource(root, outputDir, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		return false
	}
	if out, err := filepath.Rel(outputDir, path); err == nil && filepath.IsLocal(out) {
		return false
	}
	// EvalSymlinks also expands Windows 8.3 names, so comparing its result
	// with path would reject ordinary files. Inspect each component without
	// following links and compare the output directory by its file identity.
	file, err := os.Lstat(path)
	if err != nil || !file.Mode().IsRegular() {
		return false
	}
	output, err := os.Stat(outputDir)
	if err != nil && !os.IsNotExist(err) {
		return false
	}
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() || (output != nil && os.SameFile(info, output)) {
			return false
		}
		if dir == filepath.Dir(dir) {
			return true
		}
	}
}

var vrchatOriginalName = regexp.MustCompile(`(?i)^VRChat_(\d{4}-\d{2}-\d{2}_\d{2}-\d{2}-\d{2}\.\d{3})_(\d{1,5})x(\d{1,5})\.(png|jpe?g)$`)

func (b *photoRecycleBatch) afterShutter(path string, started time.Time) {
	if b == nil || b.ambiguous {
		return
	}
	current := b.scan()
	newPaths := newPhotoCandidates(current, b.known, time.Time{})
	if b.known == nil || len(newPaths) != 1 || !samePath(newPaths[0], path) || !b.contains(path) {
		b.ambiguous = true
		return
	}
	b.known = current
	match := vrchatOriginalName.FindStringSubmatch(filepath.Base(path))
	if match == nil {
		return
	}
	captured, err := time.ParseInLocation("2006-01-02_15-04-05.000", match[1], time.Local)
	// The filename has millisecond precision. A late/timeout candidate is
	// still usable for the normal capture flow but never for automatic removal.
	if err != nil || captured.Before(started.Truncate(time.Millisecond)) ||
		captured.After(time.Now()) || captured.Sub(started) > 5*time.Second ||
		current[path].Before(started.Truncate(time.Millisecond)) || time.Since(started) > 10*time.Second {
		return
	}
	original, ok := inspectOriginal(path, match)
	if ok {
		b.candidates[path] = original
	}
}

func inspectOriginal(path string, match []string) (photoOriginal, bool) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxImageInputBytes(DefaultMaxImageInputMB) {
		return photoOriginal{}, false
	}
	f, err := os.Open(path)
	if err != nil {
		return photoOriginal{}, false
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !sameFileVersion(info, opened) {
		return photoOriginal{}, false
	}
	if match != nil {
		w, _ := strconv.Atoi(match[2])
		h, _ := strconv.Atoi(match[3])
		header, format, err := image.DecodeConfig(f)
		if err != nil || header.Width != w || header.Height != h || (format == "png") != strings.EqualFold(match[4], "png") ||
			(format != "png" && format != "jpeg") {
			return photoOriginal{}, false
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return photoOriginal{}, false
		}
	}
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(f, opened.Size()+1))
	if err != nil || n != opened.Size() {
		return photoOriginal{}, false
	}
	original := photoOriginal{file: opened}
	hash.Sum(original.sum[:0])
	return original, true
}

func (original photoOriginal) unchanged(path string) bool {
	current, ok := inspectOriginal(path, nil)
	return ok && sameFileVersion(original.file, current.file) && original.sum == current.sum
}

func (b *photoRecycleBatch) finish(ctx context.Context, r AutoCaptureRunner, results []Result, batchErr error) {
	if b == nil {
		return
	}
	pending := false
	for i := range results {
		result := &results[i]
		if result.Error != "" {
			b.ambiguous = true
		}
		if result.SkippedSave && result.PhotoRetained && result.SourcePath != "" {
			pending = true
		}
	}
	if !pending || batchErr != nil || b.ambiguous || ctx.Err() != nil || !b.allowed() {
		return
	}
	// A second photo may have arrived during decoding or collage rendering.
	if paths := newPhotoCandidates(b.scan(), b.known, time.Time{}); b.ambiguous || len(paths) != 0 {
		return
	}
	for i := range results {
		result := &results[i]
		path := result.SourcePath
		original, ok := b.candidates[path]
		if !result.SkippedSave || !result.PhotoRetained || !ok || result.URL != "" || result.OutputPath != "" {
			continue
		}
		ref := r.Comparison.last["view:"+result.ViewID]
		if !ref.savedFileExists() || ref.verified == nil || os.SameFile(ref.file, original.file) {
			continue
		}
		verify := func() bool {
			if ctx.Err() != nil || !b.contains(path) || !b.allowed() {
				return false
			}
			return ref.verified.unchanged(ref.path) && original.unchanged(path) &&
				ref.savedFileExists() && ctx.Err() == nil && b.allowed()
		}
		if err := b.recycle(path, verify); err != nil {
			diagAutoCapture(r.Config.DiagnosticLogPath, "photo recycle skipped: %v", err)
			continue
		}
		result.PhotoRecycled = true
		result.PhotoRetained = false
	}
}
