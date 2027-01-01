package vrclink

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
)

func newBeaconLink(t *testing.T) *testLink {
	t.Helper()
	cfg := appcore.DefaultConfig()
	cfg.AutoCapture.PlayerLocal.BasisSource = appcore.PlayerLocalBasisSourceAvatarOSC
	cfg.AutoCapture.PlayerLocal.AvatarOSC.FreshnessSec = 3
	cfg.AutoCapture.Presence.WatchOutputLog = false
	cfg.AutoCapture.Capture.PreplacedLocalAnchor = boolPtr(false)
	cfg.AutoCapture.Capture.AutoEnablePreplaced = true
	return newTestLink(filepath.Join(t.TempDir(), "config.json"), cfg)
}

func TestLastKnownBasisSurvivesSilenceForScheduledAndManualCapture(t *testing.T) {
	l := newBeaconLink(t)
	now := time.Now()
	at := now.Add(-15 * time.Minute)
	l.avatarOSCBasisSamples = readyAvatarOSCBasisSamples(at)
	first := l.AvatarBasis(l.cfg, at)
	if !first.Fresh {
		t.Fatalf("first = %+v", first)
	}
	// A different Avatar Parameter must not refresh the time of the last position.
	l.avatarOSCBasisSamples["avatar_beacon/coord/extra"] = avatarOSCBasisSample{HasFloat: true, Float: 0.2, ReceivedAt: now}
	got := l.PlayerBasis(l.cfg, now)
	if got.Fresh || got.Status != "last_known" || got.AgeMS != 900000 || got.UpdatedAt != first.UpdatedAt || got.Pose != first.Pose || got.AutoFallback {
		t.Fatalf("after gap = %+v", got)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := l.WaitForCaptureReady(ctx, l.cfg, 50*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	cfg, err := l.PrepareCapture(l.cfg)
	if err != nil || cfg.AutoCapture.Capture.PreplacedLocalAnchorEnabled() || cfg.AutoCapture.PlayerLocal.BasisPose != first.Pose || cfg.AutoCapture.PlayerLocal.UpdatedAt != first.UpdatedAt {
		t.Fatalf("scheduled fallback = %+v, %v", cfg.AutoCapture.PlayerLocal, err)
	}
	cfg, err = l.PrepareCameraMove(l.cfg, appcore.CameraViewConfig{CoordinateSpace: "player_local"})
	if err != nil || cfg.AutoCapture.PlayerLocal.BasisPose != first.Pose || cfg.AutoCapture.PlayerLocal.UpdatedAt != first.UpdatedAt {
		t.Fatalf("move fallback = %+v, %v", cfg.AutoCapture.PlayerLocal, err)
	}
	refresh := l.BasisRefresher(l.cfg)
	if pose, stamp, err := refresh(); err != nil || pose != first.Pose || stamp != first.UpdatedAt {
		t.Errorf("in-frame refresh = %+v, %s, %v", pose, stamp, err)
	}
}

func TestLastKnownBasisKeepsValidPoseAndTimestampUntilRecovery(t *testing.T) {
	l := newBeaconLink(t)
	now := time.Now()
	// An invalid first update is not a default pose.
	l.avatarOSCBasisSamples = readyAvatarOSCBasisSamples(now)
	l.avatarOSCBasisSamples["avatar_beacon/coord/x"] = avatarOSCBasisSample{Float: math.NaN(), HasFloat: true, ReceivedAt: now}
	if _, err := l.FreshPlayerBasis(l.cfg); err == nil {
		t.Fatal("used invalid initial sample")
	}
	l.avatarOSCBasisSamples = readyAvatarOSCBasisSamples(now)
	first := l.AvatarBasis(l.cfg, now)
	l.avatarOSCBasisSamples["avatar_beacon/coord/x"] = avatarOSCBasisSample{Float: .9, HasFloat: true, ReceivedAt: now.Add(time.Second)}
	last := l.AvatarBasis(l.cfg, now.Add(time.Second))
	if !last.Fresh || first.Pose == last.Pose {
		t.Fatal("expected new valid position")
	}
	l.avatarOSCBasisSamples["avatar_beacon/coord/x"] = avatarOSCBasisSample{Float: math.NaN(), HasFloat: true, ReceivedAt: now.Add(2 * time.Second)}
	l.rebuildAvatarOSCBasisLocked(l.cfg, now.Add(2*time.Second), appcore.DiagnosticLogPath(l.configPath))
	for _, s := range []string{"invalid", "partial", "missing"} {
		if s == "partial" {
			delete(l.avatarOSCBasisSamples, "avatar_beacon/coord/x")
		}
		if s == "missing" {
			l.avatarOSCBasisSamples = nil
		}
		got := l.AvatarBasis(l.cfg, now.Add(4*time.Second))
		if got.Status != "last_known" || got.Fresh || got.Pose != last.Pose || got.UpdatedAt != last.UpdatedAt || got.AgeMS != 3000 {
			t.Errorf("%s: %+v", s, got)
		}
	}
	l.avatarOSCBasisSamples = readyAvatarOSCBasisSamples(now.Add(5 * time.Second))
	fresh := l.AvatarBasis(l.cfg, now.Add(5*time.Second))
	if !fresh.Fresh || fresh.Status != "ready" || fresh.Pose != first.Pose || fresh.UpdatedAt == first.UpdatedAt {
		t.Fatalf("recovery: %+v", fresh)
	}
}

func TestLastKnownBasisKeepsPoseAcrossAvatarChangeOnly(t *testing.T) {
	l := newBeaconLink(t)
	dir := t.TempDir()
	t.Setenv("USERPROFILE", dir)
	t.Setenv("LOCALAPPDATA", filepath.Join(dir, "AppData", "Local"))
	l.cfg.AutoCapture.Presence.WatchOutputLog = true
	l.cfg.AutoCapture.Presence.OutputLogDirectory = dir
	change := func(place, avatar string) {
		t.Helper()
		path := filepath.Join(dir, "output_log_test.txt")
		if err := os.WriteFile(path, []byte("Joining "+place+"\nLoading avatar "+avatar+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		// Windowsでサイズと更新時刻が両方変わらない連続更新を再現する。
		at := time.Unix(1700000000, 0)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	change("wrld_abc:17", "avtr_aaa")
	l.avatarOSCBasisSamples = readyAvatarOSCBasisSamples(now)
	last := l.AvatarBasis(l.cfg, now)
	if !last.Fresh {
		t.Fatal("no initial pose")
	}
	change("wrld_abc:17", "avtr_bbb")
	// The first coordinate after a change belongs to the new avatar.
	var data [4]byte
	put := func(k string, v float32) {
		binary.BigEndian.PutUint32(data[:], math.Float32bits(v))
		l.storeAvatarParameter("/avatar/parameters/avatar_beacon/"+k, ",f", data[:], now.Add(time.Second), appcore.DiagnosticLogPath(l.configPath), &summaryLogTimes{})
	}
	put("coord/x", .501)
	got := l.AvatarBasis(l.cfg, now.Add(time.Second))
	if got.Status != "last_known" || got.RawSampleCount != 1 || got.Pose != last.Pose || got.Fresh {
		t.Errorf("avatar changed: %+v", got)
	}
	put("coord/y", .501)
	put("coord/z", .501)
	put("forward/x", .5)
	put("forward/y", .5)
	put("forward/z", .501)
	got = l.AvatarBasis(l.cfg, now.Add(2*time.Second))
	if !got.Fresh || got.Pose == last.Pose || math.Abs(got.Pose.Position.X-2) > 0.001 {
		t.Errorf("avatar recovered: %+v", got)
	}
	for _, place := range []string{"wrld_abc:18", "wrld_def:18"} {
		change(place, "avtr_bbb")
		got = l.AvatarBasis(l.cfg, now.Add(4*time.Second))
		if got.Fresh || got.Status == "last_known" || got.UpdatedAt != "" || got.RawSampleCount != 0 {
			t.Fatalf("crossed instance: %+v", got)
		}
		if _, err := l.PrepareCapture(l.cfg); err == nil {
			t.Fatal("used previous instance")
		}
		l.avatarOSCBasisSamples = readyAvatarOSCBasisSamples(now.Add(5 * time.Second))
		_ = l.AvatarBasis(l.cfg, now.Add(5*time.Second))
	}
}

func TestLastKnownBasisRejectsOldPacketsAndSurvivesUnrelatedTraffic(t *testing.T) {
	l := newBeaconLink(t)
	now := time.Now()
	at := now.Add(-time.Hour)
	l.avatarOSCBasisSamples = readyAvatarOSCBasisSamples(at)
	first := l.AvatarBasis(l.cfg, at)
	if !first.Fresh {
		t.Fatal("missing initial sample")
	}
	l.storeAvatarOSCBasisSampleLocked("avatar_beacon/coord/x", avatarOSCBasisSample{HasFloat: true, Float: .8, ReceivedAt: at.Add(-time.Second)}, l.cfg)
	for i := 0; i < maxAvatarOSCSamples*2; i++ {
		l.storeAvatarOSCBasisSampleLocked(fmt.Sprintf("unrelated/%d", i), avatarOSCBasisSample{HasFloat: true, ReceivedAt: now}, l.cfg)
	}
	got := l.AvatarBasis(l.cfg, now)
	if got.RawSampleCount != maxAvatarOSCSamples || got.Pose != first.Pose || got.UpdatedAt != first.UpdatedAt || got.Status != "last_known" {
		t.Errorf("after unrelated events: %+v", got)
	}
	l.avatarOSCBasisSamples = nil
	got = l.AvatarBasis(l.cfg, now)
	if !got.usable() || got.Pose != first.Pose || got.AutoFallback {
		t.Errorf("after samples cleared: %+v", got)
	}
	l.cfg.AutoCapture.PlayerLocal.AvatarOSC.FreshnessSec = 9
	if !l.AvatarBasis(l.cfg, now).usable() {
		t.Error("changing freshness should retain pose")
	}
	l.cfg.AutoCapture.PlayerLocal.AvatarOSC.PositionScale *= 2
	if got := l.AvatarBasis(l.cfg, now); got.usable() || got.UpdatedAt != "" {
		t.Errorf("changed decoder used previous position: %+v", got)
	}
}

func TestLastKnownBasisDoesNotReplaceManualCalibration(t *testing.T) {
	l := newBeaconLink(t)
	now := time.Now()
	l.avatarOSCBasisSamples = readyAvatarOSCBasisSamples(now.Add(-time.Hour))
	if !l.AvatarBasis(l.cfg, now).usable() {
		t.Fatal("missing retained pose")
	}
	cfg := l.cfg
	cfg.AutoCapture.PlayerLocal.BasisSource = "manual"
	cfg.AutoCapture.PlayerLocal.BasisPose.Position.X = 5
	cfg.AutoCapture.PlayerLocal.Calibrated = true
	if got := l.PlayerBasis(cfg, now); got.Source != "manual" || got.Pose.Position.X != 5 || !got.Fresh {
		t.Fatalf("manual: %+v", got)
	}
	cfg.AutoCapture.PlayerLocal.Calibrated = false
	if got := l.PlayerBasis(cfg, now); got.usable() {
		t.Errorf("unexpected manual pose: %+v", got)
	}
}
