package appcore

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"os"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/collage"
)

// Placeholder colors are exclusively for the editor. Exports require every file.
func RenderFiles(l collage.Layout, limit int, preview bool) (*image.RGBA, error) {
	plan, err := l.Compile()
	if err != nil {
		return nil, err
	}
	return renderFiles(plan, l, limit, preview)
}

func renderFiles(plan *collage.Plan, l collage.Layout, limit int, preview bool) (*image.RGBA, error) {
	var lastPath string
	var lastImage image.Image
	return plan.RenderSources(func(i int) (image.Image, error) {
		path := l.Panels[i].File
		if path == "" {
			if !preview {
				return nil, fmt.Errorf("画像を指定してください")
			}
			tile := image.NewRGBA(image.Rect(0, 0, 1, 1))
			tile.SetRGBA(0, 0, color.RGBA{byte(37 + i*13), byte(67 + i*12), byte(89 + i*14), 255})
			return tile, nil
		}
		if path != lastPath {
			lastImage = nil
			img, _, err := DecodeImageFileWithLimit(path, limit)
			if err != nil {
				return nil, err
			}
			lastPath, lastImage = path, img
		}
		return lastImage, nil
	})
}

func (p Processor) ProcessCollage(img image.Image) Result {
	return p.processImage(img, "png", "collage_"+time.Now().Format("20060102_150405.000000000")+".png", false)
}

// RunCollageBatch scopes view selection and Discord suppression to a copy of this run.
func RunCollageBatch(ctx context.Context, r AutoCaptureRunner, run func(AutoCaptureRunner, context.Context) ([]Result, error)) ([]Result, error) {
	r.Comparison = r.Comparison.ForBatch(r.Config)
	ac := r.Config.AutoCapture
	if r.Comparison != nil && ac.Capture.Mode == "stream" && ac.Similarity.Mode == SimilarityAll {
		dir, err := os.MkdirTemp("", "clipforvrchat-capture-")
		if err != nil {
			return nil, fmt.Errorf("撮影用の一時フォルダーを作成できません: %w", err)
		}
		defer os.RemoveAll(dir)
		r.stagingDir = dir
	}
	r.photoRecycle = r.newPhotoRecycleBatch()
	results, err := runCaptureViews(ctx, r, run)
	r.photoRecycle.finish(ctx, r, results, err)
	for i := range results {
		if results[i].SkippedSave {
			// The source was needed only by RenderFiles and must never reach history.
			results[i].SourcePath = ""
		}
	}
	return results, err
}

func runCaptureViews(ctx context.Context, r AutoCaptureRunner, run func(AutoCaptureRunner, context.Context) ([]Result, error)) ([]Result, error) {
	cfg := r.Config
	if cfg.ScheduledCollage == nil {
		return run(r, ctx)
	}
	l := *cfg.ScheduledCollage
	plan, err := l.Compile()
	if err != nil {
		return nil, err
	}
	l.Panels = append([]collage.Panel(nil), l.Panels...)
	wanted := map[string]bool{}
	for _, p := range l.Panels {
		if p.View == "" {
			return nil, fmt.Errorf("全枠に構図を指定してください")
		}
		wanted[p.View] = true
	}
	if len(wanted) > 1 && cfg.AutoCapture.Capture.PreplacedLocalAnchorEnabled() {
		return nil, fmt.Errorf("複数の構図を順次撮影するには、事前配置モードを解除してください")
	}
	r.Config.AutoCapture.Views = append([]CameraViewConfig(nil), cfg.AutoCapture.Views...)
	for i, v := range r.Config.AutoCapture.Views {
		r.Config.AutoCapture.Views[i].Enabled = wanted[v.ID]
	}
	views := enabledCameraViews(r.Config.AutoCapture.Views)
	for _, v := range views {
		if !wanted[v.ID] {
			return nil, fmt.Errorf("構図IDが重複しています")
		}
		delete(wanted, v.ID)
	}
	if len(wanted) != 0 {
		return nil, fmt.Errorf("指定した構図が見つかりません")
	}
	if l.OnlyComposite {
		r.Config.AutoCapture.Discord.Enabled = false
	}
	results, err := run(r, ctx)
	if err != nil {
		return results, err
	}
	fail := func(e error) ([]Result, error) {
		return append(results, Result{Name: "コラージュ", Error: e.Error()}), nil
	}
	if len(results) != len(views) {
		return fail(fmt.Errorf("撮影枚数が不足しています"))
	}
	paths := map[string]string{}
	for i, result := range results {
		if result.Error != "" || result.SourcePath == "" {
			return fail(fmt.Errorf("撮影失敗のため合成を中止しました"))
		}
		paths[views[i].ID] = result.SourcePath
	}
	for i := range l.Panels {
		l.Panels[i].File = paths[l.Panels[i].View]
	}
	img, err := renderFiles(plan, l, cfg.Image.MaxInputMB, false)
	if err != nil {
		return fail(err)
	}
	if err := ctx.Err(); err != nil {
		return results, err
	}
	return append(results, r.Comparison.processCollage(cfg, img, plan)), nil
}

// ProcessCollage compares the visible panels together before writing any file.
func (s *CaptureComparison) ProcessCollage(cfg Config, img image.Image) Result {
	if s == nil || cfg.ScheduledCollage == nil {
		return ProcessScheduledCollage(cfg, img)
	}
	plan, err := cfg.ScheduledCollage.Compile()
	if err != nil {
		return Result{Name: "コラージュ", Error: err.Error()}
	}
	return s.processCollage(cfg, img, plan)
}

func (s *CaptureComparison) processCollage(cfg Config, img image.Image, plan *collage.Plan) Result {
	d := s.compare(cfg, "collage", img, plan, "")
	if d.skipSave {
		return d.skipped("", "コラージュ")
	}
	if d.skipPost {
		cfg.AutoCapture.Discord.Enabled = false
	}
	return d.finish(ProcessScheduledCollage(cfg, img))
}

// ProcessScheduledCollage は順次撮影とSpoutの合成画像を同じ保存先・投稿設定で処理する。
func ProcessScheduledCollage(cfg Config, img image.Image) Result {
	cfg = cfg.ForSource(SourceAutoCapture)
	cfg.Image.OutputDirectory = cfg.AutoCapture.Output.Directory
	cfg.Image.OutputFormat = cfg.AutoCapture.Output.ImageFormat
	discord := cfg.AutoCapture.Discord
	cfg.Output.SaveLocal = true
	cfg.Output.UploadDiscord = discord.Enabled && discord.IncludeImages
	if discord.WebhookURL != "" {
		cfg.Discord.WebhookURL = discord.WebhookURL
	}
	return Processor{Config: cfg}.ProcessCollage(img)
}
