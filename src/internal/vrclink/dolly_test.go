package vrclink

import (
	"github.com/hatolife/ClipForVRChat/internal/appcore"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var mainBasisAxes = []string{"avatar_beacon/coord/x", "avatar_beacon/coord/y", "avatar_beacon/coord/z", "avatar_beacon/forward/x", "avatar_beacon/forward/y", "avatar_beacon/forward/z"}

func TestCameraFeedbackUsesLiveUnsaturatedBeacon(t *testing.T) {
	cfg := appcore.DefaultConfig()
	a := New("", nil, nil)
	a.avatarOSCBasisSamples = map[string]avatarOSCBasisSample{}
	feedback := a.CameraFeedback(cfg)
	if _, ok := feedback.Head(); ok {
		t.Fatal("no live head")
	}
	set := func(now time.Time, x float64) {
		for i, address := range mainBasisAxes {
			a.avatarOSCBasisSamples[address] = avatarOSCBasisSample{
				Float:    []float64{x, .504, .505, .5, .5, 1}[i],
				HasFloat: true, ReceivedAt: now,
			}
		}
	}
	set(time.Now(), .503)
	if head, ok := feedback.Head(); !ok || math.Abs(head.Position.X-6) > 1e-4 {
		t.Fatalf("head=%+v, ok=%t", head, ok)
	}
	set(time.Now(), 0)
	if _, ok := feedback.Head(); ok {
		t.Fatal("clipped position")
	}
	set(time.Now().Add(-time.Second), .503)
	if _, ok := feedback.Head(); ok {
		t.Fatal("stale head")
	}
}

func TestCameraFeedbackBlocksClippedBasisAndRecovers(t *testing.T) {
	cfg := appcore.DefaultConfig()
	cfg.AutoCapture.PlayerLocal.BasisSource = appcore.PlayerLocalBasisSourceAvatarOSC
	cfg.AutoCapture.Presence.WatchOutputLog = false
	cfg.AutoCapture.Capture.AutoEnablePreplaced = false
	a := New(filepath.Join(t.TempDir(), "config.json"), nil, nil)
	a.avatarOSCBasisSamples = map[string]avatarOSCBasisSample{}
	set := func(at time.Time, values []float64) {
		for i, key := range mainBasisAxes {
			a.avatarOSCBasisSamples[key] = avatarOSCBasisSample{Float: values[i], HasFloat: true, ReceivedAt: at}
		}
	}
	now := time.Now()
	for _, values := range [][]float64{
		{0, 0, 0, 0, 0, 0},
		{.51, .52, 0, .5, .5, 1},
		{1, .52, .51, .5, .5, 1},
	} {
		set(now.Add(-18*time.Second), values)
		if _, err := a.FreshPlayerBasis(cfg); err == nil || !strings.Contains(err.Error(), "送信範囲") {
			t.Fatalf("used clipped position %v, err=%v", values, err)
		}
		if _, err := a.PrepareCapture(cfg); err == nil {
			t.Fatal("scheduled capture accepted clipped coordinates")
		}
		if _, _, err := a.BasisRefresher(cfg)(); err == nil {
			t.Fatal("refresh after waiting for sender accepted clipped coordinates")
		}
	}
	set(now, []float64{.503, .52, .51, .5, .5, 1})
	if p, err := a.FreshPlayerBasis(cfg); err != nil || math.Abs(p.Position.X-6) > 1e-4 {
		t.Fatalf("did not recover when data returned: %+v %v", p, err)
	}
}

func TestDollyAcceptsOnlyLocalPlaybackAndExportReplies(t *testing.T) {
	l := New(filepath.Join(t.TempDir(), "config.json"), nil, nil)
	now := time.Now()
	var events []DollyEvent
	l.OnDolly(func(e DollyEvent) bool {
		_ = l.CameraReply("/usercamera/Pose")
		events = append(events, e)
		return e.ExportPath != ""
	})
	packet := func(address, tags, value string) []byte {
		data := appendOSCStringForIntegration(nil, address)
		data = appendOSCStringForIntegration(data, tags)
		if value != "" {
			data = appendOSCStringForIntegration(data, value)
		}
		return data
	}
	handle := func(p []byte, local bool) bool {
		_, used := l.handlePacket(p, "", local, now, "", &summaryLogTimes{})
		return used
	}
	play := packet("/dolly/Play", ",T", "")
	export := packet("/dolly/Export", ",s", "backup.json")
	if handle(play, false) || handle(export, false) || handle(packet("/dolly/Export", ",s", ""), true) || len(events) > 0 {
		t.Fatal(events)
	}
	if handle(play, true) || !handle(export, true) || len(events) != 2 || !events[0].Playing || events[1].ExportPath != "backup.json" {
		t.Fatal(events)
	}
	feedback := l.CameraFeedback(appcore.DefaultConfig())
	stopped := feedback.DollyStoppedSince
	confirmed := feedback.DollyStopConfirmedSince
	stop := packet("/dolly/Play", ",F", "")
	handle(stop, false)
	if stopped(now) {
		t.Fatal("accepted remote stop")
	}
	handle(stop, true)
	handle(export, true)
	if !stopped(now) || stopped(now.Add(time.Millisecond)) {
		t.Fatal("stop must be current and independent of an export reply")
	}
	if confirmed(now) {
		t.Fatal("counted the immediate echo as the final stop")
	}
	handle(stop, true)
	if !confirmed(now) || confirmed(now.Add(time.Millisecond)) {
		t.Fatal("missing second stop reply")
	}
	handle(play, true)
	if stopped(now) || confirmed(now) {
		t.Fatal("a later play must invalidate the stop")
	}
	playing := feedback.DollyPlayConfirmedSince
	handle(play, false)
	if playing(now) {
		t.Fatal("play echo or remote packet counted as playback")
	}
	handle(play, true)
	if !playing(now) || playing(now.Add(time.Millisecond)) {
		t.Fatal("missing fresh second play reply")
	}
	handle(stop, true)
	if playing(now) {
		t.Fatal("a later stop must invalidate playback")
	}
}

func TestCameraReplyOrderWithinOneTick(t *testing.T) {
	l := New(filepath.Join(t.TempDir(), "config.json"), nil, nil)
	now := time.Now()
	emit := func(on bool) {
		tags := ",F"
		if on {
			tags = ",T"
		}
		packet := appendOSCStringForIntegration(appendOSCStringForIntegration(nil, "/usercamera/Flying"), tags)
		l.HandlePacket(packet, now)
	}
	emit(true)
	before := l.CameraFeedback(appcore.DefaultConfig()).Sequence()
	emit(false)
	sample := l.CameraReply("/usercamera/Flying")
	if !sample.HasBool || sample.Bool || !appcore.CameraReplyAfter(sample.ReceivedAt, sample.Sequence, now, before) {
		t.Fatalf("unexpected reply: %+v", sample)
	}
}
