package main

import (
	"context"
	"errors"
	"sync"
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

// A single scheduler owns all deadlines. Enabling or stopping one target
// only changes its context and comparison history.
type captureClock struct {
	ctx      context.Context
	cancel   context.CancelFunc
	updates  chan appcore.AutoCaptureScheduleConfig
	schedule appcore.AutoCaptureScheduleConfig
	progress appcore.AutoCaptureProgress
}

type captureTimer struct {
	ctx            context.Context
	cancel         context.CancelFunc
	comparison     *appcore.CaptureComparison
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
	a.stopWatchersLocked()
	a.applyWatcherConfigLocked(cfg)
}

func (a *App) stopWatchersLocked() {
	a.releaseParkingLocked("watchers stopped")
	if a.autoCancel != nil {
		a.autoCancel()
		a.autoCancel = nil
	}
	a.photoWatcherCancel = nil
	a.photoBaseline = nil
	a.clock = captureClock{}
	a.timers = [captureTimerCount]captureTimer{}
}

func (a *App) applyWatcherConfigLocked(cfg appcore.Config) {
	cfg.Normalize()
	a.autoCaptureLiveConfig = &cfg
	schedule := cfg.SharedSchedule()
	if a.ctx == nil || (!cfg.AutoPhoto.Enabled && !cfg.ScreenshotAutoPost.Enabled && !schedule.Enabled) {
		a.stopWatchersLocked()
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
	a.updateClockLocked(cfg, schedule)
	a.emitAutoCaptureStatusLocked()
}

func (a *App) updateClockLocked(cfg appcore.Config, schedule appcore.AutoCaptureScheduleConfig) {
	c := &a.clock
	if h := a.parkingHold; h != nil && (!schedule.Enabled || a.parkingTimerLocked(h.osc) == nil) {
		a.releaseParkingLocked("schedule changed")
	}
	if !schedule.Enabled {
		if c.cancel != nil {
			c.cancel()
		}
		*c = captureClock{}
		a.timers = [captureTimerCount]captureTimer{}
		return
	}
	start := c.cancel == nil
	if start {
		c.ctx, c.cancel = context.WithCancel(a.watcherCtx)
		c.updates = make(chan appcore.AutoCaptureScheduleConfig, 1)
		c.schedule = schedule
		c.progress = appcore.AutoCaptureProgress{Phase: appcore.AutoCapturePhasePreparing}
	}
	for id := range captureTimerCount {
		t := &a.timers[id]
		enabled := cfg.ForCameraSchedule(id == multiTimer).AutoCapture.Schedule.Enabled
		if !enabled && t.cancel != nil {
			t.cancel()
			*t = captureTimer{}
		} else if enabled && t.cancel == nil {
			t.ctx, t.cancel = context.WithCancel(c.ctx)
			t.comparison = &appcore.CaptureComparison{}
			t.progress = c.progress
		}
	}
	if start {
		appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(a.configPath), "auto-capture scheduler launch: camera=%t multi_camera=%t", cfg.AutoCapture.Schedule.Enabled, cfg.MultiCamera.Schedule.Enabled)
		go a.autoCaptureScheduler(c.ctx, cfg).Run(c.ctx)
	} else if c.schedule != schedule {
		c.schedule = schedule
		// Coalesce edits without replaying startup or adding another timer.
		select {
		case <-c.updates:
		default:
		}
		c.updates <- schedule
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
	multi.ParkingHeld = a.parkingHold != nil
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

type scheduledCapture struct {
	id         captureTimerID
	ctx        context.Context
	comparison *appcore.CaptureComparison
}

// Snapshot membership once per tick. An addition during a capture joins
// the next tick. A removed or restarted target cancels only its own job.
func (a *App) capturesDue(ctx context.Context) []scheduledCapture {
	a.mu.Lock()
	defer a.mu.Unlock()
	if ctx.Err() != nil {
		return nil
	}
	a.clock.progress = appcore.AutoCaptureProgress{Phase: appcore.AutoCapturePhasePreparing}
	var jobs []scheduledCapture
	// A fixed Dolly run leaves a known parking path for ordinary Stream recovery.
	for _, id := range []captureTimerID{multiTimer, cameraTimer} {
		t := &a.timers[id]
		if t.ctx != nil {
			jobs = append(jobs, scheduledCapture{id, t.ctx, t.comparison})
		}
	}
	return jobs
}

func (a *App) autoCaptureScheduler(ctx context.Context, cfg appcore.Config) appcore.AutoCaptureScheduler {
	var initial []scheduledCapture
	return appcore.AutoCaptureScheduler{
		Schedule: a.clock.schedule,
		Updates:  a.clock.updates,
		LogPath:  appcore.DiagnosticLogPath(a.configPath),
		Ready: func(ctx context.Context) error {
			jobs := a.capturesDue(ctx)
			// Named inputs need no VRChat signals. Check each target on its own
			// so a missing signal doesn't discard the other target's first shot.
			errs := make([]error, len(jobs))
			var wg sync.WaitGroup
			for i, j := range jobs {
				wg.Go(func() { errs[i] = a.link.WaitForCaptureReady(j.ctx, a.scheduledConfig(j.id, cfg), 30*time.Second) })
			}
			wg.Wait()
			a.mu.Lock()
			defer a.mu.Unlock()
			for i, j := range jobs {
				if j.ctx.Err() != nil {
					continue
				}
				if errs[i] != nil {
					a.timers[j.id].lastError = j.id.String() + "の開始時撮影を見送りました: " + errs[i].Error()
				} else {
					initial = append(initial, j)
				}
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if len(initial) == 0 {
				return errors.New("開始時撮影の準備ができた対象がありません")
			}
			return nil
		},
		StartSkipped: func(err error) {
			a.mu.Lock()
			defer a.mu.Unlock()
			if ctx.Err() == nil {
				a.state.Message = err.Error()
				a.state.Mode = autoCaptureResultMode(a.state.Mode)
			}
		},
		Capture: func(ctx context.Context) {
			jobs := initial
			initial = nil
			if len(jobs) == 0 {
				jobs = a.capturesDue(ctx)
			}
			// Reserve the camera in a deterministic order, then let the next
			// capture queue normally. It need not wait for file writes or uploads.
			if len(jobs) == 0 {
				return
			}
			if len(jobs) == 1 {
				a.runAutoCaptureBatch(jobs[0], cfg, nil)
				return
			}
			first, second := jobs[0], jobs[1]
			a.setAutoCaptureProgress(second.ctx, second.id, appcore.AutoCaptureProgress{Phase: appcore.AutoCapturePhaseQueued})
			reserved := make(chan struct{})
			var wg sync.WaitGroup
			wg.Go(func() { a.runAutoCaptureBatch(first, cfg, reserved) })
			<-reserved
			a.runAutoCaptureBatch(second, cfg, nil)
			wg.Wait()
		},
		Progress: func(p appcore.AutoCaptureProgress) {
			a.mu.Lock()
			defer a.mu.Unlock()
			if ctx.Err() != nil {
				return
			}
			a.clock.progress = p
			if p.Phase == appcore.AutoCapturePhaseStopped {
				a.releaseParkingLocked("clock stopped")
			}
			for id := range captureTimerCount {
				t := &a.timers[id]
				if t.ctx != nil {
					t.progress = p
					if p.Phase == appcore.AutoCapturePhaseStopped {
						t.unchangedViews = false
					}
				}
			}
			a.emitAutoCaptureStatusLocked()
		},
	}
}
