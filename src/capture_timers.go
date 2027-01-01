package main

import (
	"context"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
)

type captureTimerID uint8

const (
	cameraTimer captureTimerID = iota
	multiTimer
	captureTimerCount
)

func (id captureTimerID) String() string {
	if id == multiTimer {
		return "マルチカメラ"
	}
	return "カメラ"
}

// Each timer has its own cancellation, timing updates, progress and comparison
// history. Only the physical camera and the output destinations are shared.
type captureTimer struct {
	cancel         context.CancelFunc
	updates        chan appcore.AutoCaptureScheduleConfig
	schedule       appcore.AutoCaptureScheduleConfig
	progress       appcore.AutoCaptureProgress
	lastError      string
	lastNotice     string
	unchangedViews bool
}

type CaptureSchedulesStatus struct {
	Camera      AutoCaptureStatus `json:"camera"`
	MultiCamera AutoCaptureStatus `json:"multiCamera"`
}

func (a *App) restartAutoPhotoWatcher(cfg appcore.Config) {
	if a.autoCancel != nil {
		a.autoCancel()
		a.autoCancel = nil
	}
	a.photoWatcherCancel = nil
	a.timers = [captureTimerCount]captureTimer{}
	a.applyWatcherConfigLocked(cfg)
}

// A timer update never restarts the other timer, or the photo watchers.
func (a *App) applyWatcherConfigLocked(cfg appcore.Config) {
	cfg.Normalize()
	a.autoCaptureLiveConfig = &cfg
	if a.ctx == nil || (!cfg.AutoPhoto.Enabled && !cfg.ScreenshotAutoPost.Enabled && !cfg.AutoCapture.Schedule.Enabled && !cfg.MultiCamera.Schedule.Enabled) {
		if a.autoCancel != nil {
			a.autoCancel()
			a.autoCancel = nil
		}
		a.photoWatcherCancel = nil
		a.timers = [captureTimerCount]captureTimer{}
		a.emitAutoCaptureStatusLocked()
		return
	}
	if a.autoCancel == nil {
		a.watcherCtx, a.autoCancel = context.WithCancel(a.ctx)
	}
	if a.photoWatcherCancel == nil || photoWatcherKey(cfg) != a.photoWatcherKey {
		if a.photoWatcherCancel != nil {
			a.photoWatcherCancel()
		}
		a.startPhotoWatchersLocked(a.watcherCtx, cfg)
	}
	for id := range captureTimerCount {
		a.updateTimerLocked(id, cfg)
	}
	a.emitAutoCaptureStatusLocked()
}

func (a *App) updateTimerLocked(id captureTimerID, cfg appcore.Config) {
	t := &a.timers[id]
	schedule := cfg.ForCameraSchedule(id == multiTimer).AutoCapture.Schedule
	if !schedule.Enabled {
		if t.cancel != nil {
			t.cancel()
		}
		*t = captureTimer{}
		return
	}
	if t.cancel == nil {
		ctx, cancel := context.WithCancel(a.watcherCtx)
		*t = captureTimer{
			schedule: schedule, cancel: cancel,
			updates:  make(chan appcore.AutoCaptureScheduleConfig, 1),
			progress: appcore.AutoCaptureProgress{Phase: appcore.AutoCapturePhasePreparing},
		}
		appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(a.configPath), "auto-capture scheduler launch: timer=%s", id)
		go a.autoCaptureScheduler(ctx, id, cfg).Run(ctx)
		return
	}
	if t.schedule != schedule {
		t.schedule = schedule
		// Only the most recent edit needs to reach a busy timer.
		select {
		case <-t.updates:
		default:
		}
		t.updates <- schedule
	}
}

func (a *App) scheduledConfig(id captureTimerID, cfg appcore.Config) appcore.Config {
	a.mu.Lock()
	defer a.mu.Unlock()
	if live := a.autoCaptureLiveConfig; live != nil {
		cfg = *live
	}
	return cfg.ForCameraSchedule(id == multiTimer)
}

