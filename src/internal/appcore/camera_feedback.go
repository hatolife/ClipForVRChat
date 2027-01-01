package appcore

import (
	"math"
	"time"
)

// CameraFeedback is read only while the app owns the camera. Pose is the
// received OSC position, not the last command or OSCQuery's zero placeholder.
// Head is optional and must never return a saved manual calibration.
type CameraFeedback struct {
	Pose     func() (CameraPoseConfig, time.Time, uint64)
	Head     func() (CameraPoseConfig, bool)
	Sequence func() uint64
	// Only a confirmed stop of this shot allows an additional temporary route.
	DollyStoppedSince func(time.Time) bool
	// VRChat can echo the stop command before the camera actually stops.
	DollyStopConfirmedSince func(time.Time) bool
	// Holding a parked camera requires both the echo and playback reply.
	DollyPlayConfirmedSince func(time.Time) bool
}

type cameraMove struct {
	pose         CameraPoseConfig
	sent         time.Time
	before       uint64
	requireReply bool
	verticalDrop float64
}

// Only the resolved idle pose has this geometry. In particular a default
// world-space fallback, a shot and a restored snapshot have no local drop.
func verticalParkingDrop(idle AutoCaptureIdleConfig) float64 {
	p := idle.View.Pose.Position
	if idle.Enabled && idle.View.CoordinateSpace == "player_local" && p.X == 0 && p.Z == 0 && isFiniteFloat64(p.Y) && p.Y < CollageParkingY {
		return -p.Y
	}
	return 0
}

// Go's Windows clock can give the same time to an OSC command and its
// loopback reply. A previously cached sample in that tick is still stale.
func (f CameraFeedback) mark() (time.Time, uint64) {
	if f.Sequence != nil {
		return time.Now(), f.Sequence()
	}
	return time.Now(), 0
}

func (f CameraFeedback) beginMove(pose CameraPoseConfig) cameraMove {
	sent, before := f.mark()
	return cameraMove{pose: pose, sent: sent, before: before}
}

func CameraReplyAfter(at time.Time, sequence uint64, sent time.Time, before uint64) bool {
	if sent.IsZero() || at.Before(sent) {
		return false
	}
	if sequence == 0 {
		return at.After(sent)
	}
	return sequence > before
}

func cameraDistance(p, q CameraVector3Config) float64 {
	return math.Hypot(math.Hypot(p.X-q.X, p.Z-q.Z), p.Y-q.Y)
}

func (f CameraFeedback) positionAfter(move cameraMove) (CameraVector3Config, bool) {
	if f.Pose == nil || move.sent.IsZero() {
		return CameraVector3Config{}, false
	}
	got, at, seq := f.Pose()
	if !CameraReplyAfter(at, seq, move.sent, move.before) || at.After(time.Now()) || !isFiniteFloat64(cameraDistance(got.Position, move.pose.Position)) {
		return CameraVector3Config{}, false
	}
	return got.Position, true
}

func (f CameraFeedback) relativePosition(position CameraVector3Config) (CameraVector3Config, bool) {
	if f.Head == nil {
		return CameraVector3Config{}, false
	}
	head, fresh := f.Head()
	if !fresh || !isFiniteFloat64(head.Rotation.Y) || !isFiniteFloat64(cameraDistance(position, head.Position)) {
		return CameraVector3Config{}, false
	}
	return InverseTransformPlayerLocalPose(head, CameraPoseConfig{Position: position}).Position, true
}

// The horizontal head direction is available from AvatarBeacon. These
// offsets describe the body, never the user's actual on-screen visibility.
func (s DollySetup) ParkingOffset(position CameraVector3Config) (CameraVector3Config, bool) {
	return s.feedback.relativePosition(position)
}

