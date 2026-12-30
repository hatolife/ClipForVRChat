package appcore

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/hatolife/ClipForVRChat/internal/collage"
)

func testLayout() collage.Layout {
	return collage.Layout{Width: 128, Height: 64, OnlyComposite: true, Panels: []collage.Panel{{Path: "0", View: "b", Zoom: 1}, {Path: "1", View: "a", Zoom: 1}}, Cuts: []collage.Cut{{Position: .5, Color: "#ffffff"}}}
}

func TestCollageBatch(t *testing.T) {
	cfg := DefaultConfig()
	l := testLayout()
	cfg.ScheduledCollage = &l
	cfg.AutoCapture.Views = []CameraViewConfig{{ID: "b", SortOrder: 2}, {ID: "a", SortOrder: 1}, {ID: "unused", Enabled: true}}
	cfg.AutoCapture.Output.Directory = t.TempDir()
	cfg.AutoCapture.Output.ImageFormat = "png"
	cfg.Image.MaxWidth = 64
	cfg.Automation.ManualResize = boolConfigPtr(false)
	cfg.Automation.AutoCapture = &AutoCaptureActionsConfig{Resize: true}
	cfg.AutoCapture.Discord.Enabled = true
	cfg.AutoCapture.Discord.IncludeImages = false
	cfg.Output.UploadDiscord = false
	paths := []Result{}
	for i, name := range []string{"a.png", "b.png"} {
		f, err := os.Create(filepath.Join(t.TempDir(), name))
		if err != nil {
			t.Fatal(err)
		}
		img := image.NewRGBA(image.Rect(0, 0, 1, 1))
		img.SetRGBA(0, 0, color.RGBA{uint8(30 + i*120), 0, 0, 255})
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
		f.Close()
		paths = append(paths, Result{SourcePath: f.Name()})
	}
	l.Panels[0].File = paths[0].SourcePath
	run := func(r AutoCaptureRunner, _ context.Context) ([]Result, error) {
		if len(enabledCameraViews(r.Config.AutoCapture.Views)) != 2 || r.Config.AutoCapture.Discord.Enabled {
			t.Fatal("view filter or composite-only mode ignored")
		}
		return paths, nil
	}
	results, err := RunCollageBatch(context.Background(), AutoCaptureRunner{Config: cfg}, run)
	if err != nil || len(results) != 3 || results[2].Error != "" {
		t.Fatalf("%+v %v", results, err)
	}
	if got := results[2]; got.Kind != SourceAutoCapture || got.Width != 64 || filepath.Dir(got.OutputPath) != cfg.AutoCapture.Output.Directory {
		t.Fatalf("unexpected scheduled processing: %s width=%d path=%s", got.Kind, got.Width, got.OutputPath)
	}
	img, _, err := DecodeImageFile(results[2].OutputPath)
	if err != nil {
		t.Fatal(err)
	}
	r, _, _, _ := img.At(5, 5).RGBA()
	if r>>8 != 150 {
		t.Fatal("wrong capture order or stale file")
	}
	paths[1].Error = "lost"
	results, err = RunCollageBatch(context.Background(), AutoCaptureRunner{Config: cfg}, run)
	if err != nil || results[2].Error == "" || results[2].OutputPath != "" {
		t.Fatal("partial composite")
	}
	if cfg.AutoCapture.Views[0].Enabled || !cfg.AutoCapture.Views[2].Enabled {
		t.Fatal("mutated source settings")
	}
}

type bufferCloser struct{ bytes.Buffer }

func (b *bufferCloser) Close() error { return nil }
func TestCollageSpout(t *testing.T) {
	l := testLayout()
	for _, sender := range []string{"ClipForVRChat Collage", "clipforvrchat collage_1", ""} {
		l.Panels[0].Sender = sender
		l.Panels[1].Sender = "cam"
		if _, err := NewCollageStream(context.Background(), AutoCaptureStreamConfig{}, l, true); err == nil {
			t.Fatal("feedback accepted")
		}
	}
	plan, _ := l.Compile()
	pipe := func(ms byte) *framePipe {
		return &framePipe{in: &bufferCloser{}, out: io.NopCloser(bytes.NewReader([]byte{1, 0, 0, 0, 1, 0, 0, 0, ms, 0, 0, 0, 0, 0, 0, 0, ms, 0, 0, 255}))}
	}
	sent := &bufferCloser{}
	s := CollageStream{plan: plan, names: []string{"a", "b"}, inputs: map[string]*framePipe{"a": pipe(10), "b": pipe(17)}, output: &framePipe{in: sent, out: io.NopCloser(bytes.NewBufferString("K"))}, cancel: func() {}}
	img, d, err := s.Frame()
	if err != nil || d != 7 || img.RGBAAt(100, 30).R != 17 || sent.Len() != 8+128*64*4 {
		t.Fatalf("output %v %d", err, d)
	}
	s.inputs["a"] = pipe(30)
	if _, _, err = s.Frame(); err == nil || sent.Len() != 8+128*64*4 {
		t.Fatal("stale frame sent on disconnect")
	}
}

func TestCollageSequentialSevenViews(t *testing.T) {
	cfg := DefaultConfig()
	cfg.AutoCapture.Views = nil
	cfg.AutoCapture.Output.Directory = t.TempDir()
	cfg.AutoCapture.Discord.Enabled = false
	l := collage.Layout{Width: 700, Height: 100, OnlyComposite: true}
	path := ""
	for i, id := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		cfg.AutoCapture.Views = append(cfg.AutoCapture.Views, CameraViewConfig{ID: id, SortOrder: i})
		leaf := path
		if i < 6 {
			l.Cuts = append(l.Cuts, collage.Cut{Path: path, Position: 1 / float64(7-i), Color: "#ffffff"})
			leaf += "0"
			path += "1"
		}
		l.Panels = append(l.Panels, collage.Panel{Path: leaf, Zoom: 1, View: id})
	}
	cfg.ScheduledCollage = &l
	results, err := RunCollageBatch(context.Background(), AutoCaptureRunner{Config: cfg}, func(r AutoCaptureRunner, _ context.Context) ([]Result, error) {
		var frames []Result
		for i, v := range enabledCameraViews(r.Config.AutoCapture.Views) {
			filename := filepath.Join(cfg.AutoCapture.Output.Directory, v.ID+".png")
			f, err := os.Create(filename)
			if err != nil {
				t.Fatal(err)
			}
			img := image.NewRGBA(image.Rect(0, 0, 1, 1))
			img.SetRGBA(0, 0, color.RGBA{uint8(30 * i), 0, 0, 255})
			if err = png.Encode(f, img); err != nil {
				t.Fatal(err)
			}
			f.Close()
			frames = append(frames, Result{SourcePath: filename})
		}
		return frames, nil
	})
	if err != nil || len(results) != 8 || results[7].Error != "" {
		t.Fatal(err, len(results))
	}
	img, _, err := DecodeImageFile(results[7].OutputPath)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 7; i++ {
		red, _, _, _ := img.At(i*100+50, 50).RGBA()
		if red>>8 != uint32(30*i) {
			t.Fatal(i, red)
		}
	}
}
