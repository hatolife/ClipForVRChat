package appcore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// StreamRecovery is supplied only for an ordinary multi-view Stream batch.
// A successful export and an exact parked route are required for any import.
type StreamRecovery struct {
	Idle        func(context.Context) bool
	Listen      func() (<-chan string, func())
	OnRecovered func()
	Archive     *StreamParkArchive
}

var errStreamStuck = errors.New("カメラの移動を確認できず、保存・投稿を見送りました。VRChatでStreamカメラの操作パネルを開いたままにしてください。")

// Keep confirmed tracking errors separate from image-based guesses. A miss
// after a retry is eligible only after parking and a new verified export.
// No transport, sender, or output error is a reason to replace a path.
func (r *AutoCaptureRunner) streamRetryReason(pending []pendingSpoutSessionShot, observed, allowLayout bool) string {
	ac := r.Config.AutoCapture
	if r.StreamRecovery == nil || ac.Capture.Mode != "stream" || len(pending) < 2 || r.Config.ScheduledCollage != nil || r.Config.ScheduledSpout != nil || ac.Capture.PreplacedLocalAnchorEnabled() {
		return ""
	}
	missed, wideMatch := false, false
	frames, different := 0, 0
	for _, item := range pending {
		if _, offTarget := item.captureErr.(trackingPositionError); offTarget && item.outputPath != "" && r.CollageParkingPose != nil {
			missed = true
			continue
		}
		frames++
		if item.captureErr != nil || item.sessionIndex != frames || !item.primarySender {
			return ""
		}
		if frames > 1 {
			if item.sameAsFirst || (allowLayout && item.stableLayout) {
				wideMatch = wideMatch || item.wideFromFirst
			} else {
				different++
			}
		}
	}
	if missed {
		if frames > 0 || ac.Stream.SpoutAutoSelect || strings.EqualFold(ac.Stream.SpoutSenderName, "VRCSender1") {
			return "position"
		}
		return ""
	}
	if different == 0 && (!observed || allowLayout) {
		return "image"
	}
	// After parking, motion in one frame can hide a stuck Stream camera.
	// Require at least three matching frames, including a requested jump of
	// 1 m or more, and no confirmed arrival. Export and verify the inactive
	// parking path before replacing anything, exactly as for a full repeat.
	if ac.Schedule.Enabled && r.CollageParkingPose != nil && allowLayout && wideMatch && frames >= 4 && different == 1 {
		return "partial_repeat"
	}
	return ""
}

// A world export of WriteParkingDolly has two coincident points just below
// the player, with VRChat renumbering them 0 and 1. Never substitute a user's
// path, even when an export is available or the last capture used Dolly.
func streamParkingPath(data []byte, head CameraVector3Config) (CameraPoseConfig, bool) {
	type point struct {
		dollyPoint
		Hue, Saturation, Lightness, LookAtMeXOffset, LookAtMeYOffset float64
	}
	var points []point
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&points) != nil || len(points) != 2 {
		return CameraPoseConfig{}, false
	}
	p, q := points[0], points[1]
	if p.Index != 0 || q.Index != 1 {
		return CameraPoseConfig{}, false
	}
	q.Index = 0
	pose := CameraPoseConfig{Position: CameraVector3Config(p.Position), Rotation: CameraVector3Config(p.Rotation)}
	d := pose.Position
	return pose, p == q && !p.IsLocal && p.PathIndex == 0 && p.Duration == CollagePathDuration.Seconds() && p.Speed == 3 &&
		p.Hue == 120 && p.Saturation == 100 && p.Lightness == 50 && p.LookAtMeXOffset == 0 && p.LookAtMeYOffset == 0 &&
		p.Zoom == userCameraZoomDefault && p.Exposure == userCameraExposureDefault && p.FocalDistance == 1.5 && p.Aperture == 15 &&
		math.Abs(math.Remainder(p.Rotation.X, 360)) < .01 && math.Abs(math.Remainder(p.Rotation.Z, 360)) < .01 &&
		math.Abs(d.Y-head.Y-CollageParkingY) < 3 && math.Hypot(d.X-head.X, d.Z-head.Z) < 8
}

func (r *AutoCaptureRunner) recoveryHead() (CameraVector3Config, bool) {
	if r.Feedback.Head != nil {
		if h, ok := r.Feedback.Head(); ok {
			return h.Position, true
		}
	}
	local := r.Config.AutoCapture.PlayerLocal
	return local.BasisPose.Position, local.BasisSource == PlayerLocalBasisSourceAvatarOSC && local.Calibrated
}

// Inspect an export before touching playback. The immutable session copy
// is used for restoration, not the OSC-supplied filename.
func (r *AutoCaptureRunner) exportParkedStream(ctx context.Context, c oscClient, dir string) (string, CameraPoseConfig, error) {
	recovery := r.StreamRecovery
	var none CameraPoseConfig
	head, ok := r.recoveryHead()
	if !ok || !strings.EqualFold(c.host, "localhost") && c.host != "127.0.0.1" || recovery == nil || recovery.Idle == nil || recovery.Listen == nil ||
		r.Feedback.Pose == nil || r.Feedback.DollyStoppedSince == nil {
		return "", none, errStreamStuck
	}
	if !recovery.Idle(ctx) {
		return "", none, fmt.Errorf("Spout配信とDollyの停止を確認できません。%w", errStreamStuck)
	}
	replies, release := recovery.Listen()
	if replies == nil {
		return "", none, fmt.Errorf("Dollyの書き出しを開始できません。%w", errStreamStuck)
	}
	defer release()
	start := time.Now()
	check := recovery.Archive.beforeExport(start)
	if err := c.send("/dolly/Export", ",", func(b []byte) []byte { return b }); err != nil {
		return "", none, err
	}
	select {
	case <-ctx.Done():
		return "", none, ctx.Err()
	case <-time.After(1500 * time.Millisecond):
		return "", none, fmt.Errorf("Dollyの書き出し応答がありません。%w", errStreamStuck)
	case path := <-replies:
		setup := DollySetup{Path: filepath.Join(dir, "park.json")}
		if backupDollySince(path, &setup, start) != nil {
			return "", none, fmt.Errorf("Dollyの書き出しファイルを確認できません。%w", errStreamStuck)
		}
		data, err := os.ReadFile(setup.Backup)
		pose, valid := streamParkingPath(data, head)
		if err != nil || !valid {
			return "", none, fmt.Errorf("退避用の経路を確認できず、現在の経路を維持しました。%w", errStreamStuck)
		}
		if !recovery.Idle(ctx) {
			return "", none, fmt.Errorf("書き出し後にDollyの停止を確認できません。%w", errStreamStuck)
		}
		recovery.Archive.keepBackup(check, path, data)
		return setup.Backup, pose, nil
	}
}

