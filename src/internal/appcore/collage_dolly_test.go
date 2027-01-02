package appcore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestCollageDollyGrouping(t *testing.T) {
	views := DefaultCameraViews()
	views[0].CoordinateSpace = "world"
	ids := []string{views[1].ID, views[0].ID, views[1].ID, views[2].ID}
	setup, err := WriteCollageDolly(t.TempDir(), views, ids)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(setup.Path)
	if err != nil {
		t.Fatal(err)
	}
	var points []dollyPoint
	if err = json.Unmarshal(data, &points); err != nil || len(points) != 6 || setup.Count != 3 || !bytes.Contains(data, []byte(`"X"`)) {
		t.Fatal(string(data), err)
	}
	for i, index := range []int{1, 0, 2} {
		p := points[i*2]
		if p != points[i*2+1] || p.PathIndex != i || p.Index != -1 || p.Duration != 60 || p.Position != dollyVector(views[index].Pose.Position) || p.Rotation != dollyVector(views[index].Pose.Rotation) || p.IsLocal != (index != 0) || p.Zoom != *views[index].Zoom {
			t.Fatalf("path %d: %+v", i, p)
		}
	}
	if _, err := collagePoints(views, []string{"", views[0].ID}); err == nil {
		t.Fatal("empty view")
	}
	views = append(views, CameraViewConfig{ID: "4", CoordinateSpace: "world"}, CameraViewConfig{ID: "5", CoordinateSpace: "world"})
	if _, err := collagePoints(views, append(ids, "4", "5")); err == nil {
		t.Fatal("too many views")
	}
}

