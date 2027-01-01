package vrclink

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
	"github.com/hatolife/ClipForVRChat/internal/collage"
)

// testLink は受信処理が参照する設定を差し替えられるLinkを表す。
type testLink struct {
	*Link
	cfg appcore.Config
}

func newTestLink(configPath string, cfg appcore.Config) *testLink {
	link := &testLink{cfg: cfg}
	link.Link = New(configPath, func() appcore.Config { return link.cfg }, nil)
	return link
}

func TestWorldMetadataLogFieldsRedactsInstanceID(t *testing.T) {
	worldID, instanceID := worldMetadataLogFields(appcore.AutoCaptureVRChatMetadata{
		WorldID:    "wrld_abc",
		InstanceID: "12345~private(usr_abc)~nonce(secret)",
	})
	if worldID != "wrld_abc" {
		t.Fatalf("worldID = %q", worldID)
	}
	if instanceID != "<redacted-vrchat-instance-id>" {
		t.Fatalf("instanceID = %q, want redacted", instanceID)
	}
}

func TestLinkLatestPlayerLocalBasisAvatarOSC(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	link := newTestLink(configPath, appcore.Config{})
	now := time.Date(2026, 7, 2, 12, 0, 0, 0, time.UTC)
	link.cfg.AutoCapture.PlayerLocal.BasisSource = appcore.PlayerLocalBasisSourceAvatarOSC
	link.cfg.AutoCapture.PlayerLocal.AvatarOSC.PositionScale = 1000
	link.cfg.AutoCapture.PlayerLocal.AvatarOSC.InvertMagnitude = true
	link.cfg.AutoCapture.PlayerLocal.AvatarOSC.PositiveFlagThreshold = 0
	link.cfg.AutoCapture.PlayerLocal.AvatarOSC.MaxAbsPosition = 2000
	link.cfg.AutoCapture.PlayerLocal.AvatarOSC.MaxAbsForward = 2000
	link.cfg.AutoCapture.PlayerLocal.AvatarOSC.FreshnessSec = 3
	link.avatarOSCBasisSamples = map[string]avatarOSCBasisSample{
		"avatar_beacon/coord/x":       {Float: 0.877, HasFloat: true, ReceivedAt: now.Add(-time.Second)},
		"avatar_beacon/coord/xSign":   {Float: 1, HasFloat: true, ReceivedAt: now.Add(-time.Second)},
		"avatar_beacon/coord/y":       {Float: 0.544, HasFloat: true, ReceivedAt: now.Add(-time.Second)},
		"avatar_beacon/coord/ySign":   {Float: 0, HasFloat: true, ReceivedAt: now.Add(-time.Second)},
		"avatar_beacon/coord/z":       {Float: 0.211, HasFloat: true, ReceivedAt: now.Add(-time.Second)},
		"avatar_beacon/coord/zSign":   {Float: 1, HasFloat: true, ReceivedAt: now.Add(-time.Second)},
		"avatar_beacon/forward/x":     {Float: 1, HasFloat: true, ReceivedAt: now.Add(-time.Second)},
		"avatar_beacon/forward/xSign": {Float: 1, HasFloat: true, ReceivedAt: now.Add(-time.Second)},
		"avatar_beacon/forward/y":     {Float: 0.5, HasFloat: true, ReceivedAt: now.Add(-time.Second)},
		"avatar_beacon/forward/ySign": {Float: 1, HasFloat: true, ReceivedAt: now.Add(-time.Second)},
		"avatar_beacon/forward/z":     {Float: 0, HasFloat: true, ReceivedAt: now.Add(-time.Second)},
		"avatar_beacon/forward/zSign": {Float: 1, HasFloat: true, ReceivedAt: now.Add(-time.Second)},
	}

	got := link.latestPlayerLocalBasisLocked(link.cfg, now)
	if got.Source != "avatar_osc" || got.Status != "ready" || !got.Fresh {
		t.Fatalf("snapshot = %+v", got)
	}
	if got.ParameterPrefix != "avatar_beacon" || got.RawSampleCount != 12 || got.LastReceivedAddress == "" {
		t.Fatalf("unexpected raw OSC status: %+v", got)
	}
	if math.Abs(got.Pose.Position.X-123) > 0.000001 || math.Abs(got.Pose.Position.Y+456) > 0.000001 || math.Abs(got.Pose.Position.Z-789) > 0.000001 {
		t.Fatalf("pose = %+v", got.Pose)
	}
	if math.Abs(got.Pose.Rotation.Y) > 0.000001 {
		t.Fatalf("rotation = %+v", got.Pose.Rotation)
	}
}

func TestLinkAvatarOSCBasisStatusResolvesEvenWhenManualBasisMissing(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	link := newTestLink(configPath, appcore.Config{})
	now := time.Date(2026, 7, 3, 12, 0, 0, 0, time.UTC)
	link.cfg.AutoCapture.PlayerLocal.BasisSource = appcore.PlayerLocalBasisSourceManual
	link.cfg.AutoCapture.PlayerLocal.Calibrated = false
	link.cfg.AutoCapture.PlayerLocal.AvatarOSC.FreshnessSec = 3
	link.avatarOSCBasisSamples = map[string]avatarOSCBasisSample{
		"avatar_beacon/coord/x":       {Float: 0.8, HasFloat: true, ReceivedAt: now.Add(-time.Second)},
		"avatar_beacon/coord/xSign":   {Float: 1, HasFloat: true, ReceivedAt: now.Add(-time.Second)},
		"avatar_beacon/coord/y":       {Float: 0.5, HasFloat: true, ReceivedAt: now.Add(-time.Second)},
		"avatar_beacon/coord/ySign":   {Float: 1, HasFloat: true, ReceivedAt: now.Add(-time.Second)},
		"avatar_beacon/coord/z":       {Float: 0.2, HasFloat: true, ReceivedAt: now.Add(-time.Second)},
		"avatar_beacon/coord/zSign":   {Float: 1, HasFloat: true, ReceivedAt: now.Add(-time.Second)},
		"avatar_beacon/forward/x":     {Float: 0, HasFloat: true, ReceivedAt: now.Add(-time.Second)},
		"avatar_beacon/forward/xSign": {Float: 1, HasFloat: true, ReceivedAt: now.Add(-time.Second)},
		"avatar_beacon/forward/y":     {Float: 0, HasFloat: true, ReceivedAt: now.Add(-time.Second)},
		"avatar_beacon/forward/ySign": {Float: 1, HasFloat: true, ReceivedAt: now.Add(-time.Second)},
		"avatar_beacon/forward/z":     {Float: 1, HasFloat: true, ReceivedAt: now.Add(-time.Second)},
		"avatar_beacon/forward/zSign": {Float: 1, HasFloat: true, ReceivedAt: now.Add(-time.Second)},
	}

	got := link.latestAvatarOSCBasisSnapshotLocked(link.cfg, now)
	if got.Source != "avatar_osc" || got.Status != "ready" || !got.Fresh {
		t.Fatalf("snapshot = %+v, want ready avatar_osc", got)
	}
	if strings.Contains(got.Error, "プレイヤー基準位置") {
		t.Fatalf("error = %q, want no manual basis error", got.Error)
	}
}

