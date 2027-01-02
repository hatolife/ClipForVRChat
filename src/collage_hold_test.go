package main

import (
	"context"
	"errors"
	"image"
	"io"
	"net"
	"testing"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
	"github.com/hatolife/ClipForVRChat/internal/collage"
)

// Exercise the real loopback handler and stop packet with private UDP
// endpoints. No timer, camera, Spout process or external output is started.
func TestScheduledParkingHandoff(t *testing.T) {
	for _, action := range []string{"manual", "camera", "shutdown", "disabled", "sender mode", "clock ended", "canceled", "missing flight", "external stop", "external play"} {
		t.Run(action, func(t *testing.T) {
			a := newWorkspaceTestApp(t)
			cfg := a.currentConfig()
			cfg.MultiCamera.Schedule.Enabled = true
			cfg.ScheduledCollage = &collage.Layout{}
			cfg.ScheduledSpout = &appcore.ScheduledSpoutConfig{Mode: appcore.ScheduledSpoutDolly}
			sink, port := listenAppOSCPackets(t)
			defer sink.Close()
			listener, receivePort := listenAppOSCPackets(t)
			listener.Close()
			osc := &cfg.AutoCapture.OSC
			osc.Host, osc.SendPort, osc.ReceivePort = "127.0.0.1", port, receivePort
			a.autoCaptureLiveConfig = &cfg
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			a.autoCancel = cancel
			a.timers[multiTimer] = captureTimer{ctx: ctx, cancel: cancel}
			timer := a.parkingTimerLocked(*osc)
			if timer == nil {
				t.Fatal("missing timer")
			}
			a.link.Restart(t.Context(), cfg)
			defer a.link.Stop()
			notify := func(tags string) {
				t.Helper()
				before := a.link.LastDollyPlayback().At
				dst := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: receivePort}
				packet := appendOSCStringForIntegration(appendOSCStringForIntegration(nil, "/dolly/Play"), tags)
				for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
					if _, err := sink.WriteTo(packet, dst); err != nil {
						t.Fatal(err)
					}
					time.Sleep(10 * time.Millisecond)
					if a.link.LastDollyPlayback().At.After(before) {
						return
					}
				}
				t.Fatal("no loopback playback reply")
			}
			park := appcore.DollySetup{ParkingSentAt: time.Now(), DollyHeld: true}
			notify(",T")
			notify(",T")
			park.FlyingOffSentAt = time.Now()
			if action == "canceled" {
				cancel()
			}
			if err := a.finishParkingHold(timer, *osc, park, action != "missing flight"); err != nil {
				t.Fatal(err)
			}
			status := a.GetAutoCaptureStatus()
			if status.Camera.ParkingHeld || status.MultiCamera.ParkingHeld != (action != "canceled" && action != "missing flight") {
				t.Fatal("wrong owner after handoff", status)
			}
			switch action {
			case "manual":
				if err := a.ReleaseCameraParking(); err != nil || timer.Err() != nil {
					t.Fatal("manual release stopped the timer or failed", err)
				}
			case "camera":
				release, done, err := a.reserveAutoCaptureJob()
				if err != nil {
					t.Fatal(err)
				}
				release()
				done()
			case "shutdown":
				a.stopScheduledCamera()
			case "disabled", "sender mode":
				a.mu.Lock()
				if action == "disabled" {
					cfg.MultiCamera.Schedule.Enabled = false
				} else {
					cfg.ScheduledSpout.Mode = appcore.ScheduledSpoutSenders
				}
				a.clock = captureClock{ctx: ctx, cancel: cancel, schedule: cfg.SharedSchedule()}
				a.updateClockLocked(cfg, cfg.SharedSchedule())
				a.mu.Unlock()
			case "clock ended":
				a.autoCaptureScheduler(ctx, cfg).Progress(appcore.AutoCaptureProgress{Phase: appcore.AutoCapturePhaseStopped})
			case "external stop":
				notify(",F")
			case "external play":
				notify(",T")
			}
			if a.GetAutoCaptureStatus().MultiCamera.ParkingHeld {
				t.Fatal("hold should have ended")
			}
			if err := a.ReleaseCameraParking(); err != nil {
				t.Fatal(err)
			}
			packets := readAppOSCPackets(t, sink)
			if action == "external stop" || action == "external play" {
				if len(packets) != 0 {
					t.Fatal("interrupted external camera", packets)
				}
			} else if len(packets) != 1 || packets[0].Address != "/dolly/Play" || packets[0].TypeTags != ",F" {
				t.Fatal("expected exactly one stop and no anchor/stream changes", packets)
			}
		})
	}
}

func TestCollageParkingAfterRead(t *testing.T) {
	live := t.Context()
	stopped, cancel := context.WithCancel(live)
	cancel()
	frame := image.NewRGBA(image.Rect(0, 0, 1, 1))
	partial := errors.Join(appcore.ErrCollagePartial, io.EOF)
	for _, tc := range []struct {
		name       string
		ctx, timer context.Context
		img        *image.RGBA
		err        error
		want       bool
	}{
		{"complete", live, live, frame, nil, true},
		{"partial without image", live, live, nil, partial, true},
		{"no input", live, live, nil, io.EOF, false},
		{"no frame", live, live, nil, nil, false},
		{"other error", live, live, frame, appcore.ErrDollyMoved, false},
		{"no timer", live, nil, nil, partial, false},
		{"timer canceled", live, stopped, nil, partial, false},
		{"shot canceled", stopped, live, nil, partial, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := canHoldDollyAfterRead(tc.ctx, tc.timer, tc.img, tc.err); got != tc.want {
				t.Fatalf("parking after read = %v, want %v", got, tc.want)
			}
		})
	}
}
