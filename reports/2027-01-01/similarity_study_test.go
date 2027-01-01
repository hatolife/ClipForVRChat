// 調査 #342 専用。go test -overlay で実際のレイアウトのマスクを参照する。
// 入力はメモリ上の不透明なテスト画像だけ。アプリからは呼び出さない。
package collage

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"testing"
)

const studyCells = 96 * 54

type studyGrid [studyCells]color.RGBA

// 全体比較なら plan を nil とし、枠別なら完成画像のうち対象の枠だけを集計する。
func studySample(img *image.RGBA, plan *Plan, panel int, dst *studyGrid) {
	studySampleAt(img, plan, panel, dst, 20)
}

func studySampleAt(img *image.RGBA, plan *Plan, panel int, dst *studyGrid, minSide int) {
	box := img.Bounds()
	if plan != nil {
		box = plan.boxes[panel]
	}
	cols := min(96, max(1, box.Dx()/minSide))
	rows := min(54, max(1, box.Dy()/minSide))
	clear(dst[cols*rows:])
	for j := range rows {
		top, bottom := box.Min.Y+j*box.Dy()/rows, box.Min.Y+(j+1)*box.Dy()/rows
		for i := range cols {
			left, right := box.Min.X+i*box.Dx()/cols, box.Min.X+(i+1)*box.Dx()/cols
			var r, g, b, n int
			for y := top; y < bottom; y++ {
				line := img.Pix[img.PixOffset(left, y):]
				for x := left; x < right; x++ {
					if plan != nil && plan.mask[y*plan.size.Dx()+x] != byte(panel) {
						continue
					}
					p := line[(x-left)*4:][:3]
					r += int(p[0])
					g += int(p[1])
					b += int(p[2])
					n++
				}
			}
			var c color.RGBA
			if n > 0 {
				c = color.RGBA{uint8(r / n), uint8(g / n), uint8(b / n), 255}
			}
			dst[j*cols+i] = c
		}
	}
}

func studyPercent(a, b *studyGrid) float64 {
	changed, valid := 0, 0
	delta := func(x, y uint8) uint8 { return max(x, y) - min(x, y) }
	for i := range studyCells {
		x, y := a[i], b[i]
		if x.A != y.A {
			return 100
		}
		if x.A == 0 {
			continue
		}
		valid++
		if max(delta(x.R, y.R), delta(x.G, y.G), delta(x.B, y.B)) >= 16 {
			changed++
		}
	}
	if valid == 0 {
		return 100
	}
	return 100 * float64(changed) / float64(valid)
}

func studyLayout(t testing.TB) *Plan {
	l := Layout{Width: 1920, Height: 1080}
	for _, path := range []string{"0", "100", "101", "1100", "1101", "1110", "1111"} {
		l.Panels = append(l.Panels, Panel{Path: path, Zoom: 1})
	}
	for _, c := range []Cut{
		{}, {Path: "1", Horizontal: true, Position: 1.0 / 3}, {Path: "10"},
		{Path: "11", Horizontal: true}, {Path: "110"}, {Path: "111"},
	} {
		if c.Position == 0 {
			c.Position = .5
		}
		c.Color = "#ffffff"
		l.Cuts = append(l.Cuts, c)
	}
	p, err := l.Compile()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func studyFrame(w, h, d int) *image.RGBA {
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			shade := (x/61+y/53)%2*60 + d
			out.SetRGBA(x, y, color.RGBA{uint8(36 + shade), uint8(80 + shade), uint8(120 + shade), 255})
		}
	}
	return out
}