func TestLinkAvatarOSCBasisStatusUsesLastReadyBasisWhenNotMoving(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	link := newTestLink(configPath, appcore.Config{})
	now := time.Date(2026, 7, 4, 4, 35, 50, 0, time.UTC)
	link.cfg.AutoCapture.PlayerLocal.BasisSource = appcore.PlayerLocalBasisSourceAvatarOSC
	link.cfg.AutoCapture.PlayerLocal.AvatarOSC.FreshnessSec = 3
	staleAt := now.Add(-31 * time.Second)
	link.avatarOSCBasisSamples = map[string]avatarOSCBasisSample{
		"avatar_beacon/coord/x":       {Float: 0.8, HasFloat: true, ReceivedAt: staleAt},
		"avatar_beacon/coord/xSign":   {Float: 1, HasFloat: true, ReceivedAt: staleAt},
		"avatar_beacon/coord/y":       {Float: 0.5, HasFloat: true, ReceivedAt: staleAt},
		"avatar_beacon/coord/ySign":   {Float: 1, HasFloat: true, ReceivedAt: staleAt},
		"avatar_beacon/coord/z":       {Float: 0.2, HasFloat: true, ReceivedAt: staleAt},
		"avatar_beacon/coord/zSign":   {Float: 1, HasFloat: true, ReceivedAt: staleAt},
		"avatar_beacon/forward/x":     {Float: 1, HasFloat: true, ReceivedAt: staleAt},
		"avatar_beacon/forward/xSign": {Float: 1, HasFloat: true, ReceivedAt: staleAt},
		"avatar_beacon/forward/y":     {Float: 0, HasFloat: true, ReceivedAt: staleAt},
		"avatar_beacon/forward/ySign": {Float: 1, HasFloat: true, ReceivedAt: staleAt},
		"avatar_beacon/forward/z":     {Float: 0, HasFloat: true, ReceivedAt: staleAt},
		"avatar_beacon/forward/zSign": {Float: 1, HasFloat: true, ReceivedAt: staleAt},
		"Ahoge_Angle":                 {Float: 0.4, HasFloat: true, ReceivedAt: now},
	}

	got := link.latestAvatarOSCBasisSnapshotLocked(link.cfg, now)
	if got.Status != "last_known" || got.Fresh || !got.usable() || got.AgeMS != 31000 {
		t.Fatalf("snapshot = %+v, want last usable pose without refreshing age", got)
	}
	if got.AutoFallback {
		t.Fatalf("autoFallback = true, want false after AvatarBeacon was received")
	}
	if got.LastReceivedAddress != "Ahoge_Angle" {
		t.Fatalf("last address = %q, want Ahoge_Angle", got.LastReceivedAddress)
	}
}

func TestLinkAvatarOSCBasisUnrelatedParameterDoesNotSuppressAutoFallback(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	cfg := appcore.DefaultConfig()
	cfg.AutoCapture.PlayerLocal.BasisSource = appcore.PlayerLocalBasisSourceAvatarOSC
	cfg.AutoCapture.Capture.AutoEnablePreplaced = true
	cfg.AutoCapture.Capture.AutoEnablePreplacedAfterMinutes = 1
	link := newTestLink(configPath, cfg)
	now := time.Date(2026, 7, 4, 4, 35, 50, 0, time.UTC)
	link.avatarOSCContextAt = now.Add(-2 * time.Minute)
	link.avatarOSCBasisSamples = map[string]avatarOSCBasisSample{
		"GestureLeft": {Float: 1, HasFloat: true, ReceivedAt: now},
	}

	got := link.latestAvatarOSCBasisSnapshotLocked(cfg, now)
	if !got.AutoFallback {
		t.Fatalf("snapshot = %+v, want unrelated parameter not to suppress fallback", got)
	}
}

func TestLinkStoreAvatarOSCBasisSampleBoundsCache(t *testing.T) {
	link := newTestLink(filepath.Join(t.TempDir(), "config.json"), appcore.DefaultConfig())
	now := time.Date(2026, 7, 4, 4, 35, 50, 0, time.UTC)
	for i := 0; i < maxAvatarOSCSamples+20; i++ {
		link.storeAvatarOSCBasisSampleLocked(fmt.Sprintf("Junk/%03d", i), avatarOSCBasisSample{Float: float64(i), HasFloat: true, ReceivedAt: now.Add(time.Duration(i) * time.Millisecond)}, link.cfg)
	}
	if len(link.avatarOSCBasisSamples) != maxAvatarOSCSamples {
		t.Fatalf("sample count = %d, want %d", len(link.avatarOSCBasisSamples), maxAvatarOSCSamples)
	}
}

func TestLinkRebuildAvatarOSCBasisDoesNotRepeatPartialLog(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	logPath := appcore.DiagnosticLogPath(configPath)
	link := newTestLink(configPath, appcore.Config{})
	now := time.Date(2026, 7, 3, 12, 0, 0, 0, time.UTC)
	link.avatarOSCBasisSamples = map[string]avatarOSCBasisSample{
		"avatar_beacon/coord/x": {Float: 0.8, HasFloat: true, ReceivedAt: now},
	}

	link.rebuildAvatarOSCBasisLocked(link.cfg, now, logPath)
	link.rebuildAvatarOSCBasisLocked(link.cfg, now.Add(10*time.Millisecond), logPath)

	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(data), "avatar osc basis resolve status"); got != 1 {
		t.Fatalf("partial log count = %d, want 1; log=%s", got, string(data))
	}
}

