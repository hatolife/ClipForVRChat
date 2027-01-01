package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
)

// AutoCaptureStatus は自動撮影の進み具合を画面へ渡す。
type AutoCaptureStatus struct {
	Enabled        bool   `json:"enabled"`
	Phase          string `json:"phase"`
	NextAt         string `json:"nextAt,omitempty"`
	IntervalSec    int    `json:"intervalSec"`
	ViewCount      int    `json:"viewCount"`
	LastError      string `json:"lastError,omitempty"`
	UnchangedViews bool   `json:"unchangedViews,omitempty"`
	LastNotice     string `json:"lastNotice,omitempty"`
}

// photoWatcherKey は写真とスクリーンショットの監視に影響する設定だけを文字列にする。
func photoWatcherKey(cfg appcore.Config) string {
	cfg.ScheduledCollage = nil
	cfg.ScheduledSpout = nil
	cfg.AutoCapture = appcore.AutoCaptureConfig{Output: cfg.AutoCapture.Output, Presence: cfg.AutoCapture.Presence}
	data, err := json.Marshal(cfg)
	if err != nil {
		return ""
	}
	return string(data)
}

func (a *App) restartAutoPhotoWatcher(cfg appcore.Config) {
	cfg.Normalize()
	logPath := appcore.DiagnosticLogPath(a.configPath)
	if a.autoCancel != nil {
		appcore.AppendDiagnosticLog(logPath, "auto-watchers restart: cancelling existing watchers")
		a.autoCancel()
		a.autoCancel = nil
	}
	a.photoWatcherCancel = nil
	a.autoCaptureLiveConfig = nil
	a.autoCaptureLastError = ""
	a.autoCaptureLastNotice = ""
	a.autoCaptureSchedule = cfg.AutoCapture.Schedule
	a.autoCaptureUpdates = nil
	a.setAutoCaptureProgressLocked(appcore.AutoCaptureProgress{Phase: appcore.AutoCapturePhaseStopped})
	if a.ctx == nil || (!cfg.AutoPhoto.Enabled && !cfg.ScreenshotAutoPost.Enabled && !cfg.AutoCapture.Schedule.Enabled) {
		appcore.AppendDiagnosticLog(
			logPath,
			"auto-watchers disabled: ctx_nil=%t autoPhoto=%t screenshotAutoPost=%t autoCaptureSchedule=%t",
			a.ctx == nil,
			cfg.AutoPhoto.Enabled,
			cfg.ScreenshotAutoPost.Enabled,
			cfg.AutoCapture.Schedule.Enabled,
		)
		return
	}
	appcore.AppendDiagnosticLog(
		logPath,
		"auto-watchers start: autoPhoto=%t screenshotAutoPost=%t autoCaptureSchedule=%t autoCapture_captureOnStart=%t autoCapture_interval_sec=%d autoCapture_initial_delay_sec=%d autoCapture_max_batches=%d autoCapture_mode=%q osc=%s:%d photo_dir=%q auto_capture_output_dir=%q auto_capture_views=%d/%d",
		cfg.AutoPhoto.Enabled,
		cfg.ScreenshotAutoPost.Enabled,
		cfg.AutoCapture.Schedule.Enabled,
		cfg.AutoCapture.Schedule.CaptureOnStart,
		cfg.AutoCapture.Schedule.CaptureIntervalSec,
		cfg.AutoCapture.Schedule.InitialDelaySec,
		cfg.AutoCapture.Schedule.MaxBatches,
		cfg.AutoCapture.Capture.Mode,
		cfg.AutoCapture.OSC.Host,
		cfg.AutoCapture.OSC.SendPort,
		cfg.AutoPhoto.PhotoDirectory,
		cfg.AutoCapture.Output.Directory,
		captureViewCount(cfg),
		len(cfg.AutoCapture.Views),
	)
	ctx, cancel := context.WithCancel(a.ctx)
	a.autoCancel = cancel
	a.watcherCtx = ctx
	a.startPhotoWatchersLocked(ctx, cfg)
	if cfg.AutoCapture.Schedule.Enabled {
		appcore.AppendDiagnosticLog(logPath, "auto-capture scheduler launch")
		a.setAutoCaptureProgressLocked(appcore.AutoCaptureProgress{Phase: appcore.AutoCapturePhasePreparing})
		a.autoCaptureUpdates = make(chan appcore.AutoCaptureScheduleConfig, 1)
		go a.autoCaptureScheduler(ctx, cfg).Run(ctx)
	}
}

