package appcore

import (
	"context"
	"errors"
	"math"
	"time"
)

// A stationary path has no LookAtMe switch. Resolve its orientation against
// the subject at shot time without moving either camera position.
func (r *AutoCaptureRunner) recoveryView(v CameraViewConfig, tracking bool) (CameraViewConfig, error) {
	pose, err := r.resolveCameraView(v)
	if err != nil {
		return v, err
	}
	if tracking {
		head, ok := r.recoveryHead()
		if !ok {
			return v, errStreamStuck
		}
		x, y, z := head.X-pose.Position.X, head.Y-pose.Position.Y, head.Z-pose.Position.Z
		if math.Hypot(x, z) > .0001 {
			pose.Rotation.Y = math.Atan2(x, z) * 180 / math.Pi
		}
		if cameraDistance(head, pose.Position) > .0001 {
			pose.Rotation.X = math.Atan2(-y, math.Hypot(x, z)) * 180 / math.Pi
		}
	}
	if level := r.Config.AutoCapture.Capture.AutoLevelRollBeforeShot; level == nil || *level {
		pose.Rotation.Z = 0
	}
	v.Pose, v.CoordinateSpace = pose, "world"
	return v, nil
}

func rotationGap(a, b CameraVector3Config) float64 {
	return max(math.Abs(math.Remainder(a.X-b.X, 360)), math.Abs(math.Remainder(a.Y-b.Y, 360)), math.Abs(math.Remainder(a.Z-b.Z, 360)))
}

func (f CameraFeedback) streamArrival(move cameraMove) (float64, float64, bool) {
	got, at, seq := f.Pose()
	distance, angle := cameraDistance(got.Position, move.pose.Position), rotationGap(got.Rotation, move.pose.Rotation)
	fresh := CameraReplyAfter(at, seq, move.sent, move.before) && !at.After(time.Now())
	return distance, angle, fresh && distance <= .05 && angle <= 1.5
}

const streamRenderDelay = 90 * time.Millisecond

var errStreamArrivalTimeout = errors.New("VRChatから指定したカメラ位置と向きの応答がありませんでした")

// Require positive feedback for each replacement, including the first.
// VRChat stops repeating Pose at rest. The freshness threshold for Pose
// can precede playback during restoration, but never for a shot.
func (f CameraFeedback) waitStreamArrival(ctx context.Context, move cameraMove, playStart time.Time, log string) error {
	deadline := playStart.Add(3 * time.Second)
	var near time.Time
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		// A delayed notification for the previous stop may cross the next
		// start. Never accept a position during that transition.
		stopped := f.DollyStoppedSince(playStart)
		if stopped && time.Since(playStart) > 450*time.Millisecond {
			return errors.New("移動中にDollyの再生が停止しました")
		}
		distance, angle, arrived := f.streamArrival(move)
		if !stopped && arrived {
			if near.IsZero() {
				near = time.Now()
			}
			if time.Since(near) >= streamRenderDelay {
				diagAutoCapture(log, "stream recovery arrival: error_m=%.4f angle_deg=%.2f elapsed_ms=%d", distance, angle, time.Since(playStart).Milliseconds())
				return nil
			}
		} else {
			near = time.Time{}
		}
		if time.Now().After(deadline) {
			diagAutoCapture(log, "stream recovery timeout: error_m=%.4f angle_deg=%.2f", distance, angle)
			return errStreamArrivalTimeout
		}
		if !sleepContext(ctx, 12*time.Millisecond) {
			return ctx.Err()
		}
	}
}

func (r *AutoCaptureRunner) stopRecovery(c oscClient) error {
	started := time.Now()
	if err := c.sendBool("/dolly/Play", false); err != nil {
		return err
	}
	// A first OSC reply can precede VRChat's update by several frames.
	// Do not import the next path during that window.
	confirm := r.Feedback.DollyStopConfirmedSince
	if confirm == nil {
		confirm = r.Feedback.DollyStoppedSince
	}
	for time.Since(started) < 500*time.Millisecond {
		if confirm(started) {
			return nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	if r.Feedback.DollyStoppedSince(started) && r.StreamRecovery != nil && r.StreamRecovery.Idle != nil && r.StreamRecovery.Idle(context.Background()) {
		return nil
	}
	return errors.New("Dollyの停止を確認できませんでした")
}

func (r *AutoCaptureRunner) atStreamPose(ctx context.Context, c oscClient, path string, pose CameraPoseConfig, shot func(cameraMove) error) (err error) {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// A parking pose can arrive as soon as Import is processed, with
	// no second OSC sample when Play starts at that same point.
	var move cameraMove
	if shot == nil {
		move = r.Feedback.beginMove(pose)
	}
	if err = c.sendString("/dolly/Import", path); err != nil {
		return err
	}
	if !sleepContext(ctx, 220*time.Millisecond) {
		return ctx.Err()
	}
	if shot != nil {
		move = r.Feedback.beginMove(pose)
	}
	playStart := time.Now()
	if err = c.sendBool("/dolly/Play", true); err != nil {
		return err
	}
	defer func() {
		if stopErr := r.stopRecovery(c); stopErr != nil {
			err = errors.Join(err, stopErr)
		}
	}()
	if err = r.Feedback.waitStreamArrival(ctx, move, playStart, r.Config.DiagnosticLogPath); err != nil {
		return err
	}
	if shot != nil {
		return shot(move)
	}
	return nil
}

// Cleanup uses its own bounded context, including after a cancelled delay.
// Restore the exact exported path even when the body has a separate idle pose.
func (r *AutoCaptureRunner) restoreStreamPark(c oscClient, dir, backup string, park CameraPoseConfig) error {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	cfg := r.Config.AutoCapture
	if !r.StreamRecovery.Idle(ctx) {
		return errors.New("Dollyの停止を確認できず、退避経路の再読込を中止しました")
	}
	var target *CameraPoseConfig
	if cfg.Restore.Enabled {
		target = mergeUserCameraRestoreState(cfg.Restore).Pose
	}
	if cfg.Idle.Enabled {
		if p, err := r.resolveCameraView(cfg.Idle.View); err == nil {
			target = &p
		} else {
			target = nil
		}
	}
	if target == nil {
		return r.atStreamPose(ctx, c, backup, park, nil)
	}
	v := CameraViewConfig{ID: "return", CoordinateSpace: "world", Pose: *target}
	route, err := WriteCollageDolly(dir, []CameraViewConfig{v}, []string{v.ID, v.ID})
	if err == nil {
		err = r.atStreamPose(ctx, c, route.Path, v.Pose, nil)
	}
	reload := c.sendString("/dolly/Import", backup)
	if reload == nil {
		time.Sleep(300 * time.Millisecond)
	}
	return errors.Join(err, reload)
}
