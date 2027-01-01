package main

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
	"github.com/hatolife/ClipForVRChat/internal/collage"
)

// Exercise the real OSC/pipe lifecycle with isolated fake inputs. In particular,
// losing a sender after starting Dolly must stop Dolly while keeping the camera open.
func TestCollageTemporaryCleanup(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("uses a shell helper and XDG_CONFIG_HOME")
	}
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	cfg := appcore.DefaultConfig()
	helper := filepath.Join(dir, "spout")
	const script = `#!/bin/bash
if [ "$1" = "--list-senders" ]; then
 echo '{"ok":true,"senders":[{"name":"VRCSender1"},{"name":"VRCSender2"},{"name":"VRCSender3"},{"name":"VRCSender4"}]}'
 exit 0
fi
read -r sender
if [ "$FAIL_INPUT" = "1" ]; then exit 1; fi
while read -r -N1 request; do
  [ "$request" = "F" ] || exit 2
  if [ "$DELAY_FRAME" = "1" ] && mkdir "$XDG_CONFIG_HOME/late" 2>/dev/null; then sleep .35; fi
  # Compare elapsed time across helpers. WSL can adjust the wall clock
  # between reads and cause a spurious stale-frame retry.
  IFS='. ' read -r seconds centis _ < /proc/uptime || exit 3
  stamp=$((10#$seconds * 1000 + 10#$centis * 10))
  printf '\001\000\000\000\001\000\000\000'
  for ((i=0;i<8;i++)); do
    printf '%b' "$(printf '\\%03o' "$((stamp & 255))")"
    stamp=$((stamp >> 8))
  done
  printf '\377\000\000\377'
done
`
	if err := os.WriteFile(helper, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	cfg.AutoCapture.Stream.SpoutHelperPath = helper
	for _, scenario := range []string{"fast", "reload", "failure", "late"} {
		t.Setenv("DELAY_FRAME", "0")
		if scenario == "late" {
			t.Setenv("DELAY_FRAME", "1")
		}
		fail, fast := scenario == "failure", scenario != "reload"
		server, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		defer server.Close()
		cfg.AutoCapture.OSC.Host = "127.0.0.1"
		cfg.AutoCapture.OSC.SendPort = server.LocalAddr().(*net.UDPAddr).Port
		app := NewApp(filepath.Join(t.TempDir(), "config.json"), UIState{})
		app.ctx = context.Background()
		l := collage.Layout{Width: 700, Height: 100}
		var views []appcore.CameraViewConfig
		path := ""
		for i, id := range []string{"a", "b", "c", "d", "e", "f", "g"} {
			leaf := path
			if i < 6 {
				l.Cuts = append(l.Cuts, collage.Cut{Path: path, Position: 1 / float64(7-i), Color: "#ffffff"})
				leaf += "0"
				path += "1"
			}
			l.Panels = append(l.Panels, collage.Panel{Path: leaf, Zoom: 1, View: id})
			views = append(views, appcore.CameraViewConfig{ID: id, CoordinateSpace: "world"})
		}
		t.Setenv("FAIL_INPUT", map[bool]string{true: "1", false: "0"}[fail])
		var frame CollageFrame
		img, delta, err := app.temporaryDollyImage(cfg, l, views, true, true, fast, &frame)
		if (err != nil) != fail || (img == nil) != fail || frame.Backup != "" {
			t.Fatal(fail, err, frame.Backup)
		}
		if !fail {
			t.Logf("%s: mock receiver span %dms", scenario, delta)
			if delta <= 0 || (!fast && delta < 1200) {
				t.Fatal("receiver span", delta)
			}
		}
		if err = server.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
			t.Fatal(err)
		}
		imports, plays := 0, 0
		for {
			var packet [2048]byte
			n, _, err := server.ReadFromUDP(packet[:])
			if err != nil {
				t.Fatal(err)
			}
			addr, tags, payload, _ := appcore.ParseOSCPacket(packet[:n])
			if addr == "/usercamera/Streaming" && tags != ",T" {
				t.Fatal("Spout disabled during cleanup", tags)
			}
			if addr == "/usercamera/Pose" {
				t.Fatal("direct move would override the camera anchor")
			}
			if addr == "/usercamera/Flying" {
				if tags != ",F" || imports != plays+1 {
					t.Fatal("expected flying off after parking")
				}
				break
			}
			if addr == "/usercamera/Close" || (addr == "/usercamera/Mode" && len(payload) == 4 && payload[3] == 0) {
				t.Fatal("camera state changed during parking", addr)
			}
			if addr == "/dolly/Export" {
				t.Fatal("unexpected backup")
			}
			if addr == "/dolly/Import" {
				imports++
			}
			if addr == "/dolly/Play" && tags == ",T" {
				plays++
			}
		}
		if plays != 2 || imports != plays+1 {
			t.Fatal(imports, plays)
		}
		if files, _ := filepath.Glob(filepath.Join(dir, "ClipForVRChat", "CameraPaths", "*.json")); len(files) > 0 {
			t.Fatal(files)
		}
	}
}

