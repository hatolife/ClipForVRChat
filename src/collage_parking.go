package main

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
	"github.com/hatolife/ClipForVRChat/internal/vrclink"
)

// VRChat reports position and flight changes separately. A stationary camera
// may send neither. Only use replies inside this park's camera reservation.
const (
	parkingSettleWindow = 100 * time.Millisecond
	parkingReplyWindow  = 250 * time.Millisecond
)

func (a *App) setCollageParkingTarget(cfg appcore.Config, setup *appcore.DollySetup) {
	setup.PreserveAnchor = true
	setup.SetParkingTarget(func() *appcore.CameraPoseConfig {
		return a.collageParkingPose(cfg)
	}, cfg.AutoCapture.Idle, a.link.CameraFeedback(cfg), appcore.DiagnosticLogPath(a.configPath))
}

type parkingReport struct {
	message  string
	notice   string
	complete bool
}

func parkingFeedback(setup appcore.DollySetup, pose, flight vrclink.CameraSample) parkingReport {
	deadline := setup.FlyingOffSentAt.Add(parkingReplyWindow)
	fresh := func(sample vrclink.CameraSample, sent time.Time, before uint64) bool {
		return appcore.CameraReplyAfter(sample.ReceivedAt, sample.Sequence, sent, before) && !sample.ReceivedAt.After(deadline)
	}
	var notice string
	position, flying := "本体位置は未確認", "飛行状態は未確認"
	hasPosition := pose.HasPose && fresh(pose, setup.ParkingSentAt, setup.ParkingBefore)
	// There is no destination to compare with when only the local path
	// was loaded. Do not interpret a late handheld pose as a failed move.
	if setup.PreserveAnchor && setup.DefaultPark {
		hasPosition = false
	}
	hasFlight := flight.HasBool && fresh(flight, setup.FlyingOffSentAt, setup.FlyingOffBefore)
	if hasPosition {
		want := appcore.CameraVector3Config{Y: appcore.CollageParkingY}
		if setup.ParkingPose != nil {
			want = setup.ParkingPose.Position
		}
		got := pose.Pose.Position
		distance := math.Hypot(math.Hypot(got.X-want.X, got.Z-want.Z), got.Y-want.Y)
		hasPosition = !math.IsNaN(distance) && !math.IsInf(distance, 0)
		if hasPosition {
			if distance > 0.5 {
				if setup.DollyStoppedAfterArrival {
					notice = fmt.Sprintf("Dolly停止後にカメラ本体が退避先から%.2f m離れました。", distance)
				} else {
					notice = fmt.Sprintf("カメラ本体が退避先から%.2f mずれています。", distance)
				}
			}
			position = fmt.Sprintf("本体Y %.3f m（目標Y %.3f m、位置差 %.2f m）", got.Y, want.Y, distance)
			if v, ok := setup.ParkingOffset(got); ok {
				position += "\n頭から" + parkingDirection(v.Z, "後方", "前方", "前後差") + "・" + parkingDirection(v.Y, "下", "上", "高低差") + "（水平基準）"
			}
		}
	}
	if hasFlight {
		flying = "飛行オフ"
		if flight.Bool {
			flying = "飛行オン"
			notice += "飛行がオンのままです。"
		}
	}
	if setup.PreserveAnchor && setup.DefaultPark {
		flying += " ・ 退避先を取得できず経路だけを退避"
	} else if setup.DefaultPark {
		flying += fmt.Sprintf(" ・ 退避先を取得できず既定位置を指定（ワールドY %d m）", appcore.CollageParkingY)
	}
	if setup.DollyHeld {
		flying += " ・ 静止経路で退避先に到着"
	} else if setup.DollyStoppedAfterArrival {
		flying += " ・ 再生中は退避先に到着"
	} else if setup.DollyMove && setup.PreserveAnchor {
		flying += " ・ Dollyで退避を指示（到着は未確認）"
	} else if setup.DollyMove {
		flying += " ・ Dollyで位置を再指定"
	}
	if setup.AlternatePark {
		flying += fmt.Sprintf(" ・ 代替退避（初回の位置差 %.2f m）", setup.ParkingMiss)
	} else if setup.ParkingMiss > 0.5 && !setup.DollyMove {
		flying += " ・ 位置を再指定"
	}
	return parkingReport{message: flying + "\n" + position, notice: notice, complete: hasPosition && hasFlight}
}

func parkingDirection(value float64, negative, positive, zero string) string {
	if math.Abs(value) < 0.05 {
		return zero + " 0.0 m"
	}
	if value < 0 {
		return fmt.Sprintf("%s %.1f m", negative, -value)
	}
	return fmt.Sprintf("%s %.1f m", positive, value)
}

func (a *App) reportCollageParking(setup appcore.DollySetup) parkingReport {
	deadline := setup.FlyingOffSentAt.Add(parkingReplyWindow)
	var pose, flight vrclink.CameraSample
	for {
		if sample := a.link.CameraReply("/usercamera/Pose"); !sample.ReceivedAt.After(deadline) {
			pose = sample
		}
		if sample := a.link.CameraReply("/usercamera/Flying"); !sample.ReceivedAt.After(deadline) {
			flight = sample
		}
		listening := a.link.Listening()
		remaining := time.Until(deadline)
		// Flying=false can arrive before the last moving Pose. Keep the
		// usual settling window, then allow for slow VR frame updates
		// only if a reply is missing or the camera is still flying.
		if !listening || remaining <= parkingReplyWindow-parkingSettleWindow {
			report := parkingFeedback(setup, pose, flight)
			if !listening || remaining <= 0 || (report.complete && !flight.Bool) {
				appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(a.configPath), "collage parking feedback: %s", strings.ReplaceAll(report.message, "\n", " ・ "))
				a.emit("collage:parking", report.message)
				return report
			}
		}
		time.Sleep(min(10*time.Millisecond, remaining))
	}
}
