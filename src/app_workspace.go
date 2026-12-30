package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	autoCapturePhaseStopped   = "stopped"
	autoCapturePhasePreparing = "preparing"
	autoCapturePhaseWaiting   = "waiting"
	autoCapturePhaseCapturing = "capturing"

	miniWindowWidth  = 344
	miniWindowHeight = 430
	miniWindowMargin = 24
)

type autoCaptureProgress struct {
	Phase  string
	NextAt time.Time
}

// AutoCaptureStatus は自動撮影の進み具合を画面へ渡す。
type AutoCaptureStatus struct {
	Enabled     bool   `json:"enabled"`
	Phase       string `json:"phase"`
	NextAt      string `json:"nextAt,omitempty"`
	IntervalSec int    `json:"intervalSec"`
	ViewCount   int    `json:"viewCount"`
}

// ConnectionStatus はVRChat、このアプリ、転送先のつながりを画面へ渡す。
type ConnectionStatus struct {
	Receiving      bool                     `json:"receiving"`
	LastReceivedMS int64                    `json:"lastReceivedMs"`
	ListenPort     int                      `json:"listenPort"`
	Listening      bool                     `json:"listening"`
	SendPort       int                      `json:"sendPort"`
	CameraMode     *int                     `json:"cameraMode,omitempty"`
	Beacon         PlayerLocalBasisSnapshot `json:"beacon"`
}

type windowPlacement struct {
	width, height, x, y int
	maximised           bool
}

func autoCaptureScheduleKey(cfg appcore.Config) string {
	data, err := json.Marshal(cfg.AutoCapture.Schedule)
	if err != nil {
		return ""
	}
	return string(data)
}

// photoWatcherKey は写真とスクリーンショットの監視に影響する設定だけを文字列にする。
func photoWatcherKey(cfg appcore.Config) string {
	cfg.AutoCapture = appcore.AutoCaptureConfig{Output: cfg.AutoCapture.Output, Presence: cfg.AutoCapture.Presence}
	data, err := json.Marshal(cfg)
	if err != nil {
		return ""
	}
	return string(data)
}

// ApplyConfig は画面での変更をすぐ保存する。撮影の予定が変わらない限り、次の撮影までの時間は進め続ける。
func (a *App) ApplyConfig(cfg appcore.Config) (appcore.Config, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.settingsDraftDirty {
		return a.state.Config, fmt.Errorf("設定画面に保存していない変更があります。先に保存するか、破棄してください。")
	}
	cfg.Normalize()
	if err := appcore.SaveConfig(a.configPath, cfg); err != nil {
		a.logSettingsSaveErrorLocked(err)
		return a.state.Config, err
	}
	a.state.Config = cfg
	a.restartCameraPoseReceiverLocked(cfg)
	a.applyWatcherConfigLocked(cfg)
	a.logSettingsSavedConfigLocked(cfg)
	return a.state.Config, nil
}

// applyWatcherConfigLocked は撮影の予定が同じなら監視だけを新しい設定へ切り替える。
func (a *App) applyWatcherConfigLocked(cfg appcore.Config) {
	cfg.Normalize()
	if a.autoCancel == nil || a.ctx == nil || !cfg.AutoCapture.Schedule.Enabled || a.autoCaptureScheduleKey != autoCaptureScheduleKey(cfg) {
		a.restartAutoPhotoWatcher(cfg)
		return
	}
	live := cfg
	a.autoCaptureLiveConfig = &live
	if key := photoWatcherKey(cfg); key != a.photoWatcherKey {
		if a.photoWatcherCancel != nil {
			a.photoWatcherCancel()
		}
		a.startPhotoWatchersLocked(a.watcherCtx, cfg)
	}
	a.emitAutoCaptureStatusLocked()
}

// finishAutoCaptureResultsLocked は自動撮影の結果へ場所と同席者を補い、必要なら最後のURLをコピーする。
func (a *App) finishAutoCaptureResultsLocked(cfg appcore.Config, results []appcore.Result) {
	appcore.AnnotateResultsWithVRChatContext(cfg, results)
	for i := len(results) - 1; i >= 0; i-- {
		if results[i].URL == "" || results[i].Error != "" {
			continue
		}
		if err := copySingleURLIfNeeded(cfg.ForSource(appcore.SourceAutoCapture), results[i:i+1]); err != nil {
			appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(a.configPath), "auto-capture url copy failed: %v", err)
		}
		return
	}
}

func (a *App) setAutoCaptureProgress(ctx context.Context, progress autoCaptureProgress) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	a.setAutoCaptureProgressLocked(progress)
}

func (a *App) setAutoCaptureProgressLocked(progress autoCaptureProgress) {
	a.autoCaptureProgress = progress
	a.emitAutoCaptureStatusLocked()
}

// finishAutoCaptureProgress は回数の上限などで予定が終わったことを表示へ反映する。
func (a *App) finishAutoCaptureProgress(ctx context.Context) {
	a.setAutoCaptureProgress(ctx, autoCaptureProgress{Phase: autoCapturePhaseStopped})
}

func (a *App) emitAutoCaptureStatusLocked() {
	emitWailsEvent(a.ctx, "auto-capture:status", a.autoCaptureStatusLocked())
}