// タイマーの有効・無効が変わらない限り、開始時撮影を繰り返さずに設定を更新する。
func (a *App) applyWatcherConfigLocked(cfg appcore.Config) {
	cfg.Normalize()
	if a.autoCaptureUpdates == nil || a.ctx == nil || !cfg.AutoCapture.Schedule.Enabled {
		a.restartAutoPhotoWatcher(cfg)
		return
	}
	live := cfg
	a.autoCaptureLiveConfig = &live
	if a.autoCaptureSchedule != cfg.AutoCapture.Schedule {
		// 撮影中の連続編集では最新の設定だけを渡す。書き込み側は mu で直列化済み。
		a.autoCaptureSchedule = cfg.AutoCapture.Schedule
		select {
		case <-a.autoCaptureUpdates:
		default:
		}
		a.autoCaptureUpdates <- a.autoCaptureSchedule
	}
	if key := photoWatcherKey(cfg); key != a.photoWatcherKey {
		if a.photoWatcherCancel != nil {
			a.photoWatcherCancel()
		}
		a.startPhotoWatchersLocked(a.watcherCtx, cfg)
	}
	a.emitAutoCaptureStatusLocked()
}

// startPhotoWatchersLocked は写真とスクリーンショットの監視だけを開始する。
func (a *App) startPhotoWatchersLocked(parent context.Context, cfg appcore.Config) {
	logPath := appcore.DiagnosticLogPath(a.configPath)
	ctx, cancel := context.WithCancel(parent)
	a.photoWatcherCancel = cancel
	a.photoWatcherKey = photoWatcherKey(cfg)
	handler := func(event appcore.AutoPhotoEvent) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if event.Error != "" {
			a.state.Results = append([]appcore.Result{event.Result}, a.state.Results...)
			a.state.Mode = ModeResults
			a.emit("auto-photo:result", event)
			return
		}
		if appcore.ResultHasUserVisibleWork(event.Result) && event.Result.Error == "" {
			results := []appcore.Result{event.Result}
			if err := copySingleURLIfNeeded(cfg.ForSource(event.Result.Kind), results); err != nil {
				appcore.AppendDiagnosticLog(logPath, "auto-photo url copy failed: %v", err)
			}
			appcore.AnnotateResultsWithVRChatContext(cfg, results)
			if history, err := cfg.HistoryOutputs().AddResults(appcore.HistoryPath(a.configPath), results); err == nil {
				a.state.History = history
			}
			event.Result = results[0]
		}
		if appcore.ResultHasUserVisibleWork(event.Result) {
			a.state.Results = append([]appcore.Result{event.Result}, a.state.Results...)
		}
		a.state.Mode = ModeResults
		a.emit("auto-photo:result", event)
	}
	if cfg.AutoPhoto.Enabled {
		watcher := appcore.AutoPhotoWatcher{
			Config:             cfg.ForSource(appcore.SourcePhoto),
			Directory:          cfg.AutoPhoto.PhotoDirectory,
			ExcludeDirectories: []string{cfg.AutoCapture.Output.Directory},
			WebhookURL:         cfg.AutoPhoto.WebhookURL,
			Interval:           time.Duration(cfg.AutoPhoto.ScanIntervalSeconds) * time.Second,
			Handler:            handler,
			ShouldSkip:         a.photoSuppression.ShouldSkip,
		}
		go watcher.Run(ctx)
	}
	if cfg.ScreenshotAutoPost.Enabled {
		watcher := appcore.AutoPhotoWatcher{
			Config:     cfg.ForSource(appcore.SourceScreenshot),
			Directory:  cfg.ScreenshotAutoPost.ScreenshotDirectory,
			WebhookURL: cfg.ScreenshotAutoPost.WebhookURL,
			Interval:   time.Duration(cfg.ScreenshotAutoPost.ScanIntervalSeconds) * time.Second,
			Handler:    handler,
		}
		go watcher.Run(ctx)
	}
}