func TestOSCForwarderForwardsPacket(t *testing.T) {
	receiver := listenUDPForTest(t)
	cfg := appcore.DefaultConfig().AutoCapture.OSC
	cfg.Forward.Enabled = true
	cfg.Forward.Mode = appcore.OSCForwardModeAll
	cfg.Forward.Targets = []appcore.OSCForwardTarget{{Host: "127.0.0.1", Port: receiver.LocalAddr().(*net.UDPAddr).Port}}

	forwarder := newOSCForwarder(cfg, &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 9001}, appcore.DiagnosticLogPath(filepath.Join(t.TempDir(), "config.json")), nil)
	defer forwarder.Close()

	packet := []byte("/avatar/parameters/test\x00\x00\x00\x00,T\x00\x00")
	forwarder.Forward(packet, "/avatar/parameters/test", true)

	got := readUDPForTest(t, receiver)
	if string(got) != string(packet) {
		t.Fatalf("forwarded packet = %q, want %q", got, packet)
	}
}

func TestOSCForwarderUnhandledOnlySkipsHandledPacket(t *testing.T) {
	receiver := listenUDPForTest(t)
	cfg := appcore.DefaultConfig().AutoCapture.OSC
	cfg.Forward.Enabled = true
	cfg.Forward.Mode = appcore.OSCForwardModeUnhandledOnly
	cfg.Forward.Targets = []appcore.OSCForwardTarget{{Host: "127.0.0.1", Port: receiver.LocalAddr().(*net.UDPAddr).Port}}

	forwarder := newOSCForwarder(cfg, &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 9001}, appcore.DiagnosticLogPath(filepath.Join(t.TempDir(), "config.json")), nil)
	defer forwarder.Close()

	forwarder.Forward([]byte("/avatar/parameters/test\x00\x00\x00\x00,T\x00\x00"), "/avatar/parameters/test", true)
	_ = receiver.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	buf := make([]byte, 256)
	if n, _, err := receiver.ReadFromUDP(buf); err == nil {
		t.Fatalf("unexpected forwarded packet bytes=%d", n)
	}
}

func TestOSCForwarderSkipsSelfTarget(t *testing.T) {
	cfg := appcore.DefaultConfig().AutoCapture.OSC
	cfg.Forward.Enabled = true
	cfg.Forward.Targets = []appcore.OSCForwardTarget{{Host: "127.0.0.1", Port: 9001}}

	forwarder := newOSCForwarder(cfg, &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 9001}, appcore.DiagnosticLogPath(filepath.Join(t.TempDir(), "config.json")), nil)
	defer forwarder.Close()

	if len(forwarder.targets) != 0 {
		t.Fatalf("targets = %d, want 0", len(forwarder.targets))
	}
}

func TestOSCForwarderSkipsWildcardLocalSelfTarget(t *testing.T) {
	ifaces, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	var localIP net.IP
	for _, iface := range ifaces {
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipNet, ok := addr.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipNet.IP
			if ip == nil || ip.IsLoopback() || ip.IsUnspecified() {
				continue
			}
			if v4 := ip.To4(); v4 != nil {
				localIP = v4
				break
			}
		}
		if localIP != nil {
			break
		}
	}
	if localIP == nil {
		t.Skip("no non-loopback local IPv4 address")
	}
	if !sameOSCForwardEndpoint(&net.UDPAddr{IP: net.IPv4zero, Port: 9001}, &net.UDPAddr{IP: localIP, Port: 9001}) {
		t.Fatalf("wildcard listener should treat local same-port target %s as self", localIP)
	}
}

func TestLinkOSCLogEntriesAreBounded(t *testing.T) {
	link := newTestLink(filepath.Join(t.TempDir(), "config.json"), appcore.Config{})
	for i := 0; i < maxLogEntries+50; i++ {
		link.log.record(LogEntry{Direction: "receive", Address: fmt.Sprintf("/test/%d", i)})
	}
	got := link.ReceiveLog()
	if len(got) != maxLogEntries {
		t.Fatalf("entries = %d, want %d", len(got), maxLogEntries)
	}
	if got[0].Address != "/test/50" || got[len(got)-1].Address != "/test/1049" {
		t.Fatalf("unexpected ring contents: first=%q last=%q", got[0].Address, got[len(got)-1].Address)
	}
}

func TestLinkOSCSendLogEntriesAreSeparateFromReceiveLog(t *testing.T) {
	link := newTestLink(filepath.Join(t.TempDir(), "config.json"), appcore.Config{})
	link.log.record(LogEntry{Direction: "send", Address: "/avatar/parameters/debug", Target: "127.0.0.1:9000"})
	for i := 0; i < maxLogEntries+50; i++ {
		link.log.record(LogEntry{Direction: "receive", Address: fmt.Sprintf("/test/%d", i)})
	}

	receiveLog := link.ReceiveLog()
	if len(receiveLog) != maxLogEntries {
		t.Fatalf("receive entries = %d, want %d", len(receiveLog), maxLogEntries)
	}
	for _, entry := range receiveLog {
		if entry.Direction == "send" {
			t.Fatalf("receive log contains send entry: %+v", entry)
		}
	}
	sendLog := link.SendLog()
	if len(sendLog) != 1 {
		t.Fatalf("send entries = %d, want 1: %+v", len(sendLog), sendLog)
	}
	if sendLog[0].Address != "/avatar/parameters/debug" {
		t.Fatalf("send address = %q", sendLog[0].Address)
	}
}

func listenUDPForTest(t *testing.T) *net.UDPConn {
	t.Helper()
	addr, err := net.ResolveUDPAddr("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.ListenUDP("udp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = conn.Close()
	})
	return conn
}

func freeUDPPortForTest(t *testing.T) int {
	t.Helper()
	conn := listenUDPForTest(t)
	port := conn.LocalAddr().(*net.UDPAddr).Port
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	return port
}

func readUDPForTest(t *testing.T, conn *net.UDPConn) []byte {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	buf := make([]byte, 256)
	n, _, err := conn.ReadFromUDP(buf)
	if err != nil {
		t.Fatal(err)
	}
	return append([]byte(nil), buf[:n]...)
}

