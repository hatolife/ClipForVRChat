package main

import (
	"golang.org/x/image/draw"
	"image"
	"image/color"
	"math"
	"sync"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
	"github.com/hatolife/ClipForVRChat/internal/collage"
)

// Only the editor reads this bounded cache. Output, saving and streaming
// always require fresh frames. A sender may carry two different views.
type collageInputCache struct {
	mu     sync.RWMutex
	frames []editorInput
}
type editorInput struct {
	view, sender string
	img          image.Image
}
type CollageEditPreview struct {
	Preview string            `json:"preview"`
	Mapping []collage.Mapping `json:"mapping"`
	Missing []int             `json:"missing"`
}

func (a *App) ClearCollagePreview() {
	a.collageInputs.mu.Lock()
	a.collageInputs.frames = nil
	a.collageInputs.mu.Unlock()
}

func (a *App) keepInputs(l collage.Layout) func([]image.Image) {
	return func(images []image.Image) {
		frames := make([]editorInput, len(images))
		resized := map[image.Image]image.Image{}
		for i, src := range images {
			if resized[src] == nil {
				b := src.Bounds()
				scale := min(1.0, 960/float64(b.Dx()), 720/float64(b.Dy()))
				img := image.NewRGBA(image.Rect(0, 0, max(1, int(math.Round(float64(b.Dx())*scale))), max(1, int(math.Round(float64(b.Dy())*scale)))))
				draw.ApproxBiLinear.Scale(img, img.Bounds(), src, b, draw.Src, nil)
				resized[src] = img
			}
			frames[i] = editorInput{l.Panels[i].View, l.Panels[i].Sender, resized[src]}
		}
		a.collageInputs.mu.Lock()
		a.collageInputs.frames = frames
		a.collageInputs.mu.Unlock()
	}
}

var calibrationGrid = sync.OnceValue(func() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 960, 540))
	for y := -270; y < 270; y++ {
		for x := -480; x < 480; x++ {
			c := color.RGBA{25, 43, 62, 255}
			switch {
			case x*x+y*y <= 25:
				c = color.RGBA{255, 255, 255, 255}
			case absGrid(x) <= 1 || absGrid(y) <= 1 || absGrid(x*x+y*y-36*36) < 100:
				c = color.RGBA{52, 209, 225, 255}
			case x%60 == 0 || y%60 == 0:
				c = color.RGBA{82, 111, 138, 255}
			case x%15 == 0 || y%15 == 0:
				c = color.RGBA{40, 62, 84, 255}
			}
			img.SetRGBA(x+480, y+270, c)
		}
	}
	return img
})

func absGrid(i int) int {
	if i < 0 {
		return -i
	}
	return i
}

// PreviewCollageEdit uses the same crop and pixel mask as export. A smaller
// raster keeps pointer input responsive even when the output is 4K.
func (a *App) PreviewCollageEdit(l collage.Layout, mode string, manual bool) (CollageEditPreview, error) {
	result := CollageEditPreview{Missing: []int{}}
	if l.Width >= 64 && l.Height >= 64 && l.Width <= 4096 && l.Height <= 4096 {
		scale := min(1.0, 960/float64(l.Width), 720/float64(l.Height))
		l.Width = max(64, int(math.Round(float64(l.Width)*scale)))
		l.Height = max(64, int(math.Round(float64(l.Height)*scale)))
		l.Cuts = append([]collage.Cut(nil), l.Cuts...)
		for i, c := range l.Cuts {
			l.Cuts[i].Width = int(math.Round(float64(c.Width) * scale))
		}
	}
	plan, err := l.Compile()
	if err != nil {
		return result, err
	}
	a.collageInputs.mu.RLock()
	frames := a.collageInputs.frames
	a.collageInputs.mu.RUnlock()
	limit := 0
	if mode == "画像" {
		cfg, e := a.LoadConfig()
		if e != nil {
			return result, e
		}
		limit = cfg.Image.MaxInputMB
	}
	result.Mapping = make([]collage.Mapping, len(l.Panels))
	out, err := plan.RenderSources(func(i int) (image.Image, error) {
		p := l.Panels[i]
		var img image.Image
		switch mode {
		case "画像":
			if p.File != "" {
				var e error
				img, _, e = appcore.DecodeImageFileWithLimit(p.File, limit)
				if e != nil {
					return nil, e
				}
			}
		case "Spout":
			for _, f := range frames {
				if p.View == f.view && ((!manual && p.View != "") || (manual && p.Sender != "" && p.Sender == f.sender)) {
					img = f.img
					break
				}
			}
		}
		if img == nil {
			img = calibrationGrid()
			result.Missing = append(result.Missing, i+1)
		}
		result.Mapping[i] = plan.Mapping(i, img.Bounds())
		return img, nil
	})
	if err == nil {
		result.Preview, err = collagePreview(out)
	}
	return result, err
}