// Capture source, feedback and camera ownership are shared by the timer and a manual run.
func (a *App) captureRunner(cfg appcore.Config, release func()) appcore.AutoCaptureRunner {
	return appcore.AutoCaptureRunner{
		Config:                  cfg,
		RefreshPlayerLocalBasis: a.link.BasisRefresher(cfg),
		OnCameraReleased:        release,
		OnSpoutFrame:            a.noteSpoutFrame,
		KeepStreaming:           cfg.AutoCapture.Schedule.Enabled || a.collageParked.Load(),
		CollageParkingPose:      a.collageParkingForBatch(cfg),
		Feedback:                a.link.CameraFeedback(cfg),
		StreamRecovery: &appcore.StreamRecovery{
			Idle:    func(ctx context.Context) bool { return a.link.StreamDollyIdle(ctx, cfg) },
			Listen:  a.listenStreamExport,
			Archive: &a.streamParks,
		},
	}
}

func (a *App) scheduledConfig(cfg appcore.Config) appcore.Config {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.autoCaptureLiveConfig != nil {
		return *a.autoCaptureLiveConfig
	}
	return cfg
}

func (a *App) runAutoCaptureBatch(ctx context.Context, cfg appcore.Config, comparison *appcore.CaptureComparison) {
	cfg = a.scheduledConfig(cfg)
	kind := cameraScheduled
	if cfg.ScheduledSpout != nil || cfg.AutoCapture.Capture.Mode == "stream" {
		kind = cameraScheduledStream
	}
	release, done, err := a.reserveCameraJob(ctx, kind)
	if err != nil {
		a.mu.Lock()
		defer a.mu.Unlock()
		if ctx.Err() == nil {
			a.state.Message = "今回の定期撮影を見送りました: " + err.Error()
			a.autoCaptureLastError = a.state.Message
			appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(a.configPath), "auto-capture scheduler skipped: camera busy err=%v", err)
		}
		return
	}
	defer done()
	defer release()
	logPath := appcore.DiagnosticLogPath(a.configPath)
	a.setAutoCaptureProgress(ctx, appcore.AutoCaptureProgress{Phase: appcore.AutoCapturePhaseCapturing})
	cfg = a.scheduledConfig(cfg)
	cfg.DiagnosticLogPath = logPath
	appcore.AppendDiagnosticLog(logPath, "auto-capture batch begin")
	var results []appcore.Result
	var stream streamViewStatus
	if cfg.ScheduledSpout != nil {
		results, err = a.runScheduledSpout(ctx, cfg, release, comparison)
	} else {
		results, stream, err = a.runScheduledViews(ctx, cfg, release, comparison)
	}
	release()
	a.mu.Lock()
	defer a.mu.Unlock()
	if ctx.Err() != nil && err != nil {
		return
	}
	if err != nil {
		a.autoCaptureLastError = err.Error()
		appcore.AppendDiagnosticLog(logPath, "auto-capture batch error: %v", err)
		a.state.Message = "自動処理でエラーが発生しました: " + err.Error()
		a.state.Mode = autoCaptureResultMode(a.state.Mode)
		a.emit("auto-photo:result", appcore.AutoPhotoEvent{Result: appcore.Result{Name: "自動撮影", Error: err.Error()}, Error: err.Error()})
		return
	}
	errorCount := 0
	for _, result := range results {
		if result.Error != "" {
			if errorCount == 0 && ctx.Err() == nil {
				a.autoCaptureLastError = result.Error
			}
			errorCount++
		}
	}
	if ctx.Err() == nil {
		a.unchangedViews = stream.unchanged && errorCount == 0
	}
	appcore.AppendDiagnosticLog(logPath, "auto-capture batch complete: results=%d errors=%d", len(results), errorCount)
	visible := autoCaptureVisibleResults(results)
	a.autoCaptureLastNotice = similarCaptureNotice(results)
	if a.autoCaptureLastNotice != "" {
		appcore.AppendDiagnosticLog(logPath, "auto-capture similarity: %s", a.autoCaptureLastNotice)
	}
	if stream.recovered && errorCount == 0 {
		a.autoCaptureLastNotice = "カメラが移動しなかったため、Dolly（VRC+）で撮り直しました。" + a.autoCaptureLastNotice
	}
	a.finishAutoCaptureResultsLocked(cfg, visible)
	if len(visible) > 0 {
		a.state.Results = append(visible, a.state.Results...)
		if history, historyErr := cfg.HistoryOutputs().AddResults(appcore.HistoryPath(a.configPath), visible); historyErr == nil {
			a.state.History = history
		}
		a.state.Message = fmt.Sprintf("自動撮影で%d件撮影しました。", len(visible))
		for _, result := range visible {
			a.emit("auto-photo:result", appcore.AutoPhotoEvent{Path: result.SourcePath, Result: result, Error: result.Error})
		}
	} else if a.autoCaptureLastNotice != "" {
		a.state.Message = a.autoCaptureLastNotice
		a.emitAutoCaptureStatusLocked()
		return
	} else if len(results) > 0 {
		a.state.Message = summarizeAutoCaptureErrors(results)
	}
	a.state.Mode = autoCaptureResultMode(a.state.Mode)
}