func TestLinkRestartKeepsSameEndpoint(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	logPath := appcore.DiagnosticLogPath(configPath)
	link := newTestLink(configPath, appcore.Config{})
	cfg := appcore.DefaultConfig()
	cfg.AutoCapture.OSC.ReceivePort = freeUDPPortForTest(t)
	cancelCalled := false
	link.cancel = func() {
		cancelCalled = true
	}
	link.receiverHost = "127.0.0.1"
	link.receiverPort = cfg.AutoCapture.OSC.ReceivePort
	link.receiverLogPath = logPath
	link.receiverForwardKey = oscForwardConfigKey(cfg.AutoCapture.OSC.Forward)
	link.receiverSeq = 7

	link.Restart(context.Background(), cfg)

	if cancelCalled {
		t.Fatal("receiver was canceled for the same endpoint")
	}
	if link.cancel == nil || link.receiverHost != "127.0.0.1" || link.receiverPort != cfg.AutoCapture.OSC.ReceivePort || link.receiverSeq != 7 {
		t.Fatalf("receiver state changed: cancel=%v host=%q port=%d seq=%d", link.cancel != nil, link.receiverHost, link.receiverPort, link.receiverSeq)
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "auto-capture osc receiver keep") {
		t.Fatalf("keep log missing: %s", string(data))
	}
}

func TestLinkRestartRestartsWhenForwardConfigChanges(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	logPath := appcore.DiagnosticLogPath(configPath)
	link := newTestLink(configPath, appcore.Config{})
	cfg := appcore.DefaultConfig()
	cfg.AutoCapture.OSC.ReceivePort = freeUDPPortForTest(t)
	cancelCalled := false
	link.cancel = func() {
		cancelCalled = true
	}
	link.receiverHost = "127.0.0.1"
	link.receiverPort = cfg.AutoCapture.OSC.ReceivePort
	link.receiverLogPath = logPath
	link.receiverForwardKey = oscForwardConfigKey(appcore.OSCForwardConfig{Enabled: false, Mode: appcore.OSCForwardModeAll})
	link.receiverSeq = 7

	cfg.AutoCapture.OSC.Forward.Enabled = true
	cfg.AutoCapture.OSC.Forward.Targets = []appcore.OSCForwardTarget{{Host: "127.0.0.1", Port: 9101}}
	link.Restart(context.Background(), cfg)
	defer stopReceiverForTest(link)

	if !cancelCalled {
		t.Fatal("receiver was not canceled after forward config changed")
	}
	if link.receiverForwardKey != oscForwardConfigKey(cfg.AutoCapture.OSC.Forward) {
		t.Fatal("forward config key was not updated")
	}
}

func stopReceiverForTest(link *testLink) {
	link.mu.Lock()
	done := link.receiverDone
	link.stopLocked()
	link.mu.Unlock()
	if done == nil {
		return
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		panic("camera pose receiver did not stop")
	}
}

func TestLinkAvatarOSCBasisAddressAffectsBasisOnlyForConfiguredAxes(t *testing.T) {
	cfg := appcore.DefaultConfig()

	for _, address := range []string{
		"/avatar/parameters/avatar_beacon/coord/x",
		"/avatar/parameters/avatar_beacon/coord/xSign",
		"/avatar/parameters/avatar_beacon/forward/z",
		"/avatar/parameters/avatar_beacon/forward/zSign",
	} {
		if !avatarOSCBasisAddressAffectsBasis(address, cfg) {
			t.Fatalf("%s should affect AvatarBeacon basis", address)
		}
	}
	for _, address := range []string{
		"/avatar/parameters/GestureLeft",
		"/avatar/parameters/Viseme",
		"/avatar/parameters/avatar_beacon/coord/debug",
	} {
		if avatarOSCBasisAddressAffectsBasis(address, cfg) {
			t.Fatalf("%s should not affect AvatarBeacon basis", address)
		}
	}
}

