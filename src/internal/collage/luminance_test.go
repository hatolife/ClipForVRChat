package collage

import (
	"image"
	"image/color"
	"math"
	"testing"
)

func TestCollagePanelLightUsesVisiblePixels(t *testing.T) {
	layout := Layout{Width: 96, Height: 64, Panels: []Panel{
		{Path: "0", Zoom: 2, X: -1, Y: .3}, {Path: "1", Zoom: 2, X: 1, Y: -.8},
	}, Cuts: []Cut{{Position: .5, Tilt: .21, Width: 6, Color: "#ffffff"}}}
	src := image.NewRGBA(image.Rect(3, 5, 131, 69))
	for y := 5; y < 69; y++ {
		for x := 3; x < 131; x++ {
			v := byte((x + y) % 11)
			if x > 65 {
				v += 64
			}
			src.SetRGBA(x, y, color.RGBA{v, v, v, 255})
		}
	}
	plan, err := layout.Compile()
	if err != nil {
		t.Fatal(err)
	}
	out, err := plan.Render([]image.Image{src, src})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		light := plan.PanelLight(i, src)
		count, sum := 0, 0
		for k, id := range plan.mask {
			if id == byte(i) {
				count++
				sum += int(out.Pix[k*4])
			}
		}
		if light.Samples != count || math.Abs(light.Mean-float64(sum)/float64(count)) > 1e-6 || light.DarkRatio != float64(1-i) || light.StdDev < 2 {
			t.Fatalf("panel %d: %+v want %d samples, sum=%d", i, light, count, sum)
		}
	}
	if plan.PanelLight(-1, src).Samples != 0 || plan.PanelLight(0, nil).Samples != 0 {
		t.Fatal("invalid sources must not qualify")
	}
}
