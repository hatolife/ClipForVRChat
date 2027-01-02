package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
	"github.com/hatolife/ClipForVRChat/internal/collage"
)

// Resolve the camera separately from the local Dolly path. Cleanup must
// still run when AvatarBeacon samples have expired during a capture.
func (a *App) collageParkingPose(cfg appcore.Config) *appcore.CameraPoseConfig {
	view := cfg.AutoCapture.Idle.View
	if !cfg.AutoCapture.Idle.Enabled {
		view = appcore.CameraViewConfig{ID: "park", CoordinateSpace: "player_local"}
		view.Pose.Position.Y = appcore.CollageParkingY
	}
	resolved, err := a.resolveCollageViews(cfg, []appcore.CameraViewConfig{view}, []string{view.ID}, &appcore.DollySetup{})
	if err != nil {
		return nil
	}
	return &resolved[0].Pose
}

// Called with the camera reserved. Resolve the position at cleanup time so
// a player-local parking spot follows the player, even on a delayed batch.
func (a *App) collageParkingForBatch(cfg appcore.Config) func() *appcore.CameraPoseConfig {
	if cfg.AutoCapture.Capture.Mode != "stream" || (!a.collageParked.Load() && cfg.ScheduledCollage == nil) {
		return nil
	}
	return func() *appcore.CameraPoseConfig { return a.collageParkingPose(cfg) }
}