func TestLinkAvatarOSCSessionResetsWhenWorldAvatarContextChanges(t *testing.T) {
	logDir := t.TempDir()
	logPath := filepath.Join(logDir, "output_log_2026-07-07.txt")
	if err := os.WriteFile(logPath, []byte("Joining wrld_aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee:1\nLoading avatar avtr_11111111-2222-3333-4444-555555555555\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := appcore.DefaultConfig()
	cfg.AutoCapture.Presence.WatchOutputLog = true
	cfg.AutoCapture.Presence.OutputLogDirectory = logDir
	link := newTestLink(filepath.Join(t.TempDir(), "config.json"), cfg)
	now := time.Now()
	link.avatarOSCBasisSamples = readyAvatarOSCBasisSamples(now)
	_ = link.latestAvatarOSCBasisSnapshotLocked(cfg, now)
	if len(link.avatarOSCBasisSamples) == 0 {
		t.Fatal("basis samples were reset before context changed")
	}

	if err := os.WriteFile(logPath, []byte("Joining wrld_ffffffff-bbbb-cccc-dddd-eeeeeeeeeeee:2\nLoading avatar avtr_99999999-2222-3333-4444-555555555555\n"), 0600); err != nil {
		t.Fatal(err)
	}
	_ = link.latestAvatarOSCBasisSnapshotLocked(cfg, now.Add(time.Second))
	if len(link.avatarOSCBasisSamples) != 0 {
		t.Fatalf("basis samples were not reset after context change: %d", len(link.avatarOSCBasisSamples))
	}
}

func TestLinkFormatAvatarOSCBasisValuesOmitsDebugPing(t *testing.T) {
	link := newTestLink(filepath.Join(t.TempDir(), "config.json"), appcore.Config{})
	cfg := appcore.DefaultConfig()
	got := link.formatAvatarOSCBasisValuesLocked(cfg)

	if strings.Contains(got, "avatar_beacon/debug/ping") {
		t.Fatalf("summary values include removed debug ping: %q", got)
	}
	for _, want := range []string{"avatar_beacon/coord/x=<missing>", "avatar_beacon/forward/z=<missing>"} {
		if !strings.Contains(got, want) {
			t.Fatalf("summary values = %q, want %q", got, want)
		}
	}
}

func TestLinkAvatarOSCBasisStatusSupportsMainWithoutSignParameters(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	link := newTestLink(configPath, appcore.Config{})
	now := time.Date(2026, 7, 7, 12, 0, 0, 0, time.UTC)
	link.cfg.AutoCapture.PlayerLocal.BasisSource = appcore.PlayerLocalBasisSourceAvatarOSC
	link.cfg.AutoCapture.PlayerLocal.AvatarOSC.PositionScale = 1000
	link.cfg.AutoCapture.PlayerLocal.AvatarOSC.InvertMagnitude = true
	link.cfg.AutoCapture.PlayerLocal.AvatarOSC.PositiveFlagThreshold = 0
	link.cfg.AutoCapture.PlayerLocal.AvatarOSC.MaxAbsPosition = 2000
	link.cfg.AutoCapture.PlayerLocal.AvatarOSC.MaxAbsForward = 2000
	link.cfg.AutoCapture.PlayerLocal.AvatarOSC.FreshnessSec = 3
	link.avatarOSCBasisSamples = map[string]avatarOSCBasisSample{
		"avatar_beacon/coord/x":   {Float: 0.75, HasFloat: true, ReceivedAt: now.Add(-time.Second)}, // +0.5
		"avatar_beacon/coord/y":   {Float: 0.25, HasFloat: true, ReceivedAt: now.Add(-time.Second)}, // -0.5
		"avatar_beacon/coord/z":   {Float: 0.5, HasFloat: true, ReceivedAt: now.Add(-time.Second)},  // 0
		"avatar_beacon/forward/x": {Float: 1, HasFloat: true, ReceivedAt: now.Add(-time.Second)},    // +1
		"avatar_beacon/forward/y": {Float: 0.5, HasFloat: true, ReceivedAt: now.Add(-time.Second)},  // 0
		"avatar_beacon/forward/z": {Float: 0.5, HasFloat: true, ReceivedAt: now.Add(-time.Second)},  // 0
	}

	got := link.latestAvatarOSCBasisSnapshotLocked(link.cfg, now)
	if got.Source != "avatar_osc" || got.Status != "ready" || !got.Fresh {
		t.Fatalf("snapshot = %+v, want ready avatar_osc", got)
	}
	if got.RawSampleCount != 6 {
		t.Fatalf("RawSampleCount = %d, want 6", got.RawSampleCount)
	}
	if math.Abs(got.Pose.Position.X-500) > 0.000001 || math.Abs(got.Pose.Position.Y+500) > 0.000001 || math.Abs(got.Pose.Position.Z) > 0.000001 {
		t.Fatalf("pose = %+v", got.Pose)
	}
	if math.Abs(got.Pose.Rotation.Y-90) > 0.000001 {
		t.Fatalf("rotation = %+v", got.Pose.Rotation)
	}
}

func TestLinkAvatarOSCBasisStatusMigratesLegacyCoordPrefixToAvatarBeacon(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	link := newTestLink(configPath, appcore.Config{})
	now := time.Date(2026, 7, 7, 12, 0, 0, 0, time.UTC)
	link.cfg.AutoCapture.PlayerLocal.BasisSource = appcore.PlayerLocalBasisSourceAvatarOSC
	link.cfg.AutoCapture.PlayerLocal.AvatarOSC = appcore.DefaultConfig().AutoCapture.PlayerLocal.AvatarOSC
	link.cfg.AutoCapture.PlayerLocal.AvatarOSC.ParameterPrefix = "coord"
	link.avatarOSCBasisSamples = map[string]avatarOSCBasisSample{
		"avatar_beacon/coord/x":   {Float: 0.75, HasFloat: true, ReceivedAt: now.Add(-time.Second)},
		"avatar_beacon/coord/y":   {Float: 0.25, HasFloat: true, ReceivedAt: now.Add(-time.Second)},
		"avatar_beacon/coord/z":   {Float: 0.5, HasFloat: true, ReceivedAt: now.Add(-time.Second)},
		"avatar_beacon/forward/x": {Float: 1, HasFloat: true, ReceivedAt: now.Add(-time.Second)},
		"avatar_beacon/forward/y": {Float: 0.5, HasFloat: true, ReceivedAt: now.Add(-time.Second)},
		"avatar_beacon/forward/z": {Float: 0.5, HasFloat: true, ReceivedAt: now.Add(-time.Second)},
	}

	got := link.latestAvatarOSCBasisSnapshotLocked(link.cfg, now)
	if got.Status != "ready" || got.ParameterPrefix != "avatar_beacon" {
		t.Fatalf("snapshot = %+v, want ready with migrated avatar_beacon prefix", got)
	}
}

func TestLatestAvatarOSCBasisParameterIgnoresOtherParameters(t *testing.T) {
	now := time.Date(2026, 7, 4, 6, 0, 0, 0, time.UTC)
	l := newBeaconLink(t)
	l.avatarOSCBasisSamples = map[string]avatarOSCBasisSample{
		"avatar_beacon/coord/x":   {Float: 1, HasFloat: true, ReceivedAt: now.Add(-30 * time.Second)},
		"avatar_beacon/coord/y":   {Float: 1, HasFloat: true, ReceivedAt: now.Add(-20 * time.Second)},
		"avatar_beacon/coord/z":   {Float: 1, HasFloat: true, ReceivedAt: now.Add(-10 * time.Second)},
		"avatar_beacon/forward/y": {Float: 1, HasFloat: true, ReceivedAt: now.Add(-time.Second)},
		"Ahoge_Angle":             {Float: 1, HasFloat: true, ReceivedAt: now},
	}
	_, got := l.latestAvatarOSCBasisParameterSampleLocked(l.cfg)
	if !got.Equal(now.Add(-time.Second)) {
		t.Fatalf("latest basis timestamp = %s, want %s", got, now.Add(-time.Second))
	}
}

func TestFormatOSCLogValuesIncludesUnsupportedAndRemainingPayload(t *testing.T) {
	payload := make([]byte, 0, 24)
	payload = binary.BigEndian.AppendUint32(payload, math.Float32bits(0.4))
	negativeTwo := int32(-2)
	payload = binary.BigEndian.AppendUint32(payload, uint32(negativeTwo))
	payload = append(payload, []byte("hello\x00\x00\x00")...)
	payload = append(payload, 0xaa, 0xbb)

	got := formatOSCLogValues(",fisTz", payload)
	for _, want := range []string{"0.4", "-2", `"hello"`, "true", "<unsupported:z>", "remaining_hex=aabb"} {
		if !strings.Contains(got, want) {
			t.Fatalf("formatOSCLogValues = %q, want %q", got, want)
		}
	}
}

func TestLinkLogsAvatarBeaconVersionOSCOncePerVersion(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	logPath := appcore.DiagnosticLogPath(configPath)
	link := newTestLink(configPath, appcore.Config{})
	payload := oscStringPayloadForTest("v0.1.8-b8")

	link.logAvatarBeaconVersionOSC(logPath, "/avatar/parameters/AvatarBeacon/version", ",s", payload)
	link.logAvatarBeaconVersionOSC(logPath, "/avatar/parameters/AvatarBeacon/version", ",s", payload)

	text, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	got := string(text)
	if strings.Count(got, "avatarbeacon version osc received") != 1 || !strings.Contains(got, `version="v0.1.8-b8"`) {
		t.Fatalf("log = %q, want one AvatarBeacon version entry", got)
	}
}

func oscStringPayloadForTest(value string) []byte {
	payload := append([]byte(value), 0)
	for len(payload)%4 != 0 {
		payload = append(payload, 0)
	}
	return payload
}

func TestHexPreviewTruncatesLongPayload(t *testing.T) {
	got := hexPreview([]byte{0x00, 0x11, 0x22, 0x33}, 2)
	if got != "0011..." {
		t.Fatalf("hexPreview = %q", got)
	}
}

func TestLinkPrepareCaptureKeepsFallbackOffAfterAvatarBeaconTimeout(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	link := newTestLink(configPath, appcore.Config{})
	now := time.Now()
	link.cfg.AutoCapture.PlayerLocal.BasisSource = appcore.PlayerLocalBasisSourceAvatarOSC
	link.cfg.AutoCapture.PlayerLocal.AvatarOSC.FreshnessSec = 3
	link.cfg.AutoCapture.Capture.PreplacedLocalAnchor = boolPtr(false)
	link.cfg.AutoCapture.Capture.AutoEnablePreplaced = false
	link.cfg.AutoCapture.Capture.AutoDisablePreplaced = false
	link.avatarOSCBasisSamples = map[string]avatarOSCBasisSample{
		"avatar_beacon/coord/x":       {Float: 0.8, HasFloat: true, ReceivedAt: now.Add(-31 * time.Second)},
		"avatar_beacon/coord/xSign":   {Float: 1, HasFloat: true, ReceivedAt: now.Add(-31 * time.Second)},
		"avatar_beacon/coord/y":       {Float: 0.5, HasFloat: true, ReceivedAt: now.Add(-31 * time.Second)},
		"avatar_beacon/coord/ySign":   {Float: 1, HasFloat: true, ReceivedAt: now.Add(-31 * time.Second)},
		"avatar_beacon/coord/z":       {Float: 0.2, HasFloat: true, ReceivedAt: now.Add(-31 * time.Second)},
		"avatar_beacon/coord/zSign":   {Float: 1, HasFloat: true, ReceivedAt: now.Add(-31 * time.Second)},
		"avatar_beacon/forward/x":     {Float: 1, HasFloat: true, ReceivedAt: now.Add(-31 * time.Second)},
		"avatar_beacon/forward/xSign": {Float: 1, HasFloat: true, ReceivedAt: now.Add(-31 * time.Second)},
		"avatar_beacon/forward/y":     {Float: 0, HasFloat: true, ReceivedAt: now.Add(-31 * time.Second)},
		"avatar_beacon/forward/ySign": {Float: 1, HasFloat: true, ReceivedAt: now.Add(-31 * time.Second)},
		"avatar_beacon/forward/z":     {Float: 0, HasFloat: true, ReceivedAt: now.Add(-31 * time.Second)},
		"avatar_beacon/forward/zSign": {Float: 1, HasFloat: true, ReceivedAt: now.Add(-31 * time.Second)},
	}

	cfg, err := link.PrepareCapture(link.cfg)
	if err != nil {
		t.Fatalf("PrepareCapture error = %v", err)
	}
	if cfg.AutoCapture.Capture.PreplacedLocalAnchorEnabled() {
		t.Fatal("fallback mode should remain off after AvatarBeacon was received")
	}
}

func TestLinkPrepareCaptureKeepsFallbackOnWhenAutoFallbackDisabled(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	link := newTestLink(configPath, appcore.Config{})
	link.cfg.AutoCapture.PlayerLocal.BasisSource = appcore.PlayerLocalBasisSourceAvatarOSC
	link.cfg.AutoCapture.PlayerLocal.AvatarOSC.FreshnessSec = 3
	link.cfg.AutoCapture.Capture.PreplacedLocalAnchor = boolPtr(true)
	link.cfg.AutoCapture.Capture.AutoEnablePreplaced = false
	link.cfg.AutoCapture.Capture.AutoDisablePreplaced = false
	link.avatarOSCBasisSamples = readyAvatarOSCBasisSamples(time.Now().Add(-5 * time.Second))

	cfg, err := link.PrepareCapture(link.cfg)
	if err != nil {
		t.Fatalf("PrepareCapture error = %v", err)
	}
	if !cfg.AutoCapture.Capture.PreplacedLocalAnchorEnabled() {
		t.Fatal("fallback mode should remain on when AvatarBeacon basis was received")
	}
}

func TestLinkPrepareCaptureDoesNotAutoFallbackAfterAvatarBeaconWasReceived(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	link := newTestLink(configPath, appcore.Config{})
	now := time.Now()
	link.cfg.AutoCapture.PlayerLocal.BasisSource = appcore.PlayerLocalBasisSourceAvatarOSC
	link.cfg.AutoCapture.PlayerLocal.AvatarOSC.FreshnessSec = 3
	link.cfg.AutoCapture.Capture.PreplacedLocalAnchor = boolPtr(false)
	link.cfg.AutoCapture.Capture.AutoEnablePreplaced = true
	link.avatarOSCBasisSamples = readyAvatarOSCBasisSamples(now.Add(-31 * time.Second))

	cfg, err := link.PrepareCapture(link.cfg)
	if err != nil {
		t.Fatalf("PrepareCapture error = %v", err)
	}
	if cfg.AutoCapture.Capture.PreplacedLocalAnchorEnabled() {
		t.Fatal("fallback mode should stay off when AvatarBeacon basis was received once")
	}
}

func TestLinkPrepareCaptureAutoFallbackEnablesFallbackAfterNoAvatarBeaconTimeout(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	link := newTestLink(configPath, appcore.Config{})
	now := time.Now()
	link.cfg.AutoCapture.PlayerLocal.BasisSource = appcore.PlayerLocalBasisSourceAvatarOSC
	link.cfg.AutoCapture.Capture.PreplacedLocalAnchor = boolPtr(false)
	link.cfg.AutoCapture.Capture.AutoEnablePreplaced = true
	link.cfg.AutoCapture.Capture.AutoEnablePreplacedAfterMinutes = 5
	link.cfg.AutoCapture.Presence.WatchOutputLog = false
	link.avatarOSCContextAt = now.Add(-6 * time.Minute)

	cfg, err := link.PrepareCapture(link.cfg)
	if err != nil {
		t.Fatalf("PrepareCapture error = %v", err)
	}
	if !cfg.AutoCapture.Capture.PreplacedLocalAnchorEnabled() {
		t.Fatal("fallback mode should turn on after configured no-AvatarBeacon timeout")
	}
}

func TestLinkPrepareCaptureAutoFallbackDisablesFallbackWhenAvatarBeaconReady(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	link := newTestLink(configPath, appcore.Config{})
	link.cfg.AutoCapture.PlayerLocal.BasisSource = appcore.PlayerLocalBasisSourceAvatarOSC
	link.cfg.AutoCapture.PlayerLocal.AvatarOSC.FreshnessSec = 3
	link.cfg.AutoCapture.Capture.PreplacedLocalAnchor = boolPtr(true)
	link.cfg.AutoCapture.Capture.AutoDisablePreplaced = true
	link.avatarOSCBasisSamples = readyAvatarOSCBasisSamples(time.Now().Add(-5 * time.Second))

	cfg, err := link.PrepareCapture(link.cfg)
	if err != nil {
		t.Fatalf("PrepareCapture error = %v", err)
	}
	if cfg.AutoCapture.Capture.PreplacedLocalAnchorEnabled() {
		t.Fatal("fallback mode should turn off when auto fallback is enabled and AvatarBeacon basis is ready")
	}
}

func readyAvatarOSCBasisSamples(now time.Time) map[string]avatarOSCBasisSample {
	return map[string]avatarOSCBasisSample{
		"avatar_beacon/coord/x":       {Float: 0.8, HasFloat: true, ReceivedAt: now},
		"avatar_beacon/coord/xSign":   {Float: 1, HasFloat: true, ReceivedAt: now},
		"avatar_beacon/coord/y":       {Float: 0.5, HasFloat: true, ReceivedAt: now},
		"avatar_beacon/coord/ySign":   {Float: 1, HasFloat: true, ReceivedAt: now},
		"avatar_beacon/coord/z":       {Float: 0.2, HasFloat: true, ReceivedAt: now},
		"avatar_beacon/coord/zSign":   {Float: 1, HasFloat: true, ReceivedAt: now},
		"avatar_beacon/forward/x":     {Float: 1, HasFloat: true, ReceivedAt: now},
		"avatar_beacon/forward/xSign": {Float: 1, HasFloat: true, ReceivedAt: now},
		"avatar_beacon/forward/y":     {Float: 0, HasFloat: true, ReceivedAt: now},
		"avatar_beacon/forward/ySign": {Float: 1, HasFloat: true, ReceivedAt: now},
		"avatar_beacon/forward/z":     {Float: 0, HasFloat: true, ReceivedAt: now},
		"avatar_beacon/forward/zSign": {Float: 1, HasFloat: true, ReceivedAt: now},
	}
}

func TestLinkWaitForCaptureReadyWaitsForAvatarOSCBasis(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	link := newTestLink(configPath, appcore.Config{})
	link.cfg.AutoCapture.PlayerLocal.BasisSource = appcore.PlayerLocalBasisSourceAvatarOSC
	link.cfg.AutoCapture.PlayerLocal.AvatarOSC.FreshnessSec = 3
	link.cfg.AutoCapture.Capture.PreplacedLocalAnchor = boolPtr(false)
	link.cfg.AutoCapture.Presence.WatchOutputLog = false
	link.avatarOSCBasisSamples = map[string]avatarOSCBasisSample{
		"avatar_beacon/coord/x": {Float: 0.8, HasFloat: true, ReceivedAt: time.Now()},
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	go func() {
		time.Sleep(30 * time.Millisecond)
		link.mu.Lock()
		link.avatarOSCBasisSamples = readyAvatarOSCBasisSamples(time.Now())
		link.mu.Unlock()
	}()
	start := time.Now()
	if err := link.WaitForCaptureReady(ctx, link.cfg, 500*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed < 30*time.Millisecond {
		t.Fatalf("wait returned too early: %s", elapsed)
	}
}

func TestLinkWaitForCaptureReadyAutoFallbacksWithoutAvatarOSCBasis(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	link := newTestLink(configPath, appcore.Config{})
	link.cfg.AutoCapture.PlayerLocal.BasisSource = appcore.PlayerLocalBasisSourceAvatarOSC
	link.cfg.AutoCapture.PlayerLocal.AvatarOSC.FreshnessSec = 3
	link.cfg.AutoCapture.Capture.AutoEnablePreplaced = true
	link.cfg.AutoCapture.Presence.WatchOutputLog = false
	link.avatarOSCContextAt = time.Now().Add(-6 * time.Minute)
	ctx := context.Background()
	start := time.Now()
	err := link.WaitForCaptureReady(ctx, link.cfg, 50*time.Millisecond)
	if err != nil {
		t.Fatalf("readiness wait error = %v", err)
	}
	if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
		t.Fatalf("fallback readiness took too long: %s", elapsed)
	}
}

func TestLinkWaitForCaptureReadyTimesOutWithoutWorldMetadata(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	link := newTestLink(configPath, appcore.Config{})
	link.cfg.AutoCapture.PlayerLocal.BasisSource = appcore.PlayerLocalBasisSourceAvatarOSC
	link.cfg.AutoCapture.PlayerLocal.AvatarOSC.FreshnessSec = 3
	link.cfg.AutoCapture.Presence.WatchOutputLog = true
	link.cfg.AutoCapture.Presence.OutputLogDirectory = t.TempDir()
	link.avatarOSCBasisSamples = readyAvatarOSCBasisSamples(time.Now())

	err := link.WaitForCaptureReady(context.Background(), link.cfg, 50*time.Millisecond)
	if err == nil {
		t.Fatal("expected readiness wait to time out without world metadata")
	}
	if !strings.Contains(err.Error(), "world情報") {
		t.Fatalf("err = %v, want world metadata timeout", err)
	}
}

func TestLinkPersistsOSCLogsAsSeparateLatestThousandJSON(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	link := newTestLink(configPath, appcore.Config{})

	for i := 0; i < maxLogEntries+5; i++ {
		link.log.record(LogEntry{
			Direction: "receive",
			Address:   fmt.Sprintf("/receive/%d", i),
			TypeTags:  ",i",
			Values:    fmt.Sprintf("%d", i),
			Remote:    "127.0.0.1:9001",
			Status:    "ok",
		})
		link.log.record(LogEntry{
			Direction: "send",
			Address:   fmt.Sprintf("/send/%d", i),
			TypeTags:  ",i",
			Values:    fmt.Sprintf("%d", i),
			Target:    "127.0.0.1:9000",
			Status:    "ok",
		})
	}

	link.FlushLogs()

	receiveEntries := readOSCLogEntriesFile(t, filepath.Join(appcore.DiagnosticLogDir(configPath), ReceiveLogFileName))
	if len(receiveEntries) != maxLogEntries {
		t.Fatalf("receive entries = %d, want %d", len(receiveEntries), maxLogEntries)
	}
	if receiveEntries[0].Address != "/receive/5" || receiveEntries[len(receiveEntries)-1].Address != "/receive/1004" {
		t.Fatalf("receive addresses = first %q last %q, want latest 1000", receiveEntries[0].Address, receiveEntries[len(receiveEntries)-1].Address)
	}
	if receiveEntries[0].Direction != "receive" || receiveEntries[0].Remote == "" {
		t.Fatalf("receive entry = %+v, want receive direction and remote", receiveEntries[0])
	}

	sendEntries := readOSCLogEntriesFile(t, filepath.Join(appcore.DiagnosticLogDir(configPath), SendLogFileName))
	if len(sendEntries) != maxLogEntries {
		t.Fatalf("send entries = %d, want %d", len(sendEntries), maxLogEntries)
	}
	if sendEntries[0].Address != "/send/5" || sendEntries[len(sendEntries)-1].Address != "/send/1004" {
		t.Fatalf("send addresses = first %q last %q, want latest 1000", sendEntries[0].Address, sendEntries[len(sendEntries)-1].Address)
	}
	if sendEntries[0].Direction != "send" || sendEntries[0].Target == "" {
		t.Fatalf("send entry = %+v, want send direction and target", sendEntries[0])
	}
}

func readOSCLogEntriesFile(t *testing.T, path string) []LogEntry {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	entries := make([]LogEntry, 0, len(lines))
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var entry LogEntry
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatal(err)
		}
		entries = append(entries, entry)
	}
	return entries
}

func TestScheduledDollyOnlyWaitsForSelectedPlayerLocalViews(t *testing.T) {
	link := newTestLink(filepath.Join(t.TempDir(), "config.json"), appcore.Config{})
	cfg := appcore.DefaultConfig()
	cfg.AutoCapture.Presence.WatchOutputLog = false
	cfg.AutoCapture.PlayerLocal.BasisSource = appcore.PlayerLocalBasisSourceAvatarOSC
	cfg.AutoCapture.Views = []appcore.CameraViewConfig{
		{ID: "a", CoordinateSpace: "world"}, {ID: "b", CoordinateSpace: "world"}, {ID: "c", CoordinateSpace: "player_local"},
	}
	cfg.ScheduledCollage = &collage.Layout{Panels: []collage.Panel{{View: "a"}, {View: "b"}}}
	cfg.ScheduledSpout = &appcore.ScheduledSpoutConfig{Mode: appcore.ScheduledSpoutDolly}
	if err := link.WaitForCaptureReady(t.Context(), cfg, 50*time.Millisecond); err != nil {
		t.Fatal("world-only layout", err)
	}
	cfg.ScheduledCollage.Panels[1].View = "c"
	if err := link.WaitForCaptureReady(t.Context(), cfg, 50*time.Millisecond); err == nil || !strings.Contains(err.Error(), "AvatarBeacon") {
		t.Fatal("selected local view missing basis", err)
	}
	cfg.ScheduledSpout.NativeLocal = true
	if err := link.WaitForCaptureReady(t.Context(), cfg, 50*time.Millisecond); err != nil {
		t.Fatal("native Dolly coordinates", err)
	}
	cfg.ScheduledSpout.NativeLocal = false
	cfg.ScheduledSpout.Opposite = &appcore.CameraViewConfig{ID: "collage-opposite-diagonal", CoordinateSpace: "player_local"}
	cfg.ScheduledCollage.Panels[1].View = cfg.ScheduledSpout.Opposite.ID
	if !needsAvatarBasis(cfg) {
		t.Fatal("opposite diagonal must use the same basis as regular player-local views")
	}
	cfg.AutoCapture.PlayerLocal.BasisSource = "manual"
	if err := link.WaitForCaptureReady(t.Context(), cfg, 50*time.Millisecond); err != nil {
		t.Fatal("manual basis", err)
	}
	cfg.ScheduledSpout = nil
	if err := link.WaitForCaptureReady(t.Context(), cfg, 50*time.Millisecond); err != nil {
		t.Fatal("sequential manual basis", err)
	}
}

func TestCameraStatusExpiresEachSignalIndependently(t *testing.T) {
	l := newTestLink(filepath.Join(t.TempDir(), "config.json"), appcore.DefaultConfig())
	now := time.Now()
	if mode, stream := l.CameraStatus(now); mode != nil || stream != nil {
		t.Fatal("unknown camera must not count as closed")
	}
	put := func(address, tags string, data []byte, at time.Time) {
		t.Helper()
		sample, ok := appcore.DecodeOSCUserCameraSample(address, tags, data)
		if !ok {
			t.Fatalf("cannot decode %s", address)
		}
		l.storeUserCameraSample(sample, at, appcore.DiagnosticLogPath(l.configPath), &summaryLogTimes{})
	}
	put("/usercamera/Mode", ",i", []byte{0, 0, 0, 0}, now)
	put("/usercamera/Streaming", ",T", nil, now.Add(time.Second))
	if mode, stream := l.CameraStatus(now.Add(time.Second)); mode == nil || *mode != 0 || stream == nil || !*stream {
		t.Fatal("spout can remain on in mode 0")
	}
	if mode, stream := l.CameraStatus(now.Add(ConnectionFreshness)); mode != nil || stream == nil || !*stream {
		t.Fatal("streaming must not renew mode")
	}
	put("/usercamera/Streaming", ",F", nil, now.Add(ConnectionFreshness))
	if _, stream := l.CameraStatus(now.Add(ConnectionFreshness)); stream == nil || *stream {
		t.Fatal("explicit off must be distinct from no signal")
	}
	put("/usercamera/Mode", ",i", []byte{0, 0, 0, 2}, now.Add(2*ConnectionFreshness))
	if mode, stream := l.CameraStatus(now.Add(2 * ConnectionFreshness)); mode == nil || *mode != 2 || stream != nil {
		t.Fatal("mode must not renew streaming")
	}
}
