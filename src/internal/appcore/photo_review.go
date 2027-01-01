package appcore

import (
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const reviewPageSize = 20

// Only the opaque ID and display data cross the desktop bridge. A review
// never accepts a path or a Discord destination from the webview.
type ReviewPhoto struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	TakenAt   string `json:"takenAt"`
	Thumbnail string `json:"thumbnail"`
	path      string
	sum       [32]byte
}

type PhotoReview struct {
	Photos     []ReviewPhoto `json:"photos"`
	More       bool          `json:"more"`
	Unreadable int           `json:"unreadable"`
	Upload     bool          `json:"upload"`
	Dedicated  bool          `json:"dedicated"`
	Save       bool          `json:"save"`
}

func knownPhotoNames(history []HistoryEntry) map[string]bool {
	seen := make(map[string]bool, len(history))
	for _, item := range history {
		for _, name := range []string{item.SourcePath, item.OutputPath, item.Name} {
			if name != "" {
				seen[strings.ToLower(filepath.Base(name))] = true
			}
		}
	}
	return seen
}

// The display thumbnail and the processed image must come from identical
// bytes. A hidden or changed file must not take the place of the preview.
func reviewBytes(cfg Config, path string) ([]byte, error) {
	root := cleanAbsPath(cfg.AutoPhoto.PhotoDirectory)
	if !inPhotoSource(root, cleanAbsPath(cfg.AutoCapture.Output.Directory), path) {
		return nil, errors.New("写真フォルダーの元画像を確認できません")
	}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return nil, err
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	f, err := dir.Open(rel)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	limit := maxImageInputBytes(cfg.Image.MaxInputMB)
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > limit {
		return nil, errors.New("写真のサイズを確認してください")
	}
	data, err := io.ReadAll(io.LimitReader(f, info.Size()+1))
	if err != nil || int64(len(data)) != info.Size() {
		return nil, errors.New("写真が変更されました")
	}
	return data, nil
}

func prepareReviewPhoto(cfg Config, path string) (ReviewPhoto, error) {
	data, err := reviewBytes(cfg, path)
	if err != nil {
		return ReviewPhoto{}, err
	}
	img, _, err := DecodeImageWithLimit(data, path, cfg.Image.MaxInputMB)
	if err != nil {
		return ReviewPhoto{}, err
	}
	thumb, err := ThumbnailDataURL(img)
	if err != nil {
		return ReviewPhoto{}, err
	}
	p := ReviewPhoto{Name: filepath.Base(path), TakenAt: imageTakenAt(path, false), Thumbnail: thumb, path: path, sum: sha256.Sum256(data)}
	return p, nil
}

// PhotoBaseline contains only files seen at the beginning of this watch.
// Later arrivals (including copies with old timestamps) belong to the
// normal watcher alone. No file names or snapshots are persisted.
type PhotoBaseline struct {
	paths     []string
	scanError string
}

func recentPhotoBaseline(root string, before time.Time, files map[string]time.Time, status autoPhotoScanStatus) *PhotoBaseline {
	root = cleanAbsPath(root)
	from := before.Add(-24 * time.Hour)
	var paths []string
	for path, modified := range files {
		name := filepath.Base(path)
		if modified.Before(from) || !modified.Before(before) {
			continue
		}
		match := vrchatOriginalName.FindStringSubmatch(name)
		if match == nil {
			continue
		}
		taken, err := time.ParseInLocation("2006-01-02_15-04-05.000", match[1], time.Local)
		if err != nil || taken.Before(from) || !taken.Before(before) {
			continue
		}
		folder := filepath.Dir(path)
		if !samePath(folder, root) && !samePath(folder, filepath.Join(root, taken.Format("2006-01"))) {
			continue
		}
		paths = append(paths, path)
	}
	sort.Slice(paths, func(i, j int) bool {
		a, b := filepath.Base(paths[i]), filepath.Base(paths[j])
		if a == b {
			return paths[i] < paths[j]
		}
		return a > b
	})
	return &PhotoBaseline{paths: paths, scanError: status.Error}
}

func reviewPhotoSettings(cfg Config) (Config, error) {
	cfg = cfg.ForSource(SourcePhoto)
	if !cfg.Output.UploadDiscord && !cfg.Output.SaveLocal && !cfg.Output.DetectQRCodeURLs {
		return Config{}, errors.New("「VRChatで撮った写真」で保存、Discordへの投稿、QRコードの読み取りのいずれかを選んでください")
	}
	if cfg.Output.UploadDiscord {
		if url := strings.TrimSpace(cfg.AutoPhoto.WebhookURL); url != "" {
			cfg.Discord.WebhookURL = url
		}
		if _, _, _, err := ValidateDiscordWebhookURL(cfg.Discord.WebhookURL); err != nil {
			return Config{}, errors.New("「Discordの投稿先」で、VRChatの写真専用またはふだんの投稿先を確認してください")
		}
	}
	return cfg, nil
}

// Review is explicit; enumerating the initial folder never sends anything.
func (b *PhotoBaseline) Review(cfg Config, history []HistoryEntry, page int) (PhotoReview, error) {
	var result PhotoReview
	if b == nil || !cfg.AutoPhoto.Enabled || page < 0 || strings.TrimSpace(cfg.AutoPhoto.PhotoDirectory) == "" {
		return result, errors.New("VRChatの写真の監視を確認してください")
	}
	if b.scanError != "" {
		return result, errors.New(b.scanError)
	}
	var err error
	cfg, err = reviewPhotoSettings(cfg)
	if err != nil {
		return result, err
	}
	result.Upload = cfg.Output.UploadDiscord
	result.Save = cfg.Output.SaveLocal
	result.Dedicated = strings.TrimSpace(cfg.AutoPhoto.WebhookURL) != ""
	seen := knownPhotoNames(history)
	var paths []string
	for _, path := range b.paths {
		key := strings.ToLower(filepath.Base(path))
		if seen[key] {
			continue
		}
		seen[key] = true
		paths = append(paths, path)
	}
	if page > len(paths)/reviewPageSize {
		return result, nil
	}
	paths = paths[page*reviewPageSize:]
	if len(paths) > reviewPageSize {
		result.More = true
		paths = paths[:reviewPageSize]
	}
	for _, path := range paths {
		p, err := prepareReviewPhoto(cfg, path)
		if err != nil {
			result.Unreadable++
			continue
		}
		result.Photos = append(result.Photos, p)
	}
	return result, nil
}

func (p ReviewPhoto) Process(cfg Config, history []HistoryEntry) (Result, error) {
	if !cfg.AutoPhoto.Enabled || p.path == "" || knownPhotoNames(history)[strings.ToLower(p.Name)] {
		return Result{}, errors.New("監視が停止したか、写真はすでに処理されています")
	}
	data, err := reviewBytes(cfg, p.path)
	if err != nil || sha256.Sum256(data) != p.sum {
		return Result{}, errors.New("元の写真が変更されました。もう一度確認してください")
	}
	cfg, err = reviewPhotoSettings(cfg)
	if err != nil {
		return Result{}, err
	}
	img, format, err := DecodeImageWithLimit(data, p.path, cfg.Image.MaxInputMB)
	if err != nil {
		return Result{}, err
	}
	return (Processor{Config: cfg}).processImage(img, format, p.path, false), nil
}