func (a *App) ParkCollageDolly(backup bool) (string, error) {
	release, done, err := a.reserveCollageJob()
	if err != nil {
		return "", err
	}
	defer done()
	defer release()
	cfg, err := a.LoadConfig()
	if err != nil {
		return "", err
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	setup, err := appcore.WriteParkingDolly(filepath.Join(dir, "ClipForVRChat", "CameraPaths"))
	if err != nil {
		return "", err
	}
	defer os.Remove(setup.Path)
	a.setCollageParkingTarget(cfg, &setup)
	err = a.configureDolly(a.captureContext(), cfg, &setup, !backup, appcore.ParkCollageDolly)
	if err == nil {
		a.collageParked.Store(true)
		a.reportCollageParking(setup)
	}
	return setup.Backup, err
}

func (a *App) CaptureTemporaryDolly(l collage.Layout, views []appcore.CameraViewConfig, nativeLocal, backup, preview, fast bool) (CollageFrame, error) {
	var frame CollageFrame
	release, done, err := a.reserveCameraJob(a.captureContext(), cameraTemporaryDolly)
	if err != nil {
		return frame, err
	}
	defer done()
	defer release()
	cfg, err := a.LoadConfig()
	if err != nil {
		return frame, err
	}
	img, delta, err := a.temporaryDollyImage(cfg, l, views, nativeLocal, !backup, fast, &frame)
	release() // The Dolly has parked. Saving the image no longer needs the camera.
	if err != nil {
		return frame, err
	}
	result, err := a.finishDollyImage(cfg, img, delta, preview)
	result.Backup = frame.Backup
	result.DollyFeedback = frame.DollyFeedback
	for _, panel := range l.Panels {
		result.Senders = append(result.Senders, panel.Sender)
	}
	return result, err
}

// Park before preview encoding, disk IO or Discord delivery. No automatic
// replay or follow job may start while a temporary capture owns the camera.
func (a *App) temporaryDollyImage(cfg appcore.Config, l collage.Layout, views []appcore.CameraViewConfig, nativeLocal, skipBackup, fast bool, frame *CollageFrame) (img *image.RGBA, delta int64, err error) {
	return a.fixedDollyImage(a.captureContext(), cfg, l, views, nativeLocal, skipBackup, fast, frame, a.keepInputs(l))
}

// Keep the original relative views outside this snapshot. A retry must use
// the same new player pose for both passes, including repeated panels.
type temporaryDollyRoutes struct {
	first, second appcore.DollySetup
	views         []appcore.CameraViewConfig
	basis         *appcore.CameraPoseConfig
}

func (r temporaryDollyRoutes) remove() {
	if r.second.Path != "" {
		os.Remove(r.second.Path)
	}
	os.Remove(r.first.Path)
}

func (a *App) temporaryRoutes(cfg appcore.Config, dir string, views []appcore.CameraViewConfig, ids []string, plan *appcore.DollyPair, nativeLocal bool) (temporaryDollyRoutes, error) {
	r := temporaryDollyRoutes{views: views}
	var err error
	if !nativeLocal {
		var snapshot appcore.DollySetup
		r.views, err = a.resolveCollageViews(cfg, views, ids, &snapshot)
		if err != nil {
			return temporaryDollyRoutes{}, err
		}
		r.basis = snapshot.Basis
	}
	r.first, err = appcore.WriteCollageDolly(dir, r.views, plan.First)
	if err != nil {
		return temporaryDollyRoutes{}, err
	}
	if len(plan.Second) > 0 {
		r.second, err = appcore.WriteCollageDolly(dir, r.views, plan.Second)
		if err != nil {
			r.remove()
			return temporaryDollyRoutes{}, err
		}
	}
	return r, nil
}

// 定期撮影にはタイマーの停止を伝え、手動プレビューの入力は更新しない。
func (a *App) fixedDollyImage(ctx context.Context, cfg appcore.Config, l collage.Layout, views []appcore.CameraViewConfig, nativeLocal, skipBackup, fast bool, frame *CollageFrame, keep func([]image.Image)) (img *image.RGBA, delta int64, err error) {
	if _, err = l.Compile(); err != nil {
		return
	}
	if _, err = appcore.ResolveSpoutHelperPath(cfg.AutoCapture.Stream.SpoutHelperPath); err != nil {
		return
	}
	ids := make([]string, len(l.Panels))
	for i, p := range l.Panels {
		ids[i] = p.View
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return
	}
	dir = filepath.Join(dir, "ClipForVRChat", "CameraPaths")
	plan := appcore.PlanFixedDolly(ids)
	paired := len(plan.Second) > 0
	routes, err := a.temporaryRoutes(cfg, dir, views, ids, plan, nativeLocal)
	if err != nil {
		return
	}
	// A schedule enabled or restarted during a shot must not inherit it.
	a.mu.Lock()
	timer := a.parkingTimerLocked(cfg.AutoCapture.OSC)
	a.mu.Unlock()
	// Keep both attempts until the separate parking route takes over.
	generated := []temporaryDollyRoutes{routes}
	defer func() {
		for _, paths := range generated {
			paths.remove()
		}
	}()
	setup := routes.first
	park, err := appcore.WriteParkingDolly(dir)
	if err != nil {
		return
	}
	defer os.Remove(park.Path)
	if err = ctx.Err(); err != nil {
		return
	}
	initial := appcore.DollyShot{Plan: plan, Temporary: true, PlayerBasis: routes.basis, ReadZoom: a.dollyZoom, Camera: a.link.CameraFeedback(cfg)}
	err = a.configureDolly(ctx, cfg, &setup, skipBackup, initial.Start)
	started := time.Now()
	frame.Backup = setup.Backup
	if err != nil && setup.Backup == "" && !skipBackup {
		return
	}
	defer func() {
		a.setCollageParkingTarget(cfg, &park)
		// A missing secondary sender does not turn off the main camera.
		// Keep its verified position even when we have no complete image.
		if canHoldDollyAfterRead(ctx, timer, img, err) {
			park.HoldInterval = time.Duration(cfg.SharedSchedule().CaptureIntervalSec) * time.Second
		}
		if parkErr := appcore.ParkCollageDolly(context.Background(), cfg.AutoCapture.OSC, &park, nil); parkErr != nil {
			err = errors.Join(err, fmt.Errorf("Dollyの退避に失敗しました: %w", parkErr))
		} else {
			a.collageParked.Store(true)
			report := a.reportCollageParking(park)
			frame.parkingNotice = report.notice
			if park.DollyHeld {
				if holdErr := a.finishParkingHold(timer, cfg.AutoCapture.OSC, park, ctx.Err() == nil && report.complete && report.notice == ""); holdErr != nil {
					err = errors.Join(err, holdErr)
				}
			}
		}
	}()
	if err != nil {
		return
	}
	// The named receiver checks the connected sender and waits for a fresh
	// frame. It does not need the global list or metadata of unrelated apps.
	standard := make([]appcore.SpoutSenderInfo, setup.Count)
	for i := range standard {
		standard[i].Name = fmt.Sprintf("VRCSender%d", i+1)
	}
	if !appcore.AssignDollyInputs(l, standard) {
		return nil, 0, fmt.Errorf("構図数とDollyの経路数が一致しません")
	}
	var discovery string
	rebased := false
	for attempt := 1; attempt <= 2; attempt++ {
		shot := initial
		shot.PlayerBasis = routes.basis
		quickRetry := rebased && fast && !paired
		shot.Views, shot.FirstPath, shot.SecondPath = routes.views, routes.first.Path, routes.second.Path
		if attempt == 2 {
			// Rewind only our generated route, without a second backup.
			if rebased {
				err = shot.ReloadAfterMove(ctx, cfg.AutoCapture.OSC, quickRetry)
			} else {
				err = appcore.ReloadCollageDolly(ctx, cfg.AutoCapture.OSC, shot.FirstPath)
			}
			if err != nil {
				return
			}
			started = time.Now()
		}
		shot.AttemptStartedAt = started
		// A refreshed fast route waits for a new, settled camera reply
		// before requesting frames. Open the pipes during that wait.
		if !quickRetry && (!paired || !fast) {
			select {
			case <-ctx.Done():
				return nil, 0, ctx.Err()
			case <-time.After(350 * time.Millisecond):
			}
		} else if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		img, delta, err = shot.Capture(ctx, cfg, l, fast, keep)
		frame.DollyFeedback = shot.Feedback
		appcore.AppendDiagnosticLog(cfg.DiagnosticLogPath, "collage receive: attempt=%d cameras=%d elapsed_ms=%d fast=%t span_ms=%d error=%v", attempt, setup.Count, time.Since(started).Milliseconds(), fast, delta, err)
		if err == nil || ctx.Err() != nil || errors.Is(err, appcore.ErrDollyUnchanged) || errors.Is(err, appcore.ErrDollyBlack) {
			return
		}
		moved := errors.Is(err, appcore.ErrDollyMoved) || errors.Is(err, appcore.ErrDollyPlayerMoved)
		if moved && (shot.Switched || attempt == 2) {
			return nil, 0, err
		}
		if attempt == 2 {
			if errors.Is(err, appcore.ErrCollagePartial) {
				return nil, 0, fmt.Errorf("Dollyの映像がそろいません（%d台必要%s）。VRChatでDollyの配信が「複数」になっているか確認してください。%w", setup.Count, discovery, err)
			}
			return nil, 0, fmt.Errorf("再撮影に失敗しました（%d台必要%s）。VRChatでSpoutをオンにし、複数視点ではDollyの配信を「複数」にしてください。詳細: %w", setup.Count, discovery, err)
		}
		if !moved {
			discovery = a.rediscoverDollyInputs(ctx, cfg, l)
			if paired && fast && !shot.Switched {
				plan.SeparateInputs = true
				appcore.AppendDiagnosticLog(cfg.DiagnosticLogPath, "collage receive: retry=separate_inputs")
			}
		} else if routes.basis != nil {
			if pauseErr := shot.WaitForPlayerPause(ctx); pauseErr != nil {
				return nil, 0, pauseErr
			}
			next, refreshErr := a.temporaryRoutes(cfg, dir, views, ids, plan, false)
			if refreshErr != nil {
				return nil, 0, refreshErr
			}
			generated = append(generated, next)
			// A player who returned to the original spot still needs a new
			// Play mark. A displacement recorded on the old Play must expire.
			if next.basis != nil && (*routes.basis != *next.basis || errors.Is(err, appcore.ErrDollyPlayerMoved)) {
				routes, rebased = next, true
				appcore.AppendDiagnosticLog(cfg.DiagnosticLogPath, "collage receive: retry=refreshed_player_basis")
			}
		}
	}
	return
}

func canHoldDollyAfterRead(ctx, timer context.Context, img *image.RGBA, err error) bool {
	if timer == nil || timer.Err() != nil || ctx.Err() != nil {
		return false
	}
	return (err == nil && img != nil) || errors.Is(err, appcore.ErrCollagePartial)
}

// Only enumerate after a failed named read, to handle alternate spelling
// (e.g. VRC Sender 1). Never overwrite a valid mapping with a partial list.
func (a *App) rediscoverDollyInputs(parent context.Context, cfg appcore.Config, l collage.Layout) string {
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	status, err := appcore.ListSpoutSenders(ctx, cfg.AutoCapture.Stream, cfg.DiagnosticLogPath)
	if err != nil {
		appcore.AppendDiagnosticLog(cfg.DiagnosticLogPath, "collage sender discovery failed: %v", err)
		return "、一覧取得失敗のため番号指定で再試行"
	}
	candidate := l
	candidate.Panels = append([]collage.Panel(nil), l.Panels...)
	if appcore.AssignDollyInputs(candidate, status.Senders) {
		copy(l.Panels, candidate.Panels)
	}
	var names []string
	for _, sender := range status.Senders {
		names = append(names, sender.Name)
	}
	return fmt.Sprintf("、検出した送信元: %v", names)
}