func (a *App) autoCaptureStatusLocked() AutoCaptureStatus {
	schedule := a.state.Config.AutoCapture.Schedule
	status := AutoCaptureStatus{Enabled: schedule.Enabled, Phase: a.autoCaptureProgress.Phase, IntervalSec: schedule.CaptureIntervalSec}
	if status.Phase == "" {
		status.Phase = autoCapturePhaseStopped
	}
	if !a.autoCaptureProgress.NextAt.IsZero() {
		status.NextAt = a.autoCaptureProgress.NextAt.Format(time.RFC3339Nano)
	}
	for _, view := range a.state.Config.AutoCapture.Views {
		if view.Enabled {
			status.ViewCount++
		}
	}
	return status
}

func (a *App) GetAutoCaptureStatus() AutoCaptureStatus {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.autoCaptureStatusLocked()
}

func (a *App) GetConnectionStatus() ConnectionStatus {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	cfg := a.state.Config
	cfg.Normalize()
	status := ConnectionStatus{
		LastReceivedMS: -1,
		ListenPort:     cfg.AutoCapture.OSC.ReceivePort,
		Listening:      a.oscCancel != nil,
		SendPort:       cfg.AutoCapture.OSC.SendPort,
		Beacon:         a.latestAvatarOSCBasisSnapshotLocked(cfg, now),
	}
	if !a.oscLastReceivedAt.IsZero() {
		status.LastReceivedMS = now.Sub(a.oscLastReceivedAt).Milliseconds()
		status.Receiving = status.LastReceivedMS < 15000
	}
	if sample, ok := a.userCameraSamples["/usercamera/Mode"]; ok && sample.HasInt {
		mode := sample.Int
		status.CameraMode = &mode
	}
	return status
}

// RevealHistoryFile は履歴に載っている画像の保存先を開く。
func (a *App) RevealHistoryFile(id string) error {
	history, err := appcore.LoadHistory(appcore.HistoryPath(a.configPath))
	if err != nil {
		return err
	}
	for _, entry := range history {
		if entry.ID != id {
			continue
		}
		path := historyImagePath(a.configPath, entry)
		if path == "" {
			return fmt.Errorf("画像ファイルが見つかりません。移動または削除された可能性があります。")
		}
		return revealFileInExplorer(path)
	}
	return fmt.Errorf("写真が見つかりません。")
}

func historyImagePath(configPath string, entry appcore.HistoryEntry) string {
	baseDir := filepath.Dir(configPath)
	for _, candidate := range []string{entry.OutputPath, entry.SourcePath} {
		path := appcore.ResolveHistoryOutputPath(candidate, baseDir)
		if strings.TrimSpace(path) == "" {
			continue
		}
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path
		}
	}
	return ""
}

// SetMiniWindow は常に手前の小さな窓と通常の窓を切り替える。
func (a *App) SetMiniWindow(enabled bool) error {
	a.mu.Lock()
	ctx := a.ctx
	before := a.windowBeforeMini
	a.mu.Unlock()
	if ctx == nil {
		return fmt.Errorf("ウィンドウの準備ができていません。")
	}
	if runningGoTest {
		return nil
	}
	if !enabled {
		runtime.WindowSetAlwaysOnTop(ctx, false)
		runtime.WindowSetMinSize(ctx, 0, 0)
		if before != nil {
			runtime.WindowSetSize(ctx, before.width, before.height)
			restoreWindowPosition(ctx, before.x, before.y)
			if before.maximised {
				runtime.WindowMaximise(ctx)
			}
		}
		a.mu.Lock()
		a.windowBeforeMini = nil
		a.mu.Unlock()
		return nil
	}
	if before != nil {
		return nil
	}
	placement := &windowPlacement{maximised: runtime.WindowIsMaximised(ctx)}
	if placement.maximised {
		runtime.WindowUnmaximise(ctx)
	}
	placement.width, placement.height = runtime.WindowGetSize(ctx)
	placement.x, placement.y = runtime.WindowGetPosition(ctx)
	a.mu.Lock()
	a.windowBeforeMini = placement
	a.mu.Unlock()
	runtime.WindowSetMinSize(ctx, miniWindowWidth, miniWindowHeight)
	runtime.WindowSetSize(ctx, miniWindowWidth, miniWindowHeight)
	runtime.WindowSetAlwaysOnTop(ctx, true)
	if screens, err := runtime.ScreenGetAll(ctx); err == nil {
		for _, screen := range screens {
			if screen.IsCurrent {
				runtime.WindowSetPosition(ctx, miniWindowOffset(screen.PhysicalSize.Width, screen.Size.Width, miniWindowWidth+miniWindowMargin), miniWindowOffset(screen.PhysicalSize.Height, screen.Size.Height, miniWindowHeight+windowMarginHeight))
				break
			}
		}
	}
	return nil
}

// miniWindowOffset は画面の右下から指定した余白を引いた位置を、画面の拡大率を考慮した物理ピクセルで返す。
func miniWindowOffset(physical, logical, inset int) int {
	if physical <= 0 || logical <= 0 {
		return max(0, logical-inset)
	}
	return max(0, physical-inset*physical/logical)
}

// restoreWindowPosition は記録した画面上の位置へ戻す。
// Wailsの位置指定は今あるモニターの作業領域が基準で、取得値は画面全体が基準のため、差を測って補正する。
func restoreWindowPosition(ctx context.Context, x, y int) {
	runtime.WindowSetPosition(ctx, 0, 0)
	originX, originY := runtime.WindowGetPosition(ctx)
	runtime.WindowSetPosition(ctx, x-originX, y-originY)
}
