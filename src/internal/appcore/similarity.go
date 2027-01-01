package appcore

import (
	"crypto/sha256"
	"encoding/json"
	"image"
	"os"
	"path/filepath"

	"github.com/hatolife/ClipForVRChat/internal/collage"
)

const (
	SimilarityOff     = "off"
	SimilarityDiscord = "discord"
	SimilarityAll     = "all"
)

type SimilarityConfig struct {
	Mode                  string  `json:"mode"`
	ThresholdPercent      float64 `json:"thresholdPercent"` // 0 = identical pixels only
	RecyclePhotoOriginals bool    `json:"recyclePhotoOriginals"`
}

func defaultSimilarityConfig() SimilarityConfig {
	return SimilarityConfig{Mode: SimilarityAll, ThresholdPercent: 2, RecyclePhotoOriginals: true}
}

func (s *SimilarityConfig) normalize() {
	// Old settings drafts can be decoded without going through LoadConfig.
	if *s == (SimilarityConfig{}) {
		*s = defaultSimilarityConfig()
		return
	}
	if s.Mode != SimilarityOff && s.Mode != SimilarityDiscord && s.Mode != SimilarityAll {
		s.Mode = SimilarityOff
		s.RecyclePhotoOriginals = false
	}
	if !(s.ThresholdPercent >= 0 && s.ThresholdPercent <= 10) {
		s.ThresholdPercent = defaultSimilarityConfig().ThresholdPercent
		s.RecyclePhotoOriginals = false
	}
}

// Keep the user's preference when switching modes. Only Photo with local
// saving suppressed can ever produce an original eligible for recycling.
func (s SimilarityConfig) recyclesPhoto(captureMode string) bool {
	return captureMode == "photo" && s.Mode == SimilarityAll && s.RecyclePhotoOriginals
}

// CaptureComparison belongs to a single, synchronous timer. Neither a manual
// run nor a new timer inherits the references of a previous timer.
type CaptureComparison struct {
	scope           [32]byte
	world, instance string
	sender          string
	last            map[string]*captureReference
}

type captureReference struct {
	saved, posted collage.ImageSample
	path          string
	file          os.FileInfo
	verified      *photoOriginal
	caption       [32]byte
}

// ForBatch clears references on changes to framing, inputs or destinations.
// Interval changes and live player tracking must not reset them.
func (s *CaptureComparison) ForBatch(cfg Config) *CaptureComparison {
	if s == nil {
		return nil
	}
	ac := cfg.AutoCapture
	mode := ac.Similarity.Mode
	if !ac.Schedule.Enabled || (mode != SimilarityAll && (mode != SimilarityDiscord || !ac.Discord.Enabled)) {
		*s = CaptureComparison{}
		return nil
	}
	// Imported settings may contain duplicate IDs. Don't let two cameras
	// share a reference or qualify one another for recycling.
	if cfg.ScheduledSpout == nil {
		ids := make(map[string]bool, len(ac.Views))
		for _, view := range ac.Views {
			if view.ID == "" || ids[view.ID] {
				*s = CaptureComparison{}
				return nil
			}
			ids[view.ID] = true
		}
	}
	data, err := json.Marshal([]any{
		ac.Similarity, ac.Capture.Mode, ac.Capture.PreplacedLocalAnchorEnabled(), ac.PlayerLocal.BasisSource, ac.Views,
		cfg.ScheduledCollage, cfg.ScheduledSpout, ac.Stream.SpoutSenderName, ac.Stream.SpoutAutoSelect,
		cfg.AutoPhoto.PhotoDirectory, ac.Output.Directory, ac.Output.ImageFormat, cfg.Automation.AutoCapture,
		ac.Output.WriteSidecarJSON, ac.Output.WriteEXIF, ac.Output.WriteUserListToEXIF, ac.Output.WriteUserIDsToEXIF,
		cfg.Image.MaxWidth, cfg.Image.MaxHeight, cfg.Image.JPEGQuality, cfg.Image.Suffix,
		ac.Discord, cfg.Discord.WebhookURL, ac.Presence,
	})
	if err != nil {
		*s = CaptureComparison{}
		return nil
	}
	key := sha256.Sum256(data)
	if key != s.scope || s.last == nil {
		*s = CaptureComparison{scope: key, last: map[string]*captureReference{}}
	}
	return s
}

func (s *CaptureComparison) ObserveWorld(world AutoCaptureVRChatMetadata) {
	if s == nil || s.world == world.WorldID && s.instance == world.InstanceID {
		return
	}
	s.world, s.instance = world.WorldID, world.InstanceID
	clear(s.last)
}

func (s *CaptureComparison) observeSender(sender string) {
	if s.sender != sender {
		s.sender = sender
		clear(s.last)
	}
}

