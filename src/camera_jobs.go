package main

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
)

type cameraJobKind uint8

const (
	cameraManual cameraJobKind = iota
	cameraCollage
	cameraTemporaryDolly
	cameraScheduled
	cameraScheduledStream
)

// Manual operations only wait for a short handover. Two timers share the
// camera until restoration, even if one of them takes longer than 5 seconds.
func (kind cameraJobKind) waitsFor(owner cameraJobKind) bool {
	switch kind {
	case cameraCollage, cameraTemporaryDolly:
		return owner == cameraScheduled || owner == cameraScheduledStream
	case cameraScheduledStream:
		return owner == cameraTemporaryDolly
	}
	return false
}

func (a *App) reserveCollageJob() (func(), func(), error) {
	return a.reserveCameraJob(a.captureContext(), cameraCollage)
}

func (a *App) reserveAutoCaptureJob() (func(), func(), error) {
	return a.reserveCameraJob(nil, cameraManual)
}

// Keep the two-job limit and recheck cancellation before taking the camera.
func (a *App) reserveCameraJob(ctx context.Context, kind cameraJobKind) (func(), func(), error) {
	return a.reserveCamera(ctx, kind, nil)
}

func (kind cameraJobKind) scheduled() bool {
	return kind == cameraScheduled || kind == cameraScheduledStream
}

func (a *App) reserveCamera(ctx context.Context, kind cameraJobKind, queued func()) (func(), func(), error) {
	if ctx == nil {
		ctx = context.Background()
	}
	a.mu.Lock()
	// The other schedule may still be moving or parking the camera. Don't
	// count this waiter as a pending output, or block stop/settings changes.
	for a.cameraReleased != nil && kind.scheduled() && a.cameraOwner.scheduled() {
		released := a.cameraReleased
		a.mu.Unlock()
		if queued != nil {
			queued()
			queued = nil
		}
		select {
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		case <-released:
		}
		a.mu.Lock()
	}
	if a.cameraReleased != nil && kind.waitsFor(a.cameraOwner) && a.autoCapturePending < 2 {
		released := a.cameraReleased
		a.mu.Unlock()
		started := time.Now()
		timeout := time.NewTimer(5 * time.Second)
		defer timeout.Stop()
		select {
		case <-released:
			message := "collage waited for scheduled camera"
			if kind == cameraScheduledStream {
				message = "auto-capture scheduler waited for temporary Dolly"
			}
			appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(a.configPath), "%s: duration_ms=%d", message, time.Since(started).Milliseconds())
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		case <-timeout.C:
			return nil, nil, fmt.Errorf("カメラを使用中です。撮影終了後に再実行してください。")
		}
		a.mu.Lock()
	}
	if err := ctx.Err(); err != nil {
		a.mu.Unlock()
		return nil, nil, err
	}
	if !a.autoCaptureRunMu.TryLock() {
		a.mu.Unlock()
		return nil, nil, fmt.Errorf("カメラを使用中です。復元後に再実行してください。")
	}
	if a.autoCapturePending >= 2 {
		a.mu.Unlock()
		a.autoCaptureRunMu.Unlock()
		return nil, nil, fmt.Errorf("2回分の保存・投稿を処理中です。完了後に再実行してください。")
	}
	if err := a.releaseParkingLocked("camera reservation"); err != nil {
		a.mu.Unlock()
		a.autoCaptureRunMu.Unlock()
		return nil, nil, err
	}
	a.autoCapturePending++
	pending := a.autoCapturePending
	a.cameraOwner = kind
	a.cameraReleased = make(chan struct{})
	a.mu.Unlock()
	appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(a.configPath), "auto-capture job reserved: pending=%d", pending)
	a.emit("auto-capture:state", map[string]interface{}{"cameraBusy": true, "pending": pending})
	var once sync.Once
	release := func() {
		once.Do(func() {
			appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(a.configPath), "auto-capture camera released: postprocess_may_continue=true")
			// 解放通知を次の予約通知より先に届ける。
			a.emit("auto-capture:state", map[string]interface{}{"cameraBusy": false})
			a.mu.Lock()
			close(a.cameraReleased)
			a.cameraReleased = nil
			a.cameraOwner = cameraManual
			a.autoCaptureRunMu.Unlock()
			a.mu.Unlock()
		})
	}
	done := func() {
		a.mu.Lock()
		a.autoCapturePending--
		pending := a.autoCapturePending
		a.mu.Unlock()
		a.emit("auto-capture:state", map[string]interface{}{"pending": pending})
	}
	return release, done, nil
}

func (a *App) captureContext() context.Context {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ctx == nil {
		return context.Background()
	}
	return a.ctx
}
