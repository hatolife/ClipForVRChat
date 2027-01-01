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
	ParkingHeld    bool   `json:"parkingHeld,omitempty"`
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
	cfg.MultiCamera = nil
	cfg.Automation.AutoCapture = nil
	cfg.ScheduledCollage = nil
	cfg.ScheduledSpout = nil
	cfg.AutoCapture = appcore.AutoCaptureConfig{Output: cfg.AutoCapture.Output, Presence: cfg.AutoCapture.Presence}
	data, err := json.Marshal(cfg)
	if err != nil {
		return ""
	}
	return string(data)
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
	a.photoBaseline = nil
	if cfg.AutoPhoto.Enabled {
		watcher := appcore.AutoPhotoWatcher{
			StartedAt: time.Now(),
			OnBaseline: func(b *appcore.PhotoBaseline) {
				a.mu.Lock()
				defer a.mu.Unlock()
				if ctx.Err() == nil {
					a.photoBaseline = b
				}
			},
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
	// A view test strips the multi-camera layout from its private config.
	// The running timers still need Spout after the test releases the camera.
	a.mu.Lock()
	scheduled := a.timers[cameraTimer].cancel != nil || a.timers[multiTimer].cancel != nil
	a.mu.Unlock()
	return appcore.AutoCaptureRunner{
		Config:                  cfg,
		RefreshPlayerLocalBasis: a.link.BasisRefresher(cfg),
		OnCameraReleased:        release,
		OnSpoutFrame:            a.noteSpoutFrame,
		KeepStreaming:           scheduled || cfg.AutoCapture.Schedule.Enabled || a.collageParked.Load(),
		CollageParkingPose:      a.collageParkingForBatch(cfg),
		Feedback:                a.link.CameraFeedback(cfg),
		StreamRecovery: &appcore.StreamRecovery{
			Idle:    func(ctx context.Context) bool { return a.link.StreamDollyIdle(ctx, cfg) },
			Listen:  a.listenStreamExport,
			Archive: &a.streamParks,
		},
	}
}

func (a *App) runAutoCaptureBatch(job scheduledCapture, base appcore.Config, reserved chan<- struct{}) {
	ctx, id, comparison := job.ctx, job.id, job.comparison
	cfg := a.scheduledConfig(id, base)
	timer := &a.timers[id]
	kind := cameraScheduled
	if cfg.ScheduledSpout != nil || cfg.AutoCapture.Capture.Mode == "stream" {
		kind = cameraScheduledStream
	}
	release, done, err := a.reserveCamera(ctx, kind, func() {
		a.setAutoCaptureProgress(ctx, id, appcore.AutoCaptureProgress{Phase: appcore.AutoCapturePhaseQueued})
	})
	// Even a failed or canceled reservation must unblock the second target.
	if reserved != nil {
		close(reserved)
	}
	if err != nil {
		a.mu.Lock()
		defer a.mu.Unlock()
		if ctx.Err() == nil {
			a.state.Message = "今回の定期撮影を見送りました: " + err.Error()
			timer.lastError = a.state.Message
			appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(a.configPath), "auto-capture scheduler skipped: camera busy err=%v", err)
		}
		return
	}
	defer done()
	defer release()
	logPath := appcore.DiagnosticLogPath(a.configPath)
	a.setAutoCaptureProgress(ctx, id, appcore.AutoCaptureProgress{Phase: appcore.AutoCapturePhaseCapturing})
	cfg = a.scheduledConfig(id, base)
	cfg.DiagnosticLogPath = logPath
	appcore.AppendDiagnosticLog(logPath, "auto-capture batch begin: timer=%s", id)
	var results []appcore.Result
	var stream streamViewStatus
	var parkingNotice string
	if id == multiTimer && cfg.ScheduledCollage == nil {
		err = fmt.Errorf("マルチカメラの配置がありません")
	} else if cfg.ScheduledSpout != nil {
		results, parkingNotice, err = a.runScheduledSpout(ctx, cfg, release, comparison)
	} else {
		results, stream, err = a.runScheduledViews(ctx, id, cfg, release, comparison)
	}
	release()
	a.mu.Lock()
	defer a.mu.Unlock()
	if ctx.Err() != nil && err != nil {
		return
	}
	if err != nil {
		timer.lastError = err.Error()
		timer.lastNotice = parkingNotice
		appcore.AppendDiagnosticLog(logPath, "auto-capture batch error: %v", err)
		a.state.Message = id.String() + "の定期撮影でエラーが発生しました: " + err.Error()
		a.state.Mode = autoCaptureResultMode(a.state.Mode)
		a.emit("auto-photo:result", appcore.AutoPhotoEvent{Result: appcore.Result{Name: id.String(), Error: err.Error()}, Error: err.Error()})
		return
	}
	errorCount := 0
	for _, result := range results {
		if result.Error != "" {
			if errorCount == 0 && ctx.Err() == nil {
				timer.lastError = result.Error
			}
			errorCount++
		}
	}
	appcore.AppendDiagnosticLog(logPath, "auto-capture batch complete: results=%d errors=%d timer=%s", len(results), errorCount, id)
	visible := autoCaptureVisibleResults(results)
	notice := similarCaptureNotice(results)
	if notice != "" {
		appcore.AppendDiagnosticLog(logPath, "auto-capture similarity: %s", notice)
	}
	if stream.recovered && errorCount == 0 {
		notice = "カメラが移動しなかったため、Dolly（VRC+）で撮り直しました。" + notice
	}
	// 停止前に出力済みの写真は履歴に残し、再開後の状態は上書きしない。
	if ctx.Err() == nil {
		timer.unchangedViews = stream.unchanged && errorCount == 0
		timer.lastNotice = parkingNotice + notice
	}
	a.finishAutoCaptureResultsLocked(cfg, visible)
	if len(visible) > 0 {
		a.state.Results = append(visible, a.state.Results...)
		if history, historyErr := cfg.HistoryOutputs().AddResults(appcore.HistoryPath(a.configPath), visible); historyErr == nil {
			a.state.History = history
		}
		a.state.Message = fmt.Sprintf("%sで%d件撮影しました。", id, len(visible))
		for _, result := range visible {
			a.emit("auto-photo:result", appcore.AutoPhotoEvent{Path: result.SourcePath, Result: result, Error: result.Error})
		}
	} else if ctx.Err() != nil {
		return
	} else if notice != "" {
		a.state.Message = notice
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

func (a *App) runScheduledViews(ctx context.Context, id captureTimerID, cfg appcore.Config, release func(), comparison *appcore.CaptureComparison) ([]appcore.Result, streamViewStatus, error) {
	cfg, err := a.link.PrepareCapture(cfg)
	if err != nil {
		return nil, streamViewStatus{}, err
	}
	runner := a.captureRunner(cfg, release)
	runner.Comparison = comparison
	runner.AllowPhotoRecycle = func() bool {
		// The user may have stopped the timer or changed their mind mid-shot.
		live := a.scheduledConfig(id, cfg)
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