func (a *App) setAutoCaptureProgress(ctx context.Context, id captureTimerID, progress appcore.AutoCaptureProgress) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if ctx.Err() == nil {
		a.setAutoCaptureProgressLocked(id, progress)
	}
}

func (a *App) setAutoCaptureProgressLocked(id captureTimerID, progress appcore.AutoCaptureProgress) {
	t := &a.timers[id]
	if progress.Phase == appcore.AutoCapturePhaseCapturing {
		t.lastError, t.lastNotice = "", ""
	}
	if progress.Phase == appcore.AutoCapturePhaseCapturing || progress.Phase == appcore.AutoCapturePhaseStopped {
		t.unchangedViews = false
	}
	t.progress = progress
	a.emitAutoCaptureStatusLocked()
}

func (a *App) emitAutoCaptureStatusLocked() {
	a.emit("auto-capture:status", a.autoCaptureStatusLocked())
}

func (t *captureTimer) status(cfg appcore.Config) AutoCaptureStatus {
	schedule := cfg.AutoCapture.Schedule
	status := AutoCaptureStatus{
		Enabled: schedule.Enabled, Phase: t.progress.Phase, IntervalSec: schedule.CaptureIntervalSec,
		ViewCount: captureViewCount(cfg), LastError: t.lastError, LastNotice: t.lastNotice,
	}
	if status.Phase == "" {
		status.Phase = appcore.AutoCapturePhaseStopped
	}
	if !t.progress.NextAt.IsZero() {
		status.NextAt = t.progress.NextAt.Format(time.RFC3339Nano)
	}
	status.UnchangedViews = t.unchangedViews && status.Enabled && status.LastError == "" && status.ViewCount > 1 &&
		cfg.ScheduledSpout == nil && cfg.AutoCapture.Capture.Mode == "stream" && !cfg.AutoCapture.Capture.PreplacedLocalAnchorEnabled()
	return status
}

func (a *App) autoCaptureStatusLocked() CaptureSchedulesStatus {
	cfg := a.state.Config
	if a.autoCaptureLiveConfig != nil {
		cfg = *a.autoCaptureLiveConfig
	}
	camera := a.timers[cameraTimer].status(cfg.ForCameraSchedule(false))
	multi := a.timers[multiTimer].status(cfg.ForCameraSchedule(true))
	if cfg.ScheduledCollage == nil {
		multi.Enabled, multi.ViewCount = false, 0
	}
	return CaptureSchedulesStatus{Camera: camera, MultiCamera: multi}
}

func (a *App) GetAutoCaptureStatus() CaptureSchedulesStatus {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.autoCaptureStatusLocked()
}

func (a *App) autoCaptureScheduler(ctx context.Context, id captureTimerID, cfg appcore.Config) appcore.AutoCaptureScheduler {
	cfg.Normalize()
	comparison := &appcore.CaptureComparison{}
	return appcore.AutoCaptureScheduler{
		Schedule: cfg.ForCameraSchedule(id == multiTimer).AutoCapture.Schedule,
		Updates:  a.timers[id].updates,
		LogPath:  appcore.DiagnosticLogPath(a.configPath),
		Ready: func(ctx context.Context) error {
			return a.link.WaitForCaptureReady(ctx, a.scheduledConfig(id, cfg), 30*time.Second)
		},
		StartSkipped: func(err error) {
			a.mu.Lock()
			defer a.mu.Unlock()
			if ctx.Err() == nil {
				a.state.Message = id.String() + "の開始時撮影を見送りました: " + err.Error()
				a.timers[id].lastError = a.state.Message
				a.state.Mode = autoCaptureResultMode(a.state.Mode)
			}
		},
		Capture:  func(ctx context.Context) { a.runAutoCaptureBatch(ctx, id, cfg, comparison) },
		Progress: func(p appcore.AutoCaptureProgress) { a.setAutoCaptureProgress(ctx, id, p) },
	}
}