func TestSimilarityStudy(t *testing.T) {
	base := studyFrame(1920, 1080, 0)
	patch := func(w, h int) *image.RGBA {
		img := studyFrame(1920, 1080, 0)
		draw.Draw(img, image.Rect(1200, 420, 1200+w, 420+h), image.White, image.Point{}, draw.Src)
		return img
	}
	var ref, now studyGrid
	studySample(base, nil, 0, &ref)
	check := func(name string, current *image.RGBA, keep bool) {
		t.Helper()
		studySample(current, nil, 0, &now)
		pct := studyPercent(&ref, &now)
		t.Logf("%s %.3f%%", name, pct)
		if (pct >= 2) != keep {
			t.Errorf("%s 判定が想定と異なる", name)
		}
	}
	check("同一", base, false)
	check("全体のRGBが各+4", studyFrame(1920, 1080, 4), false)
	check("全体のRGBが各+15", studyFrame(1920, 1080, 15), false)
	check("全体のRGBが各+16", studyFrame(1920, 1080, 16), true)
	check("80×60の変化", patch(80, 60), false)
	check("360×240の変化", patch(360, 240), true)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, base, &jpeg.Options{Quality: 92}); err != nil {
		t.Fatal(err)
	}
	decoded, err := jpeg.Decode(&buf)
	if err != nil {
		t.Fatal(err)
	}
	reencoded := image.NewRGBA(decoded.Bounds())
	draw.Draw(reencoded, reencoded.Bounds(), decoded, image.Point{}, draw.Src)
	check("JPEG品質92", reencoded, false)

	lastShot := ref
	for k := 1; k <= 9; k++ {
		studySample(patch(k*20, 240), nil, 0, &now)
		prev, anchor := studyPercent(&lastShot, &now), studyPercent(&ref, &now)
		if prev >= 2 || (anchor >= 2) != (k == 9) {
			t.Fatalf("段階 %d 直前 %.3f%% 基準 %.3f%%", k, prev, anchor)
		}
		t.Logf("段階 %d 直前 %.3f%% 基準 %.3f%%", k, prev, anchor)
		lastShot = now
	}

	p := studyLayout(t)
	render := func(change bool) *image.RGBA {
		img, err := p.RenderSources(func(i int) (image.Image, error) {
			b := p.boxes[i]
			frame := studyFrame(b.Dx(), b.Dy(), i*4)
			if change && i == 6 {
				draw.Draw(frame, image.Rect(320, 40, 440, 120), image.White, image.Point{}, draw.Src)
			}
			return frame, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return img
	}
	a, b := render(false), render(true)
	studySample(a, nil, 0, &ref)
	check("7枠をまとめて比較", b, false)
	for i := range p.panels {
		studySample(a, p, i, &ref)
		studySample(b, p, i, &now)
		pct := studyPercent(&ref, &now)
		t.Logf("枠%d %.3f%%", i+1, pct)
		if (i != 6 && pct != 0) || (i == 6 && (pct < 5.55 || pct > 5.56)) {
			t.Fatalf("枠%dの変化率が想定外", i+1)
		}
	}
}

// 同じ1pxの揺れでも、狭い枠や高コントラストの背景では差が大きくなる。
func TestSimilarityStudyShift(t *testing.T) {
	for _, w := range []int{1920, 480} {
		h := w * 9 / 16
		img := image.NewRGBA(image.Rect(0, 0, w+1, h))
		for x := 0; x <= w; x += 122 {
			draw.Draw(img, image.Rect(x, 0, x+61, h), image.White, image.Point{}, draw.Src)
			draw.Draw(img, image.Rect(x+61, 0, x+122, h), image.Black, image.Point{}, draw.Src)
		}
		for _, side := range []int{1, 20} {
			var a, b studyGrid
			studySampleAt(img.SubImage(image.Rect(0, 0, w, h)).(*image.RGBA), nil, 0, &a, side)
			studySampleAt(img.SubImage(image.Rect(1, 0, w+1, h)).(*image.RGBA), nil, 0, &b, side)
			pct := studyPercent(&a, &b)
			t.Logf("幅%dの縦縞を1pxずらす、セルの一辺は最小%dpx、変化 %.3f%%", w, side, pct)
			if (pct >= 2) != (w == 480 && side == 1) {
				t.Fatal("幅による判定の差が想定外")
			}
		}
	}
}

func TestSimilarityStudyTilt(t *testing.T) {
	p, err := (Layout{Width: 960, Height: 540,
		Panels: []Panel{{Path: "0", Zoom: 1}, {Path: "1", Zoom: 1}},
		Cuts:   []Cut{{Position: .5, Tilt: .6, Width: 8, Color: "#ffffff"}},
	}).Compile()
	if err != nil {
		t.Fatal(err)
	}
	first, second := studyFrame(960, 540, 0), studyFrame(960, 540, 40)
	a, err := p.Render([]image.Image{first, first})
	if err != nil {
		t.Fatal(err)
	}
	b, err := p.Render([]image.Image{first, second})
	if err != nil {
		t.Fatal(err)
	}
	for i := range p.panels {
		var ref, now studyGrid
		studySample(a, p, i, &ref)
		studySample(b, p, i, &now)
		if pct := studyPercent(&ref, &now); pct != float64(i*100) {
			t.Errorf("斜め境界の枠%d %.3f%%", i+1, pct)
		}
	}
}

func BenchmarkSimilarityStudy(b *testing.B) {
	img := studyFrame(1920, 1080, 0)
	plan := studyLayout(b)
	for _, tc := range []struct {
		name string
		plan *Plan
		n    int
	}{{"single", nil, 1}, {"seven", plan, 7}} {
		b.Run(tc.name, func(b *testing.B) {
			ref := make([]studyGrid, tc.n)
			var now studyGrid
			for i := range tc.n {
				studySample(img, tc.plan, i, &ref[i])
			}
			b.ReportAllocs()
			for b.Loop() {
				for i := range tc.n {
					studySample(img, tc.plan, i, &now)
					if studyPercent(&ref[i], &now) != 0 {
						b.Fatal("同じ画像で変化を検出")
					}
				}
			}
		})
	}
}
