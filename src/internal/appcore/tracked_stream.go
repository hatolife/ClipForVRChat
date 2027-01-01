package appcore

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"
)

// LookAtMe controls rotation. A change in yaw/pitch is expected and must
// never be used to decide that the camera has moved off its mark.
func (r *AutoCaptureRunner) trackedPositionError(view CameraViewConfig) (float64, bool) {
	got, ok := r.Feedback.positionAfter(r.lastMove)
	if !ok {
		return 0, false
	}
	target := r.lastMove.pose.Position
	if view.CoordinateSpace == "player_local" && r.Config.AutoCapture.PlayerLocal.BasisSource == PlayerLocalBasisSourceAvatarOSC && r.Feedback.Head != nil {
		if head, fresh := r.Feedback.Head(); fresh {
			target = TransformPlayerLocalPose(head, view.Pose).Position
		}
	}
	return cameraDistance(got, target), true
}

// A dark preview is a reason to wait for another render, not grounds to
// reject night scenes, change exposure or switch off tracking.
func trackedPreviewDark(s *SpoutFrameStats) bool {
	return s != nil && s.Samples > 0 && s.Mean >= 0 && s.Mean < 4 &&
		s.NearBlackRatio >= .95 && s.TransparentRatio < .01
}

// Move along the line to the tracked subject. This is a trial for this
// frame only. Never write the alternate pose into the user's saved views.
func (r *AutoCaptureRunner) closerTrackedView(view CameraViewConfig) (CameraViewConfig, float64, bool) {
	var target CameraVector3Config
	if view.CoordinateSpace == "world" {
		if r.Feedback.Head == nil {
			return view, 0, false
		}
		head, ok := r.Feedback.Head()
		if !ok {
			return view, 0, false
		}
		target = head.Position
	} else {
		local := r.Config.AutoCapture.PlayerLocal
		if view.CoordinateSpace != "player_local" || !local.Calibrated {
			return view, 0, false
		}
		// A saved origin may be at the feet. Prefer the subject's current
		// head if we can express it in the same coordinate system.
		if local.BasisSource == "manual" && r.Feedback.Head != nil {
			if head, ok := r.Feedback.Head(); ok {
				target = InverseTransformPlayerLocalPose(local.BasisPose, head).Position
			}
		}
	}
	p := &view.Pose.Position
	d := cameraDistance(*p, target)
	if !isFiniteFloat64(d) || d < 0.8 || d > 5 {
		return view, 0, false
	}
	step := math.Min(0.4, d*0.25)
	p.X += (target.X - p.X) * step / d
	p.Y += (target.Y - p.Y) * step / d
	p.Z += (target.Z - p.Z) * step / d
	return view, step, true
}

func usableTrackingTrial(s *SpoutFrameStats) bool {
	return s != nil && s.Samples > 0 && s.Mean >= 8 && s.Stddev >= 3 &&
		s.NearBlackRatio < .85 && s.NearWhiteRatio < .95 && s.TransparentRatio < .01
}

// A sender without a frame counter can copy the same texture successfully
// twice before it has rendered the camera move. The SDK buffer drain alone
// cannot tell those copies apart. Keep this reference local to a batch.
func unnumberedStreamStats(frame spoutCaptureSessionResponse) *SpoutFrameStats {
	if !frame.OK || frame.Frame > 0 || frame.FrameStats == nil || frame.FrameStats.Samples <= 0 {
		return nil
	}
	return frame.FrameStats
}

const streamRepeatWindow = 320 * time.Millisecond

// A matching sample is a hint to wait, never proof of an invalid image.
// Stop on a change, a numbered frame, or the end of the post-move window.
// Warmup does not allocate a capture index or a frame of session storage.
func (r *AutoCaptureRunner) streamPreview(ctx context.Context, session autoCaptureSpoutSession, id string, previous *SpoutFrameStats) *SpoutFrameStats {
	warmer, ok := session.(autoCaptureSpoutSessionWarmer)
	if !ok {
		return nil
	}
	deadline := r.lastMove.sent.Add(streamRepeatWindow)
	for attempt := 0; ctx.Err() == nil; attempt++ {
		frame, err := warmer.Warmup()
		if err != nil && !errors.Is(err, errSpoutSessionWarmupUnsupported) {
			diagAutoCapture(r.Config.DiagnosticLogPath, "stream preview unavailable: view_id=%q err=%v", id, err)
		}
		if err != nil || !frame.OK {
			return nil
		}
		current := unnumberedStreamStats(frame)
		remaining := time.Until(deadline)
		if previous == nil || current == nil || *previous != *current || remaining <= 0 {
			return frame.FrameStats
		}
		if attempt == 0 {
			diagAutoCapture(r.Config.DiagnosticLogPath, "stream repeated preview: view_id=%q mean=%.3f", id, current.Mean)
		}
		if !sleepContext(ctx, min(30*time.Millisecond, remaining)) {
			return nil
		}
		if !time.Now().Before(deadline) {
			return frame.FrameStats
		}
	}
	return nil
}

