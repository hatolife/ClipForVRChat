package main

import (
	"context"
	"fmt"
	"os"
	goruntime "runtime"
	"sync"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// Wailsを直接呼ぶ処理はこのファイルだけに置く。

func runUI(configPath string, state UIState, instance *singleInstance) {
	app := NewApp(configPath, state)
	if instance != nil {
		instance.BindApp(app)
	}
	logPath := appcore.DiagnosticLogPath(configPath)
	appcore.AppendDiagnosticLog(
		logPath,
		"ui wails run begin: app_version=%q revision=%q channel=%q goos=%q goarch=%q args=%q cwd=%q config=%q initial_mode=%q frontend_assets=%q icon_bytes=%d",
		appVersion(),
		revision,
		buildChannel,
		goruntime.GOOS,
		goruntime.GOARCH,
		os.Args,
		mustGetwd(),
		configPath,
		state.Mode,
		frontendAssetSummary(),
		len(icon),
	)
	err := wails.Run(&options.App{
		Title:  fmt.Sprintf("ClipForVRChat %s", appVersion()),
		Width:  defaultWindowWidth,
		Height: defaultWindowHeight,
		AssetServer: &assetserver.Options{
			Assets:  assets,
			Handler: newPhotoHandler(configPath),
		},
		OnStartup: func(ctx context.Context) {
			app.attachDesktop(&wailsDesktop{ctx: ctx})
			app.startup(ctx)
		},
		OnDomReady:    app.domReady,
		OnBeforeClose: app.beforeClose,
		OnShutdown:    app.shutdown,
		DragAndDrop: &options.DragAndDrop{
			EnableFileDrop:     true,
			DisableWebViewDrop: true,
		},
		Bind: []interface{}{
			app,
		},
	})
	if err != nil {
		appcore.AppendDiagnosticLog(logPath, "ui wails run error: %v", err)
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	appcore.AppendDiagnosticLog(logPath, "ui wails run returned: err=nil")
}

func frontendAssetSummary() string {
	entries, err := assets.ReadDir("frontend/dist")
	if err != nil {
		return fmt.Sprintf("read_dir_error=%v", err)
	}
	indexExists := true
	if _, err := assets.ReadFile("frontend/dist/index.html"); err != nil {
		indexExists = false
	}
	return fmt.Sprintf("root_entries=%d index_html=%t", len(entries), indexExists)
}

type windowPlacement struct {
	width, height, x, y int
	maximised           bool
}

// wailsDesktop はWailsのウィンドウでdesktopを実装する。
type wailsDesktop struct {
	ctx context.Context

	mu         sync.Mutex
	beforeMini *windowPlacement // 小さな窓にする前の位置と大きさ。通常の窓ではnil。
}

func (d *wailsDesktop) Emit(name string, data any) { runtime.EventsEmit(d.ctx, name, data) }

func (d *wailsDesktop) Activate() {
	runtime.WindowShow(d.ctx)
	runtime.WindowUnminimise(d.ctx)
	runtime.Show(d.ctx)
}

func (d *wailsDesktop) Quit() { runtime.Quit(d.ctx) }

func (d *wailsDesktop) OpenURL(url string) { runtime.BrowserOpenURL(d.ctx, url) }

func (d *wailsDesktop) ChooseImage() (string, error) {
	return runtime.OpenFileDialog(d.ctx, runtime.OpenDialogOptions{Title: "コラージュに使う画像", Filters: []runtime.FileFilter{{DisplayName: "画像", Pattern: "*.png;*.jpg;*.jpeg;*.webp"}}})
}

func (d *wailsDesktop) ChooseDirectory(title string, directory string) (string, error) {
	return runtime.OpenDirectoryDialog(d.ctx, runtime.OpenDialogOptions{Title: title, DefaultDirectory: directory})
}

func (d *wailsDesktop) currentScreen() (runtime.Screen, bool) {
	screens, err := runtime.ScreenGetAll(d.ctx)
	if err != nil {
		return runtime.Screen{}, false
	}
	for _, screen := range screens {
		if screen.IsCurrent {
			return screen, true
		}
	}
	return runtime.Screen{}, false
}

// FitInitialSize は既定サイズが現在の画面に収まらない場合だけウィンドウを縮める。
func (d *wailsDesktop) FitInitialSize() {
	screen, ok := d.currentScreen()
	if !ok {
		return
	}
	width, height := initialWindowSize(screen.Size.Width, screen.Size.Height)
	if width != defaultWindowWidth || height != defaultWindowHeight {
		runtime.WindowSetSize(d.ctx, width, height)
		runtime.WindowCenter(d.ctx)
	}
}

func (d *wailsDesktop) SetMini(enabled bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !enabled {
		d.leaveMini()
		return
	}
	if d.beforeMini != nil {
		return
	}
	placement := &windowPlacement{maximised: runtime.WindowIsMaximised(d.ctx)}
	if placement.maximised {
		runtime.WindowUnmaximise(d.ctx)
	}
	placement.width, placement.height = runtime.WindowGetSize(d.ctx)
	placement.x, placement.y = runtime.WindowGetPosition(d.ctx)
	d.beforeMini = placement
	runtime.WindowSetMinSize(d.ctx, miniWindowWidth, miniWindowHeight)
	runtime.WindowSetSize(d.ctx, miniWindowWidth, miniWindowHeight)
	runtime.WindowSetAlwaysOnTop(d.ctx, true)
	if screen, ok := d.currentScreen(); ok {
		x, y := runtime.WindowGetPosition(d.ctx)
		physical, logical := screen.PhysicalSize, screen.Size
		workW, workH := miniWorkArea(x, y,
			scaledWindowPixels(physical.Width, logical.Width, miniWindowWidth),
			scaledWindowPixels(physical.Height, logical.Height, miniWindowHeight))
		runtime.WindowSetPosition(d.ctx,
			miniWindowOffset(physical.Width, logical.Width, workW, miniWindowWidth+miniWindowMargin),
			miniWindowOffset(physical.Height, logical.Height, workH, miniWindowHeight+windowMarginHeight))
	}
}

func (d *wailsDesktop) leaveMini() {
	before := d.beforeMini
	d.beforeMini = nil
	runtime.WindowSetAlwaysOnTop(d.ctx, false)
	runtime.WindowSetMinSize(d.ctx, 0, 0)
	if before == nil {
		return
	}
	runtime.WindowSetSize(d.ctx, before.width, before.height)
	d.restorePosition(before.x, before.y)
	if before.maximised {
		runtime.WindowMaximise(d.ctx)
	}
}

// restorePosition は記録した画面上の位置へ戻す。
// Wailsの位置指定は今あるモニターの作業領域が基準で、取得値は画面全体が基準のため、差を測って補正する。
func (d *wailsDesktop) restorePosition(x, y int) {
	runtime.WindowSetPosition(d.ctx, 0, 0)
	originX, originY := runtime.WindowGetPosition(d.ctx)
	runtime.WindowSetPosition(d.ctx, x-originX, y-originY)
}