func TestCollageParkingPose(t *testing.T) {
	a := NewApp(filepath.Join(t.TempDir(), "config.json"), UIState{})
	cfg := appcore.DefaultConfig()
	cfg.AutoCapture.PlayerLocal.BasisSource = "manual"
	cfg.AutoCapture.PlayerLocal.Calibrated = true
	cfg.AutoCapture.PlayerLocal.BasisPose.Position.Y = 17
	cfg.AutoCapture.Idle.Enabled = false
	if pose := a.collageParkingPose(cfg); pose == nil || pose.Position.Y != -83 {
		t.Fatal(pose)
	}
	cfg.AutoCapture.Idle.Enabled = true
	cfg.AutoCapture.Idle.View.CoordinateSpace = "world"
	cfg.AutoCapture.Idle.View.Pose.Position.Y = 42
	if pose := a.collageParkingPose(cfg); pose == nil || pose.Position.Y != 42 {
		t.Fatal(pose)
	}
}

// A stalled global sender list must not block two healthy named receivers.
func TestCollageTemporaryDirect(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("shell helper")
	}
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	server, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	cfg := appcore.DefaultConfig()
	cfg.AutoCapture.OSC.Host = "127.0.0.1"
	cfg.AutoCapture.OSC.SendPort = server.LocalAddr().(*net.UDPAddr).Port
	cfg.AutoCapture.Stream.SpoutHelperPath = filepath.Join(dir, "helper")
	cfg.AutoCapture.Stream.CaptureTimeoutMS = 10000
	const script = `#!/bin/bash
if [ "$1" = "--list-senders" ]; then
 if [ "$ALT_NAMES" = "1" ]; then
  echo '{"ok":true,"senders":[{"name":"OBS"},{"name":"VRC Sender 2"},{"name":"VRC Sender 1"}]}'
  exit 0
 fi
 touch "$XDG_CONFIG_HOME/list"
 exec sleep 15
fi
read -r name
if [ "$ALT_NAMES" = "1" ]; then
 [[ "$name" == "VRC Sender "* ]] || exit 1
 name="VRCSender${name: -1}"
fi
read -r -N1 request
[ "$request" = "F" ] || exit 1
printf '\001\000\000\000\001\000\000\000\001\000\000\000\000\000\000\000'
case "$name" in
VRCSender1) printf '\377\000\000\377';;
VRCSender2) printf '\000\377\000\377';;
*) exit 1;;
esac
`
	if err := os.WriteFile(cfg.AutoCapture.Stream.SpoutHelperPath, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	l := collage.Layout{Width: 1920, Height: 1080, Panels: []collage.Panel{{Path: "0", Zoom: 1, View: "a"}, {Path: "1", Zoom: 1, View: "b"}}, Cuts: []collage.Cut{{Position: .5, Tilt: .35, Width: 6, Color: "#ffffff"}}}
	views := []appcore.CameraViewConfig{{ID: "a", CoordinateSpace: "world"}, {ID: "b", CoordinateSpace: "world"}}
	app := NewApp(filepath.Join(t.TempDir(), "config.json"), UIState{})
	app.ctx = context.Background()
	var frame CollageFrame
	t.Setenv("ALT_NAMES", "0")
	for range 2 {
		img, _, err := app.temporaryDollyImage(cfg, l, views, true, true, true, &frame)
		if err != nil {
			t.Fatal(err)
		}
		if img.RGBAAt(300, 500).R != 255 || img.RGBAAt(1600, 500).G != 255 {
			t.Fatal("incorrect sender mapping")
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "list")); !os.IsNotExist(err) {
		t.Fatal("unnecessary sender listing")
	}
	t.Run("moved", func(t *testing.T) { testDollyRetryAfterPlayerMove(t, cfg, l) })
	t.Setenv("ALT_NAMES", "1")
	img, _, err := app.temporaryDollyImage(cfg, l, views, true, true, true, &frame)
	if err != nil || img == nil || l.Panels[0].Sender != "VRC Sender 1" || l.Panels[1].Sender != "VRC Sender 2" {
		t.Fatal("alternate names", err, l.Panels)
	}
}

