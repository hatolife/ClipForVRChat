package vrclink

import (
	"fmt"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
)

// CameraSample はVRChatから受信した値と受信順をまとめる。
type CameraSample struct {
	Sequence uint64
	appcore.UserCameraOSCSample
	ReceivedAt time.Time
}

func (l *Link) latestCameraPoseLocked(cfg appcore.Config) appcore.CameraPoseSnapshot {
	cfg.Normalize()
	if l.poseAt.IsZero() {
		return appcore.CameraPoseSnapshot{Configured: true, Fresh: false}
	}
	age := time.Since(l.poseAt)
	freshness := time.Duration(cfg.AutoCapture.OSC.PoseFreshnessSec) * time.Second
	if freshness <= 0 {
		freshness = 3 * time.Second
	}
	return appcore.CameraPoseSnapshot{
		Pose:       l.latestPose,
		UpdatedAt:  l.poseAt.Format(time.RFC3339Nano),
		AgeMS:      age.Milliseconds(),
		Fresh:      age <= freshness,
		Configured: true,
	}
}

func (l *Link) latestUserCameraStateLocked(cfg appcore.Config, now time.Time) appcore.AutoCaptureUserCameraState {
	cfg.Normalize()
	freshness := time.Duration(cfg.AutoCapture.Restore.SnapshotFreshnessSec) * time.Second
	if freshness <= 0 {
		freshness = 10 * time.Second
	}
	freshSample := func(address string) (CameraSample, bool) {
		sample, ok := l.userCameraSamples[address]
		if !ok || sample.ReceivedAt.IsZero() || now.Sub(sample.ReceivedAt) > freshness {
			return CameraSample{}, false
		}
		return sample, true
	}
	var state appcore.AutoCaptureUserCameraState
	if sample, ok := freshSample("/usercamera/Mode"); ok && sample.HasInt {
		value := sample.Int
		state.Mode = &value
	}
	if sample, ok := freshSample("/usercamera/Pose"); ok && sample.HasPose {
		value := sample.Pose
		state.Pose = &value
	}
	setBool := func(target **bool, address string) {
		if sample, ok := freshSample(address); ok && sample.HasBool {
			value := sample.Bool
			*target = &value
		}
	}
	setFloat := func(target **float64, address string) {
		if sample, ok := freshSample(address); ok && sample.HasFloat {
			value := sample.Float
			*target = &value
		}
	}
	setBool(&state.Streaming, "/usercamera/Streaming")
	setBool(&state.SmoothMovement, "/usercamera/SmoothMovement")
	setBool(&state.ShowUIInCamera, "/usercamera/ShowUIInCamera")
	setBool(&state.Lock, "/usercamera/Lock")
	setBool(&state.LocalPlayer, "/usercamera/LocalPlayer")
	setBool(&state.RemotePlayer, "/usercamera/RemotePlayer")
	setBool(&state.Environment, "/usercamera/Environment")
	setBool(&state.GreenScreen, "/usercamera/GreenScreen")
	setBool(&state.LookAtMe, "/usercamera/LookAtMe")
	setBool(&state.AutoLevelRoll, "/usercamera/AutoLevelRoll")
	setBool(&state.AutoLevelPitch, "/usercamera/AutoLevelPitch")
	setBool(&state.Flying, "/usercamera/Flying")
	setBool(&state.TriggerTakesPhotos, "/usercamera/TriggerTakesPhotos")
	setBool(&state.DollyPathsStayVisible, "/usercamera/DollyPathsStayVisible")
	setBool(&state.CameraEars, "/usercamera/CameraEars")
	setBool(&state.ShowFocus, "/usercamera/ShowFocus")
	setBool(&state.RollWhileFlying, "/usercamera/RollWhileFlying")
	setBool(&state.OrientationIsLandscape, "/usercamera/OrientationIsLandscape")
	setFloat(&state.Zoom, "/usercamera/Zoom")
	setFloat(&state.Exposure, "/usercamera/Exposure")
	setFloat(&state.FocalDistance, "/usercamera/FocalDistance")
	setFloat(&state.Aperture, "/usercamera/Aperture")
	setFloat(&state.Hue, "/usercamera/Hue")
	setFloat(&state.Saturation, "/usercamera/Saturation")
	setFloat(&state.Lightness, "/usercamera/Lightness")
	setFloat(&state.LookAtMeXOffset, "/usercamera/LookAtMeXOffset")
	setFloat(&state.LookAtMeYOffset, "/usercamera/LookAtMeYOffset")
	setFloat(&state.FlySpeed, "/usercamera/FlySpeed")
	setFloat(&state.TurnSpeed, "/usercamera/TurnSpeed")
	setFloat(&state.SmoothingStrength, "/usercamera/SmoothingStrength")
	setFloat(&state.PhotoRate, "/usercamera/PhotoRate")
	setFloat(&state.Duration, "/usercamera/Duration")
	return state
}

func (l *Link) freshCameraPoseLocked(cfg appcore.Config) (appcore.CameraPoseConfig, error) {
	snapshot := l.latestCameraPoseLocked(cfg)
	if snapshot.UpdatedAt == "" {
		return appcore.CameraPoseConfig{}, fmt.Errorf("VRChatからUser Cameraの位置をまだ受信していません。VRChatのOSCを有効にし、User Cameraを表示して少し動かしてください。")
	}
	if !snapshot.Fresh {
		return appcore.CameraPoseConfig{}, fmt.Errorf("User Cameraの位置が古いです。VRChat内でUser Cameraを少し動かしてから保存してください。")
	}
	return snapshot.Pose, nil
}