func TestCollageDollyOSC(t *testing.T) {
	server, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	cfg := AutoCaptureOSCConfig{Host: "127.0.0.1", SendPort: server.LocalAddr().(*net.UDPAddr).Port}
	dir := t.TempDir()
	paths := filepath.Join(dir, "VRChat", "CameraPaths")
	if err = os.MkdirAll(paths, 0700); err != nil {
		t.Fatal(err)
	}
	original := filepath.Join(paths, "VRChat_CameraPath_123.json")
	if err = os.WriteFile(original, []byte(`[{"Index":1}]`), 0600); err != nil {
		t.Fatal(err)
	}
	setup := DollySetup{Path: filepath.Join(dir, "test file.json")}
	exports := make(chan string, 1)
	done := make(chan error, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	go func() { done <- StartCollageDolly(ctx, cfg, &setup, exports) }()
	if err = server.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"/dolly/Play,F", "/dolly/Export,", "/usercamera/Mode,i", "/usercamera/Streaming,T", "/usercamera/DollyPathsStayVisible,F", "/usercamera/LookAtMe,F", "/usercamera/SmoothMovement,F", "/usercamera/SmoothingStrength,f", "/dolly/Import,s", "/dolly/Play,T"} {
		var packet [2048]byte
		n, _, err := server.ReadFromUDP(packet[:])
		if err != nil {
			t.Fatal(err)
		}
		addr, tags, payload, ok := ParseOSCPacket(packet[:n])
		if addr == avatarBeaconVersionOSCAddress {
			n, _, err = server.ReadFromUDP(packet[:])
			if err != nil {
				t.Fatal(err)
			}
			addr, tags, payload, ok = ParseOSCPacket(packet[:n])
		}
		if !ok || addr+tags != expected {
			t.Fatalf("expected %s got %s%s", expected, addr, tags)
		}
		if addr == "/usercamera/SmoothingStrength" && !bytes.Equal(payload, []byte{0x3d, 0xcc, 0xcc, 0xcd}) {
			t.Fatalf("expected float32(0.1), got %x", payload)
		}
		if addr == "/dolly/Export" {
			exports <- original
		}
		if addr == "/dolly/Import" {
			path, _, ok := readOSCString(payload, 0)
			if !ok || path != setup.Path {
				t.Fatal(path)
			}
		}
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(setup.Backup); err != nil || string(data) != `[{"Index":1}]` {
		t.Fatal(err)
	}
	if err = backupDolly(filepath.Join(dir, "other.json"), &setup); err == nil {
		t.Fatal("unexpected export accepted")
	}
}

func TestDollyBackupLocalURL(t *testing.T) {
	dir := t.TempDir()
	paths := filepath.Join(dir, "撮影 データ #1", "VRChat", "CameraPaths")
	if err := os.MkdirAll(paths, 0700); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(paths, "VRChat_CameraPath_test.json")
	content := []byte(`[{"PathIndex":0},{"PathIndex":0}]`)
	if err := os.WriteFile(name, content, 0600); err != nil {
		t.Fatal(err)
	}
	slash := "/" + strings.TrimLeft(filepath.ToSlash(name), "/")
	u := (&url.URL{Scheme: "file", Path: slash}).String()
	for _, src := range []string{name, u} {
		setup := DollySetup{Path: filepath.Join(t.TempDir(), "test.json")}
		if err := backupDolly(src, &setup); err != nil {
			t.Fatalf("could not back up local export: %v", err)
		}
		got, err := os.ReadFile(setup.Backup)
		if err != nil || !bytes.Equal(content, got) {
			t.Fatal("the original route must be preserved exactly")
		}
	}
	for _, bad := range []string{
		"file://server" + slash, "file:////server/share" + slash,
		"https://example.invalid" + slash, "file:relative", u + "?a=1", u + "#p",
		strings.Replace(u, "/VRChat/", "/%2e%2e/VRChat/", 1),
		strings.Replace(u, "/VRChat/", "/%5C/VRChat/", 1),
		strings.Replace(u, "/VRChat/", "/AnotherApp/", 1),
	} {
		setup := DollySetup{Path: filepath.Join(t.TempDir(), "out.json")}
		if err := backupDolly(bad, &setup); err == nil || setup.Backup != "" {
			t.Fatal("accepted invalid export")
		}
	}
}

func TestCollageSingleSender(t *testing.T) {
	l := testLayout()
	for i := range l.Panels {
		l.Panels[i].Sender = "VRCSender1"
	}
	plan, err := l.Compile()
	if err != nil {
		t.Fatal(err)
	}
	in := &bufferCloser{}
	pipe := &framePipe{in: in, out: io.NopCloser(bytes.NewReader([]byte{1, 0, 0, 0, 1, 0, 0, 0, 10, 0, 0, 0, 0, 0, 0, 0, 33, 0, 0, 255}))}
	s := CollageStream{plan: plan, names: []string{"VRCSender1", "VRCSender1"}, inputs: map[string]*framePipe{"VRCSender1": pipe}, cancel: func() {}}
	img, d, err := s.Frame()
	if err != nil || d != 0 || in.String() != "F" || img.RGBAAt(3, 10).R != 33 || img.RGBAAt(100, 10).R != 33 {
		t.Fatal("shared frame", err)
	}
}

func TestCollageSingleSenderProcess(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fake helper uses /bin/sh")
	}
	helper := filepath.Join(t.TempDir(), "helper")
	script := `#!/bin/sh
read -r name
[ "$name" = "VRCSender1" ] || exit 1
[ "$(dd bs=1 count=1 2>/dev/null)" = F ] || exit 1
printf '\001\000\000\000\001\000\000\000\012\000\000\000\000\000\000\000\041\000\000\377'
`
	if err := os.WriteFile(helper, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	l := testLayout()
	for i := range l.Panels {
		l.Panels[i].Sender = "VRCSender1"
	}
	s, err := NewCollageStream(context.Background(), AutoCaptureStreamConfig{SpoutHelperPath: helper}, l, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if len(s.inputs) != 1 {
		t.Fatal("duplicate receiver")
	}
	img, delta, err := s.Frame()
	if err != nil || delta != 0 || img.RGBAAt(3, 10).R != 33 || img.RGBAAt(100, 10).R != 33 {
		t.Fatal("single receiver", err)
	}
}

func TestCollageDollyAbortOnBadExport(t *testing.T) {
	server, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	cfg := AutoCaptureOSCConfig{Host: "127.0.0.1", SendPort: server.LocalAddr().(*net.UDPAddr).Port}
	exports := make(chan string, 1)
	exports <- "untrusted.json"
	if err = StartCollageDolly(context.Background(), cfg, &DollySetup{}, exports); err == nil {
		t.Fatal("expected abort")
	}
	if err = server.SetReadDeadline(time.Now().Add(100 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	for {
		var packet [2048]byte
		n, _, err := server.ReadFromUDP(packet[:])
		if errors.Is(err, os.ErrDeadlineExceeded) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		addr, tags, _, _ := ParseOSCPacket(packet[:n])
		if addr == "/dolly/Import" || tags == ",T" {
			t.Fatalf("unexpected %s %s", addr, tags)
		}
	}
}

func TestCollageReloadDoesNotExportOrResetCamera(t *testing.T) {
	conn, port := listenOSCUserCameraPackets(t)
	defer conn.Close()
	if err := ReloadCollageDolly(context.Background(), AutoCaptureOSCConfig{Host: "127.0.0.1", SendPort: port}, "follow.json"); err != nil {
		t.Fatal(err)
	}
	packets := withoutVersionNoticePackets(readOSCPacketSamples(t, conn))
	if len(packets) != 3 || packets[0].Address != "/dolly/Play" || packets[0].Bool || packets[1].Address != "/dolly/Import" || packets[2].Address != "/dolly/Play" || !packets[2].Bool {
		t.Fatal(packets)
	}
}

func TestDollyParkRequiresEvidenceAndResolvedTarget(t *testing.T) {
	last := CameraPoseConfig{}
	now := time.Now()
	ok := false
	feedback := CameraFeedback{
		Pose:              func() (CameraPoseConfig, time.Time, uint64) { return last, now, 2 },
		DollyStoppedSince: func(time.Time) bool { return ok },
	}
	move := cameraMove{sent: now, before: 1, pose: CameraPoseConfig{Position: CameraVector3Config{Y: -99}}}
	s := DollySetup{parkingPath: true, feedback: feedback, ParkingPose: &move.pose}
	if s.needDollyMove(now, move) {
		t.Fatal("unacknowledged stop")
	}
	ok = true
	if !s.needDollyMove(now, move) {
		t.Fatal("miss ignored")
	}
	last = move.pose
	if s.needDollyMove(now, move) {
		t.Fatal("arrived")
	}
	now = now.Add(-time.Millisecond)
	if s.needDollyMove(now, move) {
		t.Fatal("stationary at target")
	}
	last = CameraPoseConfig{}
	if !s.needDollyMove(now, move) {
		t.Fatal("pose ignored during an acknowledged stop")
	}
	s.parkingPath = false
	if s.needDollyMove(now, move) {
		t.Fatal("unrelated path")
	}
	s.parkingPath = true
	s.DefaultPark = true
	if s.needDollyMove(now, move) {
		t.Fatal("unresolved body position")
	}
}

func TestParkingArrivalRequiresCurrentPlayback(t *testing.T) {
	now := time.Now()
	move := cameraMove{sent: now, before: 2}
	got, at, seq := move.pose, now, uint64(2)
	f := CameraFeedback{Pose: func() (CameraPoseConfig, time.Time, uint64) { return got, at, seq }}
	if f.parkingArrived(move) {
		t.Fatal("stale reply")
	}
	seq++
	if !f.parkingArrived(move) {
		t.Fatal("new reply in same clock tick")
	}
	got.Position.Y = .051
	if f.parkingArrived(move) {
		t.Fatal("body still moving")
	}
	got.Position.Y = 0
	at = now.Add(-time.Millisecond)
	if f.parkingArrived(move) {
		t.Fatal("reply before playback")
	}
}

func TestDollyParkingReturnAfterArrival(t *testing.T) {
	for name, confirmed := range map[string]bool{"confirmed": true, "echo only": false} {
		t.Run(name, func(t *testing.T) {
			cfg := retentionConfig(t)
			s, err := WriteParkingDolly(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			c, err := localDollyClient(cfg.AutoCapture.OSC)
			if err != nil {
				t.Fatal(err)
			}
			defer c.close()
			target := CameraPoseConfig{Position: CameraVector3Config{Y: -100}}
			var at, stoppedAt time.Time
			var body CameraPoseConfig
			readsAfterStop := 0
			s.feedback = CameraFeedback{
				Pose: func() (CameraPoseConfig, time.Time, uint64) {
					if !stoppedAt.IsZero() {
						readsAfterStop++
					}
					return body, at, 1
				},
				DollyStopConfirmedSince: func(from time.Time) bool { return confirmed && !stoppedAt.Before(from) },
			}
			t.Cleanup(SetOSCTraceHandler(func(e OSCTraceEvent) {
				if e.Direction != "send" || e.Status != "ok" || e.Address != "/dolly/Play" {
					return
				}
				at = time.Now()
				if e.TypeTags == ",T" {
					body = target
				} else {
					stoppedAt = at
					body = CameraPoseConfig{}
				}
			}))
			stop, err := s.moveWithDolly(*c, cameraMove{pose: target})
			if err != nil {
				t.Fatal(err)
			}
			if s.DollyStoppedAfterArrival != confirmed || !s.DollyMove || stoppedAt.Before(stop.sent) {
				t.Fatalf("stop confirmed=%t, arrival=%t, played=%t", confirmed, s.DollyStoppedAfterArrival, s.DollyMove)
			}
			if (readsAfterStop == 0) != confirmed {
				t.Fatalf("unexpected wait after stop: confirmed=%v reads=%d", confirmed, readsAfterStop)
			}
			if p, ok := s.feedback.positionAfter(stop); !ok || p.Y != 0 {
				t.Fatal("playback arrival replaced the return position")
			}
		})
	}
}

func TestDollyMoveOnIgnoredPose(t *testing.T) {
	cfg := retentionConfig(t)
	s, err := WriteParkingDolly(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	target := CameraPoseConfig{Position: CameraVector3Config{X: 1, Y: -99.3, Z: -2}}
	var events []string
	var routes []string
	var current CameraPoseConfig
	var at time.Time
	s.SetParkingTarget(func() *CameraPoseConfig { return &target }, cfg.AutoCapture.Idle, CameraFeedback{
		Pose:              func() (CameraPoseConfig, time.Time, uint64) { return current, at, 1 },
		DollyStoppedSince: func(time.Time) bool { return true },
	}, "")
	t.Cleanup(SetOSCTraceHandler(func(e OSCTraceEvent) {
		if e.Direction != "send" || e.Status != "ok" {
			return
		}
		switch e.Address {
		case "/dolly/Import":
			file, _, _ := readOSCString(e.Payload, 0)
			routes = append(routes, file)
			if file == s.Path {
				events = append(events, "park")
				return
			}
			content, err := os.ReadFile(file)
			var points []dollyPoint
			if err != nil || json.Unmarshal(content, &points) != nil || len(points) != 2 || points[0] != points[1] || points[0].IsLocal || points[0].Position != dollyVector(target.Position) {
				t.Fatal("unexpected body path")
			}
			events = append(events, "body")
		case "/dolly/Play":
			events = append(events, "play"+e.TypeTags)
			if e.TypeTags == ",T" {
				current, at = target, time.Now()
			}
		case "/usercamera/Flying":
			events = append(events, "flying"+e.TypeTags)
		case "/usercamera/Streaming", "/usercamera/Mode", "/usercamera/Close":
			t.Fatal(e.Address)
		}
	}))
	if err := ParkCollageDolly(t.Context(), cfg.AutoCapture.OSC, &s, nil); err != nil {
		t.Fatal(err)
	}
	want := "play,F park body play,T play,F park flying,F"
	if strings.Join(events, " ") != want || !s.DollyMove || !at.Before(s.ParkingSentAt) || !s.FlyingOffSentAt.After(s.ParkingSentAt) {
		t.Fatal(events, s.DollyMove)
	}
	if _, err := os.Stat(routes[1]); !os.IsNotExist(err) {
		t.Fatal("temporary body path still present")
	}
}

func TestCollageDollyParking(t *testing.T) {
	setup, err := WriteParkingDolly(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(setup.Path)
	var points []dollyPoint
	if err != nil || json.Unmarshal(b, &points) != nil || len(points) != 2 || points[0] != points[1] || !points[0].IsLocal || points[0].Position.Y != -100 {
		t.Fatal(string(b), err)
	}
	server, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	cfg := AutoCaptureOSCConfig{Host: "127.0.0.1", SendPort: server.LocalAddr().(*net.UDPAddr).Port}
	if err = ParkCollageDolly(context.Background(), cfg, &setup, nil); err != nil {
		t.Fatal(err)
	}
	if setup.ParkingSentAt.IsZero() || !setup.FlyingOffSentAt.After(setup.ParkingSentAt) {
		t.Fatal("missing pose and flight feedback boundaries")
	}
	if err = server.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"/dolly/Play,F", "/usercamera/DollyPathsStayVisible,F", "/usercamera/Lock,F",
		"/usercamera/LookAtMe,F", "/usercamera/SmoothMovement,F", "/dolly/Import,s", "/usercamera/Pose,ffffff", "/usercamera/Flying,F"} {
		var packet [2048]byte
		n, _, e := server.ReadFromUDP(packet[:])
		if e != nil {
			t.Fatal(e)
		}
		addr, tags, payload, ok := ParseOSCPacket(packet[:n])
		if addr == avatarBeaconVersionOSCAddress {
			n, _, e = server.ReadFromUDP(packet[:])
			if e != nil {
				t.Fatal(e)
			}
			addr, tags, payload, ok = ParseOSCPacket(packet[:n])
		}
		if !ok || addr+tags != expected {
			t.Fatal(expected, addr, tags)
		}
		if addr == "/dolly/Import" {
			name, _, ok := readOSCString(payload, 0)
			if !ok || name != setup.Path {
				t.Fatal(name)
			}
		}
		if addr == "/usercamera/Pose" && (len(payload) != 24 || !bytes.Equal(payload[4:8], []byte{0xc2, 0xc8, 0, 0})) {
			t.Fatal("expected parking Y=-100", payload)
		}
	}
	if err := server.SetReadDeadline(time.Now().Add(50 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	var extra [2048]byte
	if n, _, err := server.ReadFromUDP(extra[:]); !os.IsTimeout(err) {
		t.Fatalf("unexpected command after parking: %q (%v)", extra[:n], err)
	}
}

func TestDollyParkWithoutForcingWorldAnchor(t *testing.T) {
	for _, tc := range []struct {
		name                             string
		resolved, acknowledged, wantMove bool
		hold, playing, missed, wantHold  bool
	}{
		{name: "confirmed stop", resolved: true, acknowledged: true, wantMove: true, playing: true},
		{name: "no stop reply", resolved: true, hold: true},
		{name: "unresolved destination", acknowledged: true, hold: true},
		{name: "scheduled hold", resolved: true, acknowledged: true, wantMove: true, hold: true, playing: true, wantHold: true},
		{name: "play echo only", resolved: true, acknowledged: true, wantMove: true, hold: true},
		{name: "no arrival", resolved: true, acknowledged: true, wantMove: true, hold: true, playing: true, missed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := retentionConfig(t).AutoCapture
			s, err := WriteParkingDolly(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			s.PreserveAnchor = true
			if tc.hold {
				s.HoldInterval = 5 * time.Minute
			}
			want := CameraPoseConfig{Position: CameraVector3Config{X: 1, Y: -98, Z: 2}}
			var reply CameraPoseConfig
			var at time.Time
			s.SetParkingTarget(func() *CameraPoseConfig {
				if !tc.resolved {
					return nil
				}
				return &want
			}, cfg.Idle, CameraFeedback{
				Pose:                    func() (CameraPoseConfig, time.Time, uint64) { return reply, at, 1 },
				DollyStoppedSince:       func(time.Time) bool { return tc.acknowledged },
				DollyStopConfirmedSince: func(time.Time) bool { return tc.acknowledged },
				DollyPlayConfirmedSince: func(time.Time) bool { return tc.playing },
			}, "")
			var events []string
			t.Cleanup(SetOSCTraceHandler(func(e OSCTraceEvent) {
				if e.Status != "ok" || e.Direction != "send" {
					return
				}
				switch e.Address {
				case "/usercamera/Pose", "/usercamera/Streaming", "/usercamera/Mode", "/usercamera/Close":
					t.Fatal("unexpected camera change", e.Address)
				case "/dolly/Import":
					path, _, ok := readOSCString(e.Payload, 0)
					if !ok {
						t.Fatal("bad path")
					}
					if path == s.Path {
						events = append(events, "local")
						return
					}
					data, err := os.ReadFile(path)
					var pts []dollyPoint
					if err != nil || json.Unmarshal(data, &pts) != nil || len(pts) != 2 || pts[0] != pts[1] || pts[0].IsLocal || pts[0].Position != dollyVector(want.Position) {
						t.Fatal("unexpected target", err)
					}
					wantDuration := 60.0
					if tc.hold {
						wantDuration += 300
					}
					if pts[0].Duration != wantDuration || pts[0].PathIndex != 0 {
						t.Fatalf("stationary route duration = %v, want %v", pts[0].Duration, wantDuration)
					}
					events = append(events, "target")
				case "/dolly/Play":
					events = append(events, "play"+e.TypeTags)
					if e.TypeTags == ",T" {
						reply, at = want, time.Now()
						if tc.missed {
							reply.Position.Y += 1
						}
					}
				case "/usercamera/Flying":
					events = append(events, "flying"+e.TypeTags)
				}
			}))
			if err := ParkCollageDolly(t.Context(), cfg.OSC, &s, nil); err != nil {
				t.Fatal(err)
			}
			seq := "play,F local flying,F"
			if tc.wantMove {
				seq = "play,F local target play,T play,F local flying,F"
			}
			if tc.wantHold {
				seq = "play,F local target play,T flying,F"
				if !s.feedback.parkingArrived(cameraMove{pose: want, sent: s.ParkingSentAt, before: s.ParkingBefore}) {
					t.Fatal("lost the original move when handing off to the timer")
				}
			}
			stopped := tc.wantMove && !tc.wantHold && !tc.missed
			if strings.Join(events, " ") != seq || s.DollyMove != tc.wantMove || s.DollyStoppedAfterArrival != stopped || s.DollyHeld != tc.wantHold || s.FlyingOffSentAt.IsZero() {
				t.Fatal("unsafe release", events, s.DollyMove, s.DollyStoppedAfterArrival)
			}
		})
	}
}
