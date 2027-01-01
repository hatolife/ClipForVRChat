package appcore

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"slices"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/collage"
)

type dollyZoomChange struct {
	read        func() (float64, time.Time, uint64)
	target      float64
	before      uint64
	unconfirmed bool
}

func (s *DollyShot) viewZoom(id string) float64 {
	for _, v := range s.Views {
		if v.ID == id && v.Zoom != nil {
			return *v.Zoom
		}
	}
	return userCameraZoomDefault
}

// Only sender 1 has OSC feedback. Do not make it a prerequisite for
// installations without a receiver, or assume a reply for unchanged zoom.
func (s *DollyShot) zoomChange() dollyZoomChange {
	if len(s.Plan.Second) == 0 {
		return dollyZoomChange{}
	}
	from, to := s.viewZoom(s.Plan.First[0]), s.viewZoom(s.Plan.Second[0])
	if math.Abs(from-to) <= .1 {
		return dollyZoomChange{}
	}
	if s.ReadZoom == nil {
		return dollyZoomChange{target: to, unconfirmed: true}
	}
	value, at, seq := s.ReadZoom()
	if age := time.Since(at); age < 0 || age > CollagePathDuration || !isFiniteFloat64(value) || math.Abs(value-from) > .05 {
		return dollyZoomChange{target: to, unconfirmed: true}
	}
	return dollyZoomChange{read: s.ReadZoom, target: to, before: seq}
}

// The body can reach its new position several frames before the lens.
// Wait for the new zoom and leave time to render it. A lost notification
// only uses up the bounded wait. A conflicting reply cannot be published.
func (z dollyZoomChange) settle(ctx context.Context, played time.Time, log string) error {
	if z.read == nil {
		return nil
	}
	deadline := played.Add(850 * time.Millisecond)
	var matched time.Time
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		value, at, sequence := z.read()
		now := time.Now()
		fresh := CameraReplyAfter(at, sequence, played, z.before) && !at.After(now) && isFiniteFloat64(value)
		if fresh && math.Abs(value-z.target) <= .05 {
			// Repeated identical values do not restart the render delay.
			// Check again before reading in case the lens changed during it.
			if matched.IsZero() {
				matched = at
			}
			if remaining := matched.Add(65 * time.Millisecond).Sub(now); remaining > 0 {
				if !sleepContext(ctx, remaining) {
					return ctx.Err()
				}
				continue
			}
			AppendDiagnosticLog(log, "collage zoom: target=%.2f reply_ms=%d settled_ms=%d", z.target, matched.Sub(played).Milliseconds(), now.Sub(played).Milliseconds())
			return nil
		}
		matched = time.Time{}
		if !now.Before(deadline) {
			AppendDiagnosticLog(log, "collage zoom: target=%.2f confirmed=false reply=%t", z.target, fresh)
			if fresh {
				return fmt.Errorf("後半のズームが指定と異なります（指定 %.2f、応答 %.2f）。Dollyの複数配信を確認してください", z.target, value)
			}
			return nil
		}
		if !sleepContext(ctx, min(8*time.Millisecond, deadline.Sub(now))) {
			return ctx.Err()
		}
	}
}

const (
	fastDollyStop   = 60 * time.Millisecond
	fastDollyImport = 110 * time.Millisecond
	fastDollySettle = 170 * time.Millisecond
)

// Split the shot into two stationary routes. A four-point moving path can
// turn its outer points into anchors in VRChat, losing both intended holds.
// Keep both receiver sets running while switching only the active route.
func switchDollyPass(ctx context.Context, cfg Config, path string, fast bool, zoom dollyZoomChange) (time.Time, error) {
	var err error
	wait := 200 * time.Millisecond
	if fast {
		err = reloadDolly(ctx, cfg.AutoCapture.OSC, path, fastDollyStop, fastDollyImport, nil)
		wait = fastDollySettle
	} else {
		err = ReloadCollageDolly(ctx, cfg.AutoCapture.OSC, path)
	}
	if err != nil {
		return time.Time{}, err
	}
	// Even a newly received frame can be from the old sender immediately
	// after Play. Wait for the new cameras to render before requesting it.
	played := time.Now()
	if !sleepContext(ctx, wait) {
		return played, ctx.Err()
	}
	return played, zoom.settle(ctx, played, cfg.DiagnosticLogPath)
}

var ErrDollyUnchanged = errors.New("再読込後も前半と後半の映像を区別できません。構図とDollyの複数配信を確認し、似た構図では高速撮影をオフにしてください")
var ErrDollyMoved = errors.New("撮影中にカメラ本体が指定位置から動きました。移動や方向転換を止めて、もう一度撮影してください")

// From a distant parking position the first sender can still be travelling
// when the other senders are ready. Wait only on evidence from this play.
// The common case (already there, no reply, or local path) costs no delay.
// Wait before requesting any frames so all panels keep the same time window.
func (s *DollyShot) waitMain(ctx context.Context, id string, played time.Time, log string) error {
	if err := s.checkPlayer(log, "before_read"); err != nil {
		return err
	}
	if played.IsZero() || (s.Camera.Pose == nil && !s.rebased) {
		return ctx.Err()
	}
	for _, v := range s.Views {
		if v.ID == id && v.CoordinateSpace == "world" {
			move := cameraMove{pose: v.Pose, sent: played}
			if played.Equal(s.FirstPlayedAt) {
				move.before, move.requireReply = s.firstBefore, s.rebased
			}
			if err := s.Camera.waitDollyPosition(ctx, move, s.AttemptStartedAt, log); err != nil {
				return err
			}
			return s.checkPlayer(log, "arrival")
		}
	}
	return ctx.Err()
}