type captureDecision struct {
	ref                *captureReference
	sample             collage.ImageSample
	caption            [32]byte
	verifySaved        bool
	recycleSafe        bool
	skipSave, skipPost bool
}

func (s *CaptureComparison) compare(cfg Config, key string, img image.Image, plan *collage.Plan, caption string) captureDecision {
	if s == nil || s.last == nil || img == nil || (cfg.AutoCapture.Similarity.Mode == SimilarityDiscord && !cfg.AutoCapture.Discord.Enabled) {
		return captureDecision{}
	}
	ac := cfg.AutoCapture
	// Never suppress text-only notifications or a newly visible QR link.
	if (plan == nil && ac.Discord.Enabled && !ac.Discord.IncludeImages) ||
		(cfg.Automation.AutoCapture != nil && cfg.Automation.AutoCapture.DetectQR && len(DetectQRCodeURLsWithDiagnostics(img).URLs) > 0) {
		delete(s.last, key)
		return captureDecision{}
	}
	ref := s.last[key]
	if ref == nil {
		ref = &captureReference{}
		s.last[key] = ref
	}
	threshold := ac.Similarity.ThresholdPercent
	d := captureDecision{ref: ref, sample: collage.Sample(img, plan, threshold == 0), caption: sha256.Sum256([]byte(caption)),
		verifySaved: plan == nil && ac.Similarity.recyclesPhoto(ac.Capture.Mode)}
	upload := ac.Discord.Enabled && ac.Discord.IncludeImages
	var posted, saved collage.ImageComparison
	if upload && d.caption == ref.caption {
		posted = d.sample.Compare(ref.posted, threshold)
		d.skipPost = posted.Similar
	}
	// Preserve this shot if we still need to send it or the earlier local
	// copy disappeared (including a file replaced at the same path).
	if ac.Similarity.Mode == SimilarityAll && (!upload || d.skipPost) {
		saved = d.sample.Compare(ref.saved, threshold)
		d.skipSave = saved.Similar && ref.savedFileExists()
		// VRChat already saved a Photo original. Never expand the set of
		// originals eligible for recycling based on the weighted score.
		d.recycleSafe = d.skipSave && (threshold == 0 || saved.AreaPercent < threshold)
	}
	// Log only measurements, never the photo, its caption or the destination.
	measurement, target := saved, "save"
	if upload {
		measurement, target = posted, "post"
	}
	if threshold > 0 && measurement.Compared {
		diagAutoCapture(cfg.DiagnosticLogPath, "similarity check: target=%s panel=%d score_pct=%.3f max_area_pct=%.3f threshold_pct=%.2f skip_save=%t skip_post=%t",
			target, measurement.Panel, measurement.ChangePercent, measurement.AreaPercent, threshold, d.skipSave, d.skipPost)
	}
	return d
}

func (ref *captureReference) savedFileExists() bool {
	if ref == nil || ref.file == nil {
		return false
	}
	current, err := os.Lstat(ref.path)
	return err == nil && sameFileVersion(ref.file, current)
}

func sameFileVersion(a, b os.FileInfo) bool {
	return a.Mode().IsRegular() && b.Mode().IsRegular() && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime()) && os.SameFile(a, b)
}

func (d captureDecision) skipped(path, name string) Result {
	return Result{SourcePath: path, Name: name, Kind: SourceAutoCapture, SkippedSave: true, SkippedPost: d.skipPost}
}

func (d captureDecision) finish(result Result) Result {
	if d.ref == nil {
		return result
	}
	result.SkippedPost = d.skipPost
	if result.OutputPath != "" {
		d.ref.path = cleanAbsPath(result.OutputPath)
		// Stat the open handle so Windows records the file ID now, even
		// if a different file later appears at the original path.
		d.ref.file, d.ref.verified = nil, nil
		if d.verifySaved {
			if saved, ok := inspectOriginal(d.ref.path, nil); ok {
				d.ref.file, d.ref.verified = saved.file, &saved
			}
		} else if f, err := os.Open(d.ref.path); err == nil {
			d.ref.file, _ = f.Stat()
			f.Close()
		}
		d.ref.saved = d.sample
	}
	if result.Error == "" && result.URL != "" {
		d.ref.posted, d.ref.caption = d.sample, d.caption
	}
	return result
}

// Only Stream output created in our private staging folder can be installed.
// Skipped frames stay there until the current collage has consumed them.
func (r AutoCaptureRunner) installStagedShot(path string) (string, error) {
	dir := r.Config.AutoCapture.Output.Directory
	if err := os.MkdirAll(dir, privateDirMode); err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	dest := filepath.Join(dir, filepath.Base(path))
	return dest, writeNewAutoCaptureFile(dest, data)
}