func similarCaptureNotice(results []appcore.Result) string {
	var saves, posts, recycled, retained int
	for _, r := range results {
		if r.SkippedSave {
			saves++
		}
		if r.SkippedPost {
			posts++
		}
		if r.PhotoRecycled {
			recycled++
		}
		if r.PhotoRetained {
			retained++
		}
	}
	var parts []string
	if saves > 0 {
		parts = append(parts, fmt.Sprintf("保存%d件", saves))
	}
	if posts > 0 {
		parts = append(parts, fmt.Sprintf("投稿%d件", posts))
	}
	if len(parts) == 0 {
		return ""
	}
	message := "似た写真の" + strings.Join(parts, "・") + "を見送りました。"
	if recycled > 0 {
		message += fmt.Sprintf("原本%d枚をごみ箱に移しました。", recycled)
	}
	if retained > 0 {
		message += fmt.Sprintf("原本%d枚を残しました。", retained)
	}
	return message
}

type streamViewStatus struct {
	unchanged, recovered bool
}

func (a *App) runScheduledViews(ctx context.Context, cfg appcore.Config, release func(), comparison *appcore.CaptureComparison) ([]appcore.Result, streamViewStatus, error) {
	cfg, err := a.link.PrepareCapture(cfg)
	if err != nil {
		return nil, streamViewStatus{}, err
	}
	runner := a.captureRunner(cfg, release)
	runner.Comparison = comparison
	runner.AllowPhotoRecycle = func() bool {
		// The user may have stopped the timer or changed their mind mid-shot.
		live := a.scheduledConfig(cfg)
		return ctx.Err() == nil && live.AutoCapture.Schedule.Enabled && live.AutoCapture.Capture.Mode == "photo" &&
			live.AutoCapture.Similarity == cfg.AutoCapture.Similarity &&
			live.AutoPhoto.PhotoDirectory == cfg.AutoPhoto.PhotoDirectory && live.ScheduledSpout == nil
	}
	var stream streamViewStatus
	runner.OnUnchangedViews = func() { stream.unchanged = true }
	runner.StreamRecovery.OnRecovered = func() { stream.recovered = true }
	runner.Handler = func(event appcore.AutoCaptureEvent) { a.emit("auto-capture:result", event) }
	if a.photoSuppression.Begin(cfg) {
		defer a.photoSuppression.End()
		runner.ReserveSourcePath = a.photoSuppression.Reserve
	}
	results, err := appcore.RunCollageBatch(ctx, runner, appcore.AutoCaptureRunner.RunOnce)
	return results, stream, err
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

func autoCaptureResultMode(current Mode) Mode {
	if current == ModeSettings {
		return ModeSettings
	}
	return ModeResults
}

func autoCaptureVisibleResults(results []appcore.Result) []appcore.Result {
	visible := make([]appcore.Result, 0, len(results))
	for _, result := range results {
		if appcore.ResultHasUserVisibleWork(result) {
			visible = append(visible, result)
		}
	}
	return visible
}

func summarizeAutoCaptureErrors(results []appcore.Result) string {
	if len(results) == 0 {
		return "自動処理でエラーが発生しました: 撮影結果がありません。"
	}
	for _, result := range results {
		if strings.TrimSpace(result.Error) != "" {
			return "自動処理でエラーが発生しました: " + result.Error
		}
	}
	return "自動処理でエラーが発生しました。"
}

func (a *App) setAutoCaptureProgress(ctx context.Context, progress appcore.AutoCaptureProgress) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	a.setAutoCaptureProgressLocked(progress)
}

