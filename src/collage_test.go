package main

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
	"github.com/hatolife/ClipForVRChat/internal/collage"
)

func TestCollageExportAndHistory(t *testing.T) {
	dir := t.TempDir()
	cfg := appcore.DefaultConfig()
	cfg.Image.OutputDirectory = dir
	cfg.Image.MaxWidth = 64
	resize := false
	cfg.Automation.ManualResize = &resize
	cfg.Image.OutputFormat = "png"
	cfg.Output.SaveLocal = true
	cfg.Output.UploadDiscord = false
	path := filepath.Join(dir, "config.json")
	if err := appcore.SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	app := NewApp(path, UIState{Config: cfg})
	img := image.NewRGBA(image.Rect(0, 0, 2, 1))
	img.SetRGBA(0, 0, color.RGBA{255, 0, 0, 255})
	img.SetRGBA(1, 0, color.RGBA{0, 0, 255, 255})
	file, err := os.Create(filepath.Join(dir, "source.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err = png.Encode(file, img); err != nil {
		t.Fatal(err)
	}
	file.Close()
	l := collage.Layout{Width: 128, Height: 64, Panels: []collage.Panel{{Path: "0", Zoom: 1, X: -1, File: file.Name()}, {Path: "1", Zoom: 1, X: 1}}, Cuts: []collage.Cut{{Position: .5, Color: "#00ff00"}}}
	if preview, err := app.PreviewCollage(l); err != nil || !strings.HasPrefix(preview, "data:image/jpeg;") {
		t.Fatal("editor preview", err)
	}
	if _, err := app.ExportCollage(l); err == nil {
		t.Fatal("exported placeholder")
	}
	l.Panels[1].File = file.Name()
	result, err := app.ExportCollage(l)
	if err != nil || result.Error != "" {
		t.Fatal(err, result.Error)
	}
	if result.Kind != appcore.SourceManual || result.Width != l.Width {
		t.Fatalf("unexpected manual processing: %s width=%d", result.Kind, result.Width)
	}
	saved, _, err := appcore.DecodeImageFile(result.OutputPath)
	if err != nil {
		t.Fatal(err)
	}
	r, _, _, _ := saved.At(63, 0).RGBA()
	_, _, b, _ := saved.At(64, 0).RGBA()
	if r != 65535 || b != 65535 {
		t.Fatal("unexpected crop or overlay")
	}
	history, err := app.GetHistory()
	if err != nil || len(history) != 1 || history[0].OutputPath != result.OutputPath || history[0].Kind != appcore.SourceManual {
		t.Fatal("missing output in history", err)
	}
}

func TestCollageRespectsConfiguredSequentialSender(t *testing.T) {
	cfg := appcore.DefaultConfig()
	cfg.AutoCapture.Capture.Mode = "stream"
	cfg.AutoCapture.Stream.SpoutSenderName = "Selected camera"
	cfg.AutoCapture.Stream.SpoutAutoSelect = false
	layout := collage.Layout{Width: 128}
	shot := collageCaptureConfig(cfg, layout, cfg.AutoCapture.Views, "VRCSender1")
	if got := shot.AutoCapture.Stream; got.SpoutAutoSelect || got.SpoutSenderName != "Selected camera" {
		t.Fatalf("lost manual choice: %+v", got)
	}
	cfg.AutoCapture.Stream.SpoutAutoSelect = true
	shot = collageCaptureConfig(cfg, layout, cfg.AutoCapture.Views, " VRCSender1 ")
	if got := shot.AutoCapture.Stream; got.SpoutAutoSelect || got.SpoutSenderName != "VRCSender1" {
		t.Fatalf("ignored detected main camera: %+v", got)
	}
	if cfg.ScheduledCollage != nil || cfg.AutoCapture.Stream.SpoutSenderName != "Selected camera" || !cfg.AutoCapture.Stream.SpoutAutoSelect {
		t.Fatal("one-off shot changed the saved configuration")
	}
}
