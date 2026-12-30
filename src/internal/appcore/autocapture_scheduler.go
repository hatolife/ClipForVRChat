package appcore

import (
	"context"
	"errors"
	"time"
)

// 自動撮影の段階。
const (
	AutoCapturePhaseStopped   = "stopped"
	AutoCapturePhasePreparing = "preparing"
	AutoCapturePhaseWaiting   = "waiting"
	AutoCapturePhaseCapturing = "capturing"
)

// AutoCaptureProgress は自動撮影の段階と、次の撮影時刻を表す。
type AutoCaptureProgress struct {
	Phase  string
	NextAt time.Time
}

// AutoCaptureScheduler は設定された間隔で撮影を呼び出す。撮影そのものと結果の扱いは呼び出し元が決める。
type AutoCaptureScheduler struct {
	Schedule AutoCaptureScheduleConfig
	LogPath  string
	// Ready は開始時撮影の準備が整うまで待つ。整わなければエラーを返す。
	Ready func(ctx context.Context) error
	// StartSkipped は開始時撮影を見送ったときに理由と一緒に呼ばれる。
	StartSkipped func(err error)
	Capture      func(ctx context.Context)
	Progress     func(progress AutoCaptureProgress)
}

// Run はctxが終わるか、回数の上限に達するまで撮影を続ける。
func (s AutoCaptureScheduler) Run(ctx context.Context) {
	AppendDiagnosticLog(
		s.LogPath,
		"auto-capture scheduler start: capture_on_start=%t initial_delay_sec=%d interval_sec=%d max_batches=%d",
		s.Schedule.CaptureOnStart,
		s.Schedule.InitialDelaySec,
		s.Schedule.CaptureIntervalSec,
		s.Schedule.MaxBatches,
	)
	defer s.Progress(AutoCaptureProgress{Phase: AutoCapturePhaseStopped})
	if s.Schedule.InitialDelaySec > 0 {
		delay := time.Duration(s.Schedule.InitialDelaySec) * time.Second
		s.Progress(AutoCaptureProgress{Phase: AutoCapturePhasePreparing, NextAt: time.Now().Add(delay)})
		AppendDiagnosticLog(s.LogPath, "auto-capture scheduler initial_delay begin: seconds=%d", s.Schedule.InitialDelaySec)
		if !sleepContext(ctx, delay) {
			AppendDiagnosticLog(s.LogPath, "auto-capture scheduler initial_delay cancelled: err=%v", ctx.Err())
			return
		}
		AppendDiagnosticLog(s.LogPath, "auto-capture scheduler initial_delay complete")
	}
	batches := 0
	if s.Schedule.CaptureOnStart {
		AppendDiagnosticLog(s.LogPath, "auto-capture scheduler wait begin: reason=%q", "capture_on_start")
		if err := s.Ready(ctx); err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				AppendDiagnosticLog(s.LogPath, "auto-capture scheduler wait cancelled: reason=%q err=%v", "capture_on_start", err)
				return
			}
			AppendDiagnosticLog(s.LogPath, "auto-capture scheduler skip: reason=%q err=%v", "capture_on_start_not_ready", err)
			s.StartSkipped(err)
		} else {
			AppendDiagnosticLog(s.LogPath, "auto-capture scheduler trigger: reason=%q", "capture_on_start")
			s.Capture(ctx)
			batches++
		}
	}
	interval := time.Duration(s.Schedule.CaptureIntervalSec) * time.Second
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	AppendDiagnosticLog(s.LogPath, "auto-capture scheduler overlap_policy: synchronous=true skip_if_previous_batch_running=%t", s.Schedule.SkipIfPreviousBatchRunning)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	nextAt := time.Now().Add(interval)
	for {
		s.Progress(AutoCaptureProgress{Phase: AutoCapturePhaseWaiting, NextAt: nextAt})
		select {
		case <-ctx.Done():
			AppendDiagnosticLog(s.LogPath, "auto-capture scheduler stop: reason=%q err=%v", "context_done", ctx.Err())
			return
		case tickedAt := <-ticker.C:
			nextAt = tickedAt.Add(interval)
			if s.Schedule.MaxBatches > 0 && batches >= s.Schedule.MaxBatches {
				AppendDiagnosticLog(s.LogPath, "auto-capture scheduler stop: reason=%q batches=%d max_batches=%d", "max_batches", batches, s.Schedule.MaxBatches)
				return
			}
			AppendDiagnosticLog(s.LogPath, "auto-capture scheduler trigger: reason=%q batch_index=%d", "interval", batches+1)
			s.Capture(ctx)
			batches++
		}
	}
}
