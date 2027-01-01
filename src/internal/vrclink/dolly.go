package vrclink

import (
	"github.com/hatolife/ClipForVRChat/internal/appcore"
	"math"
	"time"
)

// DollyEvent はローカルのVRChatが返した再生状態またはエクスポート先。
type DollyEvent struct {
	At         time.Time
	Playing    bool
	ExportPath string
}

func (l *Link) OnDolly(fn func(DollyEvent) bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.dollyHandler = fn
}

func (l *Link) handleDolly(address, tags string, payload []byte, now time.Time) bool {
	event := DollyEvent{At: now}
	switch {
	case address == "/dolly/Play" && (tags == ",T" || tags == ",F"):
		event.Playing = tags == ",T"
	case address == "/dolly/Export" && tags == ",s":
		path, ok := decodeOSCFirstString(tags, payload)
		if !ok || path == "" {
			return false
		}
		event.ExportPath = path
	default:
		return false
	}
	l.mu.Lock()
	if address == "/dolly/Play" {
		l.previousDollyPlay, l.lastDollyPlay = l.lastDollyPlay, event
	}
	handler := l.dollyHandler
	l.mu.Unlock()
	// Never call application code while holding the receive lock.
	return handler != nil && handler(event)
}

// LastDollyPlayback identifies the last local playback event, even before
// its handler can obtain the application lock.
func (l *Link) LastDollyPlayback() DollyEvent {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.lastDollyPlay
}

func (l *Link) CameraReply(address string) CameraSample {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.userCameraSamples[address]
}

// The six main parameters clamp at either end. An all-zero reset during a
// world change would otherwise be treated as a valid stationary head at
// (-scale, -scale, -scale), including after a long Spout reconnection.
func avatarPositionWithinRange(p appcore.CameraVector3Config, scale float64) bool {
	return math.Abs(p.X) < scale && math.Abs(p.Y) < scale && math.Abs(p.Z) < scale
}

func (l *Link) playbackConfirmed(start time.Time, playing bool) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	first, last := l.previousDollyPlay, l.lastDollyPlay
	return first.Playing == playing && last.Playing == playing && !first.At.Before(start) && !last.At.Before(first.At) && !last.At.After(time.Now())
}

func (l *Link) CameraFeedback(cfg appcore.Config) appcore.CameraFeedback {
	return appcore.CameraFeedback{
		DollyStoppedSince: func(start time.Time) bool {
			l.mu.Lock()
			defer l.mu.Unlock()
			return !l.lastDollyPlay.Playing && !l.lastDollyPlay.At.Before(start) && !l.lastDollyPlay.At.After(time.Now())
		},
		DollyStopConfirmedSince: func(start time.Time) bool {
			return l.playbackConfirmed(start, false)
		},
		DollyPlayConfirmedSince: func(start time.Time) bool {
			return l.playbackConfirmed(start, true)
		},
		Sequence: func() uint64 {
			l.mu.Lock()
			defer l.mu.Unlock()
			return l.cameraSequence
		},
		Pose: func() (appcore.CameraPoseConfig, time.Time, uint64) {
			l.mu.Lock()
			sample := l.userCameraSamples["/usercamera/Pose"]
			l.mu.Unlock()
			if !sample.HasPose {
				return appcore.CameraPoseConfig{}, time.Time{}, 0
			}
			return sample.Pose, sample.ReceivedAt, sample.Sequence
		},
		Head: func() (appcore.CameraPoseConfig, bool) {
			l.mu.Lock()
			sample, _, ok, err := l.buildAvatarOSCBasisSampleLocked(cfg)
			l.mu.Unlock()
			now := time.Now()
			if !ok || err != nil || now.Before(sample.ReceivedAt) || now.Sub(sample.ReceivedAt) > 300*time.Millisecond {
				return appcore.CameraPoseConfig{}, false
			}
			calibration := cfg.AutoCapture.PlayerLocal.AvatarOSC
			calibration.Normalize()
			pose, err := appcore.RestoreAvatarOSCBasisPose(sample, calibration, now)
			return pose, err == nil && avatarPositionWithinRange(pose.Position, calibration.PositionScale)
		},
	}
}
