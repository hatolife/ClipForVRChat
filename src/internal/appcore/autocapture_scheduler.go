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
	AutoCapturePhaseQueued    = "queued"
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
	// Updates は実行中の間隔変更。初回待機と開始時撮影は起動時だけに適用する。
	Updates <-chan AutoCaptureScheduleConfig
	LogPath string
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
	var previous time.Time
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
			previous = time.Now()
			s.Capture(ctx)
			batches++
		}
	}
	AppendDiagnosticLog(s.LogPath, "auto-capture scheduler overlap_policy: synchronous=true skip_if_previous_batch_running=%t", s.Schedule.SkipIfPreviousBatchRunning)
	// 初回の撮影・退避・保存の時間も、次の撮影までの間隔に含める。
	if previous.IsZero() {
		previous = time.Now()
	}
	for {
		interval := time.Duration(s.Schedule.CaptureIntervalSec) * time.Second
		if interval <= 0 {
			interval = 5 * time.Minute
		}
		nextAt := previous.Add(interval)
		if late := time.Since(nextAt); late > 0 {
			if s.Schedule.SkipIfPreviousBatchRunning {
				nextAt = nextAt.Add((late/interval + 1) * interval)
			} else {
				// 待たせるのは1回まで。過ぎた回数分をまとめて撮影しない。
				nextAt = time.Now()
			}
		}
		s.Progress(AutoCaptureProgress{Phase: AutoCapturePhaseWaiting, NextAt: nextAt})
		timer := time.NewTimer(time.Until(nextAt))
		select {
		case <-ctx.Done():
			timer.Stop()
		case schedule, ok := <-s.Updates:
			timer.Stop()
			if ok {
				s.Schedule = schedule
			} else {
				s.Updates = nil
			}
			continue
		case <-timer.C:
		}
		if ctx.Err() != nil {
			AppendDiagnosticLog(s.LogPath, "auto-capture scheduler stop: reason=%q err=%v", "context_done", ctx.Err())
			return
		}
		if s.Schedule.MaxBatches > 0 && batches >= s.Schedule.MaxBatches {
			AppendDiagnosticLog(s.LogPath, "auto-capture scheduler stop: reason=%q batches=%d max_batches=%d", "max_batches", batches, s.Schedule.MaxBatches)
			return
		}
		AppendDiagnosticLog(s.LogPath, "auto-capture scheduler trigger: reason=%q batch_index=%d", "interval", batches+1)
		previous = nextAt
		s.Capture(ctx)
		batches++
	}
}