// A stuck batch is still entirely in the helper's memory. Discard it before
// starting a fresh session so that no failed frame can reach output, history,
// similarity comparisons or uploads. Each replacement still uses sender 1.
func (r *AutoCaptureRunner) recaptureStream(ctx context.Context, c oscClient, dir string, session autoCaptureSpoutSession, pending []pendingSpoutSessionShot, allowLayout bool) (err error) {
	log := r.Config.DiagnosticLogPath
	backup, park, err := r.exportParkedStream(ctx, c, dir)
	if err != nil {
		return err
	}
	if err = errors.Join(prepareParkingMotion(c), c.sendBool("/usercamera/Flying", false)); err != nil {
		return err
	}
	r.keepCameraFlying = false
	defer func() {
		restore := r.restoreStreamPark(c, dir, backup, park)
		diagAutoCapture(log, "stream recovery restore: ok=%t", restore == nil)
		if restore != nil {
			err = errors.Join(err, fmt.Errorf("カメラの退避に失敗しました。%w", restore))
		}
	}()
	ac := r.Config.AutoCapture
	state := ac.Restore.Snapshot
	tracking := state.LookAtMe != nil && *state.LookAtMe
	changed, retried := false, false
	for i := 0; i < len(pending); {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		item := &pending[i]
		if item.view.LookAtMe != nil {
			tracking = *item.view.LookAtMe
		}
		v, resolveErr := r.recoveryView(item.view, tracking)
		if resolveErr != nil {
			return resolveErr
		}
		inheritStreamLens(&v, &state)
		route, writeErr := WriteCollageDolly(dir, []CameraViewConfig{v}, []string{v.ID, v.ID})
		if writeErr != nil {
			return writeErr
		}
		sendCameraMasks(c, v)
		err = r.atStreamPose(ctx, c, route.Path, v.Pose, func(move cameraMove) error {
			settle := ac.Capture.SettleDelayMS
			if v.SettleDelayMS > 0 {
				settle = v.SettleDelayMS
			}
			// The arrival check includes the initial stable render interval.
			if !sleepContext(ctx, max(0, time.Duration(settle)*time.Millisecond-streamRenderDelay)) || !r.waitCaptureDelay(ctx, v, item.name) || ctx.Err() != nil {
				return ctx.Err()
			}
			if _, _, arrived := r.Feedback.streamArrival(move); !arrived || r.Feedback.DollyStoppedSince(move.sent) {
				return errors.New("撮影の直前にカメラの位置または再生状態が変わりました")
			}
			frame, e := session.Capture()
			if e != nil {
				return e
			}
			if !frame.OK || frame.Index != i+1 || !strings.EqualFold(frame.SenderName, "VRCSender1") || r.Feedback.DollyStoppedSince(move.sent) {
				return errors.New("再撮影の映像を確認できませんでした")
			}
			if r.OnSpoutFrame != nil {
				r.OnSpoutFrame()
			}
			changed = changed || i > 0 && !frame.SameAsFirst && !(allowLayout && frame.StableLayout)
			item.captureErr = nil
			item.sessionIndex = frame.Index
			item.outputConfig = r.Config.AutoCapture
			diagAutoCapture(log, "stream recovery shot: index=%d tracking=%t same_as_first=%t", i+1, tracking, frame.SameAsFirst)
			return nil
		})
		// Only the unwrapped timeout precedes Capture and a confirmed stop.
		// Re-resolve this view once per batch. Never repeat a recorded frame.
		if err == errStreamArrivalTimeout && !retried && ctx.Err() == nil && r.StreamRecovery.Idle(ctx) {
			retried = true
			diagAutoCapture(log, "stream recovery retry: index=%d", i+1)
			continue
		}
		if err != nil {
			return fmt.Errorf("構図%dを再撮影できませんでした。%w", i+1, err)
		}
		i++
	}
	if !changed {
		return errors.New("カメラの移動後も映像が切り替わらず、保存・投稿を見送りました。Spoutの送信元を確認してください")
	}
	return nil
}

// A path always has concrete lens values. Carry over omitted per-view
// settings just as the direct controls do.
func inheritStreamLens(v *CameraViewConfig, state *AutoCaptureUserCameraState) {
	overlayFloatState(&state.Zoom, v.Zoom)
	overlayFloatState(&state.Exposure, v.Exposure)
	overlayFloatState(&state.FocalDistance, v.FocalDistance)
	overlayFloatState(&state.Aperture, v.Aperture)
	v.Zoom, v.Exposure = state.Zoom, state.Exposure
	v.FocalDistance, v.Aperture = state.FocalDistance, state.Aperture
}
