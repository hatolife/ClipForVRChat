package main

import (
	"context"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	defaultWindowWidth   = 1200
	defaultWindowHeight  = 800
	windowMarginWidth    = 40
	windowMarginHeight   = 100 // タスクバーとタイトルバーに隠れないための余裕。
	smallestWindowWidth  = 640
	smallestWindowHeight = 480
)

// initialWindowSize は論理画面サイズに収まる初期ウィンドウサイズを返す。
func initialWindowSize(screenWidth, screenHeight int) (int, int) {
	if screenWidth <= 0 || screenHeight <= 0 {
		return defaultWindowWidth, defaultWindowHeight
	}
	width := max(min(defaultWindowWidth, screenWidth-windowMarginWidth), smallestWindowWidth)
	height := max(min(defaultWindowHeight, screenHeight-windowMarginHeight), smallestWindowHeight)
	return width, height
}

// fitInitialWindowToScreen は既定サイズが現在の画面に収まらない場合だけウィンドウを縮める。
func fitInitialWindowToScreen(ctx context.Context) {
	if ctx == nil || runningGoTest {
		return
	}
	screens, err := runtime.ScreenGetAll(ctx)
	if err != nil {
		return
	}
	for _, screen := range screens {
		if !screen.IsCurrent {
			continue
		}
		width, height := initialWindowSize(screen.Size.Width, screen.Size.Height)
		if width != defaultWindowWidth || height != defaultWindowHeight {
			runtime.WindowSetSize(ctx, width, height)
			runtime.WindowCenter(ctx)
		}
		return
	}
}
