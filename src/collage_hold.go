package main

import (
	"context"
	"fmt"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
	"github.com/hatolife/ClipForVRChat/internal/vrclink"
)

// An owned stationary route is not a loop. Never restart it in response
// to VRChat, and never send a stop for a subsequent user-owned path.
// Accessed under App.mu. The OSC receiver releases its lock before callbacks.
type parkingHold struct {
	osc      appcore.AutoCaptureOSCConfig
	playedAt time.Time
}

func (a *App) parkingTimerLocked(osc appcore.AutoCaptureOSCConfig) context.Context {
	t := &a.timers[multiTimer]
	cfg := a.autoCaptureLiveConfig
	if t.ctx == nil || t.ctx.Err() != nil || t.progress.Phase == appcore.AutoCapturePhaseStopped ||
		cfg == nil || cfg.MultiCamera == nil || !cfg.MultiCamera.Schedule.Enabled || cfg.ScheduledCollage == nil ||
		cfg.ScheduledSpout == nil || cfg.ScheduledSpout.Mode != appcore.ScheduledSpoutDolly {
		return nil
	}
	live := cfg.AutoCapture.OSC
	if live.Host != osc.Host || live.SendPort != osc.SendPort || live.ReceivePort != osc.ReceivePort {
		return nil
	}
	return t.ctx
}

// The timer or playback can stop during the final position/flight checks.
// Transfer ownership only after checking them again under the camera lock.
func (a *App) finishParkingHold(timer context.Context, osc appcore.AutoCaptureOSCConfig, park appcore.DollySetup, verified bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	// The two playback replies and target position were confirmed before
	// sending Flying=false. A later event belongs to someone else.
	play := a.link.LastDollyPlayback()
	if !play.Playing || play.At.Before(park.ParkingSentAt) || play.At.After(park.FlyingOffSentAt) {
		return nil
	}
	a.parkingHold = &parkingHold{osc: osc, playedAt: play.At}
	if !verified || timer == nil || timer != a.parkingTimerLocked(osc) {
		return a.releaseParkingLocked("unconfirmed or canceled")
	}
	appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(a.configPath), "collage parking hold: started")
	a.emitAutoCaptureStatusLocked()
	return nil
}

func (a *App) observeParkingPlayback(e vrclink.DollyEvent) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if h := a.parkingHold; h != nil && e.At.After(h.playedAt) {
		a.parkingHold = nil
		appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(a.configPath), "collage parking hold: playback changed playing=%t", e.Playing)
		a.emitAutoCaptureStatusLocked()
	}
}

// Just one local UDP command. Serialize it with reservations so a stale
// release cannot land after the next operation has started a new route.
func (a *App) releaseParkingLocked(reason string) error {
	h := a.parkingHold
	if h == nil {
		return nil
	}
	if current := a.link.LastDollyPlayback(); !current.Playing || !current.At.Equal(h.playedAt) {
		a.parkingHold = nil
		a.emitAutoCaptureStatusLocked()
		return nil
	}
	err := appcore.SetCollagePlayback(h.osc, false)
	appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(a.configPath), "collage parking hold: release reason=%q error=%v", reason, err)
	if err != nil {
		a.emitAutoCaptureStatusLocked()
		return fmt.Errorf("カメラの退避を解除できませんでした。VRChatでDollyを停止してください。%w", err)
	}
	a.parkingHold = nil
	a.emitAutoCaptureStatusLocked()
	return nil
}

// ReleaseCameraParking leaves the schedule, Spout and anchor untouched.
func (a *App) ReleaseCameraParking() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.releaseParkingLocked("manual")
}
