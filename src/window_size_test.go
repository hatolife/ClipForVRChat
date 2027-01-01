package main

import "testing"

func TestInitialWindowSize(t *testing.T) {
	tests := []struct {
		name                                    string
		screenWidth, screenHeight, wantW, wantH int
	}{
		{"FHDでは既定サイズ", 1920, 1080, 1280, 860},
		{"FHDの125%表示では高さを縮める", 1536, 864, 1280, 764},
		{"FHDの150%表示では幅と高さを縮める", 1280, 720, 1240, 620},
		{"小さい画面では幅も縮める", 1024, 768, 984, 668},
		{"極端に小さい画面では下限を使う", 320, 240, 640, 480},
		{"画面サイズが不明なら既定サイズ", 0, 0, 1280, 860},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			width, height := initialWindowSize(tt.screenWidth, tt.screenHeight)
			if width != tt.wantW || height != tt.wantH {
				t.Fatalf("size = %dx%d, want %dx%d", width, height, tt.wantW, tt.wantH)
			}
		})
	}
}
