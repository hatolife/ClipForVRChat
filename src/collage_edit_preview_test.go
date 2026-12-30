package main

import (
	"image"
	"image/color"
	"testing"

	"github.com/hatolife/ClipForVRChat/internal/collage"
)

func TestCollageEditingInputs(t *testing.T) {
	a := &App{}
	l := collage.Layout{Width: 1920, Height: 1080, Panels: []collage.Panel{{Path: "0", Zoom: 1, View: "a", Sender: "VRCSender1"}, {Path: "1", Zoom: 1, View: "e", Sender: "VRCSender1"}}, Cuts: []collage.Cut{{Position: .5, Width: 6, Color: "#ffffff"}}}
	edit := func() CollageEditPreview {
		t.Helper()
		f, err := a.PreviewCollageEdit(l, "Spout", false)
		if err != nil || f.Preview == "" || len(f.Mapping) != 2 {
			t.Fatal(err)
		}
		return f
	}
	grid := edit()
	if len(grid.Missing) != 2 {
		t.Fatal(grid.Missing)
	}
	first := image.NewRGBA(image.Rect(0, 0, 160, 90))
	second := image.NewRGBA(first.Bounds())
	for y := 0; y < 90; y++ {
		for x := 0; x < 160; x++ {
			first.SetRGBA(x, y, color.RGBA{uint8(x), 0, 0, 255})
			second.SetRGBA(x, y, color.RGBA{0, uint8(x), 0, 255})
		}
	}
	a.keepInputs(l)([]image.Image{first, second})
	before := edit()
	if len(before.Missing) != 0 || before.Preview == grid.Preview {
		t.Fatal("input missing")
	}
	l.Panels[0].FocusX = .1
	shifted := edit()
	if before.Preview == shifted.Preview || before.Mapping[1] != shifted.Mapping[1] {
		t.Fatal("independent adjustment failed")
	}
	l.Panels[0].View = "b"
	if f := edit(); len(f.Missing) != 1 || f.Missing[0] != 1 {
		t.Fatal("wrong view reused")
	}
	a.ClearCollagePreview()
	if f := edit(); len(f.Missing) != 2 {
		t.Fatal("cache not cleared")
	}
}
