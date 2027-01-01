package main

import (
	"net"
	"testing"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
	"github.com/hatolife/ClipForVRChat/internal/vrclink"
)

func TestCollageLoop(t *testing.T) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	now := time.Now()
	cfg := appcore.AutoCaptureOSCConfig{Host: "127.0.0.1", SendPort: conn.LocalAddr().(*net.UDPAddr).Port}
	a := App{dollyLoop: collageLoop{started: now, cfg: cfg}}
	var buf [128]byte
	for i := 1; i <= 2; i++ {
		a.dollyLoop.observe(now, true)
		now = now.Add(time.Minute)
		a.dollyLoop.observe(now, false)
		conn.SetReadDeadline(time.Now().Add(time.Second))
		n, _, err := conn.ReadFromUDP(buf[:])
		addr, tags, _, ok := appcore.ParseOSCPacket(buf[:n])
		if addr == "/avatar/parameters/AvatarBeacon/version" {
			n, _, err = conn.ReadFromUDP(buf[:])
			addr, tags, _, ok = appcore.ParseOSCPacket(buf[:n])
		}
		if err != nil || !ok || addr != "/dolly/Play" || tags != ",T" || a.dollyLoop.count != i {
			t.Fatalf("%s %s %v", addr, tags, err)
		}
	}
	a.EndCollageLoop()
	a.dollyLoop.observe(now.Add(time.Minute), false)
	for _, delay := range []time.Duration{2 * time.Second, 58 * time.Second, 70 * time.Second} {
		l := collageLoop{started: now, cfg: cfg}
		l.observe(now.Add(delay), false)
		l.observe(now.Add(time.Minute), false)
		if !l.started.IsZero() || l.count != 0 {
			t.Fatal(delay)
		}
	}
	conn.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
	if _, _, err := conn.ReadFromUDP(buf[:]); err == nil {
		t.Fatal("unexpected restart")
	}
}

func TestStreamExportDoesNotTakeOverDolly(t *testing.T) {
	a := App{}
	assertBusy := func() {
		t.Helper()
		if ch, release := a.listenStreamExport(); ch != nil || release != nil {
			t.Fatal("stole active export or playback")
		}
	}
	a.dollyLoop.started = time.Now()
	assertBusy()
	a.dollyLoop = collageLoop{}
	a.dollyPath = "active"
	assertBusy()
	a.dollyPath = ""
	ch, release := a.listenStreamExport()
	if ch == nil || release == nil {
		t.Fatal("missing receiver")
	}
	assertBusy()
	if !a.observeDolly(vrclink.DollyEvent{ExportPath: "local"}) {
		t.Fatal("missed export")
	}
	if got := <-ch; got != "local" {
		t.Fatal(got)
	}
	release()
	next, done := a.listenStreamExport()
	if next == nil {
		t.Fatal("still owns channel")
	}
	release()
	if !a.observeDolly(vrclink.DollyEvent{ExportPath: "second"}) {
		t.Fatal("previous release cleared a later listener")
	}
	done()
	if a.observeDolly(vrclink.DollyEvent{ExportPath: "late"}) {
		t.Fatal("late response accepted")
	}
}
