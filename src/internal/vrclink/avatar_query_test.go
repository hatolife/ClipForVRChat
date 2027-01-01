package vrclink

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
)

const testBeaconPath = "/avatar/parameters/avatar_beacon"
const testQueryName = "VRChat-Client-01A2BC"

func queryTree() avatarQueryNode {
	tree := avatarQueryNode{FullPath: testBeaconPath, Contents: map[string]avatarQueryNode{}}
	for part, xyz := range map[string][]float32{"coord": {.75, .25, .5}, "forward": {1, .5, .5}} {
		p := avatarQueryNode{FullPath: testBeaconPath + "/" + part, Contents: map[string]avatarQueryNode{}}
		for i, axis := range []string{"x", "y", "z"} {
			p.Contents[axis] = avatarQueryNode{FullPath: p.FullPath + "/" + axis, Access: 3, Type: "f", Value: []*float32{&xyz[i]}}
		}
		tree.Contents[part] = p
	}
	return tree
}

func queryFixture(t *testing.T, before func(*testLink, *avatarQueryNode)) (*testLink, *atomic.Int32) {
	t.Helper()
	// The newest log wins across all candidate directories. Keep an active
	// VRChat session from supplying a real OSCQuery endpoint to this test.
	profile := t.TempDir()
	t.Setenv("USERPROFILE", profile)
	t.Setenv("LOCALAPPDATA", filepath.Join(profile, "AppData", "Local"))
	l := newBeaconLink(t)
	ac := &l.cfg.AutoCapture
	ac.Presence.WatchOutputLog = true
	ac.Presence.OutputLogDirectory = t.TempDir()
	ac.OSC.Host = "127.0.0.1"
	ac.OSC.SendPort = 9000
	l.cfg.Normalize()
	calls := new(atomic.Int32)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.RequestURI() {
		case "/?HOST_INFO":
			json.NewEncoder(w).Encode(map[string]any{"NAME": testQueryName, "OSC_IP": "127.0.0.1", "OSC_PORT": 9000, "OSC_TRANSPORT": "UDP"})
		case testBeaconPath:
			tree := queryTree()
			if before != nil {
				before(l, &tree)
			}
			json.NewEncoder(w).Encode(tree)
		default:
			t.Errorf("unexpected endpoint %q", r.URL.RequestURI())
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	addr := server.Listener.Addr().(*net.TCPAddr)
	text := fmt.Sprintf("2027.01.01 12:34:56 Debug      -  Advertising Service %s of type OSCQuery on %d\r\nJoining wrld_one:1234\navtr_first\n", testQueryName, addr.Port)
	if err := os.WriteFile(filepath.Join(ac.Presence.OutputLogDirectory, "output_log_vrchat.txt"), []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	return l, calls
}

func TestAvatarQueryStartupWithOnlyUnrelatedOSC(t *testing.T) {
	l, calls := queryFixture(t, nil)
	l.cfg.AutoCapture.OSC.ReceivePort = freeUDPPortForTest(t)
	l.Restart(t.Context(), l.cfg)
	defer stopReceiverForTest(l)
	waitForOSCReceiverStart(t, appcore.DiagnosticLogPath(l.configPath))
	dest := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: l.cfg.AutoCapture.OSC.ReceivePort}
	conn, err := net.DialUDP("udp4", nil, dest)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for range 3 {
		if _, err = conn.Write(buildOSCFloatPacketForIntegration("/avatar/parameters/Upright", .3)); err != nil {
			t.Fatal(err)
		}
	}
	got := waitForAvatarOSCBasisReady(t, l)
	if got.Pose.Position.X != 500 || got.Pose.Position.Y != -500 || got.Pose.Rotation.Y != 90 || calls.Load() != 2 {
		t.Fatalf("unexpected result %+v (%d reads)", got, calls.Load())
	}
	if entries := l.ReceiveLog(); len(entries) != 3 {
		t.Fatalf("query was treated as UDP: %d", len(entries))
	}
	cached := l.AvatarBasis(l.cfg, time.Now().Add(20*time.Minute))
	if cached.Status != "last_known" || cached.Pose != got.Pose || cached.UpdatedAt != got.UpdatedAt {
		t.Fatal("cache was discarded or retimed")
	}
	l.HandlePacket(buildOSCFloatPacketForIntegration(testBeaconPath+"/coord/x", .625), time.Now())
	if fresh := l.PlayerBasis(l.cfg, time.Now()); !fresh.Fresh || fresh.Pose.Position.X != 250 {
		t.Fatalf("OSC did not supersede query: %+v", fresh)
	}
}

func TestAvatarQueryRejectsPartialAndUnrelatedData(t *testing.T) {
	for _, tc := range []string{"missing", "legacy", "zero", "direction", "null", "redirected leaf", "large", "wrong client", "different port", "nonlocal", "manual", "logs disabled", "other prefix", "cancel"} {
		t.Run(tc, func(t *testing.T) {
			l, calls := queryFixture(t, func(_ *testLink, n *avatarQueryNode) {
				x := n.Contents["coord"].Contents["x"]
				switch tc {
				case "missing":
					delete(n.Contents, "forward")
				case "legacy":
					n.Contents["coord"].Contents["xSign"] = x
				case "zero":
					*x.Value[0] = 0
				case "direction":
					*n.Contents["forward"].Contents["x"].Value[0] = .5
				case "null":
					x.Value[0] = nil
				case "redirected leaf":
					x.FullPath = testBeaconPath + "/forward/y"
				case "large":
					n.Type = strings.Repeat("x", 65537)
				}
				n.Contents["coord"].Contents["x"] = x
			})
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			want := int32(2)
			switch tc {
			case "wrong client":
				target, _ := l.queryTargetLocked(l.cfg, 0)
				target.name = "VRChat-Client-ABCDEF"
				if target.read(ctx, time.Now()) != nil || calls.Load() != 1 {
					t.Fatal("unrelated client accepted")
				}
				return
			case "different port":
				l.cfg.AutoCapture.OSC.SendPort++
				want = 1
			case "nonlocal":
				l.cfg.AutoCapture.OSC.Host = "192.0.2.1"
				want = 0
			case "manual":
				l.cfg.AutoCapture.PlayerLocal.BasisSource = "manual"
				want = 0
			case "logs disabled":
				l.cfg.AutoCapture.Presence.WatchOutputLog = false
				want = 0
			case "other prefix":
				l.cfg.AutoCapture.PlayerLocal.AvatarOSC.ParameterPrefix = "ATG"
				want = 0
			case "cancel":
				cancel()
				want = 0
			}
			l.tryAvatarQuery(ctx, 0)
			if !l.latestAvatarOSCBasis.UpdatedAt.IsZero() || len(l.avatarOSCBasisSamples) > 0 || calls.Load() != want {
				t.Fatalf("unexpected seed or queries: %d, wanted %d", calls.Load(), want)
			}
		})
	}
}

func TestAvatarQueryCannotOverwriteAnInterveningChange(t *testing.T) {
	for _, tc := range []string{"receiver", "instance", "avatar", "parameter", "complete", "already valid"} {
		t.Run(tc, func(t *testing.T) {
			l, calls := queryFixture(t, func(l *testLink, _ *avatarQueryNode) {
				switch tc {
				case "receiver":
					l.mu.Lock()
					l.receiverSeq++
					l.mu.Unlock()
				case "instance", "avatar":
					change := "Joining wrld_one:8888"
					if tc == "avatar" {
						change = "avtr_second"
					}
					path := filepath.Join(l.cfg.AutoCapture.Presence.OutputLogDirectory, "output_log_vrchat.txt")
					f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
					if err != nil {
						t.Error(err)
						return
					}
					_, err = fmt.Fprintln(f, change)
					if err != nil {
						t.Error(err)
					}
					f.Close()
				case "parameter":
					l.HandlePacket(buildOSCFloatPacketForIntegration(testBeaconPath+"/coord/x", .625), time.Now())
				case "complete":
					l.mu.Lock()
					l.avatarOSCBasisSamples = readyAvatarOSCBasisSamples(time.Now())
					l.rebuildAvatarOSCBasisLocked(l.cfg, time.Now(), "")
					l.mu.Unlock()
				}
			})
			if tc == "already valid" {
				old := time.Now().Add(-time.Minute)
				l.avatarOSCBasisSamples = readyAvatarOSCBasisSamples(old)
				l.AvatarBasis(l.cfg, old)
			}
			l.tryAvatarQuery(t.Context(), 0)
			got := l.AvatarBasis(l.cfg, time.Now())
			switch tc {
			case "complete", "already valid":
				if !got.usable() || got.Pose.Position.X == 500 {
					t.Fatal("overwrote a valid pose")
				}
				if tc == "already valid" && (calls.Load() != 0 || got.Status != "last_known") {
					t.Fatal("queried despite cached pose")
				}
			case "parameter":
				if got.usable() || len(l.avatarOSCBasisSamples) != 1 || l.avatarOSCBasisSamples["avatar_beacon/coord/x"].Float != .625 {
					t.Fatal("partial OSC mixed with an older response")
				}
			default:
				if got.usable() || len(l.avatarOSCBasisSamples) != 0 || calls.Load() != 2 {
					t.Fatal("query crossed a client or session change", tc, calls.Load())
				}
			}
		})
	}
}

func TestAvatarQueryNeverFollowsRedirect(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Redirect(w, r, "/unexpected", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	target := avatarQueryTarget{port: server.Listener.Addr().(*net.TCPAddr).Port}
	if target.read(t.Context(), time.Now()) != nil || calls.Load() != 1 {
		t.Fatal("followed an OSCQuery redirect")
	}
}

func TestAvatarQueryManualRecheckAfterMissingCoordinate(t *testing.T) {
	l, calls := queryFixture(t, nil)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	l.cancel = cancel
	l.RecheckAvatarBeacon(ctx)
	if calls.Load() != 0 {
		t.Fatal("silent receiver initiated a query")
	}
	l.HandlePacket(buildOSCFloatPacketForIntegration("/avatar/parameters/Upright", .3), time.Now())
	before := l.PlayerBasis(l.cfg, time.Now())
	if before.Status != "partial" || !strings.Contains(before.Error, "もう一度確認する") {
		t.Fatal(before)
	}
	if _, err := before.capturePose(); err == nil || err.Error() != before.Error {
		t.Fatal("different feedback when shooting", err)
	}
	l.RecheckAvatarBeacon(ctx)
	if !l.PlayerBasis(l.cfg, time.Now()).Fresh || calls.Load() != 2 {
		t.Fatal("manual check did not fill the missing axes")
	}
	l.RecheckAvatarBeacon(ctx)
	if calls.Load() != 2 {
		t.Fatal("queried again despite a valid pose")
	}
}