func (f CameraFeedback) waitDollyPosition(ctx context.Context, move cameraMove, replayed time.Time, log string) error {
	// A retry must not forget a known displacement on the first attempt.
	// Start only its timeout over, not the window of acceptable evidence.
	started := move.sent
	if replayed.After(started) {
		started = replayed
	}
	deadline := started.Add(dollyArrivalTimeout)
	// A regenerated route must prove arrival, even when the first
	// available position is from just before this Play.
	waited, settled := move.requireReply, false
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if got, ok := f.positionAfter(move); ok {
			gap := cameraDistance(got, move.pose.Position)
			if gap <= .05 {
				if !waited {
					return nil
				}
				if settled {
					diagAutoCapture(log, "collage arrival: error_m=%.3f elapsed_ms=%d", gap, time.Since(started).Milliseconds())
					return nil
				}
				// Recheck after the render delay. A single matching sample
				// can be followed by another frame of motion.
				if !sleepContext(ctx, 65*time.Millisecond) {
					return ctx.Err()
				}
				settled = true
				continue
			}
			if !waited {
				diagAutoCapture(log, "collage moving: error_m=%.3f", gap)
				waited = true
			}
		} else if !waited {
			return nil
		}
		settled = false
		left := time.Until(deadline)
		if left <= 0 {
			return ErrDollyMoved
		}
		if !sleepContext(ctx, min(left, 12*time.Millisecond)) {
			return ctx.Err()
		}
	}
}

// A head turn can displace the main camera even after the requested zoom
// has arrived. Only fresh world-space positions are directly comparable.
func (s *DollyShot) watchMain(id string, log string) func() bool {
	if s.Camera.Pose == nil {
		return nil
	}
	for _, v := range s.Views {
		if v.ID != id || v.CoordinateSpace != "world" {
			continue
		}
		move := s.Camera.beginMove(v.Pose)
		if id == s.Plan.First[0] && !s.FirstPlayedAt.IsZero() {
			move.sent, move.before = s.FirstPlayedAt, s.firstBefore
		}
		// VRChat may send nothing on a reload at the same wrong position.
		// Only an actual matching reply can clear a known displacement.
		moved := false
		return func() bool {
			if at, ok := s.Camera.positionAfter(move); ok {
				dist := cameraDistance(at, move.pose.Position)
				if dist > .05 && !moved {
					AppendDiagnosticLog(log, "collage receive: camera_moved error_m=%.3f", dist)
				}
				moved = dist > .05
			}
			return moved
		}
	}
	return nil
}

// A new view can arrive before the main camera has reached its requested
// zoom. Without a usable starting reply, use one main image only as a
// probe. Request all final images together once the route has settled.
func (p *DollyPair) readNext(ctx context.Context, l collage.Layout, first, second passInput, images []image.Image, lastFirst int64) ([]image.Image, int64, int64, error) {
	main := slices.Index(p.slots, 4)
	if !p.unconfirmedZoom || main < 0 {
		return p.spare.readSecond(first, second, lastFirst)
	}
	started := time.Now()
	probe, start, end, err := second.readFrames(l.Panels[main].Sender)
	if err != nil {
		return nil, 0, 0, err
	}
	// A slow receiver can first see a change while the lens is still
	// moving. Count the render delay from that observation, never from
	// the request. A stale or black probe needs the full feedback window.
	wait := 680*time.Millisecond - time.Since(started)
	if start > lastFirst && probe[0] != nil && !sameDollyFrame(images[0], probe[0]) {
		wait = min(wait, 340*time.Millisecond)
	}
	if !sleepContext(ctx, wait) || ctx.Err() != nil {
		return nil, 0, 0, ctx.Err()
	}
	next, a, b, err := p.spare.readSecond(first, second, max(lastFirst, end))
	if err == nil && a <= end {
		err = ErrDollyUnchanged
	}
	return next, a, b, err
}

// Only compare changed views against the previous view on the same sender.
// Repeated panels intentionally share a single frame.
func (p *DollyPair) retryReason(first, second []image.Image, lastFirst, firstSecond int64) string {
	if firstSecond <= lastFirst {
		return "timestamp"
	}
	if p.mainMoved != nil && p.mainMoved() {
		return "camera_moved"
	}
	var original [4]image.Image
	for i, slot := range p.slots {
		if slot < 4 {
			original[slot] = first[i]
			continue
		}
		if sameDollyFrame(original[slot-4], second[i]) {
			return fmt.Sprintf("unchanged_sender_%d", slot%4+1)
		}
	}
	return ""
}

// A fresh Spout frame can still show the same camera angle. Sample a grid
// and tolerate localized motion and small rendering noise in static scenes.
func sameDollyFrame(a, b image.Image) bool {
	return dollyFrameWithin(a, b, 12, 2)
}

func dollyFrameWithin(a, b image.Image, channelDelta uint32, maxChangedPercent int) bool {
	// A confirmed blackout is a status, never a frame for comparison or output.
	if a == nil || b == nil {
		return false
	}
	r := a.Bounds()
	if r != b.Bounds() || r.Dx() < 64 || r.Dy() < 36 {
		return false
	}
	changed := 0
	for y := 0; y < 36; y++ {
		for x := 0; x < 64; x++ {
			px, py := r.Min.X+(2*x+1)*r.Dx()/128, r.Min.Y+(2*y+1)*r.Dy()/72
			ar, ag, ab, _ := a.At(px, py).RGBA()
			br, bg, bb, _ := b.At(px, py).RGBA()
			if max(ar, br)-min(ar, br) > channelDelta*257 || max(ag, bg)-min(ag, bg) > channelDelta*257 || max(ab, bb)-min(ab, bb) > channelDelta*257 {
				changed++
				if changed*100 > 64*36*maxChangedPercent {
					return false
				}
			}
		}
	}
	return true
}
