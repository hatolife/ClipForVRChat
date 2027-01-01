package main

const (
	defaultWindowWidth   = 1280
	defaultWindowHeight  = 860
	windowMarginWidth    = 40
	windowMarginHeight   = 100 // タスクバーとタイトルバーに隠れないための余裕。
	smallestWindowWidth  = 640
	smallestWindowHeight = 480

	miniWindowWidth  = 344
	miniWindowHeight = 430
	miniWindowMargin = 24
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

func scaledWindowPixels(physical, logical, value int) int {
	if physical <= 0 || logical <= 0 {
		return value
	}
	return value * physical / logical
}

// 作業領域は物理ピクセルで届く。余白とウィンドウの寸法だけを拡大率に合わせる。
func miniWindowOffset(physical, logical, workArea, inset int) int {
	if workArea <= 0 {
		workArea = physical
		if workArea <= 0 || logical <= 0 {
			workArea = logical
		}
	}
	return max(0, workArea-scaledWindowPixels(physical, logical, inset))
}