func (f CameraFeedback) logParkingResult(logPath string, move cameraMove) {
	if logPath == "" || f.Pose == nil {
		return
	}
	got, ok := f.positionAfter(move)
	if !ok {
		diagAutoCapture(logPath, "parking result: observed=false")
		return
	}
	gap := cameraDistance(got, move.pose.Position)
	if offset, ok := f.relativePosition(got); ok {
		diagAutoCapture(logPath, "parking result: observed=true error_m=%.3f right_m=%.3f up_m=%.3f forward_m=%.3f", gap, offset.X, offset.Y, offset.Z)
	} else {
		diagAutoCapture(logPath, "parking result: observed=true error_m=%.3f head=unavailable", gap)
	}
}

// Only an actual shortfall justifies using a different destination. Do not
// assume a fixed VRChat radius. It changes with the active camera and world.
// For a smaller miss, retry the requested position once.
func (f CameraFeedback) parkingCorrection(move cameraMove) (next CameraPoseConfig, miss float64, alternate, retry bool) {
	got, ok := f.positionAfter(move)
	if !ok {
		return
	}
	miss = cameraDistance(got, move.pose.Position)
	if miss <= 0.5 {
		return
	}
	next, retry = move.pose, true
	if miss <= 2 {
		return
	}
	var head CameraPoseConfig
	var fresh bool
	if f.Head != nil {
		head, fresh = f.Head()
	}
	if !fresh || !isFiniteFloat64(head.Rotation.Y) {
		// A live head may disappear between resolving the destination
		// and receiving the reply. Do not guess its direction. Only
		// shorten a straight descent if this reply already places the
		// body at least 2 m beyond the local parking height.
		p := move.pose.Position
		parkY := p.Y + move.verticalDrop + CollageParkingY
		if move.verticalDrop > 0 && got.Y-p.Y > 2 && parkY-got.Y >= 2 && math.Hypot(got.X-p.X, got.Z-p.Z) <= 0.5 {
			next.Position.Y = parkY
			alternate = true
		}
		return
	}
	wantRange := cameraDistance(move.pose.Position, head.Position)
	reached := cameraDistance(got, head.Position)
	if !isFiniteFloat64(wantRange) || !isFiniteFloat64(reached) || wantRange < 10 || wantRange-reached < 2 {
		return
	}
	// Keep the body below and behind the live head. The inactive Dolly
	// path stays 100 m below the player, independently of this correction.
	local := CameraPoseConfig{Position: CameraVector3Config{Y: -6, Z: -6}}
	next.Position = TransformPlayerLocalPose(head, local).Position
	alternate = true
	return
}

// Flight can keep translating the camera after it has reached the requested
// position. Release on the first close reply. Allow the next frames to land
// before checking the error. The caller always sends the final release too.
func (f CameraFeedback) settleParking(c oscClient, move cameraMove, logPath string) {
	deadline := move.sent.Add(cameraPoseSettleBeforeFlyingOff)
	for f.Pose != nil && time.Now().Before(deadline) {
		if got, ok := f.positionAfter(move); ok && cameraDistance(got, move.pose.Position) <= 0.5 {
			if err := c.sendBool("/usercamera/Flying", false); err != nil {
				diagAutoCapture(logPath, "parking early release error: err=%v", err)
			}
			break
		}
		time.Sleep(min(8*time.Millisecond, time.Until(deadline)))
	}
	time.Sleep(time.Until(deadline))
}

func (f CameraFeedback) correctParking(c oscClient, move cameraMove, logPath string) (cameraMove, float64, bool, error) {
	f.settleParking(c, move, logPath)
	next, miss, alternate, retry := f.parkingCorrection(move)
	if !retry {
		f.logParkingResult(logPath, move)
		return move, miss, false, nil
	}
	diagAutoCapture(logPath, "parking correction: miss_m=%.3f alternate=%t", miss, alternate)
	nextMove := f.beginMove(next)
	if err := sendCollageParkingPose(c, &next); err != nil {
		return move, miss, false, err
	}
	f.settleParking(c, nextMove, logPath)
	f.logParkingResult(logPath, nextMove)
	return nextMove, miss, alternate, nil
}
