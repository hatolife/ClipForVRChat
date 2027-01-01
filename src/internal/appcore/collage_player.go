package appcore

import (
	"context"
	"errors"
	"time"
)

const (
	dollyArrivalTimeout = 2200 * time.Millisecond
	// Allow normal head sway, but do not publish a portrait aimed at a
	// previous standing position just because the camera reached that spot.
	maxDollyPlayerShift = .25
)

var ErrDollyPlayerMoved = errors.New("撮影中にプレイヤーが構図の基準位置から移動しました。少し立ち止まって、もう一度撮影してください")

func (s *DollyShot) playerShift() float64 {
	if s.PlayerBasis == nil || s.Camera.Head == nil {
		return 0
	}
	head, ok := s.Camera.Head()
	// A missing update alone does not invalidate the last known pose.
	if !ok {
		return 0
	}
	return cameraDistance(head.Position, s.PlayerBasis.Position)
}

func (s *DollyShot) checkPlayer(log, stage string) error {
	shift := s.playerShift()
	if s.shiftAtPlay > maxDollyPlayerShift {
		shift, stage = s.shiftAtPlay, "play"
	}
	if shift > maxDollyPlayerShift {
		AppendDiagnosticLog(log, "collage receive: player_moved stage=%s shift_m=%.3f", stage, shift)
		return ErrDollyPlayerMoved
	}
	return nil
}

// WaitForPlayerPause uses only the time left over from the first camera
// arrival check. Never block an ordinary shot or extend the retry deadline.
func (s *DollyShot) WaitForPlayerPause(ctx context.Context) error {
	if s.PlayerBasis == nil || s.Camera.Head == nil {
		return ctx.Err()
	}
	deadline := s.AttemptStartedAt.Add(dollyArrivalTimeout)
	var anchor CameraVector3Config
	var since time.Time
	for time.Now().Before(deadline) {
		if err := ctx.Err(); err != nil {
			return err
		}
		head, ok := s.Camera.Head()
		if !ok {
			return ctx.Err()
		}
		now := time.Now()
		if since.IsZero() || cameraDistance(anchor, head.Position) > .05 {
			anchor, since = head.Position, now
		} else if now.Sub(since) >= 200*time.Millisecond {
			return nil
		}
		if !sleepContext(ctx, min(25*time.Millisecond, time.Until(deadline))) {
			return ctx.Err()
		}
	}
	return ctx.Err()
}
