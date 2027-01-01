package vrclink

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
)

func cacheFixture(t *testing.T) (*testLink, func(string)) {
	t.Helper()
	l := newBeaconLink(t)
	dir := t.TempDir()
	t.Setenv("USERPROFILE", dir)
	t.Setenv("LOCALAPPDATA", filepath.Join(dir, "AppData", "Local"))
	l.cfg.AutoCapture.Presence.WatchOutputLog = true
	l.cfg.AutoCapture.Presence.OutputLogDirectory = dir
	setWorld := func(place string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "output_log_test.txt"), []byte("Joining "+place+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	setWorld("wrld_home:12345~private(usr_secret)\navtr_before")
	return l, setWorld
}

func saveTestAvatar(t *testing.T, l *testLink, at time.Time) PlayerBasisSnapshot {
	t.Helper()
	l.avatarOSCBasisSamples = readyAvatarOSCBasisSamples(at)
	got := l.PlayerBasis(l.cfg, at)
	if !got.Fresh {
		t.Fatal("no valid reference position")
	}
	l.Stop()
	return got
}

func TestAvatarCacheAcrossRestart(t *testing.T) {
	l, world := cacheFixture(t)
	const original = "unchanged config"
	if err := os.WriteFile(l.configPath, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-24 * time.Hour)
	old := saveTestAvatar(t, l, at)
	// A new position after the previous flush, followed by invalid data.
	at = at.Add(time.Minute)
	l.avatarOSCBasisSamples["avatar_beacon/coord/x"] = avatarOSCBasisSample{Float: .9, HasFloat: true, ReceivedAt: at}
	latest := l.PlayerBasis(l.cfg, at)
	if latest.Pose == old.Pose || !latest.Fresh {
		t.Fatal("no new position")
	}
	l.avatarOSCBasisSamples["avatar_beacon/coord/x"] = avatarOSCBasisSample{Float: math.NaN(), HasFloat: true, ReceivedAt: at.Add(time.Second)}
	l.PlayerBasis(l.cfg, at.Add(time.Second))
	l.Stop()
	data, err := os.ReadFile(l.avatarCache.path)
	if err != nil || strings.Contains(string(data), "wrld_home") || strings.Contains(string(data), "avtr_before") || strings.Contains(string(data), "usr_secret") {
		t.Fatalf("missing cache or raw metadata: %v", err)
	}
	if config, err := os.ReadFile(l.configPath); err != nil || string(config) != original {
		t.Fatal("config changed")
	}
	world("wrld_home:12345~private(usr_secret)\navtr_after")
	restarted := newTestLink(l.configPath, l.cfg)
	restarted.cfg.AutoCapture.PlayerLocal.AvatarOSC.FreshnessSec++
	got := restarted.PlayerBasis(restarted.cfg, time.Now())
	if got.Status != "last_known" || got.Pose != latest.Pose || got.UpdatedAt != latest.UpdatedAt || got.Fresh || got.AutoFallback || got.RawSampleCount != 0 || !restarted.LastReceivedAt().IsZero() {
		t.Fatalf("restored = %+v", got)
	}
	if _, ok := restarted.CameraFeedback(restarted.cfg).Head(); ok {
		t.Fatal("restored position treated as movement")
	}
	cfg, err := restarted.PrepareCapture(restarted.cfg)
	if err != nil || cfg.AutoCapture.PlayerLocal.BasisPose != latest.Pose || cfg.AutoCapture.PlayerLocal.UpdatedAt != latest.UpdatedAt || cfg.AutoCapture.Capture.PreplacedLocalAnchorEnabled() {
		t.Fatalf("capture: %v", err)
	}
	if pose, stamp, err := restarted.BasisRefresher(restarted.cfg)(); err != nil || pose != latest.Pose || stamp != latest.UpdatedAt {
		t.Fatal("in-frame refresh lost the persisted basis")
	}
	if pose, err := restarted.FreshPlayerBasis(restarted.cfg); err != nil || pose != latest.Pose {
		t.Fatal("Dolly route is missing its basis")
	}
	now := time.Now()
	restarted.HandlePacket(buildOSCFloatPacketForIntegration(testBeaconPath+"/coord/x", .6), now)
	if partial := restarted.PlayerBasis(restarted.cfg, now); partial.Fresh || partial.Pose != latest.Pose || partial.UpdatedAt != latest.UpdatedAt {
		t.Fatal("partial input changed the previous value")
	}
	for part, value := range map[string]float32{"coord/y": .55, "coord/z": .5, "forward/x": .5, "forward/y": .5, "forward/z": 1} {
		restarted.HandlePacket(buildOSCFloatPacketForIntegration(testBeaconPath+"/"+part, value), now)
	}
	fresh := restarted.PlayerBasis(restarted.cfg, now)
	if !fresh.Fresh || fresh.Pose == latest.Pose {
		t.Fatalf("live recovery: %+v", fresh)
	}
	restarted.Stop()
	again := newTestLink(l.configPath, l.cfg)
	if last := again.PlayerBasis(l.cfg, now); last.Pose != fresh.Pose || last.Fresh || last.UpdatedAt != fresh.UpdatedAt {
		t.Fatalf("second restart: %+v", last)
	}
}

func TestAvatarCacheRequiresConfirmedWorld(t *testing.T) {
	l, world := cacheFixture(t)
	at := time.Now().Add(-time.Hour)
	saveTestAvatar(t, l, at)
	unavailable := func(link *testLink) {
		t.Helper()
		if s := link.PlayerBasis(link.cfg, time.Now()); s.usable() || s.UpdatedAt != "" {
			t.Fatalf("unexpected basis: %+v", s)
		}
	}
	manual := newTestLink(l.configPath, l.cfg)
	manual.cfg.AutoCapture.PlayerLocal.BasisSource = "manual"
	manual.cfg.AutoCapture.PlayerLocal.Calibrated = true
	manual.cfg.AutoCapture.PlayerLocal.BasisPose = appcore.CameraPoseConfig{Position: appcore.CameraVector3Config{X: 10}}
	if got := manual.PlayerBasis(manual.cfg, time.Now()); got.Source != "manual" || got.Pose.Position.X != 10 {
		t.Fatal("overrode manual calibration")
	}
	other := newTestLink(l.configPath, l.cfg)
	other.cfg.AutoCapture.PlayerLocal.AvatarOSC.PositionScale = 750
	unavailable(other)
	off := newTestLink(l.configPath, l.cfg)
	off.cfg.AutoCapture.Presence.WatchOutputLog = false
	unavailable(off)
	world("wrld_elsewhere:12345~private(usr_secret)")
	unavailable(newTestLink(l.configPath, l.cfg))
	world("wrld_home:67890")
	unavailable(newTestLink(l.configPath, l.cfg))
	world("loading")
	delayed := newTestLink(l.configPath, l.cfg)
	unavailable(delayed)
	world("wrld_home")
	if got := delayed.PlayerBasis(l.cfg, time.Now()); got.Status != "last_known" {
		t.Fatal("did not retry when the world became known")
	}
	world("wrld_home:67890")
	unavailable(delayed)
	world("wrld_home:12345~private(usr_secret)")
	current := newTestLink(l.configPath, l.cfg)
	if !current.PlayerBasis(l.cfg, time.Now()).usable() {
		t.Fatal("missing expected cache")
	}
	world("loading")
	unavailable(current)
	world("wrld_foreign:12")
	unavailable(current)
	world("wrld_home:12345~private(usr_secret)")
	unavailable(current)
}

func TestAvatarCacheIgnoresUnusableFiles(t *testing.T) {
	l, _ := cacheFixture(t)
	at := time.Now()
	saveTestAvatar(t, l, at)
	raw, err := os.ReadFile(l.avatarCache.path)
	if err != nil {
		t.Fatal(err)
	}
	var record avatarBasisFile
	if err = json.Unmarshal(raw, &record); err != nil {
		t.Fatal(err)
	}
	record.Pose.Position.X++
	modified, _ := json.Marshal(record)
	for _, bad := range []string{"{}", "{", strings.Repeat(" ", 4096) + string(raw), string(modified)} {
		if err := os.WriteFile(l.avatarCache.path, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		restarted := newTestLink(l.configPath, l.cfg)
		if got := restarted.PlayerBasis(l.cfg, at); got.usable() {
			t.Fatalf("accepted damaged record: %+v", got)
		}
	}
	if err := os.WriteFile(l.avatarCache.path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if got := newTestLink(l.configPath, l.cfg).PlayerBasis(l.cfg, at.Add(-time.Minute)); got.usable() {
		t.Fatal("accepted future record")
	}
}

func TestAvatarCacheNeverBlocksLiveInput(t *testing.T) {
	l, world := cacheFixture(t)
	world("loading")
	at := time.Now().Add(-time.Second)
	saveTestAvatar(t, l, at)
	world("wrld_after:11")
	l.PlayerBasis(l.cfg, time.Now())
	l.Stop()
	if _, err := os.Stat(l.avatarCache.path); !os.IsNotExist(err) {
		t.Fatal("attached an unconfirmed sample to a later world")
	}
	if err := os.Mkdir(l.avatarCache.path, 0700); err != nil {
		t.Fatal(err)
	}
	latest := saveTestAvatar(t, l, time.Now())
	if !l.avatarCache.failed || !latest.Fresh {
		t.Fatal("expected a failed write and live input")
	}
	if _, err := l.PrepareCapture(l.cfg); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(l.avatarCache.path); err != nil {
		t.Fatal(err)
	}
	l.flushAvatarCache()
	got := newTestLink(l.configPath, l.cfg).PlayerBasis(l.cfg, time.Now())
	if got.Pose != latest.Pose || got.Status != "last_known" {
		t.Fatal("write did not recover")
	}
}

func TestAvatarCacheDoesNotBlockStartupQuery(t *testing.T) {
	l, calls := queryFixture(t, nil)
	last := saveTestAvatar(t, l, time.Now().Add(-time.Minute))
	restarted := newTestLink(l.configPath, l.cfg)
	if got := restarted.PlayerBasis(l.cfg, time.Now()); got.Status != "last_known" {
		t.Fatal("no restart fallback")
	}
	restarted.tryAvatarQuery(t.Context(), restarted.receiverSeq)
	got := restarted.PlayerBasis(l.cfg, time.Now())
	if calls.Load() != 2 || !got.Fresh || got.Pose == last.Pose || got.Pose.Position.X != 500 {
		t.Fatalf("OSCQuery did not supersede restored pose: %+v", got)
	}
}

func TestAvatarCachePeriodicAndShutdown(t *testing.T) {
	l, _ := cacheFixture(t)
	l.cfg.AutoCapture.OSC.ReceivePort = freeUDPPortForTest(t)
	l.Restart(t.Context(), l.cfg)
	defer stopReceiverForTest(l)
	waitForOSCReceiverStart(t, appcore.DiagnosticLogPath(l.configPath))
	now := time.Now()
	for part, value := range map[string]float32{"coord/x": .625, "coord/y": .55, "coord/z": .5, "forward/x": .5, "forward/y": .5, "forward/z": 1} {
		l.HandlePacket(buildOSCFloatPacketForIntegration(testBeaconPath+"/"+part, value), now)
	}
	// A crash should leave a recent checkpoint even without Stop.
	for deadline := time.Now().Add(7 * time.Second); ; {
		if _, err := os.Stat(l.avatarCache.path); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no checkpoint while receiving")
		}
		time.Sleep(30 * time.Millisecond)
	}
	if first := newTestLink(l.configPath, l.cfg).PlayerBasis(l.cfg, time.Now()); first.Status != "last_known" || first.Pose.Position.X != 250 {
		t.Fatalf("checkpoint: %+v", first)
	}
	l.HandlePacket(buildOSCFloatPacketForIntegration(testBeaconPath+"/coord/x", .75), time.Now())
	l.Stop()
	if latest := newTestLink(l.configPath, l.cfg).PlayerBasis(l.cfg, time.Now()); latest.Status != "last_known" || latest.Pose.Position.X != 500 {
		t.Fatalf("shutdown: %+v", latest)
	}
}