func (r *AutoCaptureRunner) settleStreamView(ctx context.Context, client oscClient, session autoCaptureSpoutSession, view *CameraViewConfig, settle time.Duration, tracking bool, previous *SpoutFrameStats) error {
	if r.Config.AutoCapture.Capture.PreplacedLocalAnchorEnabled() {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !tracking && (previous == nil || time.Since(r.lastMove.sent) >= streamRepeatWindow) {
		return nil
	}
	logPath := r.Config.DiagnosticLogPath
	preview := func() *SpoutFrameStats {
		return r.streamPreview(ctx, session, view.ID, nil)
	}
	first := r.streamPreview(ctx, session, view.ID, previous)
	if !tracking {
		return ctx.Err()
	}
	dark := trackedPreviewDark(first)
	if dark {
		diagAutoCapture(logPath, "tracking dark preview: view_id=%q mean=%.3f near_black=%.3f", view.ID, first.Mean, first.NearBlackRatio)
		if !sleepContext(ctx, 100*time.Millisecond) {
			return ctx.Err()
		}
	}
	move := func(v CameraViewConfig) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := r.applyCameraViewAndOptions(client, v); err != nil {
			return err
		}
		if !sleepContext(ctx, max(settle, 100*time.Millisecond)) {
			return ctx.Err()
		}
		return nil
	}
	delta, observed := r.trackedPositionError(*view)
	if err := ctx.Err(); err != nil {
		return err
	}
	if observed && delta > 0.75 {
		diagAutoCapture(logPath, "tracking position retry: view_id=%q error_m=%.3f", view.ID, delta)
		if err := move(*view); err != nil {
			return err
		}
		// A displaced camera might have shown a bright area next to a
		// blocked target. Re-evaluate the actual destination either way.
		current := r.streamPreview(ctx, session, view.ID, first)
		dark = trackedPreviewDark(current)
		delta, observed = r.trackedPositionError(*view)
		diagAutoCapture(logPath, "tracking position recheck: view_id=%q observed=%t error_m=%.3f", view.ID, observed, delta)
		if observed && delta > 1.5 {
			return trackingPositionError(delta)
		}
		if dark {
			if !sleepContext(ctx, 100*time.Millisecond) {
				return ctx.Err()
			}
			if !observed && trackedPreviewDark(preview()) {
				return fmt.Errorf("追尾中の再移動後も映像が暗く、カメラの位置を確認できません")
			}
		}
	}
	// Only try a closer view for persistent near-black, measured positions.
	// Require two clear previews and a matching pose before adopting it.
	if !dark || !observed || delta > .25 {
		return ctx.Err()
	}
	blocked := preview()
	if !trackedPreviewDark(blocked) {
		return ctx.Err()
	}
	trial, step, ok := r.closerTrackedView(*view)
	if !ok {
		return ctx.Err()
	}
	if err := move(trial); err != nil {
		return err
	}
	trialPreview := r.streamPreview(ctx, session, view.ID, blocked)
	clear := usableTrackingTrial(trialPreview) && sleepContext(ctx, 35*time.Millisecond) && usableTrackingTrial(preview())
	delta, observed = r.trackedPositionError(trial)
	if clear && observed && delta < step*.65 {
		diagAutoCapture(logPath, "tracking closer view: view_id=%q step_m=%.3f error_m=%.3f", view.ID, step, delta)
		*view = trial
		return ctx.Err()
	}
	diagAutoCapture(logPath, "tracking closer view rejected: view_id=%q clear=%t observed=%t error_m=%.3f", view.ID, clear, observed, delta)
	if err := move(*view); err != nil {
		return err
	}
	if trialPreview != nil && *trialPreview != *blocked {
		r.streamPreview(ctx, session, view.ID, trialPreview)
	}
	if d, ok := r.trackedPositionError(*view); ok && d > 1.5 {
		return trackingPositionError(d)
	}
	return ctx.Err()
}

type trackingPositionError float64

func (delta trackingPositionError) Error() string {
	return fmt.Sprintf("追尾中のカメラが再移動後も指定位置から%.2f m離れています。基準位置とカメラまでの距離を確認してください", float64(delta))
}
