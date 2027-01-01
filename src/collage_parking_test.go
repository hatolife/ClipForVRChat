package main

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
	"github.com/hatolife/ClipForVRChat/internal/vrclink"
)

func TestCollageParkingFeedbackUsesOnlyThisPark(t *testing.T) {
	now := time.Now()
	setup := appcore.DollySetup{ParkingSentAt: now, FlyingOffSentAt: now.Add(150 * time.Millisecond)}
	pose := vrclink.CameraSample{ReceivedAt: now.Add(time.Millisecond)}
	pose.HasPose = true
	pose.Pose.Position.Y = -100
	flight := vrclink.CameraSample{ReceivedAt: setup.FlyingOffSentAt.Add(time.Millisecond)}
	flight.HasBool = true
	check := func(complete bool, parts ...string) {
		t.Helper()
		report := parkingFeedback(setup, pose, flight)
		s, ok := report.message, report.complete
		if ok != complete {
			t.Fatalf("unexpected completeness %t for %s", ok, s)
		}
		for _, part := range parts {
			if !strings.Contains(s, part) {
				t.Fatalf("missing %q in %q", part, s)
			}
		}
	}
	check(true, "本体Y -100.000 m", "位置差 0.00 m", "飛行オフ")
	setup.DollyMove = true
	flight.ReceivedAt = setup.FlyingOffSentAt.Add(116 * time.Millisecond)
	check(true, "Dollyで位置を再指定", "位置差 0.00 m", "飛行オフ")
	flight.ReceivedAt = setup.FlyingOffSentAt.Add(parkingReplyWindow + time.Millisecond)
	check(false, "飛行状態は未確認")
	flight.ReceivedAt = setup.FlyingOffSentAt.Add(time.Millisecond)
	setup.DollyMove = false
	setup.DefaultPark = true
	check(true, "退避先を取得できず既定位置を指定", "ワールドY -100 m", "飛行オフ")
	setup.PreserveAnchor = true
	check(false, "退避先を取得できず経路だけを退避", "本体位置は未確認")
	setup.DefaultPark = false
	setup.DollyMove = true
	check(true, "Dollyで退避を指示", "飛行オフ")
	setup.PreserveAnchor, setup.DollyMove = false, false
	setup.ParkingPose = &appcore.CameraPoseConfig{Position: appcore.CameraVector3Config{X: 3, Y: -96}}
	flight.Bool = true
	check(true, "目標Y -96.000 m", "位置差 5.00 m", "飛行オン")
	setup.AlternatePark, setup.ParkingMiss = true, 84.917
	check(true, "84.92 m", "代替退避", "位置差 5.00 m")
	setup.AlternatePark, setup.ParkingMiss = false, 1.38
	check(true, "位置を再指定", "位置差 5.00 m")
	flight.ReceivedAt = setup.FlyingOffSentAt.Add(-time.Millisecond)
	check(false, "位置差 5.00 m", "飛行状態は未確認")
	pose.ReceivedAt = now.Add(-time.Second)
	check(false, "本体位置は未確認", "飛行状態は未確認")
	flight.ReceivedAt = setup.FlyingOffSentAt.Add(time.Millisecond)
	check(false, "本体位置は未確認", "飛行オン")
	pose.ReceivedAt = now.Add(time.Second)
	check(false, "本体位置は未確認")
	pose.ReceivedAt = now.Add(time.Millisecond)
	pose.Pose.Position.Z = math.NaN()
	check(false, "本体位置は未確認")
	pose.Pose.Position.Z = 0
	pose.ReceivedAt, flight.ReceivedAt = setup.ParkingSentAt, setup.FlyingOffSentAt
	setup.ParkingBefore, setup.FlyingOffBefore = 20, 22
	pose.Sequence, flight.Sequence = 20, 22
	check(false, "本体位置は未確認", "飛行状態は未確認")
	pose.Sequence, flight.Sequence = 21, 23
	check(true, "位置差 5.00 m", "飛行オン")
	setup.SetParkingTarget(nil, appcore.AutoCaptureIdleConfig{}, appcore.CameraFeedback{Head: func() (appcore.CameraPoseConfig, bool) {
		return appcore.CameraPoseConfig{Position: appcore.CameraVector3Config{X: 6, Y: -94}, Rotation: appcore.CameraVector3Config{Y: 90}}, true
	}}, "")
	check(true, "頭から後方 6.0 m・下 6.0 m（水平基準）")
	pose.Pose.Position.X, pose.Pose.Position.Y = 8.5, -93.5
	check(true, "頭から前方 2.5 m・上 0.5 m")
	pose.Pose.Position.X, pose.Pose.Position.Y = 6, -94
	check(true, "前後差 0.0 m・高低差 0.0 m")
	pose.Sequence = 19
	check(false, "本体位置は未確認")
	if strings.Contains(parkingFeedback(setup, pose, flight).message, "水平基準") {
		t.Fatal("reported a direction for a stale body position")
	}
}