func (a *App) setAutoCaptureProgressLocked(progress appcore.AutoCaptureProgress) {
	if progress.Phase == appcore.AutoCapturePhaseCapturing {
		a.autoCaptureLastError = ""
		a.autoCaptureLastNotice = ""
	}
	if progress.Phase == appcore.AutoCapturePhaseCapturing || progress.Phase == appcore.AutoCapturePhaseStopped {
		a.unchangedViews = false
	}
	a.autoCaptureProgress = progress
	a.emitAutoCaptureStatusLocked()
}

func (a *App) emitAutoCaptureStatusLocked() {
	a.emit("auto-capture:status", a.autoCaptureStatusLocked())
}

// 同じ構図を複数の枠で使う場合も撮影は1回。合成中は通常のオン・オフに依存しない。
func captureViewCount(cfg appcore.Config) int {
	if layout := cfg.ScheduledCollage; layout != nil {
		ids := make(map[string]struct{}, len(layout.Panels))
		for _, panel := range layout.Panels {
			id := panel.View
			if opts := cfg.ScheduledSpout; opts != nil && opts.Mode == appcore.ScheduledSpoutSenders {
				id = panel.Sender
			}
			if id != "" {
				ids[id] = struct{}{}
			}
		}
		return len(ids)
	}
	count := 0
	for _, view := range cfg.AutoCapture.Views {
		if view.Enabled {
			count++
		}
	}
	return count
}

func (a *App) autoCaptureStatusLocked() AutoCaptureStatus {
	schedule := a.state.Config.AutoCapture.Schedule
	status := AutoCaptureStatus{Enabled: schedule.Enabled, Phase: a.autoCaptureProgress.Phase, IntervalSec: schedule.CaptureIntervalSec}
	if status.Phase == "" {
		status.Phase = appcore.AutoCapturePhaseStopped
	}
	if !a.autoCaptureProgress.NextAt.IsZero() {
		status.NextAt = a.autoCaptureProgress.NextAt.Format(time.RFC3339Nano)
	}
	status.ViewCount = captureViewCount(a.state.Config)
	status.LastError = a.autoCaptureLastError
	status.LastNotice = a.autoCaptureLastNotice
	cfg := a.state.Config
	status.UnchangedViews = a.unchangedViews && status.Enabled && status.LastError == "" && status.ViewCount > 1 &&
		cfg.ScheduledSpout == nil && cfg.AutoCapture.Capture.Mode == "stream" && !cfg.AutoCapture.Capture.PreplacedLocalAnchorEnabled()
	return status
}

func (a *App) GetAutoCaptureStatus() AutoCaptureStatus {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.autoCaptureStatusLocked()
}

// autoCaptureScheduler は撮影の予定と、撮影時や見送り時の処理を組み合わせる。
func (a *App) autoCaptureScheduler(ctx context.Context, cfg appcore.Config) appcore.AutoCaptureScheduler {
	cfg.Normalize()
	comparison := &appcore.CaptureComparison{}
	return appcore.AutoCaptureScheduler{
		Schedule: cfg.AutoCapture.Schedule,
		Updates:  a.autoCaptureUpdates,
		LogPath:  appcore.DiagnosticLogPath(a.configPath),
		Ready: func(ctx context.Context) error {
			return a.link.WaitForCaptureReady(ctx, a.scheduledConfig(cfg), 30*time.Second)
		},
		StartSkipped: func(err error) {
			a.mu.Lock()
			defer a.mu.Unlock()
			if ctx.Err() != nil {
				return
			}
			a.state.Message = "開始時撮影を見送りました: " + err.Error()
			a.autoCaptureLastError = a.state.Message
			a.state.Mode = ModeResults
		},
		Capture:  func(ctx context.Context) { a.runAutoCaptureBatch(ctx, cfg, comparison) },
		Progress: func(progress appcore.AutoCaptureProgress) { a.setAutoCaptureProgress(ctx, progress) },
	}
}
