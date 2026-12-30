package main

const (
	defaultWindowWidth   = 1200
	defaultWindowHeight  = 800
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

// miniWindowOffset は画面の右下から指定した余白を引いた位置を、画面の拡大率を考慮した物理ピクセルで返す。
func miniWindowOffset(physical, logical, inset int) int {
	if physical <= 0 || logical <= 0 {
		return max(0, logical-inset)
	}
	return max(0, physical-inset*physical/logical)
}