func TestParkingNoticeOnlyUsesMeasuredMissAfterDollyStop(t *testing.T) {
	now := time.Now()
	setup := appcore.DollySetup{
		DollyMove: true, ParkingSentAt: now, ParkingBefore: 4,
		FlyingOffSentAt: now.Add(time.Second), FlyingOffBefore: 7,
	}
	flight := vrclink.CameraSample{ReceivedAt: setup.FlyingOffSentAt, Sequence: 8}
	flight.HasBool = true
	pose := vrclink.CameraSample{ReceivedAt: now.Add(-time.Millisecond), Sequence: 4}
	pose.HasPose = true
	pose.Pose.Position.Y = -100
	report := parkingFeedback(setup, pose, flight)
	if report.complete || report.notice != "" || !strings.Contains(report.message, "本体位置は未確認") {
		t.Fatal("playback pose counted as parked", report)
	}
	pose.Sequence, pose.ReceivedAt = 6, now.Add(50*time.Millisecond)
	pose.Pose.Position.Y = 0
	report = parkingFeedback(setup, pose, flight)
	if !report.complete || !strings.Contains(report.notice, "100.00 m") {
		t.Fatal("missing warning for returned camera", report)
	}
	if strings.Contains(report.notice, "Dolly停止後") {
		t.Fatal("unconfirmed arrival", report)
	}
	setup.DollyStoppedAfterArrival = true
	report = parkingFeedback(setup, pose, flight)
	if !strings.Contains(report.notice, "Dolly停止後") || !strings.Contains(report.message, "再生中は退避先に到着") {
		t.Fatal("missing confirmed arrival", report)
	}
	stale := pose
	stale.ReceivedAt = now.Add(-time.Millisecond)
	if before := parkingFeedback(setup, stale, flight); before.complete || before.notice != "" || !strings.Contains(before.message, "本体位置は未確認") {
		t.Fatal("stale position used after confirmed arrival", before)
	}
	pose.Pose.Position.Y = -99.5
	if got := parkingFeedback(setup, pose, flight); got.notice != "" || !got.complete {
		t.Fatal("near target", got)
	}
	flight.Bool = true
	if got := parkingFeedback(setup, pose, flight); !strings.Contains(got.notice, "飛行") {
		t.Fatal("unreleased camera", got)
	}
}

func TestCollageParkingWaitsForLastPoseAfterRelease(t *testing.T) {
	conn, port := listenAppOSCPackets(t)
	conn.Close()
	cfg := appcore.DefaultConfig()
	cfg.AutoCapture.OSC.Host = "127.0.0.1"
	cfg.AutoCapture.OSC.ReceivePort = port
	a := NewApp(filepath.Join(tempDirForBackgroundTasks(t), "config.json"), UIState{Config: cfg})
	a.link.Restart(t.Context(), cfg)
	defer a.link.Stop()
	now := time.Now()
	setup := appcore.DollySetup{ParkingSentAt: now.Add(-150 * time.Millisecond), FlyingOffSentAt: now}
	receiveOSCFloats(a, now.Add(-3*time.Millisecond), "/usercamera/Pose", 0, -100.306, 0, 0, 0, 0)
	a.link.HandlePacket(appendOSCStringForIntegration(appendOSCStringForIntegration(nil, "/usercamera/Flying"), ",F"), now)
	done := make(chan struct{})
	go func() {
		defer close(done)
		time.Sleep(20 * time.Millisecond)
		receiveOSCFloats(a, now.Add(20*time.Millisecond), "/usercamera/Pose", 0, -100.670, 0, 0, 0, 0)
	}()
	a.reportCollageParking(setup)
	<-done
	data, err := os.ReadFile(appcore.DiagnosticLogPath(a.configPath))
	if err != nil || !strings.Contains(string(data), "位置差 0.67 m") || !strings.Contains(string(data), "飛行オフ") {
		t.Fatalf("missing final park status: %v %q", err, data)
	}
}