// Cancel on the actual Play packet. Parking must not inherit the canceled
// capture context, even on Windows where the shell-based tests are skipped.
func TestCollageTemporaryCancelledAfterPlay(t *testing.T) {
	t.Run("manual", func(t *testing.T) { testCancelAfterPlay(t, false) })
	t.Run("timer", func(t *testing.T) { testCancelAfterPlay(t, true) })
}

func testCancelAfterPlay(t *testing.T, scheduled bool) {
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir)
	server, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	if err = server.SetReadDeadline(time.Now().Add(6 * time.Second)); err != nil {
		t.Fatal(err)
	}
	cfg := appcore.DefaultConfig()
	cfg.AutoCapture.OSC.Host = "127.0.0.1"
	cfg.AutoCapture.OSC.SendPort = server.LocalAddr().(*net.UDPAddr).Port
	// Resolve an existing file. Cancellation happens before any receiver starts.
	cfg.AutoCapture.Stream.SpoutHelperPath = filepath.Join(dir, "unused")
	if err = os.WriteFile(cfg.AutoCapture.Stream.SpoutHelperPath, nil, 0600); err != nil {
		t.Fatal(err)
	}
	cfg.AutoCapture.Idle.Enabled = true
	cfg.AutoCapture.Idle.View.CoordinateSpace = "world"
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	after := make(chan []string, 1)
	go func() {
		var events []string
		playing := false
		defer func() { after <- events }()
		for {
			var packet [2048]byte
			n, _, e := server.ReadFromUDP(packet[:])
			if e != nil {
				return
			}
			addr, tags, _, ok := appcore.ParseOSCPacket(packet[:n])
			if !ok {
				continue
			}
			if addr+tags == "/dolly/Play,T" {
				playing = true
				cancel()
				continue
			}
			if playing && (strings.HasPrefix(addr, "/usercamera/") || strings.HasPrefix(addr, "/dolly/")) {
				events = append(events, addr+tags)
				if addr == "/usercamera/Flying" {
					return
				}
			}
		}
	}()
	l := collage.Layout{Width: 1920, Height: 1080, Panels: []collage.Panel{
		{Path: "0", Zoom: 1, View: "a"}, {Path: "1", Zoom: 1, View: "b"},
	}, Cuts: []collage.Cut{{Position: .5, Color: "#ffffff"}}}
	views := []appcore.CameraViewConfig{{ID: "a", CoordinateSpace: "world"}, {ID: "b", CoordinateSpace: "world"}}
	app := NewApp(filepath.Join(t.TempDir(), "config.json"), UIState{})
	var produced bool
	if scheduled {
		app.ctx = t.Context() // 通常のアプリは終了せず、タイマーだけを停止する。
		cfg.AutoCapture.Views = views
		cfg.ScheduledCollage = &l
		cfg.ScheduledSpout = &appcore.ScheduledSpoutConfig{Mode: appcore.ScheduledSpoutDolly, NativeLocal: true, SkipBackup: true, Fast: true}
		results, _, captureErr := app.runScheduledSpout(ctx, cfg, func() {}, nil)
		err, produced = captureErr, len(results) != 0
	} else {
		app.ctx = ctx
		var frame CollageFrame
		img, _, captureErr := app.temporaryDollyImage(cfg, l, views, true, true, true, &frame)
		err, produced = captureErr, img != nil
	}
	got := <-after
	// There is no stop reply from this test receiver. Do not start
	// another path or send a Pose that would enter flight on cancel.
	want := []string{"/dolly/Play,F", "/usercamera/DollyPathsStayVisible,F", "/usercamera/Lock,F",
		"/usercamera/LookAtMe,F", "/usercamera/SmoothMovement,F", "/dolly/Import,s", "/usercamera/Flying,F"}
	if !errors.Is(err, context.Canceled) || produced || !slices.Equal(got, want) {
		t.Fatal("canceled capture did not park cleanly", err, got)
	}
}
